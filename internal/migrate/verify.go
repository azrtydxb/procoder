package migrate

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/azrtydxb/kuvryn-orbit-go/orbitclient"

	"procoder/internal/orbit"
)

// Verifier proves what --apply recorded is what Orbit holds. It reads; it
// never writes the map or Orbit.
type Verifier struct {
	Ctx  context.Context
	Conn *orbit.Conn
	Inv  *Inventory
	Map  *Map

	mismatches []string
}

func (v *Verifier) bad(ref, field, format string, a ...any) {
	v.mismatches = append(v.mismatches, fmt.Sprintf("%s: %s: %s", ref, field, fmt.Sprintf(format, a...)))
}

// Mismatches is every difference found, in the order found.
func (v *Verifier) Mismatches() []string { return v.mismatches }

var (
	blankRuns = regexp.MustCompile(`\n{3,}`)
	trailing  = regexp.MustCompile(`[ \t]+\n`)
)

// NormaliseMarkdown is the comparison form of Markdown text: line endings,
// trailing spaces and runs of blank lines are not content, and neither is
// the whitespace around the whole. The same function is applied to the file
// side and to what Orbit's markdown export returns.
func NormaliseMarkdown(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = trailing.ReplaceAllString(s+"\n", "\n")
	s = blankRuns.ReplaceAllString(s, "\n\n")
	return strings.TrimSpace(s)
}

func short(s string) string {
	s = strings.ReplaceAll(strings.TrimSpace(s), "\n", "⏎")
	if r := []rune(s); len(r) > 70 {
		return string(r[:70]) + "…"
	}
	return fmt.Sprintf("%q", s)
}

// Local is the inventory and freshness checks: files only, no Orbit.
func (v *Verifier) Local() {
	byPath := map[string]*Item{}
	for _, it := range v.Inv.Items {
		byPath[it.Path] = it
	}
	for _, f := range v.Inv.Files {
		it := byPath[f]
		if it == nil {
			v.mismatches = append(v.mismatches, f+": a file under the migrated directories that was not migrated")
			continue
		}
		e := v.Map.Items[it.Ref()]
		switch {
		case e == nil || e.State != StateComplete:
			v.mismatches = append(v.mismatches, f+": not migrated — no complete entry for "+it.Ref()+" in "+MapFile+"; run --apply")
		case e.SourceSHA256 != it.SHA:
			v.mismatches = append(v.mismatches, f+": changed since it was applied (its SHA-256 differs from the one in "+MapFile+"); run --apply to replay the change")
		}
	}
	known := map[string]bool{}
	for _, it := range v.Inv.Items {
		known[it.Ref()] = true
	}
	for _, ref := range v.Map.Refs() {
		if e := v.Map.Items[ref]; e.State == StateComplete && !known[ref] {
			v.mismatches = append(v.mismatches, ref+": complete in "+MapFile+" but its file is gone")
		}
	}
}

// Orbit is the content check: each complete item is read back and every
// carried field compared with its file.
func (v *Verifier) Orbit() {
	for _, it := range v.Inv.Items {
		e := v.Map.Items[it.Ref()]
		if e == nil || e.State != StateComplete || len(it.Events) == 0 {
			continue // an item with no date is already a problem
		}
		if e.ID == nil {
			v.bad(it.Ref(), "map entry", "is complete in %s but records no Orbit ID", MapFile)
			continue
		}
		switch it.Kind {
		case KStory, KTodo, KEpic:
			v.issue(it, e)
		case KSprint:
			v.sprint(it, e)
		case KMilestone:
			v.milestone(it, e)
		default:
			v.document(it, e)
		}
	}
}

func (v *Verifier) readFail(it *Item, what string, err error) {
	v.bad(it.Ref(), what, "not read: %s", orbit.Describe(err))
}

