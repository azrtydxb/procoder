package migrate

import (
	"fmt"
	"path"
	"regexp"
	"sort"
	"strings"
	"time"

	"procoder/internal/backlog"
	"procoder/internal/store"
	"procoder/internal/textutil"
)

// Inventory is everything the migration read and everything it found
// wrong with it.
type Inventory struct {
	Items []*Item
	// Problems stop every mode: an unreadable file, a broken reference, a
	// second open sprint, a spec fingerprint that no longer matches.
	Problems []string
	// Uncarriable are the fields the mapping cannot carry. They are
	// problems too (--apply refuses while any exists), kept apart so the
	// dry run can name them as what they are.
	Uncarriable []string
	// Notes are values Orbit requires and the files do not state, filled
	// by a rule the dry run prints. They never block.
	Notes []string
	// Files is every file under the migrated directories, repo-relative:
	// the inventory --verify and --cleanup compare against the map.
	Files []string

	byRef map[string]*Item
}

// Find is the item with this procoder ID, or nil.
func (inv *Inventory) Find(ref string) *Item { return inv.byRef[ref] }

// Clean reports whether nothing blocks an apply.
func (inv *Inventory) Clean() bool { return len(inv.Problems) == 0 && len(inv.Uncarriable) == 0 }

func (inv *Inventory) problem(it *Item, format string, a ...any) {
	inv.Problems = append(inv.Problems, where(it)+fmt.Sprintf(format, a...))
}

func (inv *Inventory) lost(it *Item, format string, a ...any) {
	inv.Uncarriable = append(inv.Uncarriable, where(it)+fmt.Sprintf(format, a...))
}

func where(it *Item) string {
	if it == nil {
		return ""
	}
	return it.Path + ": "
}

var (
	headerRe   = regexp.MustCompile(`^([A-Z][A-Za-z-]*):[ \t]*(.*?)\s*$`)
	checkboxRe = regexp.MustCompile(`^\s*- \[([ xX-])\]\s*(.*?)\s*$`)
	dateRe     = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
	statusDone = regexp.MustCompile(`^(done|closed)\b\s*(\d{4}-\d{2}-\d{2})?\s*$`)
	// statusCancelled is a story or todo that was dropped. The spelling is
	// the one word; "canceled" is not a status Orbit's file mode knows, so it
	// is reported as one that would be dropped.
	statusCancelled = regexp.MustCompile(`^cancelled\b\s*(\d{4}-\d{2}-\d{2})?\s*$`)
	severityRe      = regexp.MustCompile(`^s[1-4]$`)
	openDated       = regexp.MustCompile(`^open(?:\s+(\d{4}-\d{2}-\d{2}))?$`)
	adrNumberRe     = regexp.MustCompile(`^(\d{4})-`)
	supersededR     = regexp.MustCompile(`^superseded-by-(\d{4})$`)
)

// allowedHeaders is every header each kind may carry. A header outside it
// is a line Orbit has nowhere to put, so it is reported, never dropped.
var allowedHeaders = map[string][]string{
	KMilestone: {"Status", "Created", "Target"},
	KEpic:      {"Status", "Created", "Milestone", "Spec"},
	KStory:     {"Status", "Created", "Epic", "Sprint", "Type", "Severity", "Blocked-by", "Carried"},
	KSprint:    {"Status", "Created"},
	KTodo:      {"Status", "Created"},
	KADR:       {"Status", "Date", "Supersedes"},
}

