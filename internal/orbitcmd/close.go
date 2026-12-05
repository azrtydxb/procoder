package orbitcmd

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/azrtydxb/kuvryn-orbit-go/orbitclient"

	"procoder/internal/gitx"
	"procoder/internal/orbit"
)

// claimLease is how long a close holds its claim: long enough to submit,
// short enough that a crashed close frees the issue on its own.
const claimLease = 300

// claimsPerMinute is Orbit's claim rate limit per agent. A batch close
// paces itself under it rather than failing on the eleventh story.
const claimsPerMinute = 10

// Closer holds what every close in one command shares: the connection,
// the repository, the gate and suite verdicts (judged once, about the
// tree, not per story), and the pacing between claims.
type Closer struct {
	Ctx       context.Context
	Conn      *orbit.Conn
	Root      string
	GateClean func() bool
	Suite     func() (bool, string) // nil when [test] policy is not block
	Out       func(string)
	// Sleep is time.Sleep in production; tests replace it to see the pacing.
	Sleep func(time.Duration)
	// run tells this command's claims apart from an earlier close's, so an
	// Idempotency-Key never replays a claim that was since released.
	run string
	// meID is the principal this credential authenticates as, read once.
	meID string
}

// CloseStories closes each key in turn and returns the worst exit code.
// The gate and the suite run once for all of them — they judge the tree.
func (cl *Closer) CloseStories(keys []string) int {
	if cl.Sleep == nil {
		cl.Sleep = time.Sleep
	}
	cl.run = strconv.FormatInt(time.Now().UnixNano(), 10)
	gate := sync.OnceValue(cl.GateClean)
	suite := cl.Suite
	if suite != nil {
		suite = sync.OnceValues(suite)
	}
	worst := 0
	claims := 0
	for _, key := range keys {
		if claims > 0 && claims%claimsPerMinute == 0 {
			cl.Out(fmt.Sprintf("  pacing: %d claims this minute is Orbit's limit — waiting before the next", claimsPerMinute))
			cl.Sleep(time.Minute)
		}
		code, claimed := cl.closeOne(key, gate, suite)
		if claimed {
			claims++
		}
		if code > worst {
			worst = code
		}
	}
	return worst
}

