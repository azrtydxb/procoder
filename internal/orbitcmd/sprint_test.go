package orbitcmd

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"procoder/internal/orbit/orbittest"
)

func (f *fixture) sprints() *Sprints {
	return &Sprints{Ctx: context.Background(), Conn: f.conn, Out: f.print,
		Today: func() time.Time { return time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC) }}
}

// proved by: skipping either refusal in close, starting without an end
// date, retrying a close Orbit refused, or opening past an empty retro.
func TestOrbitSprintLifecycle(t *testing.T) {
	f := newFixture(t)
	a := f.b.AddIssue("story", "A", "", "c")
	b := f.b.AddIssue("story", "B", "", "c")
	sp := f.sprints()

	if code := sp.Open("ship orbit mode", ""); code != 2 || !f.said("--ends") {
		t.Fatalf("open without --ends: exit %d, %q", code, f.out)
	}
	if len(f.writes()) != 0 {
		t.Fatal("an open without an end date wrote")
	}
	if code := sp.Open("ship orbit mode", "2026-12-17"); code != 0 {
		t.Fatalf("open: exit %d, %q", code, f.out)
	}
	if len(f.b.Sprints) != 1 || f.b.Sprints[0].State != "active" || f.b.Sprints[0].Name != "001-ship-orbit-mode" {
		t.Fatalf("sprint not created and started: %+v", f.b.Sprints)
	}
	start := f.srv.Sent("POST", "/sprints/"+f.b.Sprints[0].ID+"/start")
	if len(start) != 1 || start[0].Header.Get("If-Match") == "" {
		t.Fatal("start sent without If-Match")
	}
	var dates struct{ StartDate, EndDate string }
	start[0].JSON(t, &dates)
	if dates.StartDate != "2026-12-03" || dates.EndDate != "2026-12-17" {
		t.Fatalf("dates %+v", dates)
	}

	if code := sp.Pull([]string{a.Key, b.Key}); code != 0 {
		t.Fatalf("pull: exit %d, %q", code, f.out)
	}
	a.StatusCategory = "done"

	f.out = nil
	if code := sp.Close(); code != 1 || !f.said(b.Key+" — neither done nor carried") {
		t.Fatalf("close with B open: exit %d, %q", code, f.out)
	}
	if n := len(f.srv.Sent("POST", "/sprints/"+f.b.Sprints[0].ID+"/close")); n != 0 {
		t.Fatal("a refused close reached Orbit")
	}

	// B is submitted and waiting for review: still unfinished, and said so.
	f.b.Claims["c-b"] = &orbittest.Claim{ID: "c-b", IssueID: b.ID, State: "submitted", Fence: 1}
	f.out = nil
	if code := sp.Close(); code != 1 || !f.said(b.Key+" — submitted, awaiting review") || !f.said("cannot be carried while it waits") {
		t.Fatalf("close with B in review: exit %d, %q", code, f.out)
	}
	// Carrying it is refused by name before any write: Orbit refuses every
	// agent write to a submitted issue, which on PROC surfaced as a bare
	// fence_required.
	patches := len(f.srv.Sent("PATCH", "/issues/"+b.ID))
	f.out = nil
	if code := sp.Carry(b.Key, "blocked"); code != 1 || !f.said("submitted and awaiting review") {
		t.Fatalf("carry in review: exit %d, %q", code, f.out)
	}
	if len(f.srv.Sent("PATCH", "/issues/"+b.ID)) != patches {
		t.Fatal("a carry of a story in review wrote to it")
	}
	delete(f.b.Claims, "c-b")

	f.out = nil
	if code := sp.Carry(b.Key, "blocked on Orbit #516"); code != 0 {
		t.Fatalf("carry: exit %d, %q", code, f.out)
	}
	if len(f.srv.Sent("PATCH", "/issues/"+b.ID)) == patches {
		t.Fatal("the carry's PATCH is not seen at /issues/<id> — the in-review no-write check above checks nothing")
	}
	if !strings.Contains(b.Description, "Carried") || !strings.Contains(b.Description, "blocked on Orbit #516") || b.SprintID != "" {
		t.Fatalf("carry did not record its reason or leave the sprint: %q in %q", b.Description, b.SprintID)
	}

	// Orbit refuses the close because scope changed under us: no retry.
	f.srv.Handle("POST", "/sprints/{id}/close", func(w http.ResponseWriter, r *http.Request) {
		orbittest.Problem(w, 409, "sprint_scope_changed", "unfinished changed")
	})
	f.out = nil
	if code := sp.Close(); code != 1 || !f.said("rerun") {
		t.Fatalf("scope changed: exit %d, %q", code, f.out)
	}
	if n := len(f.srv.Sent("POST", "/sprints/"+f.b.Sprints[0].ID+"/close")); n != 1 {
		t.Fatalf("a refused close was retried (%d sends)", n)
	}

	// The real close, then the retro gate on the next open.
	f.srv.Handle("POST", "/sprints/{id}/close", f.b.CloseSprintHandler())
	f.out = nil
	if code := sp.Close(); code != 0 || f.b.Sprints[0].State != "closed" {
		t.Fatalf("close: exit %d, %q", code, f.out)
	}
	var closeBody struct {
		Destination        map[string]string
		ExpectedUnfinished []string
	}
	sends := f.srv.Sent("POST", "/sprints/"+f.b.Sprints[0].ID+"/close")
	sends[len(sends)-1].JSON(t, &closeBody)
	if closeBody.Destination["kind"] != "backlog" || closeBody.ExpectedUnfinished == nil {
		t.Fatalf("close body %+v", closeBody)
	}
	f.out = nil
	if code := sp.Open("next", "2026-12-31"); code != 1 || !f.said("without a retrospective") {
		t.Fatalf("open past an empty retro: exit %d, %q", code, f.out)
	}
	f.b.Sprints[0].Retrospective = "went fine"
	if code := sp.Open("next", "2026-12-31"); code != 0 {
		t.Fatalf("open after the retro: exit %d, %q", code, f.out)
	}
}