// Read reads every artifact under the migrated directories. A file that
// cannot be read or parsed is a problem naming it; it is never skipped.
func Read(root string) *Inventory {
	inv := &Inventory{byRef: map[string]*Item{}}
	for _, d := range dirs {
		names, err := store.ListDir(root, d.Dir)
		if err != nil {
			inv.Problems = append(inv.Problems, d.Dir+": unreadable: "+err.Error())
			continue
		}
		for _, name := range names {
			rel := d.Dir + "/" + name
			inv.Files = append(inv.Files, rel)
			if !strings.HasSuffix(name, ".md") {
				inv.Uncarriable = append(inv.Uncarriable, rel+": not a Markdown file; it has no Orbit object")
				continue
			}
			raw, err := store.LoadIn(root, d.Dir, name)
			if err != nil {
				inv.Problems = append(inv.Problems, rel+": unreadable: "+err.Error())
				continue
			}
			it := parseItem(inv, d.Kind, rel, strings.TrimSuffix(name, ".md"), raw)
			if it == nil {
				continue
			}
			if old := inv.byRef[it.Ref()]; old != nil {
				inv.problem(it, "has the same procoder ID %s as %s", it.Ref(), old.Path)
				continue
			}
			inv.byRef[it.Ref()] = it
			inv.Items = append(inv.Items, it)
		}
	}
	sort.Strings(inv.Files)
	inv.link(root)
	inv.History(root)
	inv.checkOpenAtDone()
	inv.limits()
	inv.checkMilestones()
	inv.checkDocuments()
	return inv
}

func parseItem(inv *Inventory, kind, rel, stem string, raw []byte) *Item {
	text := strings.ReplaceAll(string(raw), "\r\n", "\n")
	it := &Item{Kind: kind, ID: stem, Path: rel, SHA: sum(raw), Text: text, Headers: map[string]string{}, Class: classOpen}
	if kind == KADR {
		m := adrNumberRe.FindStringSubmatch(stem)
		if m == nil {
			inv.problem(it, "an ADR file name starts with its four-digit number")
			return nil
		}
		it.ID = m[1]
	}
	it.Title, it.Headers, it.Carried, it.Sections = split(inv, it, text)
	if it.Title == "" {
		inv.problem(it, "has no `# title` line")
		return nil
	}
	it.Status = it.Headers["Status"]
	if allowed, ok := allowedHeaders[kind]; ok {
		for k := range it.Headers {
			if !contains(allowed, k) {
				inv.lost(it, "the header %s: has no place in Orbit and would be dropped", k)
			}
		}
		if len(it.Carried) > 0 && !contains(allowed, "Carried") {
			inv.lost(it, "the header Carried: has no place in Orbit and would be dropped")
		}
	}
	if kind == KStory || kind == KTodo {
		readCriteria(inv, it)
		it.Evidence = it.Section("Evidence")
	}
	switch kind {
	case KStory:
		it.Bug = strings.EqualFold(it.Headers["Type"], "bug")
		if t := it.Headers["Type"]; t != "" && !it.Bug {
			inv.lost(it, "Type: %s — only bug is carried (as the bug issue type)", t)
		}
		it.Severity = it.Headers["Severity"]
		if it.Severity != "" && !severityRe.MatchString(it.Severity) {
			inv.lost(it, "Severity: %s is not s1..s4", it.Severity)
		}
		it.Blocked = it.Headers["Blocked-by"]
	case KADR:
		readADR(inv, it)
	}
	if kind == KSpec || kind == KPlan {
		return it
	}
	checkStatus(inv, it)
	return it
}

func contains(set []string, s string) bool {
	for _, v := range set {
		if v == s {
			return true
		}
	}
	return false
}