func (cl *Closer) closeOne(key string, gate func() bool, suite func() (bool, string)) (int, bool) {
	ctx, c, out := cl.Ctx, cl.Conn, cl.Out
	v, err := readIssue(ctx, c, key)
	if err != nil {
		return NotChecked(out, key, err), false
	}
	if v.issue.StatusCategory == "done" {
		out(key + " is already done")
		return 0, false
	}
	// A dropped story is not completed: closing would move it to done and
	// erase the drop. Reinstating it is a person's move in Orbit.
	if v.issue.StatusCategory == "cancelled" {
		out(key + " is cancelled — a cancelled story is not completed; reinstate it in Orbit first")
		return 0, false
	}
	// A story already submitted is awaiting review. Where the project lets
	// the submitting agent decide (Orbit ADR 0092) and the submission is
	// this agent's, the close goes on: the gates below are judged again, and
	// the review is approved rather than the story claimed a second time.
	// A story this agent already approved, whose move to done failed, is
	// finished rather than claimed again.
	var pending, approved *orbitclient.Review
	if waiting, err := cl.awaitingReview(v.issue.Id); err != nil {
		return NotChecked(out, key, err), false
	} else if waiting {
		if pending, err = cl.pendingReview(v.issue.Id); err != nil {
			return NotChecked(out, key, err), false
		}
		mine, err := cl.submittedByMe(pending)
		if err != nil {
			return NotChecked(out, key, err), false
		}
		if !mine {
			out(key + " is submitted and awaiting review in Orbit — " + c.URL + "/issue/" + key)
			return 0, false
		}
	} else if approved, err = cl.approvedByMe(v.issue.Id); err != nil {
		return NotChecked(out, key, err), false
	}

	var missing []string
	if strings.TrimSpace(plainText(v.issue.Description)) == "" {
		missing = append(missing, "Description is empty — a title is not a description")
	}
	if len(v.criteria) == 0 {
		missing = append(missing, "no acceptance criteria — a story is judged by them")
	}
	for i, cr := range v.criteria {
		switch {
		case cr.Required && cr.State == "open":
			missing = append(missing, fmt.Sprintf("criterion %d is open: %s", i+1, plainText(cr.Statement)))
		case cr.State == "met" && len(v.evidence[cr.Id]) == 0:
			missing = append(missing, fmt.Sprintf("criterion %d is met with no evidence linked — `procoder backlog criterion %s %d met --commit|--url|--note`", i+1, key, i+1))
		}
	}
	if !gate() {
		missing = append(missing, "the gate is not clean — `procoder check` must pass before a story closes")
	}
	if suite != nil {
		if ok, summary := suite(); !ok {
			missing = append(missing, "the test suite is not green — "+summary)
		}
	}
	out("  note: before this is finished — implemented as scoped, reread as a reviewer, " +
		"defects hunted (`procoder review`), then cheap polish. Four questions, not one asked harder")
	if len(missing) > 0 {
		out(key + " stays OPEN — the quality controller found:")
		for _, m := range missing {
			out("  - " + m)
		}
		return 1, false
	}
	if pending != nil {
		return cl.approve(key, v.issue.Id, pending.Id), false
	}
	if approved != nil {
		out(key + " was approved earlier by this agent — finishing the move to done")
		return cl.complete(key, v.issue.Id, approved.Id), false
	}

	claim, err := cl.claim(v.issue.Id)
	if err != nil {
		if orbit.Code(err) == "issue_already_claimed" {
			out(key + " is claimed by someone else — " + orbit.Describe(err))
			return 1, true
		}
		out(key + " was not claimed: " + orbit.Describe(err))
		return 1, true
	}

	ev := cl.evidence(v)
	sub := &orbitclient.SubmissionCreate{ClaimId: claim.Id, Fence: claim.Fence, Evidence: ev}
	params := orbitclient.CreateSubmissionParams{IssueRef: v.issue.Id, IdempotencyKey: orbit.Key(v.issue.Id, claim.Id)}
	submitted, _, err := c.C.CreateSubmission(ctx, params, sub)
	if err != nil && orbit.Unreachable(err) {
		// A submission that timed out may have landed. The same key replays
		// it if it did and creates it if it did not, so it is sent again —
		// and never answered with a release, which would throw away work
		// Orbit may already hold.
		submitted, _, err = c.C.CreateSubmission(ctx, params, sub)
		if err != nil && orbit.Unreachable(err) {
			out(key + ": the submission's fate is unknown (" + orbit.Describe(err) + ") — rerun the close: it reports the story awaiting review if the submission landed, and otherwise reuses this agent's claim")
			return 1, true
		}
	}
	if err != nil {
		code := orbit.Code(err)
		out(key + " was not submitted: " + orbit.Describe(err))
		if code == "claim_not_current" || code == "claim_paused" {
			out("  the claim is no longer active in Orbit — there is no claim left to release")
			return 1, true
		}
		if _, _, rerr := c.C.ReleaseClaim(ctx,
			orbitclient.ReleaseClaimParams{ClaimID: claim.Id, IdempotencyKey: orbit.Key(claim.Id, "release")},
			&orbitclient.ReleaseRequest{Fence: claim.Fence, Reason: ptr("submission refused: " + code)}); rerr != nil {
			out(fmt.Sprintf("  the claim was not released (%s) — its lease expires on its own in %ds", orbit.Describe(rerr), claimLease))
		} else {
			out("  the claim was released")
		}
		return 1, true
	}
	if submitted.ReviewId == nil {
		out(key + " submitted, awaiting review in Orbit — " + c.URL + "/issue/" + key)
		return 0, true
	}
	return cl.approve(key, v.issue.Id, *submitted.ReviewId), true
}

