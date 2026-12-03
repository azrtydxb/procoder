package migrate

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"procoder/internal/orbit/orbittest"
	"procoder/internal/store"
)

var errKilled = errors.New("killed")

// killAfter is a Hook that stops the run once n steps named like prefix
// have been recorded: the process dying between two writes.
func killAfter(prefix string, n int) func(string) error {
	seen := 0
	return func(step string) error {
		if strings.HasPrefix(step, prefix) {
			seen++
			if seen == n {
				return errKilled
			}
		}
		return nil
	}
}

func (o *orbitFixture) issueOf(ref string) *orbittest.Issue {
	for _, it := range o.b.Issues {
		if strings.Contains(it.Description, Marker(ref)) {
			return it
		}
	}
	return nil
}

func (o *orbitFixture) writeLines() []string {
	var out []string
	for _, w := range o.srv.Writes() {
		out = append(out, w.Method+" "+w.Path)
	}
	return out
}

// mapOf reads the map the run left.
func mapOf(t *testing.T, r *repo) *Map {
	t.Helper()
	m, err := LoadMap(r.root)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// proved by: creating a child before its parent (swapping the epic and
// story phases in run), or sending a parent ID that is not the created
// one — the walk over the writes names the request.
func TestMigrateApplyOrder(t *testing.T) {
	r := fixture(t)
	o := newOrbit(t)
	if code := o.apply(r, nil); code != 0 {
		t.Fatalf("exit %d: %s", code, strings.Join(o.out, "\n"))
	}
	// Creates in the order they were sent, by the marker each carries.
	var order []string
	idOf := map[string]string{}
	for _, w := range o.srv.Writes() {
		if w.Method != "POST" {
			continue
		}
		switch w.Path {
		case "/milestones", "/issues", "/sprints", "/documents":
			var b struct {
				Outcome, DescriptionMarkdown, Goal, BodyMarkdown string
				Record                                           struct{ ConsequencesMarkdown string }
			}
			w.JSON(t, &b)
			text := b.Outcome + b.DescriptionMarkdown + b.Goal + b.BodyMarkdown + b.Record.ConsequencesMarkdown
			order = append(order, MarkerOf(text))
		}
	}
	for ref, e := range mapOf(t, r).Items {
		idOf[ref] = *e.ID
	}
	pos := func(ref string) int {
		for i, o := range order {
			if o == ref {
				return i
			}
		}
		t.Fatalf("%s was never created; creates: %v", ref, order)
		return -1
	}
	for _, c := range [][2]string{
		{"milestone/m1", "epic/e1"}, {"epic/e1", "story/st1"}, {"epic/e1", "story/st2"},
		{"story/st1", "sprint/001-sp"}, {"story/st2", "sprint/001-sp"},
		{"adr/0001", "adr/0002"}, {"epic/e1", "spec/s1"}, {"spec/s1", "plan/p1"},
	} {
		if pos(c[0]) > pos(c[1]) {
			t.Errorf("%s was created after %s", c[0], c[1])
		}
	}
	// Every parent and link is the created ID.
	st1 := o.issueOf("story/st1")
	if st1.ParentID != idOf["epic/e1"] {
		t.Errorf("story parent %q, want the epic's created ID %q", st1.ParentID, idOf["epic/e1"])
	}
	sp := o.b.Sprints[0]
	if len(sp.Members) != 2 || sp.Members[0] != idOf["story/st1"] || sp.Members[1] != idOf["story/st2"] {
		t.Errorf("sprint scope %v, want the two created story IDs", sp.Members)
	}
	var adr2 *orbittest.Doc
	for _, d := range o.b.Documents {
		if strings.Contains(string(mustJSON(d.Record)), "adr/0002") {
			adr2 = d
		}
	}
	if adr2 == nil {
		t.Fatal("ADR 0002 was not created")
	}
	if sup, _ := adr2.Record["supersedes"].(map[string]any); sup["id"] != idOf["adr/0001"] {
		t.Errorf("ADR 0002 supersedes %v, want ADR 0001's created ID %q", adr2.Record["supersedes"], idOf["adr/0001"])
	}
	for _, d := range o.b.Documents {
		if d.Kind == "spec" || d.Kind == "plan" {
			if len(d.Links) != 1 || d.Links[0]["id"] != idOf["epic/e1"] {
				t.Errorf("%s links %v, want the epic %q", d.Kind, d.Links, idOf["epic/e1"])
			}
		}
	}
	if ids := o.b.MilestoneIssues(idOf["milestone/m1"]); len(ids) != 1 || ids[0] != idOf["epic/e1"] {
		t.Errorf("milestone holds %v, want the epic", ids)
	}
	for ref, e := range mapOf(t, r).Items {
		if e.State != StateComplete {
			t.Errorf("%s is %s after a clean run", ref, e.State)
		}
	}
}

func mustJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}