// split reads the title, the header block and the sections of a file. The
// header block is the run of `Key: value` lines right after the title; a
// `Carried:` line may repeat.
func split(inv *Inventory, it *Item, text string) (title string, headers map[string]string, carried []string, sections []Section) {
	headers = map[string]string{}
	lines := strings.Split(text, "\n")
	// Spec and plan are carried whole, so nothing in them can be dropped;
	// every other kind is built from its parts, and text outside them is lost.
	whole := it.Kind == KSpec || it.Kind == KPlan
	i := 0
	var before []string
	for ; i < len(lines); i++ {
		if strings.HasPrefix(lines[i], "# ") {
			title = strings.TrimSpace(lines[i][2:])
			i++
			break
		}
		before = append(before, lines[i])
	}
	if !whole && title != "" && strings.TrimSpace(textutil.StripComments(strings.Join(before, "\n"))) != "" {
		inv.lost(it, "the text before the `# title` line (%q) has no place in Orbit and would be dropped", firstLine(strings.TrimSpace(strings.Join(before, "\n")), 60))
	}
	for ; i < len(lines); i++ {
		l := lines[i]
		if strings.TrimSpace(l) == "" {
			continue
		}
		m := headerRe.FindStringSubmatch(l)
		if m == nil || strings.HasPrefix(l, "## ") {
			break
		}
		if m[1] == "Carried" {
			carried = append(carried, m[2])
			continue
		}
		if _, dup := headers[m[1]]; dup {
			inv.lost(it, "the header %s: appears twice", m[1])
			continue
		}
		headers[m[1]] = m[2]
	}
	// Sections: "## Name" at the start of a line, outside a code fence.
	var cur *Section
	var body, between []string
	fence := false
	seen := map[string]bool{}
	flush := func() {
		if cur != nil {
			cur.Body = strings.TrimSpace(textutil.StripComments(strings.Join(body, "\n")))
			sections = append(sections, *cur)
		}
	}
	for ; i < len(lines); i++ {
		l := lines[i]
		if strings.HasPrefix(strings.TrimSpace(l), "```") {
			fence = !fence
		}
		if !fence && strings.HasPrefix(l, "## ") {
			flush()
			cur, body = &Section{Name: strings.TrimSpace(l[3:])}, nil
			if seen[cur.Name] && !whole {
				inv.lost(it, "the section ## %s appears twice; Orbit has one place for it, so the second would be dropped", cur.Name)
			}
			seen[cur.Name] = true
			continue
		}
		if cur != nil {
			body = append(body, l)
		} else {
			between = append(between, l)
		}
	}
	flush()
	if t := strings.TrimSpace(textutil.StripComments(strings.Join(between, "\n"))); !whole && t != "" {
		inv.lost(it, "the text between the header block and the first ## section (%q) has no place in Orbit and would be dropped — an unrecognised header line reads this way too", firstLine(t, 60))
	}
	return title, headers, carried, sections
}

// readCriteria reads the Acceptance criteria section: `- [ ]`, `- [x]` and
// `- [-]` (not applicable) lines, each continued by the indented lines that
// follow it. Any other text in the section would be dropped, so it is
// reported.
func readCriteria(inv *Inventory, it *Item) {
	var cur *Criterion
	for _, l := range strings.Split(it.Section("Acceptance criteria"), "\n") {
		if strings.TrimSpace(l) == "" {
			cur = nil
			continue
		}
		if m := checkboxRe.FindStringSubmatch(l); m != nil {
			if m[2] == "..." || m[2] == "" {
				cur = nil
				continue
			}
			it.Criteria = append(it.Criteria, Criterion{Text: m[2], Checked: m[1] == "x" || m[1] == "X", NotApplicable: m[1] == "-"})
			cur = &it.Criteria[len(it.Criteria)-1]
			continue
		}
		if cur != nil && (l[0] == ' ' || l[0] == '\t') {
			cur.Text += " " + strings.TrimSpace(l)
			continue
		}
		inv.lost(it, "the Acceptance criteria text %q is not a `- [ ]` line and would be dropped", firstLine(l, 60))
		cur = nil
	}
	if len(it.Criteria) > 50 {
		inv.lost(it, "%d acceptance criteria; Orbit holds at most 50", len(it.Criteria))
	}
}

func readADR(inv *Inventory, it *Item) {
	for _, s := range it.Sections {
		switch s.Name {
		case "Context", "Decision", "Consequences":
		default:
			inv.lost(it, "the section ## %s has no place in a decision record", s.Name)
		}
	}
	if s := it.Headers["Supersedes"]; s != "" {
		it.Supersedes = strings.TrimLeft(strings.TrimSpace(s), "0")
		it.Supersedes = fmt.Sprintf("%04s", it.Supersedes)
	}
	if m := supersededR.FindStringSubmatch(it.Status); m != nil {
		it.SupersededBy = m[1]
	}
}