// export is a rich-text description as Markdown, by Orbit's own export.
func (v *Verifier) export(it *Item, doc *orbitclient.RichTextDoc) (string, error) {
	if doc == nil {
		return "", nil
	}
	var conv *orbitclient.MarkdownConversion
	var err error
	for attempt := 0; ; attempt++ {
		conv, _, err = v.Conn.C.ExportMarkdown(v.Ctx,
			orbitclient.ExportMarkdownParams{IdempotencyKey: orbit.Key("verify", it.Ref(), plain(doc))},
			&orbitclient.MarkdownExport{Document: doc, Target: "description"})
		var pr *orbitclient.Problem
		if errors.As(err, &pr) && pr.Status == 429 && attempt < 40 {
			time.Sleep(max(pr.RetryAfter, time.Second))
			continue
		}
		break
	}
	if err != nil {
		return "", err
	}
	return conv.Markdown, nil
}

// text compares Markdown after normalisation, with the marker stripped.
// Orbit keeps rich text as a document, not as the Markdown it was sent, so
// what comes back is its own spelling of the same content: a soft line
// break becomes a space and punctuation such as & or a leading -- is
// backslash-escaped. When the texts differ, the file's side is put through
// Orbit's own import and export and compared again, so only a difference
// in content is reported.
func (v *Verifier) text(it *Item, field, want, got string) {
	got = StripMarker(got)
	if NormaliseMarkdown(want) == NormaliseMarkdown(got) {
		return
	}
	canon, err := v.canonical(it, field, want)
	if err != nil {
		// Not a verdict on the content: say why it could not be compared.
		v.bad(it.Ref(), field, "not compared — Orbit could not convert the file's text for comparison: %s", orbit.Describe(err))
		return
	}
	if NormaliseMarkdown(canon) == NormaliseMarkdown(got) {
		return
	}
	v.bad(it.Ref(), field, "the file has %s, Orbit has %s", short(want), short(got))
}

// plain compares a plain-text field (a sprint goal, a milestone outcome):
// Orbit stores those as sent, so no conversion is forgiven.
func (v *Verifier) plain(it *Item, field, want, got string) {
	got = StripMarker(got)
	if NormaliseMarkdown(want) != NormaliseMarkdown(got) {
		v.bad(it.Ref(), field, "the file has %s, Orbit has %s", short(want), short(got))
	}
}

// canonical is md as Orbit spells it: imported into a rich-text document
// and exported again, by the server's own conversion.
func (v *Verifier) canonical(it *Item, field, md string) (string, error) {
	var conv *orbitclient.DocumentConversion
	var err error
	for attempt := 0; ; attempt++ {
		conv, _, err = v.Conn.C.ImportMarkdown(v.Ctx,
			orbitclient.ImportMarkdownParams{IdempotencyKey: orbit.Key("verify-import", it.Ref(), field, md)},
			&orbitclient.MarkdownImport{Markdown: md, Target: "description"})
		var pr *orbitclient.Problem
		if errors.As(err, &pr) && pr.Status == 429 && attempt < 40 {
			time.Sleep(max(pr.RetryAfter, time.Second))
			continue
		}
		break
	}
	if err != nil {
		return "", err
	}
	return v.export(it, conv.Document)
}