// proved by: an --apply that reaches Orbit while the dry run reports a
// field it cannot carry — here a header with no place in Orbit, and a
// milestone with no target date while Orbit #511 is unmerged.
func TestMigrateApplyRefusesLoss(t *testing.T) {
	for name, edit := range map[string]func(r *repo){
		"a header with no place in Orbit": func(r *repo) {
			r.write(".procoder/backlog/stories/st1.md", strings.Replace(story("`TestOne`: the first", "open", "Created: 2026-08-19\nEpic: e1\nSprint: 001-sp", "- [ ] one", ""),
				"Created:", "Reviewer: nobody\nCreated:", 1))
		},
		"a milestone with no target date": func(r *repo) {
			r.write(".procoder/backlog/milestones/m1.md", "# M One\n\nStatus: open\nCreated: 2026-08-18\n\n## Goal\n\nShip it.\n")
		},
		"an evidence section too long for a note": func(r *repo) {
			r.write(".procoder/backlog/stories/st1.md", story("`TestOne`: the first", "open", "Created: 2026-08-19\nEpic: e1\nSprint: 001-sp", "- [ ] one", strings.Repeat("x", 8193)))
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := fixture(t)
			edit(r)
			r.commit("2026-08-29", "edit")
			o := newOrbit(t)
			if code := o.apply(r, nil); code != 1 {
				t.Fatalf("exit %d, want 1: %v", code, o.out)
			}
			if n := len(o.srv.Writes()); n != 0 {
				t.Fatalf("%d write(s) were sent before the refusal: %v", n, o.writeLines())
			}
			if !o.said("nothing was sent") {
				t.Fatalf("the refusal does not say nothing was sent: %v", o.out)
			}
			if _, err := os.Stat(filepath.Join(r.root, MapFile)); err == nil {
				t.Fatal("a refused run left a map behind")
			}
		})
	}
}

// proved by: flipping documentHistory to true while the client cannot
// carry a document's date — the run would create dated-today documents.
func TestMigrateWaitsForOrbit510(t *testing.T) {
	r := fixture(t)
	o := newOrbit(t)
	documentHistory = false
	inv := Read(r.root)
	var said []string
	DryRun(inv, "", false, func(l string) { said = append(said, l) })
	if !strings.Contains(strings.Join(said, "\n"), "Orbit #510") {
		t.Fatalf("the dry run does not name #510: %v", said)
	}
	if code := o.apply(r, nil); code != 1 || len(o.srv.Writes()) != 0 {
		t.Fatalf("exit %d with %d writes", code, len(o.srv.Writes()))
	}
}

// proved by: stamping any write with the run's own day (the fixture's clock
// says 2026-12-03) instead of the file's or git's.
func TestMigrateHistoricalDates(t *testing.T) {
	r := fixture(t)
	o := newOrbit(t)
	if code := o.apply(r, nil); code != 0 {
		t.Fatalf("exit %d: %v", code, o.out)
	}
	// Every time the run sent is a historical one: none is today.
	times := map[string][]string{} // write → the time fields it carried
	for _, w := range o.srv.Writes() {
		var raw map[string]any
		w.JSON(t, &raw)
		for _, k := range []string{"occurredAt", "startedAt", "closedAt", "decidedAt", "collectedAt"} {
			if v, ok := raw[k].(string); ok {
				times[w.Method+" "+w.Path] = append(times[w.Method+" "+w.Path], k+"="+v)
				if strings.HasPrefix(v, runDay) {
					t.Errorf("%s %s carries %s=%s, the run's own day", w.Method, w.Path, k, v)
				}
			}
		}
		if rec, ok := raw["record"].(map[string]any); ok {
			if v, _ := rec["decidedAt"].(string); strings.HasPrefix(v, runDay) {
				t.Errorf("a decision carries decidedAt=%s", v)
			}
		}
	}
	// The story: created on its Created: date, finished on the day git says.
	st1 := o.issueOf("story/st1")
	if !strings.HasPrefix(st1.CreatedAt, "2026-08-19") {
		t.Errorf("st1 created at %s, want 2026-08-19", st1.CreatedAt)
	}
	var transitioned bool
	for _, h := range st1.History {
		if at, _ := h["occurredAt"].(string); strings.HasPrefix(at, "2026-08-26") {
			transitioned = true
		}
	}
	if !transitioned || st1.StatusCategory != "done" {
		t.Errorf("st1 history %v, status %s: want a done transition on 2026-08-26", st1.History, st1.StatusCategory)
	}
	// The sprint says `Status: done` with no date: its close comes from git.
	sp := o.b.Sprints[0]
	if !strings.HasPrefix(sp.ClosedAt, "2026-08-27") || !strings.HasPrefix(sp.CreatedAt, "2026-08-19") || !strings.HasPrefix(sp.StartedAt, "2026-08-19") {
		t.Errorf("sprint created %s started %s closed %s", sp.CreatedAt, sp.StartedAt, sp.ClosedAt)
	}
	// The todo closed with no date in the file: git's commit day.
	if td := o.issueOf("todo/t1"); !strings.HasPrefix(td.LastAt.Format(time.RFC3339), "2026-08-25") {
		t.Errorf("the todo's last history is %s, want 2026-08-25", td.LastAt)
	}
	t.Log(times)
}

