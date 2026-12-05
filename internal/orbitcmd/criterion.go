package orbitcmd

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/azrtydxb/kuvryn-orbit-go/orbitclient"

	"procoder/internal/gitx"
	"procoder/internal/orbit"
)

// An Orbit note evidence ref carries its body in `text`, at most 8192
// UTF-8 bytes, and a `source` label of at most 200 characters (Orbit #514,
// API 0.2.0). procoder labels a note with its first line, cut to fit.
const (
	noteLimit   = 8192
	sourceLimit = 200
)

// Evidence is one piece of evidence named on the command line.
type Evidence struct {
	Kind  string // commit | url | note
	Value string
}

// issueView is an issue with its checklist and the evidence linked to each
// criterion — what `backlog criterion`, `todo show` and the close judge.
type issueView struct {
	issue            *orbitclient.Issue
	criteria         []orbitclient.AcceptanceCriterion
	etag             string                               // the checklist's, for If-Match
	checklistVersion int64                                // the checklist version the submission answers
	evidence         map[string][]orbitclient.EvidenceRef // criterion ID → refs
	unlinked         []orbitclient.EvidenceRef            // refs on the issue, not a criterion
}

func readIssue(ctx context.Context, c *orbit.Conn, key string) (*issueView, error) {
	it, _, err := c.C.GetIssue(ctx, orbitclient.GetIssueParams{IssueRef: key})
	if err != nil {
		return nil, err
	}
	list, resp, err := c.C.GetAcceptanceCriteria(ctx, orbitclient.GetAcceptanceCriteriaParams{IssueRef: it.Id})
	if err != nil {
		return nil, err
	}
	v := &issueView{issue: it, criteria: list.Items, etag: resp.ETag, checklistVersion: list.ChecklistVersion,
		evidence: map[string][]orbitclient.EvidenceRef{}}
	refs, err := orbit.Pages(func(cur *string) ([]orbitclient.EvidenceRef, string, error) {
		page, _, err := c.C.ListEvidenceRefs(ctx, orbitclient.ListEvidenceRefsParams{IssueRef: it.Id, Cursor: cur})
		if err != nil {
			return nil, "", err
		}
		return page.Items, page.NextCursor, nil
	})
	if err != nil {
		return nil, err
	}
	for _, e := range refs {
		if e.CriterionId != nil && *e.CriterionId != "" {
			v.evidence[*e.CriterionId] = append(v.evidence[*e.CriterionId], e)
		} else {
			v.unlinked = append(v.unlinked, e)
		}
	}
	return v, nil
}

func describeRef(e orbitclient.EvidenceRef) string {
	// The source label procoder writes already opens with the kind
	// ("commit d867f644f10a"); repeating it printed "commit commit …".
	s := e.Source
	if !strings.HasPrefix(s, e.Kind+" ") {
		s = e.Kind + " " + s
	}
	if e.Url != nil && *e.Url != "" {
		s += " " + *e.Url
	}
	return s
}

