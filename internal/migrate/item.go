// Package migrate moves a repository's file-based procoder backlog into
// Kuvryn Orbit (spec orbit-migration): it reads every milestone, epic,
// story, bug, sprint, todo, ADR, spec and plan, replays them through the
// Orbit API with their historical dates, proves they arrived, and stages
// the removal of the files.
//
// Nothing here runs from a hook, and nothing here executes anything a
// session wrote: the files are read as data and sent as text. Every write
// is recorded in .procoder/orbit-map.json before and after it is sent, so
// an interrupted run resumes instead of duplicating.
package migrate

import (
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"sort"
	"strings"
	"time"
)

// The kinds, as they appear in a procoder ID ("story/<file>") and in
// .procoder/orbit-map.json. A bug is a story file with a Type: bug header,
// so its ID reads story/ too.
const (
	KMilestone = "milestone"
	KEpic      = "epic"
	KStory     = "story"
	KSprint    = "sprint"
	KTodo      = "todo"
	KADR       = "adr"
	KSpec      = "spec"
	KPlan      = "plan"
)

// dirs maps each kind to the directory its files live in. Together they
// are the "migrated directories" the inventory and cleanup speak about.
var dirs = []struct{ Kind, Dir string }{
	{KMilestone, ".procoder/backlog/milestones"},
	{KEpic, ".procoder/backlog/epics"},
	{KStory, ".procoder/backlog/stories"},
	{KSprint, ".procoder/backlog/sprints"},
	{KTodo, ".procoder/todo"},
	{KADR, ".procoder/adr"},
	{KSpec, ".procoder/specs"},
	{KPlan, ".procoder/plans"},
}

// Criterion is one acceptance criterion of a story or todo: `- [ ]` open,
// `- [x]` met, `- [-]` not applicable.
type Criterion struct {
	Text          string
	Checked       bool
	NotApplicable bool
}

// State is the criterion's state in Orbit's words.
func (c Criterion) State() string {
	switch {
	case c.Checked:
		return "met"
	case c.NotApplicable:
		return "not_applicable"
	}
	return "open"
}

// The three classes an item's status falls in. Orbit's status categories
// are finer (todo, in_progress); for a file only "finished how" matters.
const (
	classOpen      = "open"
	classDone      = "done"
	classCancelled = "cancelled"
)

// classOf is the class of an Orbit status category: anything that is not
// done or cancelled is still open.
func classOf(category string) string {
	switch category {
	case "done":
		return classDone
	case "cancelled":
		return classCancelled
	}
	return classOpen
}

// Event is one dated step of an item's life: its creation, or a change of
// status. At is the timestamp the item's Orbit history entry carries.
type Event struct {
	At time.Time
	// Class is the class the item entered at this event.
	Class string
}

// Item is one procoder file read for migration.
type Item struct {
	Kind string
	ID   string // the file name without .md; an ADR's number ("0002")
	Path string // repo-relative, forward slashes
	SHA  string // SHA-256 of the file's bytes
	Text string // the file, line endings normalised

	Title   string
	Headers map[string]string
	Carried []string // every Carried: line, in order
	Status  string
	// Class is open, done or cancelled. A cancelled story or todo (`Status:
	// cancelled`) is finished but not done — its criteria may stay open.
	Class string

	// The parts the Orbit object is built from.
	Sections []Section // every ## section, in file order
	Criteria []Criterion
	// CriterionAdded is when git first saw each criterion's line, parallel to
	// Criteria; the zero time where git has no answer.
	CriterionAdded []time.Time
	// CriterionDecided is when git first saw each decided (met or not
	// applicable) criterion in that state; zero for an open one or one git
	// has no answer for.
	CriterionDecided []time.Time
	Evidence         string // the Evidence section, comments stripped; "" when none

	// References, as procoder IDs (kind/id); resolved while reading.
	Parent string // story/todo: the epic; epic: the milestone
	Sprint string // story: the sprint it is committed to
	// Blocked is the Blocked-by: line.
	Blocked string
	// Bug is true for a story file with Type: bug; Severity is its s1..s4.
	Bug      bool
	Severity string

	// Spec is the epic's Spec: header, "name @ fingerprint".
	SpecName, SpecPrint string
	// Supersedes is the ADR number this ADR supersedes ("" when none);
	// SupersededBy is the number that supersedes it.
	Supersedes, SupersededBy string
	// SpecRef is a plan's Spec: path as the spec's procoder ID.
	SpecRef string

	// Events is the dated life of the item: the first is its creation.
	Events []Event
	// Closed is the last event's time for a done or cancelled item, the zero
	// time when the item is still open.
	Closed time.Time
	// End is an open sprint's end date, as the operator stated it.
	End time.Time
	// Members are, for a sprint, the stories committed to it and those
	// carried back out of it.
	Committed, CarriedOut []string
}