// proved by: recording the create after the request instead of before it
// (a kill between the two then loses the key), or minting a fresh key on
// resume — the server then sees a second create.
func TestMigrateResumes(t *testing.T) {
	r := fixture(t)
	o := newOrbit(t)
	if code := o.apply(r, killAfter("create:", 3)); code != 1 || !o.said("rerun") {
		t.Fatalf("a killed run exits %d and says %v", code, o.out)
	}
	if n := len(mapOf(t, r).Items); n < 3 {
		t.Fatalf("the map holds %d items after three creates", n)
	}
	if code := o.apply(r, nil); code != 0 {
		t.Fatalf("the rerun exits %d: %v", code, o.out)
	}
	keys := map[string]int{}
	creates := 0
	for _, w := range o.srv.Writes() {
		if w.Method == "POST" && (w.Path == "/issues" || w.Path == "/sprints" || w.Path == "/milestones" || w.Path == "/documents") {
			creates++
			k := w.Header.Get("Idempotency-Key")
			if k == "" {
				t.Errorf("%s %s sent without an Idempotency-Key", w.Method, w.Path)
			}
			keys[k]++
		}
	}
	if want := len(Read(r.root).Items); creates != want || len(keys) != want {
		t.Errorf("%d creates with %d distinct keys for %d items — a duplicate or a missing one", creates, len(keys), want)
	}
	for ref := range mapOf(t, r).Items {
		if keys[CreateKey("test-repo", orbittest.Project, ref)] != 1 {
			t.Errorf("%s was not created exactly once under the key derived from its ID", ref)
		}
	}
	if n := len(o.b.Issues); n != 4 {
		t.Errorf("the server holds %d issues, want 4 (epic, two stories, a todo; no duplicate)", n)
	}
}

// proved by: treating `created` as done — the rerun then never sends the
// transition and exits 0 over a story that is open in Orbit.
func TestMigrateResumesUnfinishedReplay(t *testing.T) {
	r := fixture(t)
	o := newOrbit(t)
	if code := o.apply(r, killAfter("criteria:story/st1", 1)); code != 1 {
		t.Fatalf("the killed run exits %d", code)
	}
	if st := o.issueOf("story/st1"); st == nil || st.StatusCategory == "done" {
		t.Fatal("the story should exist and not yet be done")
	}
	if e := mapOf(t, r).Items["story/st1"]; e.State != StateCreated {
		t.Fatalf("the killed story is %s, want created", e.State)
	}
	if code := o.apply(r, nil); code != 0 {
		t.Fatalf("the rerun exits %d: %v", code, o.out)
	}
	if st := o.issueOf("story/st1"); st.StatusCategory != "done" {
		t.Fatal("the rerun did not send the done transition")
	}
	for ref, e := range mapOf(t, r).Items {
		if e.State != StateComplete {
			t.Errorf("%s is %s after the rerun exited 0", ref, e.State)
		}
	}
	// And a run that cannot finish does not exit 0.
	r2 := fixture(t)
	o2 := newOrbit(t)
	o2.srv.Handle("POST", "/issues/{ref}/transitions", func(w http.ResponseWriter, _ *http.Request) {
		orbittest.Problem(w, 403, "forbidden", "the credential has no transition grant")
	})
	if code := o2.apply(r2, nil); code != 1 || !o2.said("not complete") {
		t.Fatalf("a refused transition: exit %d, said %v", code, o2.out)
	}
}

