package orbitcmd

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/azrtydxb/kuvryn-orbit-go/orbitclient"

	"procoder/internal/orbit/orbittest"
)

func (f *fixture) closer(gate bool) *Closer {
	return &Closer{Ctx: context.Background(), Conn: f.conn, Root: f.root, Out: f.print,
		GateClean: func() bool { return gate }, Sleep: func(time.Duration) {}}
}

// readyStory is a story whose criteria are met with evidence, except the
// last, which is not applicable.
func (f *fixture) readyStory() *orbittest.Issue {
	s := f.b.AddIssue("story", "Ready", "", "one", "two", "three")
	for _, c := range s.Criteria[:2] {
		c.State = "met"
		s.Evidence = append(s.Evidence, map[string]any{"id": "ev-" + c.ID, "criterionId": c.ID, "kind": "note",
			"source": "suite green", "recordedAt": "2026-12-03T00:00:00Z", "issueId": s.ID})
	}
	s.Criteria[2].State = "not_applicable"
	s.ChecklistVersion = 4
	return s
}

// proved by: transitioning, releasing after a submit, sending
// not_applicable as pass, or leaving out the claim's fence or the
// checklist version.
func TestOrbitCloseSubmits(t *testing.T) {
	f := newFixture(t)
	gitRepo(t, f.root)
	s := f.readyStory()
	if code := f.closer(true).CloseStories([]string{s.Key}); code != 0 || !f.said("submitted, awaiting review") {
		t.Fatalf("exit %d: %q", code, f.out)
	}
	subs := f.srv.Sent("POST", "/issues/"+s.ID+"/submissions")
	if len(subs) != 1 || subs[0].Header.Get("Idempotency-Key") == "" {
		t.Fatalf("want one keyed submission, got %d", len(subs))
	}
	var body struct {
		ClaimId  string
		Fence    int64
		Evidence struct {
			AcceptanceRevision, Repository, Revision string
			SchemaVersion                            int
			Criteria                                 []struct{ Id, Result, Note string }
		}
	}
	subs[0].JSON(t, &body)
	if body.ClaimId == "" || body.Fence != 7 || body.Evidence.AcceptanceRevision != "4" || body.Evidence.SchemaVersion != 1 {
		t.Fatalf("submission header wrong: %+v", body)
	}
	if body.Evidence.Repository != "https://github.com/azrtydxb/procoder" || len(body.Evidence.Revision) != 40 {
		t.Fatalf("repository/revision wrong: %q %q", body.Evidence.Repository, body.Evidence.Revision)
	}
	got := body.Evidence.Criteria
	if len(got) != 3 || got[0].Result != "pass" || !strings.Contains(got[0].Note, "suite green") ||
		got[2].Result != "unknown" || got[2].Note != "not applicable" {
		t.Fatalf("criteria results wrong: %+v", got)
	}
	for _, w := range f.writes() {
		if strings.Contains(w.Path, "/transitions") || strings.HasSuffix(w.Path, "/release") || strings.HasSuffix(w.Path, "/decisions") {
			t.Fatalf("close sent %s %s", w.Method, w.Path)
		}
	}

	f.out = nil
	if code := f.closer(true).CloseStories([]string{s.Key}); code != 0 || !f.said("awaiting review") {
		t.Fatalf("second close: exit %d, %q", code, f.out)
	}
	if n := len(f.srv.Sent("POST", "/issues/"+s.ID+"/claims")); n != 1 {
		t.Fatalf("a submitted story was claimed again (%d claims)", n)
	}
}