// approve decides the review of this agent's own submission, then moves
// the story to done — only where the project's agentReview policy allows
// it (Orbit ADR 0092), and only after the gates above passed. Anywhere else
// the story stays awaiting review, decided by a person. Orbit records the
// decision as an ordinary approval and audits that the agent made it.
func (cl *Closer) approve(key, issueID, reviewID string) int {
	ctx, c, out := cl.Ctx, cl.Conn, cl.Out
	awaiting := key + " submitted, awaiting review in Orbit — " + c.URL + "/issue/" + key
	rv, resp, err := c.C.GetReview(ctx, orbitclient.GetReviewParams{ReviewID: reviewID})
	if err != nil {
		out(awaiting)
		out("  the review was not read, so it was not approved: " + orbit.Describe(err))
		return 1
	}
	if !rv.AgentReviewAllowed {
		out(awaiting)
		return 0
	}
	params := orbitclient.DecideReviewParams{ReviewID: rv.Id, IfMatch: resp.ETag,
		IdempotencyKey: orbit.Key(rv.Id, "approve", strconv.FormatInt(rv.Version, 10), rv.EvidenceDigest)}
	body := &orbitclient.ReviewDecisionCreate{Decision: "approve", EvidenceDigest: rv.EvidenceDigest}
	_, _, err = c.C.DecideReview(ctx, params, body)
	if err != nil && orbit.Unreachable(err) {
		// Orbit fingerprints a keyed decision with its If-Match, and replays
		// the first answer to the same key and version, so a resend under
		// the same ETag is safe even when the first one landed.
		_, _, err = c.C.DecideReview(ctx, params, body)
	}
	if orbit.Code(err) == "reviewer_not_independent" {
		// The setting was turned off since, or Orbit judges the work another's.
		out(awaiting)
		return 0
	}
	if err != nil {
		out(awaiting)
		out("  the approval was refused: " + orbit.Describe(err) + " — rerun the close to try again")
		return 1
	}
	out(key + " approved — the project lets the agent that submitted approve its own work, and procoder's gates passed")
	return cl.complete(key, issueID, rv.Id)
}

// complete moves an approved story to done through the workflow's own
// transition: one that lands in a done status and resolves the issue as
// done (never a "won't do"). Where the workflow has no straight path it
// takes one step toward it first.
func (cl *Closer) complete(key, issueID, reviewID string) int {
	ctx, c, out := cl.Ctx, cl.Conn, cl.Out
	left := func(why string) int {
		out("  " + key + " is approved but not done: " + why + " — move it to done in Orbit: " + c.URL + "/issue/" + key)
		return 1
	}
	for hop := range 2 {
		iss, resp, err := c.C.GetIssue(ctx, orbitclient.GetIssueParams{IssueRef: issueID})
		if err != nil {
			return left(orbit.Describe(err))
		}
		page, _, err := c.C.ListIssueTransitions(ctx, orbitclient.ListIssueTransitionsParams{IssueRef: issueID})
		if err != nil {
			return left(orbit.Describe(err))
		}
		pick := completing(page.Items, hop == 0)
		if pick == nil {
			return left(fmt.Sprintf("the workflow offers no transition from %q that completes it", iss.Status))
		}
		req := &orbitclient.TransitionRequest{Transition: pick.Key}
		if pick.RequiresResolution {
			req.Resolution = ptr("done")
		}
		if pick.ReasonMode == "required" {
			req.Reason = ptr("approved by the agent that did the work under the project's agent review; procoder's gates passed")
		}
		tp := orbitclient.TransitionIssueParams{IssueRef: issueID, IfMatch: resp.ETag, IdempotencyKey: orbit.Key(issueID, pick.Key, reviewID)}
		done, _, err := c.C.TransitionIssue(ctx, tp, req)
		if err != nil && orbit.Unreachable(err) {
			done, _, err = c.C.TransitionIssue(ctx, tp, req)
		}
		if err != nil {
			return left(orbit.Describe(err))
		}
		if done.StatusCategory == "done" {
			out(key + " is done in Orbit — " + c.URL + "/issue/" + key)
			return 0
		}
	}
	return left("still not done after a step toward it")
}