func TestOrbitSprintOneAtATime(t *testing.T) {
	f := newFixture(t)
	f.b.AddSprint("001-now", "active")
	if code := f.sprints().Open("another", "2026-12-17"); code != 1 || !f.said("still active") {
		t.Fatalf("exit %d, %q", code, f.out)
	}
	if len(f.writes()) != 0 {
		t.Fatal("a second sprint was created")
	}
}

// proved by: creating the sprint before checking Orbit's 56-day limit
// (each retry strands a future sprint), or creating a second sprint beside
// one an earlier open left unstarted.
func TestOrbitSprintOpenNeverStrandsASprint(t *testing.T) {
	f := newFixture(t)
	sp := f.sprints()
	if code := sp.Open("ship", "2027-12-17"); code != 2 || !f.said("at most 56") {
		t.Fatalf("a year-long sprint: exit %d, %q", code, f.out)
	}
	if len(f.writes()) != 0 {
		t.Fatal("a sprint over 56 days was created")
	}
	// A decoy whose name merely ends in the slug, and the real stranded one.
	stranded := f.b.AddSprint("001-ship", "future")
	stranded.Goal = "ship"
	decoy := f.b.AddSprint("002-big-ship", "future")
	decoy.Goal = "big ship"
	f.out = nil
	if code := sp.Open("ship", "2026-12-17"); code != 0 {
		t.Fatalf("open: exit %d, %q", code, f.out)
	}
	if n := len(f.srv.Sent("POST", "/sprints")); n != 0 || stranded.State != "active" || decoy.State != "future" {
		t.Fatalf("want 001-ship started and 002-big-ship left alone: %d created, stranded %s, decoy %s", n, stranded.State, decoy.State)
	}
}

// proved by: refusing every key for one bad one (file mode refuses it by
// name and pulls the rest), or appending the carry reason again on a rerun.
func TestOrbitSprintPullEachAndCarryOnce(t *testing.T) {
	f := newFixture(t)
	a := f.b.AddIssue("story", "A", "", "c")
	d := f.b.AddIssue("story", "D", "", "c")
	d.StatusCategory = "done"
	sp := f.sprints()
	if sp.Open("g", "2026-12-17") != 0 {
		t.Fatalf("open: %q", f.out)
	}
	f.out = nil
	if code := sp.Pull([]string{d.Key, a.Key}); code != 1 || !f.said(d.Key+" not pulled") || a.SprintID == "" {
		t.Fatalf("pull: exit %d, %q, A in %q", code, f.out, a.SprintID)
	}

	// The scope change fails after the reason is written; the rerun must
	// not write the reason twice.
	f.srv.Handle("POST", "/sprints/{id}/scope", func(w http.ResponseWriter, r *http.Request) {
		orbittest.Problem(w, 503, "unavailable", "down")
	})
	sp.Carry(a.Key, "blocked")
	f.srv.Handle("POST", "/sprints/{id}/scope", f.b.ScopeHandler())
	if code := sp.Carry(a.Key, "blocked"); code != 0 {
		t.Fatalf("carry rerun: exit %d, %q", code, f.out)
	}
	if n := strings.Count(a.Description, "blocked"); n != 1 {
		t.Fatalf("the reason is written %d times:\n%s", n, a.Description)
	}
}