// checkStatus turns the Status: header into Done and checks the status is
// one Orbit can hold.
func checkStatus(inv *Inventory, it *Item) {
	st := it.Status
	if st == "" {
		inv.problem(it, "has no Status: header")
		return
	}
	if m := statusDone.FindStringSubmatch(st); m != nil {
		it.Class = classDone
		if m[2] != "" {
			if _, err := time.Parse("2006-01-02", m[2]); err != nil {
				inv.problem(it, "Status: %s is not a date", st)
			}
		}
	}
	checkFinished(inv, it, st)
	switch it.Kind {
	case KADR:
		switch st {
		case "accepted", "proposed", "rejected", "deprecated":
		default:
			if supersededR.FindString(st) == "" {
				inv.lost(it, "Status: %s — a decision record is proposed, accepted, rejected, deprecated or superseded-by-NNNN", st)
			}
		}
	case KSprint:
		if !it.Done() && st != "active" {
			inv.lost(it, "Status: %s — a sprint is active or closed", st)
		}
	default:
		if m := openDated.FindStringSubmatch(st); m != nil && m[1] != "" {
			// `open <date>`: still open; Created: carries the date that
			// matters, so the second one is reported but does not block.
			inv.Notes = append(inv.Notes, it.Path+": Status: "+st+" — an open item; the date after `open` is not carried (Created: is)")
		} else if !it.Done() && !it.Cancelled() && m == nil && !statusCancelled.MatchString(st) {
			inv.lost(it, "Status: %s — Orbit carries open, done and cancelled, and this name would be dropped", st)
		}
	}
	if c := it.Headers["Created"]; c != "" {
		if !dateRe.MatchString(c) {
			inv.problem(it, "Created: %s is not a YYYY-MM-DD date", c)
		} else if _, err := time.Parse("2006-01-02", c); err != nil {
			inv.problem(it, "Created: %s is not a date", c)
		}
	}
}

// checkFinished reads `Status: cancelled` and holds a done item to Orbit's
// rule that a finished issue has no open criterion, so the dry run names
// what --apply would otherwise fail on part-way.
func checkFinished(inv *Inventory, it *Item, st string) {
	if m := statusCancelled.FindStringSubmatch(st); m != nil {
		if it.Kind != KStory && it.Kind != KTodo {
			inv.lost(it, "Status: %s — only a story or a todo can be cancelled; Orbit would receive it as open", st)
		} else {
			it.Class = classCancelled
			if m[1] != "" {
				if _, err := time.Parse("2006-01-02", m[1]); err != nil {
					inv.problem(it, "Status: %s is not a date", st)
				}
			}
		}
	}
}

// checkOpenAtDone names every criterion Orbit cannot be told the truth about:
// one that was open when the item was done. Orbit refuses a transition to
// done while a required criterion is open (checklist_incomplete), which used
// to surface only part-way through --apply, and a criterion marked met only
// to get past it would be a false record. Two cases:
//
//   - the item is done now and the criterion is still `- [ ]`;
//   - the item was done in its history and is open or cancelled now, and the
//     criterion's line is older than that last done step. A line git first
//     saw after it is not this case: it was added with what came next, and
//     the migration adds it then (Item.late).
func (inv *Inventory) checkOpenAtDone() {
	for _, it := range inv.Items {
		if it.Kind != KStory && it.Kind != KTodo || len(it.Events) == 0 {
			continue
		}
		done, wasDone := it.lastDone()
		for i, c := range it.Criteria {
			if c.State() != "open" {
				continue
			}
			switch {
			case it.Done():
				inv.problem(it, "is done but acceptance criterion %d (%q) is unchecked — Orbit refuses to complete an issue with an open criterion; mark it `- [-]` (not applicable) or make the item `Status: cancelled YYYY-MM-DD`", i+1, firstLine(c.Text, 60))
			case wasDone && !it.late(i):
				inv.problem(it, "was done on %s with acceptance criterion %d (%q) still open — Orbit cannot record a done step over an open criterion, and writing it met would be false; mark it `- [-]` (not applicable) or make the item `Status: cancelled YYYY-MM-DD`", done.Format("2006-01-02"), i+1, firstLine(c.Text, 60))
			}
		}
	}
}