// proved by: resending a pending create without its recorded key (a second
// issue appears), or counting the pending item's issue as foreign (the
// preflight then refuses the rerun).
func TestMigrateLostCreateResponse(t *testing.T) {
	r := fixture(t)
	o := newOrbit(t)
	// The server commits the first story's create and the answer never arrives.
	o.srv.DropResponse("POST", "/issues", 1000)
	if code := o.apply(r, nil); code != 1 {
		t.Fatalf("exit %d: %v", code, o.out)
	}
	pending := ""
	for ref, e := range mapOf(t, r).Items {
		if e.State == StatePending {
			pending = ref
		}
	}
	if pending == "" {
		t.Fatal("no item is pending after a lost response")
	}
	before := len(o.b.Issues)
	o.srv.DropResponse("POST", "/issues", 0)
	if code := o.apply(r, nil); code != 0 {
		t.Fatalf("the rerun exits %d (the preflight must not count the pending issue as foreign): %v", code, o.out)
	}
	if o.said("did not create") {
		t.Fatalf("the preflight refused: %v", o.out)
	}
	// The resend carried the recorded key, and the server answered with the original.
	var sent []orbittest.Request
	for _, w := range o.srv.Sent("POST", "/issues") {
		if strings.Contains(string(w.Body), Marker(pending)) {
			sent = append(sent, w)
		}
	}
	if len(sent) < 2 || sent[0].Header.Get("Idempotency-Key") != sent[len(sent)-1].Header.Get("Idempotency-Key") {
		t.Fatalf("%d sends of %s with keys not equal", len(sent), pending)
	}
	if n := len(o.b.Issues); n != 4 || before > n {
		t.Errorf("the server holds %d issues, want 4 — a second one was created", n)
	}
	e := mapOf(t, r).Items[pending]
	if e.ID == nil || *e.ID != o.issueOf(pending).ID {
		t.Errorf("the map records %v for %s, not the original issue", e.ID, pending)
	}
}

// proved by: resending a create past the 24 h window (a duplicate), or not
// finding the issue by its marker.
func TestMigrateLostCreateResponsePastTheWindow(t *testing.T) {
	r := fixture(t)
	o := newOrbit(t)
	o.srv.DropResponse("POST", "/issues", 1000)
	if code := o.apply(r, nil); code != 1 {
		t.Fatalf("exit %d", code)
	}
	m := mapOf(t, r)
	pending := ""
	for ref, e := range m.Items {
		if e.State == StatePending {
			pending, e.SentAt = ref, rfc(runNow.Add(-30*time.Hour))
		}
	}
	if err := m.Save(); err != nil {
		t.Fatal(err)
	}
	o.srv.DropResponse("POST", "/issues", 0)
	sentBefore := len(o.srv.Sent("POST", "/issues"))
	if code := o.apply(r, nil); code != 0 {
		t.Fatalf("exit %d: %v", code, o.out)
	}
	for _, w := range o.srv.Sent("POST", "/issues")[sentBefore:] {
		if strings.Contains(string(w.Body), Marker(pending)) {
			t.Fatalf("%s was sent again past the idempotency window", pending)
		}
	}
	if n := len(o.b.Issues); n != 4 {
		t.Errorf("the server holds %d issues, want 4", n)
	}
	if e := mapOf(t, r).Items[pending]; e.State != StateComplete || *e.ID != o.issueOf(pending).ID {
		t.Errorf("%s is %s with ID %v", pending, e.State, e.ID)
	}
}

// proved by: counting Orbit's issues that belong to someone else as ours.
func TestMigrateRefusesForeignIssues(t *testing.T) {
	r := fixture(t)
	o := newOrbit(t)
	o.b.AddIssue("story", "somebody else's", "")
	if code := o.apply(r, nil); code != 1 || !o.said("1 issue(s) that this migration did not create") {
		t.Fatalf("exit %d: %v", code, o.out)
	}
	if n := len(o.srv.Writes()); n != 0 {
		t.Fatalf("%d write(s) before the refusal", n)
	}
}

