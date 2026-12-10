package migrate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/azrtydxb/kuvryn-orbit-go/orbitclient"

	"procoder/internal/orbit"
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
	// The supersede chain: the successor is accepted and points at the older
	// record, which Orbit flipped to superseded; neither was created superseded.
	var adr1 *orbittest.Doc
	for _, d := range o.b.Documents {
		if strings.Contains(string(mustJSON(d.Record)), "adr/0001") {
			adr1 = d
		}
	}
	if adr1 == nil || adr1.Record["status"] != "superseded" || adr2.Record["status"] != "accepted" {
		t.Errorf("chain: 0001 %v, 0002 %v — want superseded and accepted", adr1.Record["status"], adr2.Record["status"])
	}
	for _, w := range o.srv.Sent("POST", "/documents") {
		if strings.Contains(string(w.Body), `"status":"superseded"`) {
			t.Errorf("a record was created superseded: %s", w.Body)
		}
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
// field it cannot carry — here a header with no place in Orbit.
func TestMigrateApplyRefusesLoss(t *testing.T) {
	for name, edit := range map[string]func(r *repo){
		"a header with no place in Orbit": func(r *repo) {
			r.write(".procoder/backlog/stories/st1.md", strings.Replace(story("`TestOne`: the first", "open", "Created: 2026-08-19\nEpic: e1\nSprint: 001-sp", "- [ ] one", ""),
				"Created:", "Reviewer: nobody\nCreated:", 1))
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

// proved by: sending a milestone with no Target: a made-up target date, or
// an empty one (Orbit's targetDate is optional since contract 0.6.0).
func TestMigrateUndatedMilestoneIsCreatedWithoutATarget(t *testing.T) {
	r := fixture(t)
	r.write(".procoder/backlog/milestones/m2.md", "# M Two\n\nStatus: open\nCreated: 2026-08-20\n\n## Goal\n\nNo date yet.\n")
	r.commit("2026-08-29", "an undated milestone")
	o := newOrbit(t)
	if code := o.apply(r, nil); code != 0 {
		t.Fatalf("exit %d: %v", code, o.out)
	}
	var dated, undated int
	for _, w := range o.srv.Sent("POST", "/milestones") {
		raw := string(w.Body)
		switch {
		case strings.Contains(raw, "milestone/m2"):
			undated++
			if strings.Contains(raw, "targetDate") {
				t.Errorf("the undated milestone sent a target: %s", raw)
			}
		case strings.Contains(raw, "milestone/m1"):
			dated++
			if !strings.Contains(raw, `"targetDate":"2026-09-30"`) {
				t.Errorf("the dated milestone lost its target: %s", raw)
			}
		}
	}
	if dated != 1 || undated != 1 {
		t.Fatalf("%d dated, %d undated creates", dated, undated)
	}
	r.commit("2026-08-30", "the map")
	if code, out := o.verify(r); code != 0 {
		t.Fatalf("verify: %d\n%s", code, out)
	}
}

// proved by: comparing versions as strings (0.10.0 is older than 0.6.0 that
// way), letting a version it cannot read through, or running against an Orbit
// older than the contract — the first document would be refused for a field
// the server does not know, a long way into the run.
func TestMigrateRefusesAnOlderOrbit(t *testing.T) {
	for _, c := range []struct {
		version string
		refused bool
		want    string
	}{
		{"0.4.0", true, "API 0.4.0"},
		{"0.5.9", true, "API 0.5.9"},
		{"0.6.0", false, ""},
		{"0.6.1", false, ""},
		{"0.10.0", false, ""},
		{"0.5", true, `"0.5"`},
		{"0.6.0-rc.1", true, `"0.6.0-rc.1"`},
		{"", true, `""`},
	} {
		t.Run("server "+c.version, func(t *testing.T) {
			r := fixture(t)
			o := newOrbit(t)
			o.srv.APIVersion = c.version
			conn, err := orbit.Open(context.Background(), o.srv.Config(), o.srv.Env(), "test", nil)
			if err != nil {
				t.Fatal(err)
			}
			o.conn = conn
			code := o.apply(r, nil)
			if !c.refused {
				if code != 0 {
					t.Fatalf("exit %d: %v", code, o.out)
				}
				return
			}
			if code != 1 || !o.said(c.want) || !o.said("0.6.0") {
				t.Fatalf("exit %d: %v", code, o.out)
			}
			if vcode, out := o.verify(r); vcode != 1 || !strings.Contains(out, c.want) {
				t.Fatalf("verify exit %d: %s", vcode, out)
			}
			if n := len(o.srv.Writes()); n != 0 {
				t.Fatalf("%d write(s) to an Orbit the migration refuses", n)
			}
		})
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
	// Documents carry their dates: a spec or plan its first commit, a record
	// its Date: as creation and decision time, and the older record of a
	// supersede chain was last changed when its successor was decided.
	wantDay := map[string]string{"spec": "2026-08-18", "plan": "2026-08-18"}
	for _, d := range o.b.Documents {
		switch {
		case d.Kind == "spec" || d.Kind == "plan":
			if !strings.HasPrefix(d.CreatedAt, wantDay[d.Kind]) {
				t.Errorf("%s %s created at %s, want %s", d.Kind, d.Title, d.CreatedAt, wantDay[d.Kind])
			}
		case strings.Contains(string(mustJSON(d.Record)), "adr/0001"):
			if !strings.HasPrefix(d.CreatedAt, "2026-08-20") || !strings.HasPrefix(d.Record["decidedAt"].(string), "2026-08-20") || !strings.HasPrefix(d.LatestAt.Format(time.RFC3339), "2026-08-21") {
				t.Errorf("ADR 0001 created %s decided %v last changed %s", d.CreatedAt, d.Record["decidedAt"], d.LatestAt)
			}
		case strings.Contains(string(mustJSON(d.Record)), "adr/0002"):
			if !strings.HasPrefix(d.CreatedAt, "2026-08-21") || !strings.HasPrefix(d.Record["decidedAt"].(string), "2026-08-21") {
				t.Errorf("ADR 0002 created %s decided %v", d.CreatedAt, d.Record["decidedAt"])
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

// proved by: returning a 409 lock_timeout instead of waiting it out — the
// run then stops on the first busy row, as it did on PROC's evidence write.
func TestMigrateWaitsOutABusyRow(t *testing.T) {
	r := fixture(t)
	o := newOrbit(t)
	o.srv.Busy("PUT", "/issues/*/acceptance-criteria", 2)
	var slept []time.Duration
	opt := o.opts(nil)
	opt.Sleep = func(d time.Duration) { slept = append(slept, d) }
	if code := Apply(context.Background(), o.conn, r.root, opt, o.print); code != 0 {
		t.Fatalf("exit %d: %v", code, o.out)
	}
	if !o.said("busy with the same object") {
		t.Fatalf("the run did not say it waited for a busy row: %v", o.out)
	}
	var waited time.Duration
	for _, d := range slept {
		waited += d
	}
	if waited < 3*time.Second {
		t.Fatalf("the run slept %v in all; two lock timeouts back off 1s then 2s", slept)
	}
}

// proved by: an unbounded retry — a row held for good would hang the run
// instead of stopping it with the resume line.
func TestMigrateStopsOnARowThatStaysBusy(t *testing.T) {
	r := fixture(t)
	o := newOrbit(t)
	o.srv.Busy("PUT", "/issues/*/acceptance-criteria", busyRetries+1)
	opt := o.opts(nil)
	opt.Sleep = func(time.Duration) {}
	if code := Apply(context.Background(), o.conn, r.root, opt, o.print); code != 1 || !o.said("lock_timeout") {
		t.Fatalf("exit %d: %v", code, o.out)
	}
	// The first send and busyRetries resends, then the stop: a lower cap
	// would give up on a row Orbit frees within the minute.
	n := 0
	for _, q := range o.srv.Requests() {
		if q.Method == "PUT" && strings.HasSuffix(q.Path, "/acceptance-criteria") {
			n++
		}
	}
	if n != busyRetries+1 {
		t.Fatalf("%d criteria writes before stopping, want %d", n, busyRetries+1)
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

// proved by: mapping an ADR status silently (anything procoder's records never
// had becomes accepted), or letting a chain Orbit would refuse reach it.
func TestMigrateDecisionRecordProblems(t *testing.T) {
	cases := map[string]struct {
		edit func(r *repo)
		want string
	}{
		"a bare superseded": {func(r *repo) {
			r.write(".procoder/adr/0002-second.md", strings.Replace(r.read(".procoder/adr/0002-second.md"), "Status: accepted", "Status: superseded", 1))
		}, "Status: superseded"},
		"a status with no mapping": {func(r *repo) {
			r.write(".procoder/adr/0002-second.md", strings.Replace(r.read(".procoder/adr/0002-second.md"), "Status: accepted", "Status: withdrawn", 1))
		}, "Status: withdrawn"},
		"the file says superseded but the successor is only proposed": {func(r *repo) {
			r.write(".procoder/adr/0002-second.md", strings.Replace(r.read(".procoder/adr/0002-second.md"), "Status: accepted", "Status: proposed", 1))
		}, "is superseded by 0002, which is proposed"},
		"a successor of a record that is not accepted": {func(r *repo) {
			r.write(".procoder/adr/0001-first.md", strings.Replace(r.read(".procoder/adr/0001-first.md"), "Status: superseded-by-0002", "Status: proposed", 1))
			r.write(".procoder/adr/0002-second.md", strings.Replace(r.read(".procoder/adr/0002-second.md"), "Date:", "Supersedes: 0001\nDate:", 1))
		}, "supersedes a record that is not accepted"},
		"two successors of one record": {func(r *repo) {
			r.write(".procoder/adr/0003-third.md", "# 0003 — third\n\nStatus: accepted\nSupersedes: 0001\nDate: 2026-08-22\n\n## Context\n\nc3\n\n## Decision\n\nd3\n\n## Consequences\n\nq3\n")
		}, "which .procoder/adr/0002-second.md already supersedes"},
		"a successor dated before its predecessor": {func(r *repo) {
			r.write(".procoder/adr/0002-second.md", strings.Replace(r.read(".procoder/adr/0002-second.md"), "Date: 2026-08-21", "Date: 2026-08-10", 1))
		}, "before the record it supersedes"},
		"a record superseded by a lower number": {func(r *repo) {
			r.write(".procoder/adr/0002-second.md", strings.Replace(r.read(".procoder/adr/0002-second.md"), "Status: accepted", "Status: superseded-by-0001", 1))
		}, "does not come after it"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			r := fixture(t)
			c.edit(r)
			r.commit("2026-08-29", "edit")
			if got := problems(r); !strings.Contains(got, c.want) {
				t.Fatalf("want %q:\n%s", c.want, got)
			}
		})
	}
}

// proved by: a fake laxer than Orbit 0.6.0 on documents (ADR 0091): every
// refusal the migration relies on the contract for is asserted here, so the
// other tests cannot pass against a fake that accepts what Orbit does not.
func TestFakeOrbitEnforcesTheDocumentContract(t *testing.T) {
	o := newOrbit(t)
	c, ctx := o.conn, context.Background()
	create := func(at string, rec *orbitclient.DecisionRecordCreate) (*orbitclient.Document, error) {
		body := &orbitclient.DocumentCreate{ProjectId: ptr(c.ProjectID), Kind: "decision", Title: "r", Record: rec}
		if at != "" {
			body.OccurredAt = &at
		}
		d, _, err := c.C.CreateDocument(ctx, orbitclient.CreateDocumentParams{IdempotencyKey: orbit.Key("t", at, fmt.Sprint(rec.Status, rec.Supersedes, rec.DecidedAt))}, body)
		return d, err
	}
	rec := func(status string) *orbitclient.DecisionRecordCreate {
		return &orbitclient.DecisionRecordCreate{Status: &status, ContextMarkdown: ptr("c"), DecisionMarkdown: ptr("d"), ConsequencesMarkdown: ptr("q")}
	}
	code := func(err error) string { return orbit.Code(err) }
	if _, err := create("2026-01-02T00:00:00Z", rec("superseded")); code(err) != "validation_failed" {
		t.Errorf("created superseded: %v", err)
	}
	if _, err := create("", rec("accepted")); code(err) != "forbidden" {
		t.Errorf("a live accept by an agent: %v", err)
	}
	if _, err := create("2027-01-01T00:00:00Z", rec("accepted")); code(err) != "validation_failed" {
		t.Errorf("a future time: %v", err)
	}
	proposed := rec("proposed")
	proposed.DecidedAt = ptr("2026-01-02T00:00:00Z")
	if _, err := create("2026-01-02T00:00:00Z", proposed); code(err) != "validation_failed" {
		t.Errorf("decidedAt on a proposed record: %v", err)
	}
	early := rec("accepted")
	early.DecidedAt = ptr("2026-01-01T00:00:00Z")
	if _, err := create("2026-01-02T00:00:00Z", early); code(err) != "validation_failed" {
		t.Errorf("decidedAt before occurredAt: %v", err)
	}
	for _, st := range []string{"accepted", "rejected", "deprecated"} {
		if _, err := create("2026-01-02T00:00:00Z", rec(st)); err != nil {
			t.Errorf("a historical %s record: %v", st, err)
		}
	}
	older, err := create("2026-01-05T00:00:00Z", rec("accepted"))
	if err != nil {
		t.Fatal(err)
	}
	succ := rec("accepted")
	succ.Supersedes = &older.Id
	if _, err := create("2026-01-04T00:00:00Z", succ); code(err) != "validation_failed" {
		t.Errorf("a successor decided before the record's latest version: %v", err)
	}
	if _, err := create("2026-01-06T00:00:00Z", succ); err != nil {
		t.Errorf("a successor: %v", err)
	}
	// A record supersedes only an accepted or deprecated one: not a proposed
	// or rejected one (409 decision_status_invalid), as Orbit answers.
	proposedOld, err := create("2026-01-09T00:00:00Z", rec("proposed"))
	if err != nil {
		t.Fatal(err)
	}
	rejectedOld, err := create("2026-01-09T00:00:00Z", rec("rejected"))
	if err != nil {
		t.Fatal(err)
	}
	for name, target := range map[string]string{"proposed": proposedOld.Id, "rejected": rejectedOld.Id} {
		bad := rec("accepted")
		bad.Supersedes = &target
		if _, err := create("2026-01-10T00:00:00Z", bad); code(err) != "decision_status_invalid" {
			t.Errorf("superseding a %s record: %v", name, err)
		}
	}
	// A deprecated one may be superseded, and a proposed successor names it too.
	dep, err := create("2026-01-09T00:00:00Z", rec("deprecated"))
	if err != nil {
		t.Fatal(err)
	}
	next := rec("proposed")
	next.Supersedes = &dep.Id
	if _, err := create("2026-01-10T00:00:00Z", next); err != nil {
		t.Errorf("a proposed successor of a deprecated record: %v", err)
	}
	// An older record accepted by a person is live history: it cannot be superseded.
	live := o.b.AddDocument("decision", "live", "", map[string]any{"key": "PROC-ADR-90", "status": "accepted", "number": 90})
	succ2 := rec("accepted")
	succ2.Supersedes = &live.ID
	if _, err := create("2026-01-07T00:00:00Z", succ2); code(err) != "live_history_exists" {
		t.Errorf("superseding a live record: %v", err)
	}
	// A document title is at most 200 characters; actor needs a time.
	long := strings.Repeat("x", 201)
	if _, _, err := c.C.CreateDocument(ctx, orbitclient.CreateDocumentParams{IdempotencyKey: "k-long"},
		&orbitclient.DocumentCreate{ProjectId: ptr(c.ProjectID), Kind: "spec", Title: long}); code(err) != "validation_failed" {
		t.Errorf("a long title: %v", err)
	}
	if _, _, err := c.C.CreateDocument(ctx, orbitclient.CreateDocumentParams{IdempotencyKey: "k-actor"},
		&orbitclient.DocumentCreate{ProjectId: ptr(c.ProjectID), Kind: "spec", Title: "t", Actor: ptr("Ada")}); code(err) != "validation_failed" {
		t.Errorf("an actor without a time: %v", err)
	}
	o.b.NoHistory = true
	if _, err := create("2026-01-08T00:00:00Z", rec("accepted")); code(err) != "forbidden" {
		t.Errorf("a historical write without the grant: %v", err)
	}
}

// proved by: dropping `supersedes` from a proposed successor (the chain is then
// silently lost and verify disagrees), or mapping rejected and deprecated to
// accepted.
func TestMigrateCarriesProposedRejectedAndDeprecatedRecords(t *testing.T) {
	r := fixture(t)
	adr := func(n, status, date, extra string) string {
		return "# " + n + " — x\n\nStatus: " + status + "\n" + extra + "Date: " + date + "\n\n## Context\n\nc\n\n## Decision\n\nd\n\n## Consequences\n\nq\n"
	}
	r.write(".procoder/adr/0001-first.md", adr("0001", "accepted", "2026-08-20", ""))
	r.write(".procoder/adr/0002-second.md", adr("0002", "proposed", "2026-08-21", "Supersedes: 0001\n"))
	r.write(".procoder/adr/0003-third.md", adr("0003", "deprecated", "2026-08-22", ""))
	r.write(".procoder/adr/0004-fourth.md", adr("0004", "rejected", "2026-08-23", ""))
	r.commit("2026-08-29", "records of every kind")
	o := newOrbit(t)
	if code := o.apply(r, nil); code != 0 {
		t.Fatalf("exit %d: %v", code, o.out)
	}
	want := map[string]string{"adr/0001": "accepted", "adr/0002": "proposed", "adr/0003": "deprecated", "adr/0004": "rejected"}
	var id1 string
	for _, d := range o.b.Documents {
		for ref, st := range want {
			if strings.Contains(string(mustJSON(d.Record)), ref) && d.Record["status"] != st {
				t.Errorf("%s is %v, want %s", ref, d.Record["status"], st)
			}
		}
		if strings.Contains(string(mustJSON(d.Record)), "adr/0001") {
			id1 = d.ID
		}
	}
	for _, d := range o.b.Documents {
		if strings.Contains(string(mustJSON(d.Record)), "adr/0002") {
			if sup, _ := d.Record["supersedes"].(map[string]any); sup["id"] != id1 {
				t.Errorf("the proposed successor supersedes %v, want 0001's ID", d.Record["supersedes"])
			}
			if _, has := d.Record["decidedAt"]; has {
				t.Errorf("a proposed record carries decidedAt")
			}
		}
		if strings.Contains(string(mustJSON(d.Record)), "adr/0003") && !strings.HasPrefix(d.Record["decidedAt"].(string), "2026-08-22") {
			t.Errorf("the deprecated record decided at %v", d.Record["decidedAt"])
		}
	}
	r.commit("2026-08-30", "the map")
	if code, out := o.verify(r); code != 0 {
		t.Fatalf("verify %d:\n%s", code, out)
	}
}