// proved by: claiming before the gaps are judged.
func TestOrbitCloseRefusesUnmet(t *testing.T) {
	f := newFixture(t)
	open := f.b.AddIssue("story", "Open one", "", "one", "two")
	open.Criteria[0].State = "met"
	open.Evidence = append(open.Evidence, map[string]any{"id": "e", "criterionId": open.Criteria[0].ID, "kind": "note", "source": "x"})
	if code := f.closer(true).CloseStories([]string{open.Key}); code != 1 || !f.said("criterion 2 is open") {
		t.Fatalf("open criterion: exit %d, %q", code, f.out)
	}
	bare := f.b.AddIssue("story", "Bare", "", "one")
	bare.Criteria[0].State = "met"
	f.out = nil
	if code := f.closer(true).CloseStories([]string{bare.Key}); code != 1 || !f.said("met with no evidence") {
		t.Fatalf("met without evidence: exit %d, %q", code, f.out)
	}
	ready := f.readyStory()
	f.out = nil
	if code := f.closer(false).CloseStories([]string{ready.Key}); code != 1 || !f.said("gate is not clean") {
		t.Fatalf("dirty gate: exit %d, %q", code, f.out)
	}
	if n := len(f.writes()); n != 0 {
		t.Fatalf("a refused close sent %d write(s)", n)
	}
}

// proved by: releasing the claim when a submission times out, or not
// re-sending it with the same key. The first send lands in Orbit but its
// answer arrives after the client gave up — the case where a release
// would discard work Orbit already holds.
func TestOrbitCloseResendsATimedOutSubmission(t *testing.T) {
	f := newFixture(t)
	s := f.readyStory()
	real := f.b.Submit
	attempts := 0
	var keys []string
	f.srv.Handle("POST", "/issues/{ref}/submissions", func(w http.ResponseWriter, r *http.Request) {
		attempts++
		keys = append(keys, r.Header.Get("Idempotency-Key"))
		if attempts == 1 {
			rec := httptestRecorder()
			real(rec, r) // it lands…
			time.Sleep(300 * time.Millisecond)
			return // …and the answer is too late
		}
		real(w, r)
	})
	f.conn.C = withoutBackoff(t, f, 150*time.Millisecond)
	if code := f.closer(true).CloseStories([]string{s.Key}); code != 0 {
		t.Fatalf("exit %d: %q", code, f.out)
	}
	if attempts != 2 || keys[0] != keys[1] || keys[0] == "" {
		t.Fatalf("want one re-send under the same key, got %d attempt(s) with keys %v", attempts, keys)
	}
	if n := len(f.b.Submissions); n != 1 {
		t.Fatalf("the re-send created %d submissions, want the one replayed", n)
	}
	for _, w := range f.writes() {
		if strings.HasSuffix(w.Path, "/release") {
			t.Fatal("a timed-out submission led to a release")
		}
	}
}

// proved by: not releasing after a refusal, or releasing a claim Orbit
// says is no longer current.
func TestOrbitCloseReleasesOnRefusal(t *testing.T) {
	f := newFixture(t)
	s := f.readyStory()
	f.srv.Handle("POST", "/issues/{ref}/submissions", func(w http.ResponseWriter, r *http.Request) {
		orbittest.Problem(w, 409, "evidence_stale", "the checklist changed")
	})
	if code := f.closer(true).CloseStories([]string{s.Key}); code != 1 || !f.said("claim was released") {
		t.Fatalf("exit %d: %q", code, f.out)
	}
	if n := len(f.srv.Sent("POST", "/claims/"+firstClaim(f)+"/release")); n != 1 {
		t.Fatalf("want one release, got %d", n)
	}

	f2 := newFixture(t)
	s2 := f2.readyStory()
	f2.srv.Handle("POST", "/issues/{ref}/submissions", func(w http.ResponseWriter, r *http.Request) {
		orbittest.Problem(w, 409, "claim_not_current", "expired")
	})
	if code := f2.closer(true).CloseStories([]string{s2.Key}); code != 1 || !f2.said("no claim left to release") {
		t.Fatalf("exit %d: %q", code, f2.out)
	}
	for _, w := range f2.writes() {
		if strings.HasSuffix(w.Path, "/release") {
			t.Fatal("released a claim that was not current")
		}
	}
}