// proved by: failing a run on 429 instead of waiting out Retry-After.
func TestMigrateWaitsOutRateLimits(t *testing.T) {
	r := fixture(t)
	o := newOrbit(t)
	o.srv.Throttle("PUT", "/issues/*/acceptance-criteria", 2)
	var slept []time.Duration
	opt := o.opts(nil)
	opt.Sleep = func(d time.Duration) { slept = append(slept, d) }
	if code := Apply(context.Background(), o.conn, r.root, opt, o.print); code != 0 {
		t.Fatalf("exit %d: %v", code, o.out)
	}
	if len(slept) < 2 {
		t.Fatalf("the run slept %v; a 429 must be waited out", slept)
	}
}

// proved by: removing the pacing window — a long run would exceed the
// agent write limit. The fake clock makes the wait visible.
func TestMigratePacesItsWrites(t *testing.T) {
	r := &Runner{Now: func() time.Time { return runNow }}
	var slept time.Duration
	r.Sleep = func(d time.Duration) { slept += d }
	clock := runNow
	r.Now = func() time.Time { return clock }
	r.Sleep = func(d time.Duration) { slept += d; clock = clock.Add(d) }
	for range writesPerMinute * 2 {
		r.pace()
	}
	if slept < 55*time.Second {
		t.Fatalf("560 writes were paced with only %s of waiting", slept)
	}
}

// proved by: a token printed, written to the map, or sent anywhere but the
// bound URL.
func TestMigrateNeverWritesTheToken(t *testing.T) {
	r := fixture(t)
	o := newOrbit(t)
	if code := o.apply(r, nil); code != 0 {
		t.Fatalf("exit %d", code)
	}
	raw, err := os.ReadFile(filepath.Join(r.root, MapFile))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), orbittest.Token) || strings.Contains(strings.Join(o.out, "\n"), orbittest.Token) {
		t.Fatal("the token reached the map or the output")
	}
}

// proved by: running two replays over one map.
func TestMigrateTakesTheMapLock(t *testing.T) {
	r := fixture(t)
	o := newOrbit(t)
	release, err := store.Lock(r.root, MapFile)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if code := o.apply(r, nil); code != 1 || !o.said("holds "+MapFile) {
		t.Fatalf("exit %d: %v", code, o.out)
	}
	if n := len(o.srv.Writes()); n != 0 {
		t.Fatalf("%d write(s) while the map was locked", n)
	}
}

// proved by: failing a rerun with Orbit's idempotency_conflict when the file
// was edited between a lost response and the rerun — the create had landed,
// so the issue is found by its marker, and the edit is replayed.
func TestMigrateLostCreateResponseThenEdit(t *testing.T) {
	r := fixture(t)
	o := newOrbit(t)
	o.srv.DropResponse("POST", "/issues", 1000)
	if code := o.apply(r, nil); code != 1 {
		t.Fatalf("exit %d", code)
	}
	pending := ""
	for ref, e := range mapOf(t, r).Items {
		if e.State == StatePending {
			pending = ref
		}
	}
	file := map[string]string{"epic/e1": ".procoder/backlog/epics/e1.md", "story/st1": ".procoder/backlog/stories/st1.md"}[pending]
	if file == "" {
		t.Fatalf("the pending item is %s", pending)
	}
	r.write(file, strings.Replace(r.read(file), "Why it matters.", "Why it matters, differently.", 1))
	r.write(file, strings.Replace(r.read(file), "The epic.", "The epic, reworded.", 1))
	r.commit("2026-08-30", "edit while pending")
	o.srv.DropResponse("POST", "/issues", 0)
	if code := o.apply(r, nil); code != 0 {
		t.Fatalf("the rerun exits %d: %v", code, o.out)
	}
	if n := len(o.b.Issues); n != 4 {
		t.Errorf("%d issues, want 4", n)
	}
	r.commit("2026-08-30", "the map")
	if code, out := o.verify(r); code != 0 {
		t.Fatalf("verify: %d\n%s", code, out)
	}
}

// proved by: a Carried: header with no value reading as a sprint named "".
func TestMigrateEmptyCarriedLineIsAProblem(t *testing.T) {
	r := fixture(t)
	r.write(".procoder/backlog/stories/st3.md", story("`TestThree`: later", "open", "Created: 2026-08-30\nEpic: e1\nSprint: -\nCarried:", "- [ ] one", ""))
	r.commit("2026-08-30", "an empty carried line")
	inv := Read(r.root)
	if inv.Clean() || !strings.Contains(strings.Join(inv.Problems, "\n"), "Carried:") {
		t.Fatalf("problems %v", inv.Problems)
	}
}