func (v *Verifier) issue(it *Item, e *Entry) {
	ref, c := it.Ref(), v.Conn
	iss, _, err := rd(v.Ctx, time.Sleep, c.C.GetIssue, orbitclient.GetIssueParams{IssueRef: *e.ID})
	if err != nil {
		v.readFail(it, "issue", err)
		return
	}
	if iss.Summary != IssueSummary(it) {
		v.bad(ref, "title", "the file has %s, Orbit has %s", short(IssueSummary(it)), short(iss.Summary))
	}
	if want := c.Types[IssueType(it)]; iss.IssueTypeId != want {
		v.bad(ref, "type", "the file is a %s, Orbit's type differs", IssueType(it))
	}
	if it.Kind == KStory {
		var wantParent string
		if it.Parent != "" {
			wantParent, _ = v.Map.idOf(it.Parent)
		}
		if got := deref(iss.ParentId); got != wantParent {
			v.bad(ref, "parent", "the file names %s (%s), Orbit has %q", it.Parent, wantParent, got)
		}
	}
	// done and cancelled are different ends: a file that says done is not
	// matched by an issue Orbit holds cancelled, nor the reverse.
	if it.Class != classOf(iss.StatusCategory) {
		v.bad(ref, "status category", "the file is %s, Orbit's is %s", it.Class, iss.StatusCategory)
	}
	want, have := slices.Clone(Labels(it)), slices.Clone(iss.Labels)
	sort.Strings(want)
	sort.Strings(have)
	if !slices.Equal(want, have) {
		v.bad(ref, "labels", "the file has %v, Orbit has %v", want, have)
	}
	md, err := v.export(it, iss.Description)
	if err != nil {
		v.readFail(it, "description", err)
	} else {
		v.text(it, "description", Description(it), md)
		if got := MarkerOf(md); got != ref {
			v.bad(ref, "marker", "the description ends with %q, not the procoder-id marker", got)
		}
	}
	if it.Kind != KEpic {
		v.criteria(it, e)
		v.evidence(it, e)
	}
	v.history(it, e)
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func (m *Map) idOf(ref string) (string, bool) {
	if e := m.Items[ref]; e != nil && e.ID != nil {
		return *e.ID, true
	}
	return "", false
}

func (v *Verifier) criteria(it *Item, e *Entry) {
	list, _, err := rd(v.Ctx, time.Sleep, v.Conn.C.GetAcceptanceCriteria, orbitclient.GetAcceptanceCriteriaParams{IssueRef: *e.ID})
	if err != nil {
		v.readFail(it, "criteria", err)
		return
	}
	if len(list.Items) != len(it.Criteria) {
		v.bad(it.Ref(), "criteria", "the file has %d, Orbit has %d", len(it.Criteria), len(list.Items))
		return
	}
	for i, c := range list.Items {
		if got := plain(c.Statement); got != plain(plainDoc(it.Criteria[i].Text)) {
			v.bad(it.Ref(), fmt.Sprintf("criterion %d text", i+1), "the file has %s, Orbit has %s", short(it.Criteria[i].Text), short(got))
		}
		want := it.Criteria[i].State()
		if c.State != want {
			v.bad(it.Ref(), fmt.Sprintf("criterion %d state", i+1), "the file has %s, Orbit has %s", want, c.State)
		}
	}
}

func (v *Verifier) evidence(it *Item, e *Entry) {
	refs, err := orbit.Pages(func(cur *string) ([]orbitclient.EvidenceRef, string, error) {
		page, _, err := rd(v.Ctx, time.Sleep, v.Conn.C.ListEvidenceRefs, orbitclient.ListEvidenceRefsParams{IssueRef: *e.ID, Cursor: cur})
		if err != nil {
			return nil, "", err
		}
		return page.Items, page.NextCursor, nil
	})
	if err != nil {
		v.readFail(it, "evidence", err)
		return
	}
	var notes []string
	for _, r := range refs {
		if r.Kind == "note" {
			notes = append(notes, deref(r.Text))
		}
	}
	switch {
	case it.Evidence == "" && len(notes) > 0:
		v.bad(it.Ref(), "evidence", "the file has none, Orbit has %d note(s)", len(notes))
	case it.Evidence != "" && len(notes) != 1:
		v.bad(it.Ref(), "evidence", "the file has one Evidence section, Orbit has %d note(s)", len(notes))
	case it.Evidence != "" && notes[0] != it.Evidence:
		v.bad(it.Ref(), "evidence", "the file has %s, Orbit has %s", short(it.Evidence), short(notes[0]))
	}
}

// history checks each dated step of the file is an entry in the issue's
// history, with the time the file gave.
func (v *Verifier) history(it *Item, e *Entry) {
	entries, err := orbit.Pages(func(cur *string) ([]orbitclient.HistoryEntry, string, error) {
		page, _, err := rd(v.Ctx, time.Sleep, v.Conn.C.ListIssueHistory, orbitclient.ListIssueHistoryParams{IssueRef: *e.ID, Cursor: cur})
		if err != nil {
			return nil, "", err
		}
		return page.Items, page.NextCursor, nil
	})
	if err != nil {
		v.readFail(it, "history", err)
		return
	}
	// By day: a date-only close today is dated by the clock of the run that
	// wrote it, which a later verify cannot reproduce to the second.
	at := map[string]bool{}
	for _, h := range entries {
		at[day(h.OccurredAt)] = true
	}
	tl := TimelineOf(it)
	want := []struct {
		name string
		at   time.Time
	}{{"creation", tl.Create}}
	for k, t := range tl.Transitions {
		want = append(want, struct {
			name string
			at   time.Time
		}{fmt.Sprintf("status change %d", k+1), t})
	}
	for _, w := range want {
		if !at[w.at.Format("2006-01-02")] {
			v.bad(it.Ref(), "history", "no entry for the %s on %s", w.name, w.at.Format("2006-01-02"))
		}
	}
}

// day is the date part of an RFC 3339 time.
func day(t string) string {
	if len(t) >= 10 {
		return t[:10]
	}
	return t
}

func (v *Verifier) sprint(it *Item, e *Entry) {
	ref := it.Ref()
	sp, _, err := rd(v.Ctx, time.Sleep, v.Conn.C.GetSprint, orbitclient.GetSprintParams{SprintID: *e.ID})
	if err != nil {
		v.readFail(it, "sprint", err)
		return
	}
	if sp.Name != SprintName(it) {
		v.bad(ref, "name", "the file has %s, Orbit has %s", short(SprintName(it)), short(sp.Name))
	}
	v.plain(it, "goal", StripMarker(SprintGoal(it)), sp.Goal)
	want := "active"
	if it.Done() {
		want = "closed"
	}
	if sp.State != want {
		v.bad(ref, "state", "the file is %s, Orbit's is %s", want, sp.State)
	}
	start, end := sprintDates(it)
	if got := day(deref(sp.StartedAt)); got != it.Events[0].At.Format("2006-01-02") {
		v.bad(ref, "start", "the file dates it %s, Orbit has %s", it.Events[0].At.Format("2006-01-02"), got)
	}
	if got := deref(sp.StartDate); got != start.Format("2006-01-02") {
		v.bad(ref, "start date", "the file says %s, Orbit has %s", start.Format("2006-01-02"), got)
	}
	if got := deref(sp.EndDate); got != end.Format("2006-01-02") {
		v.bad(ref, "end date", "the file says %s, Orbit has %s", end.Format("2006-01-02"), got)
	}
	if it.Done() {
		if got := day(deref(sp.ClosedAt)); got != it.Closed.Format("2006-01-02") {
			v.bad(ref, "close", "the file dates it %s, Orbit has %s", it.Closed.Format("2006-01-02"), got)
		}
	}
	members, err := orbit.Pages(func(cur *string) ([]orbitclient.SprintMember, string, error) {
		page, _, err := rd(v.Ctx, time.Sleep, v.Conn.C.ListSprintIssues, orbitclient.ListSprintIssuesParams{SprintID: *e.ID, Cursor: cur})
		if err != nil {
			return nil, "", err
		}
		return page.Items, page.NextCursor, nil
	})
	if err != nil {
		v.readFail(it, "scope", err)
	} else {
		var wantIDs, haveIDs []string
		for _, r := range append(slices.Clone(it.Committed), it.CarriedOut...) {
			id, _ := v.Map.idOf(r)
			wantIDs = append(wantIDs, id)
		}
		for _, m := range members {
			haveIDs = append(haveIDs, m.IssueId)
		}
		sort.Strings(wantIDs)
		sort.Strings(haveIDs)
		if !slices.Equal(wantIDs, haveIDs) {
			v.bad(ref, "scope", "the file commits %d stories, Orbit's scope holds %d", len(wantIDs), len(haveIDs))
		}
	}
	if it.Done() {
		md, err := v.export(it, sp.Retrospective)
		if err != nil {
			v.readFail(it, "retrospective", err)
		} else {
			v.text(it, "retrospective", SprintRetro(it), md)
		}
	}
}

func (v *Verifier) milestone(it *Item, e *Entry) {
	ref := it.Ref()
	m, _, err := rd(v.Ctx, time.Sleep, v.Conn.C.GetMilestone, orbitclient.GetMilestoneParams{MilestoneID: *e.ID})
	if err != nil {
		v.readFail(it, "milestone", err)
		return
	}
	if m.Name != it.Title {
		v.bad(ref, "name", "the file has %s, Orbit has %s", short(it.Title), short(m.Name))
	}
	v.plain(it, "outcome", StripMarker(MilestoneOutcome(it)), m.Outcome)
	want, _ := milestoneTarget(it)
	if got := deref(m.TargetDate); got != want {
		v.bad(ref, "target date", "the file has %q, Orbit has %q", want, got)
	}
	epics := 0
	for _, o := range v.Inv.Items {
		if o.Kind == KEpic && o.Parent == it.Ref() {
			epics++
		}
	}
	if int(m.IssueCount) != epics {
		v.bad(ref, "epics", "the file puts %d epic(s) in the milestone, Orbit's milestone holds %d", epics, m.IssueCount)
	}
	r := &Runner{Inv: v.Inv}
	if reached, _ := r.reached(it); reached != (m.State == "reached") {
		v.bad(ref, "state", "expected reached=%v, Orbit's state is %s", reached, m.State)
	}
}

func (v *Verifier) document(it *Item, e *Entry) {
	ref := it.Ref()
	d, _, err := rd(v.Ctx, time.Sleep, v.Conn.C.GetDocument, orbitclient.GetDocumentParams{DocumentID: *e.ID})
	if err != nil {
		v.readFail(it, "document", err)
		return
	}
	if d.Title != it.Title {
		v.bad(ref, "title", "the file has %s, Orbit has %s", short(it.Title), short(d.Title))
	}
	if got := day(d.CreatedAt); got != it.Events[0].At.Format("2006-01-02") {
		v.bad(ref, "date", "the file dates it %s, Orbit has %s", it.Events[0].At.Format("2006-01-02"), got)
	}
	if it.Kind != KADR {
		v.text(it, "body", it.Text, d.BodyMarkdown)
		return
	}
	rec := DecisionOf(d)
	v.text(it, "context", it.Section("Context"), rec.ContextMarkdown)
	v.text(it, "decision", it.Section("Decision"), rec.DecisionMarkdown)
	v.text(it, "consequences", it.Section("Consequences"), rec.ConsequencesMarkdown)
	var wantSup string
	if it.Supersedes != "" {
		wantSup, _ = v.Map.idOf(KADR + "/" + it.Supersedes)
	}
	gotSup := ""
	if rec.Supersedes != nil {
		gotSup = rec.Supersedes.Id
	}
	if gotSup != wantSup {
		v.bad(ref, "supersedes", "the file supersedes %q, Orbit's record supersedes %q", wantSup, gotSup)
	}
	v.decisionHistory(it, rec)
}

// decisionHistory compares what a historical write carries: the record's
// status once the log is replayed and its decision date.
func (v *Verifier) decisionHistory(it *Item, rec Decision) {
	if want := decisionStatus(it); rec.Status != want {
		v.bad(it.Ref(), "status", "the file is %s, Orbit's record is %s", want, rec.Status)
	}
	if it.Status == "proposed" {
		return
	}
	if want := it.Events[0].At.Format("2006-01-02"); len(rec.DecidedAt) < 10 || rec.DecidedAt[:10] != want {
		v.bad(it.Ref(), "decision date", "the file dates it %s, Orbit has %s", want, rec.DecidedAt)
	}
}

// Verify runs the three checks and prints every mismatch. It returns 0
// when there is none.
func Verify(ctx context.Context, conn *orbit.Conn, root string, out func(string)) int {
	if err := CheckAPI(conn); err != nil {
		out(err.Error())
		return 1
	}
	inv := Read(root)
	m, err := LoadMap(root)
	if err != nil {
		out(err.Error())
		return 1
	}
	v := &Verifier{Ctx: ctx, Conn: conn, Inv: inv, Map: m}
	v.Local()
	if len(v.mismatches) == 0 {
		v.Orbit()
	}
	v.mismatches = append(v.mismatches, inv.Problems...)
	if len(v.mismatches) == 0 {
		out(fmt.Sprintf("verified: %d items match their files in %s", len(inv.Items), conn.ProjectKey))
		return 0
	}
	out(fmt.Sprintf("%d mismatch(es):", len(v.mismatches)))
	for _, mm := range v.mismatches {
		out("  - " + mm)
	}
	return 1
}