func TestOrbitCloseBatchPacesClaims(t *testing.T) {
	f := newFixture(t)
	var keys []string
	for i := 0; i < 11; i++ {
		keys = append(keys, f.readyStory().Key)
	}
	slept := 0
	cl := f.closer(true)
	cl.Sleep = func(d time.Duration) {
		if d >= time.Minute {
			slept++
		}
	}
	if code := cl.CloseStories(keys); code != 0 {
		t.Fatalf("exit %d: %q", code, f.out)
	}
	if slept != 1 {
		t.Fatalf("11 claims paced %d time(s), want 1", slept)
	}
}

// proved by: closing an epic whose child is open, or transitioning one
// whose children are all done.
func TestOrbitEpicCloseRefuses(t *testing.T) {
	f := newFixture(t)
	epic := f.b.AddIssue("epic", "E", "")
	a := f.b.AddIssue("story", "A", epic.ID)
	a.StatusCategory = "done"
	f.b.AddIssue("story", "B", epic.ID)
	if code := CloseEpic(context.Background(), f.conn, epic.Key, f.print); code != 1 || !f.said("PROC-3 [todo] B") {
		t.Fatalf("exit %d: %q", code, f.out)
	}
	f.b.Find("PROC-3").StatusCategory = "done"
	f.out = nil
	if code := CloseEpic(context.Background(), f.conn, epic.Key, f.print); code != 0 || !f.said("close it in Orbit") {
		t.Fatalf("exit %d: %q", code, f.out)
	}
	if n := len(f.writes()); n != 0 {
		t.Fatalf("an epic close wrote %d request(s)", n)
	}
}