// proved by: accepting --ends 56 days away. Orbit counts the start and the
// end date (internal/sprints.MaxDays), so 56 days away is a 57-day sprint:
// Orbit refuses the start, and the sprint created before it is stranded.
func TestOrbitSprintOpenLimitCountsBothDates(t *testing.T) {
	f := newFixture(t)
	sp := f.sprints()
	// Today is 2026-12-03; 2027-01-28 is 56 days away.
	if code := sp.Open("ship", "2027-01-28"); code != 2 || !f.said("at most 55 days away") {
		t.Fatalf("56 days away: exit %d, %q", code, f.out)
	}
	if len(f.writes()) != 0 {
		t.Fatal("a sprint Orbit would refuse to start was created")
	}
	f.out = nil
	if code := sp.Open("ship", "2027-01-27"); code != 0 {
		t.Fatalf("55 days away: exit %d, %q", code, f.out)
	}
}

// `sprint open` started the sprint at once, so every story pulled after it
// was a late add: the live PROC sprint reported committed-at-start 0 and
// added-late 2. Stories named on open are added while the sprint is
// planned, then it starts; a pull afterwards is a late add, as Orbit means.
//
// proved by: starting the sprint before the scope change — A and B land in
// LateAdds; dropping the pre-check — the done story's open creates a sprint.
func TestOrbitSprintCommitsPulledScope(t *testing.T) {
	f := newFixture(t)
	a := f.b.AddIssue("story", "A", "", "c")
	b := f.b.AddIssue("story", "B", "", "c")
	c := f.b.AddIssue("story", "C", "", "c")
	d := f.b.AddIssue("story", "D", "", "c")
	d.StatusCategory = "done"
	sp := f.sprints()

	// One story that cannot be committed refuses the open, and nothing is made.
	if code := sp.Open("ship", "2026-12-17", a.Key, d.Key); code != 1 || !f.said(d.Key+" cannot be committed") || !f.said("nothing was created") {
		t.Fatalf("open with a done story: exit %d, %q", code, f.out)
	}
	if len(f.b.Sprints) != 0 {
		t.Fatalf("a refused open left a sprint: %+v", f.b.Sprints)
	}

	f.out = nil
	if code := sp.Open("ship", "2026-12-17", a.Key, b.Key); code != 0 || !f.said(a.Key+", "+b.Key+" committed at start") {
		t.Fatalf("open: exit %d, %q", code, f.out)
	}
	s := f.b.Sprints[0]
	if s.State != "active" || a.SprintID != s.ID || b.SprintID != s.ID || len(s.LateAdds) != 0 {
		t.Fatalf("want A and B committed at start of an active sprint: state %s, late %v", s.State, s.LateAdds)
	}
	f.out = nil
	if code := sp.Pull([]string{c.Key}); code != 0 {
		t.Fatalf("pull: exit %d, %q", code, f.out)
	}
	if len(s.LateAdds) != 1 || s.LateAdds[0] != c.ID {
		t.Fatalf("a pull after the start is a late add: %v", s.LateAdds)
	}
}

// An open whose scope change failed leaves a planned sprint holding some of
// its stories; the rerun finishes that sprint instead of refusing those
// stories as "in another sprint" or creating a second sprint.
//
// proved by: refusing a story already in the stranded sprint — the rerun
// says "cannot be committed".
func TestOrbitSprintOpenResumesItsStrandedScope(t *testing.T) {
	f := newFixture(t)
	a := f.b.AddIssue("story", "A", "", "c")
	stranded := f.b.AddSprint("001-ship", "future", a)
	stranded.Goal = "ship"
	a.SprintID = stranded.ID
	sp := f.sprints()
	if code := sp.Open("ship", "2026-12-17", a.Key); code != 0 || stranded.State != "active" || len(f.b.Sprints) != 1 {
		t.Fatalf("rerun: exit %d, %q, state %s, %d sprints", code, f.out, stranded.State, len(f.b.Sprints))
	}
}

// A failed open left A and B in its planned sprint; the rerun names only A.
// B still starts with the sprint, so it is judged and named too — and if B
// went done in between, the open refuses rather than commit it silently.
//
// proved by: judging only the keys given — B goes unnamed, and the done B
// is committed.
func TestOrbitSprintOpenNamesWhatTheStrandedSprintHolds(t *testing.T) {
	f := newFixture(t)
	a := f.b.AddIssue("story", "A", "", "c")
	b := f.b.AddIssue("story", "B", "", "c")
	stranded := f.b.AddSprint("001-ship", "future", a, b)
	stranded.Goal = "ship"
	a.SprintID, b.SprintID = stranded.ID, stranded.ID
	sp := f.sprints()

	b.StatusCategory = "done"
	if code := sp.Open("ship", "2026-12-17", a.Key); code != 1 || !f.said(b.Key+" cannot be committed") || stranded.State != "future" {
		t.Fatalf("a done story in the stranded sprint: exit %d, %q, state %s", code, f.out, stranded.State)
	}
	b.StatusCategory = "todo"
	f.out = nil
	if code := sp.Open("ship", "2026-12-17", a.Key); code != 0 || !f.said(a.Key+", "+b.Key+" committed at start") {
		t.Fatalf("rerun: exit %d, %q", code, f.out)
	}
}