// link resolves every reference between items and reports the broken
// ones, the second open sprint, and the epic whose spec moved on.
func (inv *Inventory) link(root string) {
	slug := func(s string) string { return strings.TrimSpace(strings.TrimSuffix(s, ".md")) }
	activeSprints := 0
	for _, it := range inv.Items {
		switch it.Kind {
		case KEpic:
			if m := it.Headers["Milestone"]; m != "" && m != "-" {
				it.Parent = KMilestone + "/" + slug(m)
				if inv.byRef[it.Parent] == nil {
					inv.problem(it, "Milestone: %s names no milestone — a broken reference", m)
				}
			}
			if s := it.Headers["Spec"]; s != "" {
				name, fp, _ := strings.Cut(s, "@")
				it.SpecName, it.SpecPrint = slug(name), strings.TrimSpace(fp)
			}
		case KStory:
			if e := it.Headers["Epic"]; e != "" && e != "-" {
				it.Parent = KEpic + "/" + slug(e)
				if inv.byRef[it.Parent] == nil {
					inv.problem(it, "Epic: %s names no epic — a broken reference", e)
				}
			}
			if s := it.Headers["Sprint"]; s != "" && s != "-" {
				it.Sprint = KSprint + "/" + slug(s)
				if inv.byRef[it.Sprint] == nil {
					inv.problem(it, "Sprint: %s names no sprint — a broken reference", s)
				}
			}
			for _, c := range it.Carried {
				id, _, _ := strings.Cut(c, "—")
				fields := strings.Fields(id)
				if len(fields) == 0 {
					inv.problem(it, "Carried: names no sprint — a broken reference")
					continue
				}
				ref := KSprint + "/" + slug(fields[0])
				if sp := inv.byRef[ref]; sp == nil {
					inv.problem(it, "Carried: %s names no sprint — a broken reference", c)
				} else {
					sp.CarriedOut = append(sp.CarriedOut, it.Ref())
				}
			}
			if it.Sprint != "" {
				if sp := inv.byRef[it.Sprint]; sp != nil {
					sp.Committed = append(sp.Committed, it.Ref())
				}
			}
		case KSprint:
			if it.Status == "active" {
				activeSprints++
				if activeSprints == 2 {
					inv.problem(it, "is a second open sprint — Orbit holds one active sprint, and procoder one at a time")
				}
			}
		case KPlan:
			if s := it.Headers["Spec"]; s != "" {
				it.SpecRef = KSpec + "/" + strings.TrimSuffix(path.Base(s), ".md")
			}
		}
	}
	// A spec an epic was seeded from must still be the spec it was seeded
	// from: the fingerprint is recomputed from the file being migrated.
	for _, it := range inv.Items {
		if it.Kind != KEpic || it.SpecName == "" {
			continue
		}
		spec := inv.byRef[KSpec+"/"+it.SpecName]
		if spec == nil {
			inv.problem(it, "Spec: %s names no spec — a broken reference", it.SpecName)
			continue
		}
		if now := backlog.SpecFingerprint([]byte(spec.Text)); it.SpecPrint != now {
			inv.Notes = append(inv.Notes, fmt.Sprintf("%s: Spec: %s was seeded at fingerprint %s but the spec being migrated is %s — the epic carries its recorded line as written",
				it.Path, it.SpecName, it.SpecPrint, now))
		}
	}
	// ADR supersedes: ADR N says superseded-by-M, so M supersedes N.
	for _, it := range inv.Items {
		if it.Kind != KADR || it.SupersededBy == "" {
			continue
		}
		newer := inv.byRef[KADR+"/"+it.SupersededBy]
		switch {
		case newer == nil:
			inv.problem(it, "Status: %s names no record", it.Status)
		case newer.ID <= it.ID:
			inv.problem(it, "is superseded by %s, which does not come after it — records are created in number order", newer.ID)
		case newer.Supersedes != "" && newer.Supersedes != it.ID:
			inv.problem(newer, "supersedes %s, but %s says it is superseded by %s", newer.Supersedes, it.ID, newer.ID)
		default:
			newer.Supersedes = it.ID
		}
	}
	for _, it := range inv.Items {
		if it.Kind == KADR && it.Supersedes != "" && inv.byRef[KADR+"/"+it.Supersedes] == nil {
			inv.problem(it, "Supersedes: %s names no record", it.Supersedes)
		}
	}
	sort.SliceStable(inv.Items, func(a, b int) bool { return rank(inv.Items[a]) < rank(inv.Items[b]) })
}

// rank is the apply order of kinds; within a kind, items keep file order
// (sprints and ADRs by number, which is their name's prefix).
func rank(it *Item) int {
	for i, d := range dirs {
		if d.Kind == it.Kind {
			return i
		}
	}
	return len(dirs)
}