// withoutBackoff is the fixture's client making one attempt per call, so
// the only retry a test can see is the one close makes itself.
func withoutBackoff(t *testing.T, f *fixture, timeout time.Duration) *orbitclient.Client {
	t.Helper()
	c, err := orbitclient.New(f.srv.URL, orbittest.Org, orbitclient.WithToken(orbittest.Token),
		orbitclient.WithoutRetry(), orbitclient.WithHTTPClient(&http.Client{Timeout: timeout}))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func httptestRecorder() *httptest.ResponseRecorder { return httptest.NewRecorder() }

func firstClaim(f *fixture) string {
	for id := range f.b.Claims {
		return id
	}
	return ""
}

// proved by: refusing a live claim this agent already holds (a rerun
// after a lost submission then reads "claimed by someone else"), or
// reusing a claim somebody else holds.
func TestOrbitCloseReusesItsOwnClaim(t *testing.T) {
	f := newFixture(t)
	gitRepo(t, f.root)
	s := f.readyStory()
	f.b.Claims["mine"] = &orbittest.Claim{ID: "mine", IssueID: s.ID, State: "active", Fence: 3, Holder: orbittest.Agent}
	if code := f.closer(true).CloseStories([]string{s.Key}); code != 0 {
		t.Fatalf("own claim: exit %d, %q", code, f.out)
	}
	var body struct {
		ClaimId string
		Fence   int64
	}
	f.srv.Sent("POST", "/issues/"+s.ID+"/submissions")[0].JSON(t, &body)
	if body.ClaimId != "mine" || body.Fence != 3 {
		t.Fatalf("submitted under %+v, not the agent's own claim", body)
	}

	o := f.readyStory()
	f.b.Claims["theirs"] = &orbittest.Claim{ID: "theirs", IssueID: o.ID, State: "active", Fence: 4, Holder: "someone-else"}
	f.out = nil
	if code := f.closer(true).CloseStories([]string{o.Key}); code != 1 || !f.said("claimed by someone else") {
		t.Fatalf("their claim: exit %d, %q", code, f.out)
	}
	if n := len(f.srv.Sent("POST", "/issues/"+o.ID+"/submissions")); n != 0 {
		t.Fatal("submitted under somebody else's claim")
	}
}

// proved by: approving where the project has not allowed agent review (the
// default above), sending the decision without the review's digest or
// version, not moving the story to done, or moving it without resolving
// it as done.
func TestOrbitCloseApprovesWhereAgentReviewIsAllowed(t *testing.T) {
	f := newFixture(t)
	gitRepo(t, f.root)
	f.b.AgentReview = true
	s := f.readyStory()
	if code := f.closer(true).CloseStories([]string{s.Key}); code != 0 || !f.said("approved") || !f.said("is done in Orbit") {
		t.Fatalf("exit %d: %q", code, f.out)
	}
	rv := f.b.Reviews[0]
	decisions := f.srv.Sent("POST", "/reviews/"+rv.ID+"/decisions")
	if len(decisions) != 1 || decisions[0].Header.Get("If-Match") != `"v1"` || decisions[0].Header.Get("Idempotency-Key") == "" {
		t.Fatalf("want one keyed, versioned decision, got %d", len(decisions))
	}
	var d struct{ Decision, EvidenceDigest string }
	decisions[0].JSON(t, &d)
	if d.Decision != "approve" || d.EvidenceDigest != rv.Digest {
		t.Fatalf("decision body wrong: %+v", d)
	}
	if rv.State != "approved" || s.StatusCategory != "done" || s.Resolution != "done" {
		t.Fatalf("review %s, issue %s/%q", rv.State, s.StatusCategory, s.Resolution)
	}
}

// proved by: approving a pending review before the gates are judged again,
// or claiming a story that is already submitted. A close interrupted after
// its submission is finished by the next one.
func TestOrbitCloseFinishesAnEarlierSubmission(t *testing.T) {
	f := newFixture(t)
	gitRepo(t, f.root)
	s := f.readyStory()
	f.closer(true).CloseStories([]string{s.Key}) // submitted under refused
	f.b.AgentReview = true
	f.out = nil
	if code := f.closer(false).CloseStories([]string{s.Key}); code != 1 || !f.said("gate is not clean") {
		t.Fatalf("dirty gate: exit %d, %q", code, f.out)
	}
	if n := len(f.srv.Sent("POST", "/reviews/"+f.b.Reviews[0].ID+"/decisions")); n != 0 {
		t.Fatalf("approved with a dirty gate (%d decisions)", n)
	}
	f.out = nil
	if code := f.closer(true).CloseStories([]string{s.Key}); code != 0 || !f.said("is done in Orbit") {
		t.Fatalf("clean gate: exit %d, %q", code, f.out)
	}
	if n := len(f.srv.Sent("POST", "/issues/"+s.ID+"/claims")); n != 1 {
		t.Fatalf("a submitted story was claimed again (%d claims)", n)
	}
}

// proved by: judging the gates before asking whose submission it is,
// sending a decision for another's work, or moving the story anyway.
// Another agent's submission stays with its reviewer, dirty tree or not.
func TestOrbitCloseLeavesAnotherAgentsSubmission(t *testing.T) {
	f := newFixture(t)
	gitRepo(t, f.root)
	f.b.AgentReview = true
	s := f.readyStory()
	c := &orbittest.Claim{ID: "claim-other", IssueID: s.ID, State: "submitted", Fence: 3, Holder: "agent-other"}
	f.b.Claims[c.ID] = c
	f.b.Reviews = append(f.b.Reviews, &orbittest.Review{ID: "review-other", IssueID: s.ID, ClaimID: c.ID,
		SubmittedBy: c.Holder, Digest: "sha256:x", State: "pending", Version: 1})
	if code := f.closer(false).CloseStories([]string{s.Key}); code != 0 || !f.said("awaiting review") || f.said("stays OPEN") {
		t.Fatalf("exit %d: %q", code, f.out)
	}
	for _, w := range f.writes() {
		if strings.Contains(w.Path, "/transitions") || strings.Contains(w.Path, "/claims") || strings.Contains(w.Path, "/decisions") {
			t.Fatalf("close sent %s %s", w.Method, w.Path)
		}
	}
	if s.StatusCategory == "done" {
		t.Fatal("another agent's work was moved to done")
	}
}

// proved by: claiming again a story this agent already approved, or
// leaving it approved and not done. An approval whose move to done was
// refused is finished by the next close, with no second claim or
// submission.
func TestOrbitCloseFinishesAnApprovedStory(t *testing.T) {
	f := newFixture(t)
	gitRepo(t, f.root)
	f.b.AgentReview = true
	s := f.readyStory()
	f.srv.Refuse("POST", "/issues/*/transitions", 1)
	if code := f.closer(true).CloseStories([]string{s.Key}); code != 1 || !f.said("approved but not done") {
		t.Fatalf("refused move: exit %d, %q", code, f.out)
	}
	f.out = nil
	if code := f.closer(true).CloseStories([]string{s.Key}); code != 0 || !f.said("is done in Orbit") {
		t.Fatalf("rerun: exit %d, %q", code, f.out)
	}
	if c, sub := len(f.srv.Sent("POST", "/issues/"+s.ID+"/claims")), len(f.srv.Sent("POST", "/issues/"+s.ID+"/submissions")); c != 1 || sub != 1 {
		t.Fatalf("%d claims, %d submissions; want one of each", c, sub)
	}
	if len(f.b.Reviews) != 1 || s.StatusCategory != "done" {
		t.Fatalf("%d reviews, issue %s", len(f.b.Reviews), s.StatusCategory)
	}
}

// proved by: resending a decision under the ETag it already moved on, or
// reporting a landed approval as refused. A decision whose answer was lost
// is read back, not failed.
func TestOrbitCloseSurvivesALostDecision(t *testing.T) {
	f := newFixture(t)
	gitRepo(t, f.root)
	f.b.AgentReview = true
	s := f.readyStory()
	f.srv.DropResponse("POST", "/reviews/*/decisions", 1)
	if code := f.closer(true).CloseStories([]string{s.Key}); code != 0 || !f.said("is done in Orbit") {
		t.Fatalf("exit %d: %q", code, f.out)
	}
	if rv := f.b.Reviews[0]; rv.State != "approved" || rv.Version != 2 {
		t.Fatalf("review %s v%d", rv.State, rv.Version)
	}
}

// proved by: taking any transition into a done status — a "won't do" is
// one — or taking no step where the workflow has no straight path.
func TestCompletingPicksTheDoneResolution(t *testing.T) {
	wont, done := "wont_do", "done"
	ts := []orbitclient.Transition{
		{Key: "drop", ToStatusCategory: "done", DefaultResolution: &wont},
		{Key: "start", ToStatusCategory: "in_progress"},
		{Key: "finish", ToStatusCategory: "done", DefaultResolution: &done},
	}
	if got := completing(ts, false); got == nil || got.Key != "finish" {
		t.Fatalf("picked %+v", got)
	}
	if got := completing(ts[:2], true); got == nil || got.Key != "start" {
		t.Fatalf("first step: picked %+v", got)
	}
	if got := completing(ts[:2], false); got != nil {
		t.Fatalf("second step took %+v", got)
	}
	bare := []orbitclient.Transition{
		{Key: "abandon", ToStatusCategory: "done", RequiresResolution: true},
		{Key: "close", ToStatusCategory: "done"},
	}
	if got := completing(append(bare[:1:1], ts[2]), false); got == nil || got.Key != "finish" {
		t.Fatalf("a resolution-less done transition won over finish: %+v", got)
	}
	if got := completing(bare, false); got == nil || got.Key != "close" {
		t.Fatalf("picked %+v; want the done transition that asks no resolution", got)
	}
	if got := completing(bare[:1], false); got != nil {
		t.Fatalf("resolved %+v as done with no default saying so", got)
	}
}