// completing picks the transition that finishes an issue: into a done
// status whose resolution is done. One whose default resolution says done
// wins; one without a default is taken only when it asks for no
// resolution, so a "won't do" without a default is never resolved as done.
// When none is offered and a first step is still allowed, it picks one
// into a status in progress.
func completing(ts []orbitclient.Transition, step bool) *orbitclient.Transition {
	for i, t := range ts {
		if t.ToStatusCategory == "done" && t.DefaultResolution != nil && *t.DefaultResolution == "done" {
			return &ts[i]
		}
	}
	for i, t := range ts {
		if t.ToStatusCategory == "done" && t.DefaultResolution == nil && !t.RequiresResolution {
			return &ts[i]
		}
	}
	if step {
		for i, t := range ts {
			if t.ToStatusCategory == "in_progress" {
				return &ts[i]
			}
		}
	}
	return nil
}

// evidence is the submission's evidence: a result per criterion, the
// checklist version it answers, the repository and HEAD. met is pass with
// its linked refs listed; not_applicable is unknown with a note, never
// pass — the reviewer sees exactly what was claimed.
func (cl *Closer) evidence(v *issueView) *orbitclient.Evidence {
	ev := &orbitclient.Evidence{SchemaVersion: 1, IssueVersion: v.issue.Version,
		AcceptanceRevision: strconv.FormatInt(v.checklistVersion, 10),
		CollectedAt:        time.Now().UTC().Format(time.RFC3339)}
	for _, cr := range v.criteria {
		item := orbitclient.EvidenceCriteriaItem{Id: cr.Id}
		switch cr.State {
		case "met":
			var refs []string
			for _, e := range v.evidence[cr.Id] {
				refs = append(refs, describeRef(e))
			}
			item.Result, item.Note = "pass", ptr(truncate(strings.Join(refs, "; "), 2000))
		case "not_applicable":
			item.Result, item.Note = "unknown", ptr("not applicable")
		default:
			item.Result = "unknown"
		}
		ev.Criteria = append(ev.Criteria, item)
	}
	if repo := gitx.HTTPSRepo(gitx.Remotes(cl.Root)["origin"]); repo != "" {
		ev.Repository = ptr(repo)
	}
	if head, err := gitx.ResolveCommit(cl.Root, "HEAD"); err == nil {
		ev.Revision = ptr(head)
	}
	return ev
}

// claim takes the issue's claim. A claim whose answer was lost is asked
// again under the same key, which replays it if it landed. When the issue
// is already claimed by this agent and still active — an earlier close
// whose submission never landed — that claim is reused rather than
// waiting out its lease. (A submission that did land left the claim
// submitted, and closeOne reports it awaiting review before claiming.) A
// claim held by anyone else stays a refusal.
func (cl *Closer) claim(issueID string) (*orbitclient.Claim, error) {
	params := orbitclient.ClaimIssueParams{IssueRef: issueID, IdempotencyKey: orbit.Key(issueID, "claim", cl.run)}
	req := &orbitclient.ClaimRequest{LeaseSeconds: ptr(int64(claimLease))}
	claim, _, err := cl.Conn.C.ClaimIssue(cl.Ctx, params, req)
	if err != nil && orbit.Unreachable(err) {
		claim, _, err = cl.Conn.C.ClaimIssue(cl.Ctx, params, req)
	}
	if orbit.Code(err) != "issue_already_claimed" {
		return claim, err
	}
	me, _, merr := cl.Conn.C.GetMe(cl.Ctx)
	if merr != nil || me.Principal == nil {
		return nil, err
	}
	claims, lerr := cl.claims(issueID)
	if lerr != nil {
		return nil, err
	}
	for i := range claims {
		c := &claims[i]
		if c.State == "active" && c.Holder != nil && c.Holder.Id == me.Principal.Id {
			return c, nil
		}
	}
	return nil, err
}