// Scope is every story a sprint held, committed or carried back out, each
// once: a story carried out of a sprint and pulled back into it is in both
// lists, and Orbit's scope holds it once.
func (it *Item) Scope() []string {
	var refs []string
	seen := map[string]bool{}
	for _, ref := range append(slices.Clone(it.Committed), it.CarriedOut...) {
		if !seen[ref] {
			seen[ref] = true
			refs = append(refs, ref)
		}
	}
	return refs
}

// Done, Cancelled and Finished read the item's Class.
func (it *Item) Done() bool      { return it.Class == classDone }
func (it *Item) Cancelled() bool { return it.Class == classCancelled }
func (it *Item) Finished() bool  { return it.Class != classOpen }

// lastDone is when the item was last done in its history, and whether it
// ever was.
func (it *Item) lastDone() (time.Time, bool) {
	var at time.Time
	var ok bool
	for _, e := range it.Events {
		if e.Class == classDone {
			at, ok = e.At, true
		}
	}
	return at, ok
}

// late reports whether criterion i was added after the item's last done
// step, going by git: the work was done, and the criterion came with what
// was done next (a reopening). Orbit takes it as a later write to the
// checklist. A criterion git cannot date is never late, so it is written
// with the rest and judged against the done step like any other.
func (it *Item) late(i int) bool {
	if it.Done() || i >= len(it.CriterionAdded) || it.CriterionAdded[i].IsZero() {
		return false
	}
	done, ok := it.lastDone()
	return ok && it.CriterionAdded[i].After(done)
}

// lateOrder is the late criteria by the date git first saw them, then file
// order: the order their writes must be made in.
func (it *Item) lateOrder() []int {
	var idx []int
	for i := range it.Criteria {
		if it.late(i) {
			idx = append(idx, i)
		}
	}
	sort.SliceStable(idx, func(a, b int) bool { return it.CriterionAdded[idx[a]].Before(it.CriterionAdded[idx[b]]) })
	return idx
}

// allIdx is every criterion's file index.
func (it *Item) allIdx() []int {
	idx := make([]int, len(it.Criteria))
	for i := range idx {
		idx[i] = i
	}
	return idx
}

// initial is the file indices of the criteria written with the item's
// checklist, in file order: every one that is not late.
func (it *Item) initial() []int {
	var idx []int
	for i := range it.Criteria {
		if !it.late(i) {
			idx = append(idx, i)
		}
	}
	return idx
}

// Ref is the item's procoder ID, "kind/id".
func (it *Item) Ref() string { return it.Kind + "/" + it.ID }

// Section returns the named section's text, comments stripped and trimmed.
func (it *Item) Section(name string) string {
	for _, s := range it.Sections {
		if s.Name == name {
			return s.Body
		}
	}
	return ""
}

// Section is one "## Name" part of a file.
type Section struct{ Name, Body string }

func sum(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// firstLine is s up to its first newline, cut to n runes.
func firstLine(s string, n int) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	r := []rune(s)
	if len(r) > n {
		r = r[:n]
	}
	return strings.TrimSpace(string(r))
}
