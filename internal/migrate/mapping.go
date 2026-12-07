package migrate

import (
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

// markerPrefix starts the last line of every migrated item's description
// or body. Resume finds its own items by it after the 24 h idempotency
// window, and the foreign-issue preflight tells them from other people's.
const markerPrefix = "procoder-id: "

// Marker is the line an item carries.
func Marker(ref string) string { return markerPrefix + ref }

// withMarker appends the marker as the last line of text.
func withMarker(text, ref string) string {
	text = strings.TrimRight(text, "\n ")
	if text == "" {
		return Marker(ref)
	}
	return text + "\n\n" + Marker(ref)
}

// MarkerOf is the procoder ID in the last non-empty line of text, or "".
func MarkerOf(text string) string {
	lines := strings.Split(strings.TrimRight(text, "\n \t"), "\n")
	last := strings.TrimSpace(lines[len(lines)-1])
	if rest, ok := strings.CutPrefix(last, markerPrefix); ok {
		return strings.TrimSpace(rest)
	}
	return ""
}

// StripMarker is text without its trailing marker line.
func StripMarker(text string) string {
	text = strings.TrimRight(text, "\n \t")
	lines := strings.Split(text, "\n")
	if strings.HasPrefix(strings.TrimSpace(lines[len(lines)-1]), markerPrefix) {
		lines = lines[:len(lines)-1]
	}
	return strings.TrimRight(strings.Join(lines, "\n"), "\n \t")
}

// maxSummary is Orbit's longest issue summary, in characters.
const maxSummary = 500

// IssueSummary is the issue's summary: the title, or — for a title Orbit's
// summary cannot hold — its first 499 characters and an ellipsis. The full
// title then opens the description, so nothing is lost.
func IssueSummary(it *Item) string {
	if utf8.RuneCountInString(it.Title) <= maxSummary {
		return it.Title
	}
	return string([]rune(it.Title)[:maxSummary-1]) + "…"
}

// Description is the Markdown an issue is created with, without its
// marker: the Description section, every other section the file carries
// kept under its own heading, then the epic's Spec: line, ## Carried and
// ## Blocked by. The Evidence and Acceptance criteria sections are not in
// it: they become evidence and criteria.
func Description(it *Item) string {
	var parts []string
	if IssueSummary(it) != it.Title {
		parts = append(parts, "Title: "+it.Title)
	}
	if d := it.Section("Description"); d != "" {
		parts = append(parts, d)
	}
	for _, s := range it.Sections {
		switch s.Name {
		case "Description", "Acceptance criteria", "Evidence":
			continue
		}
		parts = append(parts, "## "+s.Name+"\n\n"+s.Body)
	}
	if it.Kind == KEpic && it.Headers["Spec"] != "" {
		parts = append(parts, "Spec: "+it.Headers["Spec"])
	}
	if len(it.Carried) > 0 {
		var b strings.Builder
		b.WriteString("## Carried\n\n")
		for i, c := range it.Carried {
			if i > 0 {
				b.WriteString("\n")
			}
			b.WriteString("- " + c)
		}
		parts = append(parts, b.String())
	}
	if it.Blocked != "" {
		parts = append(parts, "## Blocked by\n\n"+it.Blocked)
	}
	return strings.Join(parts, "\n\n")
}

// IssueDescription is Description with the marker, as sent.
func IssueDescription(it *Item) string { return withMarker(Description(it), it.Ref()) }

// Labels are the labels an issue carries: the bug's severity and the
// todo's marker label.
func Labels(it *Item) []string {
	var l []string
	if it.Bug && it.Severity != "" {
		l = append(l, "severity-"+it.Severity)
	}
	if it.Kind == KTodo {
		l = append(l, "procoder-todo")
	}
	return l
}

// IssueType is the Orbit issue-type key of an item.
func IssueType(it *Item) string {
	switch {
	case it.Kind == KEpic:
		return "epic"
	case it.Kind == KTodo:
		return "task"
	case it.Bug:
		return "bug"
	}
	return "story"
}

// SprintName is the sprint's title, cut to Orbit's 120 characters; the
// goal then starts with the full title so nothing is lost.
func SprintName(it *Item) string {
	if utf8.RuneCountInString(it.Title) <= 120 {
		return it.Title
	}
	r := []rune(it.Title)
	return string(r[:119]) + "…"
}

// SprintGoal is the sprint's goal as sent, with its marker.
func SprintGoal(it *Item) string {
	g := it.Section("Goal")
	if SprintName(it) != it.Title {
		g = "Title: " + it.Title + "\n\n" + g
	}
	return withMarker(g, it.Ref())
}

// SprintRetro is the retrospective: the Result and Retro sections under
// their own headings, then any other section the file carries.
func SprintRetro(it *Item) string {
	var parts []string
	for _, s := range it.Sections {
		if s.Name == "Goal" || s.Body == "" {
			continue
		}
		parts = append(parts, "## "+s.Name+"\n\n"+s.Body)
	}
	return strings.Join(parts, "\n\n")
}

// MilestoneOutcome is the milestone's outcome as sent, with its marker.
func MilestoneOutcome(it *Item) string {
	parts := []string{}
	for _, s := range it.Sections {
		if s.Body == "" {
			continue
		}
		if s.Name == "Goal" {
			parts = append(parts, s.Body)
			continue
		}
		parts = append(parts, "## "+s.Name+"\n\n"+s.Body)
	}
	return withMarker(strings.Join(parts, "\n\n"), it.Ref())
}

// EvidenceSource is a note's short label: the Evidence section's first
// line, cut to Orbit's 200 characters.
func EvidenceSource(text string) string {
	if s := firstLine(text, 200); s != "" {
		return s
	}
	return "evidence"
}

// maxNoteBytes is what a note evidence ref's text holds.
const maxNoteBytes = 8192

// rfc is the form every historical time is sent in.
func rfc(t time.Time) string { return t.UTC().Format(time.RFC3339) }

// gap separates two steps of one item's history, so each is strictly
// after the one before it whatever resolution the source dates had.
const gap = 2 * time.Second

// Timeline is when each step of an issue's replay is dated, in the order
// the steps run: the creation, the checklist, each criterion's decision,
// each status change, the evidence. Derived from the item alone, so a
// resumed run dates the remaining steps exactly as the first would have.
type Timeline struct {
	Create, Checklist time.Time
	States            []time.Time // one per criterion
	Transitions       []time.Time // one per status change after the creation
	// Late is when each late criterion (Item.late) is added and, when it is
	// not open, when its state is decided, by file index.
	Late     map[int]LateStep
	Evidence time.Time
}

// LateStep dates a criterion added after the item was done.
type LateStep struct{ Add, Decide time.Time }

// TimelineOf computes the dates of an issue's replay.
func TimelineOf(it *Item) Timeline {
	var tl Timeline
	last := it.Events[0].At
	tl.Create = last
	// A derived step is a little after the one before it, but never after
	// now: Orbit refuses a historical write in the future.
	ceiling := now().UTC()
	step := func(want time.Time) time.Time {
		if !want.After(last) {
			want = last.Add(gap)
		}
		if want.After(ceiling) {
			want = ceiling
			if want.Before(last) {
				want = last
			}
		}
		last = want
		return want
	}
	tl.Checklist = step(last)
	// The criteria were decided around the time the item was finished, the
	// last one a step before it, so the status change keeps its own time.
	decided := last
	if it.Finished() && len(it.Events) > 1 {
		decided = it.Events[len(it.Events)-1].At
	}
	for i := range it.Criteria {
		tl.States = append(tl.States, step(decided.Add(-gap*time.Duration(len(it.Criteria)-i))))
	}
	for _, e := range it.Events[1:] {
		tl.Transitions = append(tl.Transitions, step(e.At))
	}
	// Every late criterion is added first, in the order git saw them, and
	// then the ones the file has decided are decided, in the order git saw
	// that: the order the writes are made in, so no step is dated before the
	// one it follows.
	order := it.lateOrder()
	for _, i := range order {
		if tl.Late == nil {
			tl.Late = map[int]LateStep{}
		}
		tl.Late[i] = LateStep{Add: step(it.CriterionAdded[i])}
	}
	var decide []int
	for _, i := range order {
		if it.Criteria[i].State() != "open" {
			decide = append(decide, i)
		}
	}
	sort.SliceStable(decide, func(a, b int) bool { return it.CriterionDecided[decide[a]].Before(it.CriterionDecided[decide[b]]) })
	for _, i := range decide {
		ls := tl.Late[i]
		ls.Decide = step(it.CriterionDecided[i])
		tl.Late[i] = ls
	}
	tl.Evidence = step(last.Add(gap))
	return tl
}

// limit checks the sizes Orbit enforces and the mapping cannot shrink
// without losing text.
func (inv *Inventory) limits() {
	for _, it := range inv.Items {
		switch it.Kind {
		case KStory, KTodo, KEpic:
			if IssueSummary(it) != it.Title {
				inv.Notes = append(inv.Notes, fmt.Sprintf("%s: the title is over %d characters, so the summary is cut and the description starts with the full title", it.Path, maxSummary))
			}
			if len(it.Evidence) > maxNoteBytes {
				inv.lost(it, "the Evidence section is %d bytes; a note holds %d", len(it.Evidence), maxNoteBytes)
			}
		case KSprint:
			if n := utf8.RuneCountInString(SprintGoal(it)); n > 2000 {
				inv.lost(it, "the sprint goal is %d characters; Orbit's holds 2000", n)
			}
			if it.Done() && len(it.Events) > 0 && !it.Closed.IsZero() {
				start, end := sprintDates(it)
				if end.Sub(start) > sprintDays*24*time.Hour {
					inv.lost(it, "ran from %s to %s, which is more than 55 days — Orbit's 56-day sprint limit counts both dates, and the date the file records cannot be carried",
						start.Format("2006-01-02"), end.Format("2006-01-02"))
				}
			}
			if SprintName(it) != it.Title {
				inv.Notes = append(inv.Notes, fmt.Sprintf("%s: the title is over 120 characters, so the name is cut and the goal starts with the full title", it.Path))
			}
		}
	}
}