// claims is every claim on the issue, past and present.
func (cl *Closer) claims(issueID string) ([]orbitclient.Claim, error) {
	return orbit.Pages(func(cur *string) ([]orbitclient.Claim, string, error) {
		page, _, err := cl.Conn.C.ListIssueClaims(cl.Ctx, orbitclient.ListIssueClaimsParams{IssueRef: issueID, Cursor: cur})
		if err != nil {
			return nil, "", err
		}
		return page.Items, page.NextCursor, nil
	})
}

// awaitingReview reports whether the issue holds a claim in state
// submitted: work handed to a reviewer and not yet decided.
func (cl *Closer) awaitingReview(issueID string) (bool, error) {
	claims, err := cl.claims(issueID)
	if err != nil {
		return false, err
	}
	for _, c := range claims {
		if c.State == "submitted" {
			return true, nil
		}
	}
	return false, nil
}

// pendingReview is the issue's review still waiting on a decision, or nil.
func (cl *Closer) pendingReview(issueID string) (*orbitclient.Review, error) {
	page, _, err := cl.Conn.C.ListReviews(cl.Ctx, orbitclient.ListReviewsParams{IssueRef: &issueID, State: ptr("pending")})
	if err != nil {
		return nil, err
	}
	for i := range page.Items {
		if page.Items[i].IssueId == issueID {
			return &page.Items[i], nil
		}
	}
	return nil, nil
}

// me is the principal this credential authenticates as, read once.
func (cl *Closer) me() (string, error) {
	if cl.meID == "" {
		me, _, err := cl.Conn.C.GetMe(cl.Ctx)
		if err != nil {
			return "", err
		}
		if me.Principal == nil {
			return "", errors.New("orbit names no principal for this credential")
		}
		cl.meID = me.Principal.Id
	}
	return cl.meID, nil
}

// submittedByMe reports whether a pending review may be decided by this
// agent: the project allows agent review and the submission is this
// agent's own. procoder never approves another's work, whatever Orbit
// would admit.
func (cl *Closer) submittedByMe(rv *orbitclient.Review) (bool, error) {
	if rv == nil || !rv.AgentReviewAllowed || rv.Submission == nil || rv.Submission.Submitter == nil {
		return false, nil
	}
	me, err := cl.me()
	return err == nil && rv.Submission.Submitter.Id == me, err
}

// approvedByMe is the issue's latest review when this agent approved it
// and no claim on the issue is still open: an approval whose move to done
// did not land. Anything else is nil, and the close claims as usual.
func (cl *Closer) approvedByMe(issueID string) (*orbitclient.Review, error) {
	page, _, err := cl.Conn.C.ListReviews(cl.Ctx, orbitclient.ListReviewsParams{IssueRef: &issueID})
	if err != nil {
		return nil, err
	}
	var latest *orbitclient.Review
	for i := range page.Items {
		if rv := &page.Items[i]; rv.IssueId == issueID && (latest == nil || rv.CreatedAt > latest.CreatedAt) {
			latest = rv
		}
	}
	if latest == nil || latest.State != "approved" {
		return nil, nil
	}
	me, err := cl.me()
	if err != nil {
		return nil, err
	}
	for _, d := range latest.Decisions {
		if d.Decision == "approve" && d.Reviewer != nil && d.Reviewer.Id == me {
			claims, err := cl.claims(issueID)
			if err != nil {
				return nil, err
			}
			for _, c := range claims {
				if c.State == "active" || c.State == "submitted" {
					return nil, nil
				}
			}
			return latest, nil
		}
	}
	return nil, nil
}