// Criterion is `procoder backlog criterion` (spec orbit-backend [S-14]).
// With n == 0 it lists the issue's criteria; otherwise it links each piece
// of evidence to criterion n and then sets its state. `met` is refused
// unless the criterion ends with at least one linked evidence ref: a
// criterion is met when its evidence says so, not when someone says it is.
func Criterion(ctx context.Context, c *orbit.Conn, root, key string, n int, state string, ev []Evidence, out func(string)) int {
	v, err := readIssue(ctx, c, key)
	if err != nil {
		return NotChecked(out, key, err)
	}
	if n == 0 {
		if len(v.criteria) == 0 {
			out(key + " has no acceptance criteria")
			return 0
		}
		for i, cr := range v.criteria {
			req := ""
			if !cr.Required {
				req = " (optional)"
			}
			out(fmt.Sprintf("%d. [%s]%s %s", i+1, cr.State, req, plainText(cr.Statement)))
			for _, e := range v.evidence[cr.Id] {
				out("     evidence: " + describeRef(e))
			}
		}
		return 0
	}
	if n < 1 || n > len(v.criteria) {
		out(fmt.Sprintf("%s has %d criteria — `procoder backlog criterion %s` lists them", key, len(v.criteria), key))
		return 2
	}
	switch state {
	case "met", "not_applicable", "open":
	default:
		out("state " + state + " — one of met, not_applicable, open")
		return 2
	}
	cr := v.criteria[n-1]

	// Every refusal happens before the first write: a half-recorded
	// criterion is worse than an untouched one.
	refs := make([]orbitclient.EvidenceRefCreate, 0, len(ev))
	for _, e := range ev {
		ref, problem := evidenceRef(root, cr.Id, e)
		if problem != "" {
			out(problem)
			return 1
		}
		refs = append(refs, ref)
	}
	if state == "met" && len(refs) == 0 && len(v.evidence[cr.Id]) == 0 {
		out(fmt.Sprintf("criterion %d stays %s — met needs evidence: pass --commit <sha>, --url <https url> or --note <text>", n, cr.State))
		return 1
	}

	for _, r := range refs {
		// A rerun after a failed state change sends the same evidence
		// again: what is already linked is not sent twice. Its key would
		// replay with a different collectedAt (409 idempotency_conflict)
		// within 24 hours, and create a duplicate after.
		if linked(v.evidence[cr.Id], r) {
			out(fmt.Sprintf("  %s %s is already linked to criterion %d", r.Kind, nonEmpty(deref(r.Url), r.Source), n))
			continue
		}
		key := orbit.Key(v.issue.Id, cr.Id, r.Kind, r.Source, deref(r.Url), deref(r.Text))
		if _, _, err := c.C.CreateEvidenceRef(ctx, orbitclient.CreateEvidenceRefParams{IssueRef: v.issue.Id, IdempotencyKey: key}, &r); err != nil {
			out("evidence not recorded: " + orbit.Describe(err))
			return 1
		}
		out(fmt.Sprintf("  linked %s %s to criterion %d", r.Kind, nonEmpty(deref(r.Url), r.Source), n))
	}
	if cr.State == state {
		out(fmt.Sprintf("criterion %d of %s is %s", n, key, state))
		return 0
	}
	// The evidence refs above do not move the checklist version, but read
	// the ETag again rather than assume it: If-Match is only worth
	// anything when it names what was actually read.
	_, resp, err := c.C.GetAcceptanceCriteria(ctx, orbitclient.GetAcceptanceCriteriaParams{IssueRef: v.issue.Id})
	if err != nil {
		out("criterion not updated: " + orbit.Describe(err))
		return 1
	}
	if _, _, err := c.C.UpdateAcceptanceCriterion(ctx,
		orbitclient.UpdateAcceptanceCriterionParams{IssueRef: v.issue.Id, CriterionID: cr.Id, IfMatch: resp.ETag},
		&orbitclient.AcceptanceCriterionPatch{State: ptr(state)}); err != nil {
		if orbit.Code(err) == "precondition_failed" {
			out(key + "'s criteria changed in Orbit since read; rerun")
			return 1
		}
		out("criterion not updated: " + orbit.Describe(err))
		return 1
	}
	out(fmt.Sprintf("criterion %d of %s is now %s", n, key, state))
	return 0
}

// evidenceRef turns one command-line piece of evidence into the ref Orbit
// stores, or says why it cannot.
func evidenceRef(root, criterionID string, e Evidence) (orbitclient.EvidenceRefCreate, string) {
	ref := orbitclient.EvidenceRefCreate{CriterionId: ptr(criterionID),
		CollectedAt: ptr(time.Now().UTC().Format(time.RFC3339))}
	switch e.Kind {
	case "commit":
		sha, err := gitx.ResolveCommit(root, e.Value)
		if err != nil {
			return ref, "--commit " + e.Value + " is not a commit in this repository"
		}
		repo := gitx.HTTPSRepo(gitx.Remotes(root)["origin"])
		if repo == "" {
			return ref, "--commit needs an https (or ssh) origin remote to link the commit — use --url with the commit's address instead"
		}
		ref.Kind, ref.Url, ref.Revision, ref.Source = "commit", ptr(repo+"/commit/"+sha), ptr(sha), "commit "+sha[:12]
	case "url":
		u, err := url.Parse(e.Value)
		if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
			return ref, "--url " + e.Value + " — Orbit takes an https URL without credentials"
		}
		ref.Kind, ref.Url, ref.Source = "url", ptr(e.Value), u.Host
	case "note":
		text := strings.TrimSpace(e.Value)
		if text == "" {
			return ref, "--note is empty"
		}
		if n := len(text); n > noteLimit {
			return ref, fmt.Sprintf("--note is %d bytes; an Orbit note holds %d — shorten it, or link the full text with --url", n, noteLimit)
		}
		label, _, _ := strings.Cut(text, "\n")
		ref.Kind, ref.Source, ref.Text = "note", truncate(strings.TrimSpace(label), sourceLimit), ptr(text)
	default:
		return ref, "unknown evidence kind " + e.Kind
	}
	return ref, ""
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// linked reports whether r is already among a criterion's evidence refs.
func linked(have []orbitclient.EvidenceRef, r orbitclient.EvidenceRefCreate) bool {
	for _, e := range have {
		if e.Kind == r.Kind && e.Source == r.Source && deref(e.Url) == deref(r.Url) && deref(e.Text) == deref(r.Text) {
			return true
		}
	}
	return false
}
