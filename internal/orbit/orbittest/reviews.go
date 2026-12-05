package orbittest

import (
	"fmt"
	"net/http"
)

// Review is a submission's review as the fake keeps it: who submitted the
// work, the digest a decision must name, and its state.
type Review struct {
	ID, IssueID, ClaimID, SubmittedBy, Digest, State string
	DecidedBy                                        string // who approved it, once approved
	Version                                          int64
	Seq                                              int // order of creation, the fake's createdAt
}

func (rv *Review) view(b *Backlog) map[string]any {
	decisions := []any{}
	if rv.DecidedBy != "" {
		decisions = append(decisions, map[string]any{"decision": "approve", "decidedAt": "2026-01-01T00:00:00Z",
			"independent": true, "reviewer": map[string]any{"id": rv.DecidedBy}})
	}
	return map[string]any{"id": rv.ID, "issueId": rv.IssueID, "state": rv.State, "version": rv.Version,
		"evidenceDigest": rv.Digest, "agentReviewAllowed": b.AgentReview, "operatorReviewAllowed": false,
		"projectId": "proj-1", "submissionId": "", "stale": false, "criteria": []any{}, "decisions": decisions,
		"createdAt":  fmt.Sprintf("2026-01-01T00:00:%02dZ", rv.Seq),
		"submission": map[string]any{"claimId": rv.ClaimID, "submitter": map[string]any{"id": rv.SubmittedBy}}}
}

func (b *Backlog) reviewRoutes(s *Server) {
	s.Handle("GET", "/reviews", b.listReviews)
	s.Handle("GET", "/reviews/{id}", b.getReview)
	s.Handle("POST", "/reviews/{id}/decisions", b.idempotent(b.decideReview))
}

// openReview records the pending review a submission opens. Called with
// b.mu held.
func (b *Backlog) openReview(issueID, claimID string) *Review {
	submitter := Agent
	if c := b.Claims[claimID]; c != nil {
		submitter = c.Holder
	}
	rv := &Review{ID: b.next("review"), IssueID: issueID, ClaimID: claimID, SubmittedBy: submitter,
		Digest: "sha256:" + claimID, State: "pending", Version: 1, Seq: len(b.Reviews) + 1}
	b.Reviews = append(b.Reviews, rv)
	return rv
}

func (b *Backlog) findReview(id string) *Review {
	for _, rv := range b.Reviews {
		if rv.ID == id {
			return rv
		}
	}
	return nil
}

func (b *Backlog) listReviews(w http.ResponseWriter, r *http.Request) {
	b.mu.Lock()
	defer b.mu.Unlock()
	issue, state := r.URL.Query().Get("issueRef"), r.URL.Query().Get("state")
	if it := b.Find(issue); it != nil {
		issue = it.ID
	}
	items := []any{}
	for _, rv := range b.Reviews {
		if (issue == "" || rv.IssueID == issue) && (state == "" || rv.State == state) {
			items = append(items, rv.view(b))
		}
	}
	Reply(w, 200, map[string]any{"items": items, "nextCursor": ""})
}

func (b *Backlog) getReview(w http.ResponseWriter, r *http.Request) {
	b.mu.Lock()
	defer b.mu.Unlock()
	rv := b.findReview(r.PathValue("id"))
	if rv == nil {
		Problem(w, 404, "not_found", "no review")
		return
	}
	w.Header().Set("ETag", fmt.Sprintf(`"v%d"`, rv.Version))
	Reply(w, 200, rv.view(b))
}

// decideReview admits, as Orbit does under ADR 0092, only the agent that
// submitted the work and only where the project's agentReview is allowed;
// anyone else is reviewer_not_independent. The decision binds to the
// review's version and its evidence digest.
func (b *Backlog) decideReview(w http.ResponseWriter, r *http.Request) {
	var in struct{ Decision, EvidenceDigest string }
	decode(r, &in)
	b.mu.Lock()
	defer b.mu.Unlock()
	rv := b.findReview(r.PathValue("id"))
	if rv == nil {
		Problem(w, 404, "not_found", "no review")
		return
	}
	if !b.AgentReview || rv.SubmittedBy != Agent {
		Problem(w, 403, "reviewer_not_independent", "the reviewer is related to the work")
		return
	}
	if r.Header.Get("If-Match") != fmt.Sprintf(`"v%d"`, rv.Version) {
		Problem(w, 412, "precondition_failed", "stale")
		return
	}
	if rv.State != "pending" {
		Problem(w, 409, "review_not_pending", "already decided")
		return
	}
	if in.EvidenceDigest != rv.Digest {
		Problem(w, 409, "evidence_superseded", "the digest names other evidence")
		return
	}
	if in.Decision != "approve" {
		Problem(w, 422, "validation_failed", "decision")
		return
	}
	rv.State, rv.DecidedBy = "approved", Agent
	if c := b.Claims[rv.ClaimID]; c != nil {
		c.State = "completed"
	}
	rv.Version++
	w.Header().Set("ETag", fmt.Sprintf(`"v%d"`, rv.Version))
	Reply(w, 201, rv.view(b))
}

// awaitsReview is Orbit's completion gate for agent work: an issue whose
// agent claim is submitted may not move to done. Called with b.mu held.
func (b *Backlog) awaitsReview(issueID string) bool {
	for _, c := range b.Claims {
		if c.IssueID == issueID && c.State == "submitted" {
			return true
		}
	}
	return false
}