// CloseEpic refuses while any child of the epic is not done. When every
// child is, it says so and leaves the epic to a person in Orbit: procoder
// never moves an epic to done.
func CloseEpic(ctx context.Context, c *orbit.Conn, key string, out func(string)) int {
	epic, _, err := c.C.GetIssue(ctx, orbitclient.GetIssueParams{IssueRef: key})
	if err != nil {
		return NotChecked(out, key, err)
	}
	if epic.IssueTypeId != c.Types["epic"] {
		out(key + " is not an epic")
		return 2
	}
	children, err := allIssues(ctx, c, orbitclient.ListIssuesParams{ProjectId: ptr(c.ProjectID), ParentId: ptr(epic.Id)})
	if err != nil {
		return NotChecked(out, key, err)
	}
	var open []string
	for _, ch := range children {
		if ch.ParentId != nil && *ch.ParentId == epic.Id && !finished(ch) {
			open = append(open, fmt.Sprintf("%s [%s] %s", ch.Key, ch.StatusCategory, ch.Summary))
		}
	}
	if len(open) > 0 {
		out("epic " + key + " stays OPEN — children not done:")
		for _, o := range open {
			out("  - " + o)
		}
		return 1
	}
	out(fmt.Sprintf("epic %s: all %d children are done — close it in Orbit (%s/issue/%s); procoder does not transition epics",
		key, len(children), c.URL, key))
	return 0
}

// CloseMilestone refuses while any issue in the milestone is not done,
// naming each — the same shape as CloseEpic one level up, read through
// listMilestoneIssues (API 0.7.0; it was not readable before Orbit #516).
// When every issue is done it says so and leaves the milestone to a person
// in Orbit: procoder never moves a milestone to reached.
func CloseMilestone(ctx context.Context, c *orbit.Conn, id string, out func(string)) int {
	ms, _, err := c.C.GetMilestone(ctx, orbitclient.GetMilestoneParams{MilestoneID: id})
	if err != nil {
		if orbit.Code(err) == "not_found" {
			out("no milestone " + id + " in " + c.ProjectKey + " — `procoder backlog list` shows what exists")
			return 2
		}
		return NotChecked(out, "milestone "+id, err)
	}
	// The route is the organization's: a milestone of another project would
	// otherwise be judged as if it were this one's.
	if ms.ProjectId != c.ProjectID {
		out("no milestone " + id + " in " + c.ProjectKey + " — `procoder backlog list` shows what exists")
		return 2
	}
	if ms.State != "open" {
		out("milestone " + ms.Name + " is already " + ms.State)
		return 0
	}
	issues, err := milestoneIssues(ctx, c, ms.Id)
	if err != nil {
		return NotChecked(out, "milestone "+ms.Name, err)
	}
	// Fewer listed than the milestone counts means some were not seen: "all
	// done" over part of the evidence is not a verdict.
	if int64(len(issues)) != ms.IssueCount {
		out(fmt.Sprintf("milestone %s NOT checked — it counts %d issue(s) and %d were readable; nothing is judged on part of them",
			ms.Name, ms.IssueCount, len(issues)))
		return 1
	}
	var open []string
	for _, it := range issues {
		if !finishedCategory(it.StatusCategory) {
			open = append(open, fmt.Sprintf("%s [%s] %s", it.Key, it.StatusCategory, it.Summary))
		}
	}
	if len(open) > 0 {
		out("milestone " + ms.Name + " stays OPEN — these issues are not done:")
		for _, o := range open {
			out("  - " + o)
		}
		return 1
	}
	out(fmt.Sprintf("milestone %s: all %d issues are done — mark it reached in Orbit (%s/projects/%s/plan); procoder does not transition milestones",
		ms.Name, len(issues), c.URL, c.ProjectKey))
	return 0
}

// milestoneIssues is every issue in the milestone, all pages of it.
func milestoneIssues(ctx context.Context, c *orbit.Conn, id string) ([]orbitclient.IssueSummary, error) {
	return orbit.Pages(func(cur *string) ([]orbitclient.IssueSummary, string, error) {
		page, _, err := c.C.ListMilestoneIssues(ctx, orbitclient.ListMilestoneIssuesParams{MilestoneID: id, Cursor: cur})
		if err != nil {
			return nil, "", err
		}
		return page.Items, page.NextCursor, nil
	})
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}
