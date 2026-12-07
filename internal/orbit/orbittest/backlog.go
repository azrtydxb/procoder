package orbittest

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// Backlog is an in-memory Orbit project behind the fake: issues with their
// checklists and evidence, milestones, documents, claims and submissions.
// It answers the way Orbit does where procoder depends on it — idempotent
// replays, If-Match preconditions, ETags — and nothing more.
type Backlog struct {
	mu          sync.Mutex
	Issues      []*Issue
	Milestones  []map[string]any
	Documents   []*Doc
	Submissions []map[string]any
	Claims      map[string]*Claim // claim ID → claim
	Sprints     []*Sprint
	// Reviews are the reviews submissions opened, in order.
	Reviews []*Review
	// AgentReview is the project's agentReview policy (Orbit ADR 0092): when
	// true, the agent that submitted the work may decide its review.
	AgentReview bool
	// Submit is the submissions handler, so a test that wraps the route
	// can still reach Orbit's behaviour behind it.
	Submit http.HandlerFunc
	// Respell, when set, is how Orbit spells Markdown it hands back: real
	// Orbit keeps rich text as a document, so an export or a document's
	// bodyMarkdown is its own rendering (a soft line break as a space, `&`
	// as `\&`), not the text it was sent. Issue descriptions are stored as
	// sent and respelled on export; document bodies are respelled when
	// stored. Nil keeps the text as sent.
	Respell func(string) string
	// NoHistory withholds the history.write grant: a historical write is
	// answered 403, as Orbit answers a credential without it (ADR 0087).
	NoHistory bool
	// StrictWorkflow takes the direct To do → Done transition away, so an
	// issue must pass through In progress.
	StrictWorkflow bool
	// Now is the fake's clock, for the "not in the future" rule.
	Now     func() time.Time
	replays map[string]replay // path + Idempotency-Key → first response
	seq     int
}

// replay is what Orbit keeps of a keyed write for 24 hours: the request's
// fingerprint and the response, so a retry gets the original answer and a
// reused key on another body is refused.
type replay struct {
	hash   string
	status int
	body   []byte
}

func (b *Backlog) now() time.Time {
	if b.Now != nil {
		return b.Now()
	}
	return time.Now()
}

// Issue is one fake issue.
type Issue struct {
	ID, Key, Type, Summary, Description, ParentID, StatusCategory, SprintID string
	Labels                                                                  []string
	Version                                                                 int64
	Status, Resolution, CreatedAt                                           string
	// OffBoard is an issue the sprint board does not include: scoping it
	// into a sprint is refused (409 not_on_board).
	OffBoard bool
	// Live is true once the issue has history that was not written
	// historically (ADR 0087): from then on a historical write is refused.
	Live bool
	// LastAt is the time of the issue's latest history entry.
	LastAt           time.Time
	History          []map[string]any
	Criteria         []*Criterion
	ChecklistVersion int64
	Evidence         []map[string]any
	// Rich is the description document as last written, node for node:
	// Orbit keeps rich text, so the fake must not flatten it either.
	Rich json.RawMessage
}

// Criterion is one acceptance criterion.
type Criterion struct {
	ID, Statement, State string
	Required             bool
}

// Doc is one fake document.
type Doc struct {
	CreatedAt             string
	Live                  bool      // a version was written live: no historical write may follow
	LatestAt              time.Time // the time of the latest version
	ID, Kind, Title, Body string
	Record                map[string]any
	Links                 []map[string]any
	Version               int64
}

// Claim is one fake claim.
type Claim struct {
	ID, IssueID, State string
	Fence              int64
	Holder             string // principal ID; Agent unless a test says otherwise
}

// Agent is the principal the test credential authenticates as.
const Agent = "agent-procoder"

// WithBacklog installs the backlog's routes on s and returns it.
func (s *Server) WithBacklog() *Backlog {
	b := &Backlog{Claims: map[string]*Claim{}, replays: map[string]replay{}}
	s.Handle("GET", "/issues", b.listIssues)
	s.Handle("POST", "/issues", b.idempotent(b.createIssue))
	s.Handle("GET", "/issues/{ref}", b.getIssue)
	s.Handle("PATCH", "/issues/{ref}", b.patchIssue)
	s.Handle("GET", "/issues/{ref}/transitions", b.listTransitions)
	s.Handle("GET", "/issues/{ref}/history", b.listHistory)
	s.Handle("POST", "/issues/{ref}/transitions", b.idempotent(b.transition))
	s.Handle("GET", "/issues/{ref}/acceptance-criteria", b.getChecklist)
	s.Handle("PUT", "/issues/{ref}/acceptance-criteria", b.putChecklist)
	s.Handle("PATCH", "/issues/{ref}/acceptance-criteria/{cid}", b.patchCriterion)
	s.Handle("DELETE", "/evidence-refs/{id}", b.deleteEvidence)
	s.Handle("PATCH", "/documents/{id}", b.patchDocument)
	s.Handle("GET", "/issues/{ref}/evidence-refs", b.listEvidence)
	s.Handle("POST", "/issues/{ref}/evidence-refs", b.idempotent(b.createEvidence))
	s.Handle("POST", "/issues/{ref}/claims", b.idempotent(b.claim))
	s.Handle("GET", "/issues/{ref}/claims", b.listClaims)
	b.Submit = b.idempotent(b.submit)
	s.Handle("POST", "/issues/{ref}/submissions", b.Submit)
	s.Handle("GET", "/issues/{ref}/submissions", b.listSubmissions)
	s.Handle("POST", "/claims/{id}/release", b.release)
	b.reviewRoutes(s)
	s.Handle("GET", "/sprints", b.listSprints)
	s.Handle("GET", "/me", func(w http.ResponseWriter, r *http.Request) {
		Reply(w, 200, map[string]any{"principal": map[string]any{"id": Agent, "kind": "agent", "displayName": "procoder"}})
	})
	s.Handle("POST", "/sprints", b.idempotent(b.createSprint))
	s.Handle("POST", "/sprints/{id}/start", b.idempotent(b.sprintStep("start")))
	s.Handle("POST", "/sprints/{id}/scope", b.idempotent(b.sprintStep("scope")))
	s.Handle("POST", "/sprints/{id}/close", b.idempotent(b.sprintStep("close")))
	s.Handle("GET", "/sprints/{id}", b.getSprint)
	s.Handle("GET", "/sprints/{id}/issues", b.sprintIssues)
	s.Handle("GET", "/milestones", b.listMilestones)
	s.Handle("GET", "/milestones/{id}", b.getMilestone)
	s.Handle("POST", "/milestones/{id}/issues", b.idempotent(b.milestoneIssues))
	s.Handle("GET", "/milestones/{id}/issues", b.listMilestoneIssues)
	s.Handle("POST", "/milestones", b.idempotent(b.createMilestone))
	s.Handle("PATCH", "/milestones/{id}", b.patchMilestone)
	s.Handle("POST", "/documents/markdown:export", b.exportMarkdown)
	s.Handle("POST", "/documents/markdown:import", b.importMarkdown)
	s.Handle("GET", "/documents", b.listDocuments)
	s.Handle("POST", "/documents", b.idempotent(b.createDocument))
	s.Handle("GET", "/documents/{id}", b.getDocument)
	s.Handle("POST", "/documents/{id}/links", b.idempotent(b.linkDocument))
	return b
}

func (b *Backlog) next(prefix string) string {
	b.seq++
	return fmt.Sprintf("%s-%d", prefix, b.seq)
}

// AddIssue puts an issue in the backlog directly, for a test's setup.
func (b *Backlog) AddIssue(typ, summary, parentID string, criteria ...string) *Issue {
	b.mu.Lock()
	defer b.mu.Unlock()
	it := &Issue{ID: b.next("issue"), Type: typ, Summary: summary, ParentID: parentID,
		StatusCategory: "todo", Status: "To do", Version: 1, Description: "a real description", Live: true}
	it.Key = fmt.Sprintf("%s-%d", Project, len(b.Issues)+1)
	for _, c := range criteria {
		it.Criteria = append(it.Criteria, &Criterion{ID: b.next("crit"), Statement: c, State: "open", Required: true})
	}
	b.Issues = append(b.Issues, it)
	return it
}

// Find is the issue with this key or ID, or nil.
func (b *Backlog) Find(ref string) *Issue {
	for _, it := range b.Issues {
		if it.ID == ref || it.Key == ref {
			return it
		}
	}
	return nil
}

// idempotent replays the first response to a repeated Idempotency-Key, as
// Orbit does for 24 hours, refuses a missing key, and refuses a key reused
// for a different request (409 idempotency_conflict).
func (b *Backlog) idempotent(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		key := r.Header.Get("Idempotency-Key")
		if key == "" {
			Problem(w, 400, "idempotency_key_required", "the fake requires Idempotency-Key")
			return
		}
		raw, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(strings.NewReader(string(raw)))
		sum := sha256.Sum256(raw)
		hash := hex.EncodeToString(sum[:])
		id := r.Method + " " + r.URL.Path + "\x00" + key
		b.mu.Lock()
		prev, ok := b.replays[id]
		b.mu.Unlock()
		if ok {
			if prev.hash != hash {
				Problem(w, 409, "idempotency_conflict", "the key was used for a different request")
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Idempotent-Replayed", "true")
			w.WriteHeader(prev.status)
			_, _ = w.Write(prev.body)
			return
		}
		rec := &recorder{ResponseWriter: w}
		h(rec, r)
		if rec.status/100 == 2 {
			b.mu.Lock()
			b.replays[id] = replay{hash: hash, status: rec.status, body: rec.body}
			b.mu.Unlock()
		}
	}
}

type recorder struct {
	http.ResponseWriter
	status int
	body   []byte
}

func (r *recorder) WriteHeader(code int) { r.status = code; r.ResponseWriter.WriteHeader(code) }
func (r *recorder) Write(p []byte) (int, error) {
	if r.status == 0 {
		r.status = 200
	}
	r.body = append(r.body, p...)
	return r.ResponseWriter.Write(p)
}

func decode(r *http.Request, v any) {
	raw, _ := io.ReadAll(r.Body)
	_ = json.Unmarshal(raw, v)
}

func (it *Issue) view() map[string]any {
	v := map[string]any{"id": it.ID, "key": it.Key, "issueTypeId": "type-" + it.Type, "summary": it.Summary,
		"projectId": ProjectID, "statusCategory": it.StatusCategory, "status": nonEmpty(it.Status, it.StatusCategory),
		"labels": it.Labels, "version": it.Version, "descriptionMarkdown": it.Description,
		"createdAt": nonEmpty(it.CreatedAt, "2026-12-03T00:00:00Z"), "resolution": nilIfEmpty(it.Resolution),
		"description": map[string]any{"schema": "orbit.doc/1", "content": []any{map[string]any{"type": "paragraph",
			"content": []any{map[string]any{"type": "text", "text": it.Description}}}}}}
	if len(it.Rich) > 0 {
		v["description"] = it.Rich
	}
	if it.SprintID != "" {
		v["sprintId"] = it.SprintID
	}
	if it.ParentID != "" {
		v["parentId"] = it.ParentID
	} else {
		v["parentId"] = nil
	}
	return v
}

func (b *Backlog) listIssues(w http.ResponseWriter, r *http.Request) {
	b.mu.Lock()
	defer b.mu.Unlock()
	parent := r.URL.Query().Get("parentId")
	items := []any{}
	for _, it := range b.Issues {
		if parent != "" && it.ParentID != parent {
			continue
		}
		items = append(items, it.view())
	}
	Reply(w, 200, map[string]any{"items": items, "nextCursor": ""})
}

func (b *Backlog) createIssue(w http.ResponseWriter, r *http.Request) {
	var in struct {
		IssueTypeId, Summary, DescriptionMarkdown string
		ParentId                                  *string
		Labels                                    []string
		OccurredAt                                *string
	}
	decode(r, &in)
	b.mu.Lock()
	defer b.mu.Unlock()
	if utf8.RuneCountInString(in.Summary) > 500 {
		Problem(w, 422, "validation_failed", "summary: at most 500 characters")
		return
	}
	it := &Issue{ID: b.next("issue"), Type: strings.TrimPrefix(in.IssueTypeId, "type-"), Summary: in.Summary,
		Description: in.DescriptionMarkdown, StatusCategory: "todo", Status: "To do", Version: 1, Labels: in.Labels,
		CreatedAt: b.now().UTC().Format(time.RFC3339)}
	if in.OccurredAt != nil {
		t, ok := b.histTime(w, *in.OccurredAt)
		if !ok {
			return
		}
		it.CreatedAt, it.LastAt = t.Format(time.RFC3339), t
	} else {
		it.Live = true
	}
	it.History = append(it.History, map[string]any{"id": b.next("hist"), "eventType": "created", "occurredAt": it.CreatedAt, "changes": []any{}})
	if in.ParentId != nil {
		it.ParentID = *in.ParentId
	}
	it.Key = fmt.Sprintf("%s-%d", Project, len(b.Issues)+1)
	b.Issues = append(b.Issues, it)
	Reply(w, 201, it.view())
}

func (b *Backlog) getIssue(w http.ResponseWriter, r *http.Request) {
	b.mu.Lock()
	defer b.mu.Unlock()
	it := b.Find(r.PathValue("ref"))
	if it == nil {
		Problem(w, 404, "not_found", "no issue")
		return
	}
	w.Header().Set("ETag", fmt.Sprintf(`"v%d"`, it.Version))
	Reply(w, 200, it.view())
}

func (b *Backlog) patchIssue(w http.ResponseWriter, r *http.Request) {
	var in struct {
		DescriptionMarkdown *string
		Description         json.RawMessage
		Summary             *string
		Labels              []string
	}
	decode(r, &in)
	b.mu.Lock()
	defer b.mu.Unlock()
	it := b.Find(r.PathValue("ref"))
	if it == nil {
		Problem(w, 404, "not_found", "no issue")
		return
	}
	if r.Header.Get("If-Match") != fmt.Sprintf(`"v%d"`, it.Version) {
		Problem(w, 412, "precondition_failed", "stale")
		return
	}
	it.Live = true
	if in.Summary != nil {
		it.Summary = *in.Summary
	}
	if in.Labels != nil {
		it.Labels = in.Labels
	}
	if in.DescriptionMarkdown != nil {
		it.Description = *in.DescriptionMarkdown
	}
	if len(in.Description) > 0 {
		var st statement
		_ = json.Unmarshal(in.Description, &st)
		it.Description, it.Rich = st.text(), in.Description
	}
	it.Version++
	w.Header().Set("ETag", fmt.Sprintf(`"v%d"`, it.Version))
	Reply(w, 200, it.view())
}

func (it *Issue) checklist() map[string]any {
	items := []any{}
	for i, c := range it.Criteria {
		items = append(items, map[string]any{"id": c.ID, "position": i, "required": c.Required, "state": c.State,
			"statement": map[string]any{"schema": "orbit.doc/1", "content": []any{map[string]any{"type": "paragraph",
				"content": []any{map[string]any{"type": "text", "text": c.Statement}}}}},
			"updatedAt": "2026-12-03T00:00:00Z", "updatedBy": "agent"})
	}
	return map[string]any{"checklistVersion": it.ChecklistVersion, "items": items}
}

func (it *Issue) checklistETag() string { return fmt.Sprintf(`"c%d"`, it.ChecklistVersion) }

func (b *Backlog) getChecklist(w http.ResponseWriter, r *http.Request) {
	b.mu.Lock()
	defer b.mu.Unlock()
	it := b.Find(r.PathValue("ref"))
	if it == nil {
		Problem(w, 404, "not_found", "no issue")
		return
	}
	w.Header().Set("ETag", it.checklistETag())
	Reply(w, 200, it.checklist())
}

type statement struct {
	Content []struct {
		Content []struct{ Text string }
	}
}

func (s statement) text() string {
	var lines []string
	for _, p := range s.Content {
		var b strings.Builder
		for _, t := range p.Content {
			b.WriteString(t.Text)
		}
		lines = append(lines, b.String())
	}
	return strings.Join(lines, "\n")
}

func (b *Backlog) putChecklist(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Items []struct {
			Statement statement
			Required  *bool
			State     *string
		}
		OccurredAt *string
	}
	decode(r, &in)
	b.mu.Lock()
	defer b.mu.Unlock()
	it := b.Find(r.PathValue("ref"))
	if it == nil {
		Problem(w, 404, "not_found", "no issue")
		return
	}
	if r.Header.Get("If-Match") != it.checklistETag() {
		Problem(w, 412, "precondition_failed", "stale checklist")
		return
	}
	if len(in.Items) > 50 {
		Problem(w, 422, "validation_failed", "at most 50 criteria")
		return
	}
	if !b.histCheck(w, it, in.OccurredAt) {
		return
	}
	it.Criteria = nil
	for _, c := range in.Items {
		state := "open"
		if c.State != nil {
			state = *c.State
		}
		it.Criteria = append(it.Criteria, &Criterion{ID: b.next("crit"), Statement: c.Statement.text(),
			State: state, Required: c.Required == nil || *c.Required})
	}
	it.ChecklistVersion++
	w.Header().Set("ETag", it.checklistETag())
	Reply(w, 200, it.checklist())
}

func (b *Backlog) patchCriterion(w http.ResponseWriter, r *http.Request) {
	var in struct {
		State      *string
		OccurredAt *string
	}
	decode(r, &in)
	b.mu.Lock()
	defer b.mu.Unlock()
	it := b.Find(r.PathValue("ref"))
	if it == nil {
		Problem(w, 404, "not_found", "no issue")
		return
	}
	if r.Header.Get("If-Match") != it.checklistETag() {
		Problem(w, 412, "precondition_failed", "stale checklist")
		return
	}
	if in.State != nil && *in.State != "open" && *in.State != "met" && *in.State != "not_applicable" {
		Problem(w, 422, "validation_failed", "state is open, met or not_applicable")
		return
	}
	for _, c := range it.Criteria {
		if c.ID == r.PathValue("cid") {
			if !b.histCheck(w, it, in.OccurredAt) {
				return
			}
			if in.State != nil {
				c.State = *in.State
			}
			it.ChecklistVersion++
			w.Header().Set("ETag", it.checklistETag())
			Reply(w, 200, it.checklist())
			return
		}
	}
	Problem(w, 422, "criterion_not_found", "no such criterion")
}

func (b *Backlog) listEvidence(w http.ResponseWriter, r *http.Request) {
	b.mu.Lock()
	defer b.mu.Unlock()
	it := b.Find(r.PathValue("ref"))
	if it == nil {
		Problem(w, 404, "not_found", "no issue")
		return
	}
	items := []any{}
	for _, e := range it.Evidence {
		items = append(items, e)
	}
	Reply(w, 200, map[string]any{"items": items, "nextCursor": ""})
}

func (b *Backlog) createEvidence(w http.ResponseWriter, r *http.Request) {
	var in map[string]any
	decode(r, &in)
	b.mu.Lock()
	defer b.mu.Unlock()
	it := b.Find(r.PathValue("ref"))
	if it == nil {
		Problem(w, 404, "not_found", "no issue")
		return
	}
	// Orbit's limits (API 0.2.0): a 1–200 character source, and a text body
	// of at most 8192 bytes that only a note may carry.
	src, _ := in["source"].(string)
	text, hasText := in["text"].(string)
	switch {
	case src == "" || utf8.RuneCountInString(src) > 200:
		Problem(w, 422, "validation_failed", "source must be 1-200 characters")
		return
	case hasText && in["kind"] != "note":
		Problem(w, 422, "validation_failed", "only a note carries text")
		return
	case len(text) > 8192:
		Problem(w, 422, "validation_failed", "text over 8192 bytes")
		return
	}
	at, _ := in["occurredAt"].(string)
	var atp *string
	if at != "" {
		atp = &at
	}
	if !b.histCheck(w, it, atp) {
		return
	}
	in["id"] = b.next("ev")
	in["issueId"] = it.ID
	in["recordedAt"] = nonEmpty(at, "2026-12-03T00:00:00Z")
	in["verification"] = "unverified"
	it.Evidence = append(it.Evidence, in)
	Reply(w, 201, in)
}

func (b *Backlog) claim(w http.ResponseWriter, r *http.Request) {
	b.mu.Lock()
	defer b.mu.Unlock()
	it := b.Find(r.PathValue("ref"))
	if it == nil {
		Problem(w, 404, "not_found", "no issue")
		return
	}
	for _, c := range b.Claims {
		if c.IssueID == it.ID && c.State == "active" {
			Problem(w, 409, "issue_already_claimed", "the issue has a live claim")
			return
		}
	}
	c := &Claim{ID: b.next("claim"), IssueID: it.ID, State: "active", Fence: 7, Holder: Agent}
	b.Claims[c.ID] = c
	Reply(w, 201, map[string]any{"id": c.ID, "issueId": it.ID, "fence": c.Fence, "state": c.State,
		"leaseExpiresAt": "2026-12-03T00:05:00Z"})
}

func (b *Backlog) submit(w http.ResponseWriter, r *http.Request) {
	var in map[string]any
	decode(r, &in)
	b.mu.Lock()
	defer b.mu.Unlock()
	it := b.Find(r.PathValue("ref"))
	if it == nil {
		Problem(w, 404, "not_found", "no issue")
		return
	}
	id, _ := in["claimId"].(string)
	if b.Claims[id] != nil {
		b.Claims[id].State = "submitted"
	}
	in["reviewId"] = b.openReview(it.ID, id).ID
	in["id"] = b.next("sub")
	in["issueId"] = it.ID
	in["state"] = "pending"
	b.Submissions = append(b.Submissions, in)
	Reply(w, 201, in)
}

func (b *Backlog) listSubmissions(w http.ResponseWriter, r *http.Request) {
	b.mu.Lock()
	defer b.mu.Unlock()
	it := b.Find(r.PathValue("ref"))
	items := []any{}
	for _, sub := range b.Submissions {
		if it != nil && sub["issueId"] == it.ID {
			items = append(items, sub)
		}
	}
	Reply(w, 200, map[string]any{"items": items, "nextCursor": ""})
}

func (b *Backlog) release(w http.ResponseWriter, r *http.Request) {
	b.mu.Lock()
	defer b.mu.Unlock()
	c := b.Claims[r.PathValue("id")]
	if c == nil || c.State != "active" {
		Problem(w, 409, "claim_not_current", "not active")
		return
	}
	c.State = "released"
	Reply(w, 200, map[string]any{"id": c.ID, "state": c.State, "fence": c.Fence, "issueId": c.IssueID})
}

// listMilestones pages as Orbit does, 50 to a page by default, so a reader
// that takes only the first page is caught.
func (b *Backlog) listMilestones(w http.ResponseWriter, r *http.Request) {
	b.mu.Lock()
	defer b.mu.Unlock()
	from, _ := strconv.Atoi(r.URL.Query().Get("cursor"))
	to := min(from+50, len(b.Milestones))
	items := []any{}
	for _, m := range b.Milestones[from:to] {
		items = append(items, m)
	}
	next := ""
	if to < len(b.Milestones) {
		next = strconv.Itoa(to)
	}
	Reply(w, 200, map[string]any{"items": items, "nextCursor": next})
}

func (b *Backlog) createMilestone(w http.ResponseWriter, r *http.Request) {
	var in map[string]any
	decode(r, &in)
	b.mu.Lock()
	defer b.mu.Unlock()
	// API 0.6.0: the target date is optional (Orbit #511); a name is 1-120
	// characters and an outcome at most 4000.
	if n := utf8.RuneCountInString(fmt.Sprint(in["name"])); n < 1 || n > 120 {
		Problem(w, 422, "validation_failed", "name: 1 to 120 characters")
		return
	}
	if o, _ := in["outcome"].(string); utf8.RuneCountInString(o) > 4000 {
		Problem(w, 422, "validation_failed", "outcome: at most 4000 characters")
		return
	}
	in["id"] = b.next("ms")
	in["state"] = "open"
	in["version"] = 1
	in["issueCount"] = 0
	in["outcome"], _ = in["outcome"].(string)
	b.Milestones = append(b.Milestones, in)
	Reply(w, 201, in)
}

// AddDocument puts a document in the backlog directly, for a test's setup.
func (b *Backlog) AddDocument(kind, title, body string, record map[string]any) *Doc {
	b.mu.Lock()
	defer b.mu.Unlock()
	d := &Doc{ID: b.next("doc"), Kind: kind, Title: title, Body: body, Record: record, Version: 1, Live: true}
	b.Documents = append(b.Documents, d)
	return d
}

func (d *Doc) view() map[string]any {
	v := map[string]any{"id": d.ID, "kind": d.Kind, "title": d.Title, "bodyMarkdown": d.Body,
		"createdAt": nonEmpty(d.CreatedAt, "2026-12-03T00:00:00Z"),
		"projectId": ProjectID, "version": d.Version, "links": d.Links, "record": d.Record}
	if d.Record == nil {
		v["record"] = nil
	}
	return v
}

func (b *Backlog) findDoc(ref string) *Doc {
	for _, d := range b.Documents {
		if d.ID == ref {
			return d
		}
		if d.Record != nil && d.Record["key"] == ref {
			return d
		}
	}
	return nil
}

func (b *Backlog) listDocuments(w http.ResponseWriter, r *http.Request) {
	b.mu.Lock()
	defer b.mu.Unlock()
	kind := r.URL.Query().Get("kind")
	items := []any{}
	for _, d := range b.Documents {
		if kind != "" && d.Kind != kind {
			continue
		}
		v := d.view()
		delete(v, "bodyMarkdown")
		items = append(items, v)
	}
	Reply(w, 200, map[string]any{"items": items, "nextCursor": ""})
}

func (b *Backlog) createDocument(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Kind, Title       string
		BodyMarkdown      *string
		Record            map[string]any
		OccurredAt, Actor *string
	}
	decode(r, &in)
	b.mu.Lock()
	defer b.mu.Unlock()
	if n := utf8.RuneCountInString(in.Title); n < 1 || n > 200 {
		Problem(w, 422, "validation_failed", "title: 1 to 200 characters")
		return
	}
	d := &Doc{ID: b.next("doc"), Kind: in.Kind, Title: in.Title, Version: 1, CreatedAt: b.now().UTC().Format(time.RFC3339)}
	var at time.Time
	historical := in.OccurredAt != nil
	switch {
	case historical:
		t, ok := b.histTime(w, *in.OccurredAt)
		if !ok {
			return
		}
		at = t
		d.CreatedAt, d.LatestAt = t.Format(time.RFC3339), t
	case in.Actor != nil:
		Problem(w, 422, "validation_failed", "actor needs occurredAt")
		return
	default:
		d.Live, d.LatestAt = true, b.now().UTC()
	}
	if in.BodyMarkdown != nil {
		d.Body = b.respell(*in.BodyMarkdown)
	}
	if in.Kind == "decision" {
		if !b.decisionRecord(w, d, in.Record, historical, at) {
			return
		}
	}
	b.Documents = append(b.Documents, d)
	Reply(w, 201, d.view())
}

// decisionRecord applies ADR 0091 to a decision record being created: the
// statuses a historical write may state, decidedAt, and a successor that
// supersedes an older record.
func (b *Backlog) decisionRecord(w http.ResponseWriter, d *Doc, rec map[string]any, historical bool, at time.Time) bool {
	n := 0
	for _, o := range b.Documents {
		if o.Kind == "decision" {
			n++
		}
	}
	if rec == nil {
		rec = map[string]any{}
	}
	status, _ := rec["status"].(string)
	if status == "" {
		status = "proposed"
	}
	switch {
	case status == "superseded":
		Problem(w, 422, "validation_failed", "a record is never created superseded: create the record that supersedes it")
		return false
	case status != "proposed" && status != "accepted" && status != "rejected" && status != "deprecated":
		Problem(w, 422, "validation_failed", "status: not a decision status")
		return false
	case status != "proposed" && !historical:
		// A live accept needs a person with plans.publish; an agent holds neither.
		Problem(w, 403, "forbidden", "deciding a record needs a person with plans.publish, or a historical write")
		return false
	}
	decided, hasDecided := rec["decidedAt"].(string)
	if hasDecided {
		if status == "proposed" {
			Problem(w, 422, "validation_failed", "decidedAt is not allowed on a proposed record")
			return false
		}
		t, ok := b.histTime(w, decided)
		if !ok {
			return false
		}
		if t.Before(at) {
			Problem(w, 422, "validation_failed", "decidedAt is before occurredAt")
			return false
		}
		at = t
	}
	if status != "proposed" {
		if !hasDecided {
			rec["decidedAt"] = at.Format(time.RFC3339)
		}
		rec["decidedAt"] = at.Format(time.RFC3339)
	}
	rec["status"] = status
	rec["number"] = n + 1
	rec["key"] = fmt.Sprintf("%s-ADR-%d", Project, n+1)
	d.Record = rec
	if sup, ok := rec["supersedes"].(string); ok {
		old := b.findDoc(sup)
		if old == nil || old.Kind != "decision" {
			Problem(w, 422, "document_invalid", "supersedes names no record")
			return false
		}
		// Orbit: a record supersedes only an accepted or deprecated one
		// (documents.ErrStatusInvalid, 409 decision_status_invalid).
		if st, _ := old.Record["status"].(string); st != "accepted" && st != "deprecated" {
			Problem(w, 409, "decision_status_invalid", "A record moves from proposed to accepted or rejected, from accepted to deprecated or superseded, and from deprecated to superseded. Superseding needs the record that supersedes it.")
			return false
		}
		if status == "accepted" && historical {
			// The older record gets a new version at the successor's decision
			// time, historically: refused when it was ever written live, and
			// when that time is before its latest version.
			if old.Live {
				Problem(w, 409, "live_history_exists", "the superseded record has a version that was not written historically")
				return false
			}
			if at.Before(old.LatestAt) {
				Problem(w, 422, "validation_failed", "before_previous: the successor is decided before the record it supersedes last changed")
				return false
			}
			old.Record["status"] = "superseded"
			old.LatestAt = at
			old.Version++
		}
		rec["supersedes"] = map[string]any{"id": old.ID, "key": old.Record["key"], "status": old.Record["status"]}
	}
	return true
}

func (b *Backlog) getDocument(w http.ResponseWriter, r *http.Request) {
	b.mu.Lock()
	defer b.mu.Unlock()
	d := b.findDoc(r.PathValue("id"))
	if d == nil {
		Problem(w, 404, "not_found", "no document")
		return
	}
	w.Header().Set("ETag", fmt.Sprintf(`"d%d"`, d.Version))
	Reply(w, 200, d.view())
}

func (b *Backlog) linkDocument(w http.ResponseWriter, r *http.Request) {
	var in struct{ Add []map[string]any }
	decode(r, &in)
	b.mu.Lock()
	defer b.mu.Unlock()
	d := b.findDoc(r.PathValue("id"))
	if d == nil {
		Problem(w, 404, "not_found", "no document")
		return
	}
	d.Links = append(d.Links, in.Add...)
	Reply(w, 200, d.view())
}

// Sprint is one fake sprint.
type Sprint struct {
	ID, Name, Goal, State, Retrospective string
	Version                              int64
	Members                              []string // issue IDs in scope, ever
	// LateAdds is the members added while the sprint was active: Orbit's
	// late_add, which its report counts as added after start rather than
	// committed at start (internal/sprints/service.go, addedLate).
	LateAdds []string
	// Removed is the members that left at the close, unfinished.
	Removed []string
	// CreatedAt, StartedAt and ClosedAt are the sprint's own times;
	// StartDate and EndDate its planned dates. Live is true once a write
	// that was not historical started it (a historical close is then 409).
	CreatedAt, StartedAt, ClosedAt, StartDate, EndDate string
	Live                                               bool
}

// AddSprint puts a sprint on the board directly, for a test's setup.
func (b *Backlog) AddSprint(name, state string, members ...*Issue) *Sprint {
	b.mu.Lock()
	defer b.mu.Unlock()
	sp := &Sprint{ID: b.next("sprint"), Name: name, Goal: "goal of " + name, State: state, Version: 1, Live: true}
	for _, m := range members {
		sp.Members = append(sp.Members, m.ID)
	}
	b.Sprints = append(b.Sprints, sp)
	return sp
}

func (sp *Sprint) view() map[string]any {
	v := map[string]any{"id": sp.ID, "name": sp.Name, "goal": sp.Goal, "state": sp.State, "boardId": Board,
		"projectId": ProjectID, "version": sp.Version, "retrospective": nil,
		"createdAt": nonEmpty(sp.CreatedAt, "2026-12-03T00:00:00Z"), "startedAt": nilIfEmpty(sp.StartedAt),
		"closedAt": nilIfEmpty(sp.ClosedAt), "startDate": nilIfEmpty(sp.StartDate), "endDate": nilIfEmpty(sp.EndDate)}
	if sp.Retrospective != "" {
		v["retrospective"] = map[string]any{"schema": "orbit.doc/1", "content": []any{map[string]any{"type": "paragraph",
			"content": []any{map[string]any{"type": "text", "text": sp.Retrospective}}}}}
	}
	return v
}

func (b *Backlog) findSprint(id string) *Sprint {
	for _, sp := range b.Sprints {
		if sp.ID == id {
			return sp
		}
	}
	return nil
}

func (b *Backlog) listSprints(w http.ResponseWriter, r *http.Request) {
	b.mu.Lock()
	defer b.mu.Unlock()
	state := r.URL.Query().Get("state")
	items := []any{}
	for _, sp := range b.Sprints {
		if state != "" && sp.State != state {
			continue
		}
		items = append(items, sp.view())
	}
	Reply(w, 200, map[string]any{"items": items, "nextCursor": ""})
}

func (b *Backlog) getSprint(w http.ResponseWriter, r *http.Request) {
	b.mu.Lock()
	defer b.mu.Unlock()
	sp := b.findSprint(r.PathValue("id"))
	if sp == nil {
		Problem(w, 404, "not_found", "no sprint")
		return
	}
	w.Header().Set("ETag", fmt.Sprintf(`"s%d"`, sp.Version))
	Reply(w, 200, sp.view())
}

func (b *Backlog) sprintIssues(w http.ResponseWriter, r *http.Request) {
	b.mu.Lock()
	defer b.mu.Unlock()
	sp := b.findSprint(r.PathValue("id"))
	if sp == nil {
		Problem(w, 404, "not_found", "no sprint")
		return
	}
	items := []any{}
	for _, id := range sp.Members {
		if it := b.Find(id); it != nil {
			m := map[string]any{"issueId": it.ID, "issueKey": it.Key,
				"statusCategory": it.StatusCategory, "addedAt": "2026-12-03T00:00:00Z", "addedReason": "planned",
				"removedAt": nil, "removedReason": nil}
			for _, rid := range sp.Removed {
				if rid == id {
					m["removedAt"], m["removedReason"] = sp.ClosedAt, "carried"
				}
			}
			items = append(items, m)
		}
	}
	Reply(w, 200, map[string]any{"items": items, "nextCursor": ""})
}

func (b *Backlog) listClaims(w http.ResponseWriter, r *http.Request) {
	b.mu.Lock()
	defer b.mu.Unlock()
	it := b.Find(r.PathValue("ref"))
	items := []any{}
	for _, c := range b.Claims {
		if it != nil && c.IssueID == it.ID {
			items = append(items, map[string]any{"id": c.ID, "issueId": c.IssueID, "fence": c.Fence, "state": c.State,
				"holder": map[string]any{"id": c.Holder, "kind": "agent", "displayName": c.Holder}})
		}
	}
	Reply(w, 200, map[string]any{"items": items, "nextCursor": ""})
}

func (b *Backlog) createSprint(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name, Goal, BoardId string
		OccurredAt          *string
	}
	decode(r, &in)
	b.mu.Lock()
	defer b.mu.Unlock()
	if n := utf8.RuneCountInString(in.Name); n < 1 || n > 120 {
		Problem(w, 422, "validation_failed", "name: 1 to 120 characters")
		return
	}
	if utf8.RuneCountInString(in.Goal) > 2000 {
		Problem(w, 422, "validation_failed", "goal: at most 2000 characters")
		return
	}
	sp := &Sprint{ID: b.next("sprint"), Name: in.Name, Goal: in.Goal, State: "future", Version: 1,
		CreatedAt: b.now().UTC().Format(time.RFC3339)}
	if in.OccurredAt != nil {
		t, ok := b.histTime(w, *in.OccurredAt)
		if !ok {
			return
		}
		sp.CreatedAt = t.Format(time.RFC3339)
	}
	b.Sprints = append(b.Sprints, sp)
	Reply(w, 201, sp.view())
}

// sprintStep is start, scope or close, each behind the sprint's ETag.
func (b *Backlog) sprintStep(step string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Add, Remove           []string
			Move                  bool
			ExpectedUnfinished    []string
			Destination           map[string]any
			StartDate, EndDate    string
			StartedAt, ClosedAt   *string
			RetrospectiveMarkdown *string
		}
		decode(r, &in)
		b.mu.Lock()
		defer b.mu.Unlock()
		sp := b.findSprint(r.PathValue("id"))
		if sp == nil {
			Problem(w, 404, "not_found", "no sprint")
			return
		}
		if r.Header.Get("If-Match") != fmt.Sprintf(`"s%d"`, sp.Version) {
			Problem(w, 412, "precondition_failed", "stale sprint")
			return
		}
		switch step {
		case "start":
			if in.EndDate == "" || in.StartDate == "" {
				Problem(w, 422, "validation_failed", "startDate and endDate are required")
				return
			}
			// Orbit's rule (internal/sprints.MaxDays): at most 56 days, both
			// dates inclusive, so the end is at most 55 days after the start.
			s, e1 := time.Parse(time.DateOnly, in.StartDate)
			e, e2 := time.Parse(time.DateOnly, in.EndDate)
			if e1 != nil || e2 != nil || e.Before(s) || e.Sub(s) >= 56*24*time.Hour {
				Problem(w, 422, "sprint_dates_invalid", "A sprint ends on or after its start and lasts at most 56 days.")
				return
			}
			if sp.State != "future" {
				Problem(w, 409, "sprint_state_invalid", "the sprint is not future")
				return
			}
			sp.StartDate, sp.EndDate = in.StartDate, in.EndDate
			sp.StartedAt = b.now().UTC().Format(time.RFC3339)
			if in.StartedAt != nil {
				t, ok := b.histTime(w, *in.StartedAt)
				if !ok {
					return
				}
				if c, _ := time.Parse(time.RFC3339, sp.CreatedAt); t.Before(c) {
					Problem(w, 422, "validation_failed", "before_previous: startedAt is before the sprint was created")
					return
				}
				sp.StartedAt = t.Format(time.RFC3339)
			} else {
				sp.Live = true
			}
			sp.State = "active"
		case "scope":
			if sp.State == "closed" {
				Problem(w, 409, "sprint_state_invalid", "a closed sprint takes no scope change")
				return
			}
			if len(in.Add)+len(in.Remove) > 200 {
				Problem(w, 422, "validation_failed", "at most 200 issues per request")
				return
			}
			for _, id := range in.Add {
				if b.Find(id) == nil {
					Problem(w, 404, "not_found", "no issue "+id)
					return
				}
			}
			for _, id := range in.Add {
				it := b.Find(id)
				if it.OffBoard {
					Problem(w, 409, "not_on_board", "the issue is not on the sprint's board")
					return
				}
				if other := b.findSprint(it.SprintID); other != nil && other.ID != sp.ID && other.State != "closed" && !in.Move {
					Problem(w, 409, "issue_in_other_sprint", "the issue is in another open sprint")
					return
				}
			}
			for _, id := range in.Add {
				have := false
				for _, m := range sp.Members {
					have = have || m == id
				}
				if have {
					continue
				}
				if len(sp.Members) >= 500 {
					Problem(w, 422, "sprint_too_large", "at most 500 issues")
					return
				}
				sp.Members = append(sp.Members, id)
				if sp.State == "active" {
					sp.LateAdds = append(sp.LateAdds, id)
				}
				b.Find(id).SprintID = sp.ID
			}
			for _, id := range in.Remove {
				for i, m := range sp.Members {
					if m == id {
						sp.Members = append(sp.Members[:i], sp.Members[i+1:]...)
						break
					}
				}
				if it := b.Find(id); it != nil {
					it.SprintID = ""
				}
			}
		case "close":
			if in.Destination == nil || in.ExpectedUnfinished == nil {
				Problem(w, 422, "validation_failed", "destination and expectedUnfinished are required")
				return
			}
			var unfinished []string
			for _, id := range sp.Members {
				// Orbit's close sorts members into completed (done), cancelled and
				// unfinished (everything else); only the last is expected, and
				// only it leaves for the destination — the first two stay as
				// they finished (internal/sprints/close.go).
				if it := b.Find(id); it != nil && it.StatusCategory != "done" && it.StatusCategory != "cancelled" {
					unfinished = append(unfinished, id)
				}
			}
			if len(unfinished) != len(in.ExpectedUnfinished) {
				Problem(w, 409, "sprint_scope_changed", "the unfinished set changed")
				return
			}
			sp.ClosedAt = b.now().UTC().Format(time.RFC3339)
			if in.ClosedAt != nil {
				t, ok := b.histTime(w, *in.ClosedAt)
				if !ok {
					return
				}
				if sp.Live {
					Problem(w, 409, "live_history_exists", "the sprint was started live")
					return
				}
				if st, _ := time.Parse(time.RFC3339, sp.StartedAt); t.Before(st) {
					Problem(w, 422, "validation_failed", "before_previous: closedAt is before the sprint started")
					return
				}
				sp.ClosedAt = t.Format(time.RFC3339)
			}
			if in.RetrospectiveMarkdown != nil {
				sp.Retrospective = *in.RetrospectiveMarkdown
			}
			sp.Removed = unfinished
			for _, id := range unfinished {
				b.Find(id).SprintID = ""
			}
			sp.State = "closed"
		}
		sp.Version++
		Reply(w, 200, sp.view())
	}
}

// CloseSprintHandler is Orbit's close route, for a test that replaced it
// and wants it back.
func (b *Backlog) CloseSprintHandler() http.HandlerFunc { return b.idempotent(b.sprintStep("close")) }

func (b *Backlog) findMilestone(id string) map[string]any {
	for _, m := range b.Milestones {
		if m["id"] == id {
			return m
		}
	}
	return nil
}

func (b *Backlog) getMilestone(w http.ResponseWriter, r *http.Request) {
	b.mu.Lock()
	defer b.mu.Unlock()
	m := b.findMilestone(r.PathValue("id"))
	if m == nil {
		Problem(w, 404, "not_found", "no milestone")
		return
	}
	w.Header().Set("ETag", milestoneETag(m))
	Reply(w, 200, m)
}

// MilestoneIssues is what each milestone was given, by milestone ID, for a
// test to read without going through the API.
func (b *Backlog) MilestoneIssues(id string) []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	if m := b.findMilestone(id); m != nil {
		ids, _ := m["issues"].([]string)
		return ids
	}
	return nil
}

// listMilestoneIssues is listMilestoneIssues (API 0.7.0, Orbit #516): the
// milestone's issues as summaries, paged 50 at a time as Orbit pages, so a
// reader that takes only the first page is caught. An issue no longer in
// the backlog is left out, as Orbit leaves out a deleted one.
func (b *Backlog) listMilestoneIssues(w http.ResponseWriter, r *http.Request) {
	b.mu.Lock()
	defer b.mu.Unlock()
	m := b.findMilestone(r.PathValue("id"))
	if m == nil {
		Problem(w, 404, "not_found", "no milestone")
		return
	}
	ids, _ := m["issues"].([]string)
	from, _ := strconv.Atoi(r.URL.Query().Get("cursor"))
	from = min(from, len(ids))
	to := min(from+50, len(ids))
	items := []any{}
	for _, id := range ids[from:to] {
		if it := b.Find(id); it != nil {
			items = append(items, map[string]any{"id": it.ID, "key": it.Key, "status": it.Status,
				"statusCategory": it.StatusCategory, "summary": it.Summary})
		}
	}
	next := ""
	if to < len(ids) {
		next = strconv.Itoa(to)
	}
	Reply(w, 200, map[string]any{"items": items, "nextCursor": next})
}

func (b *Backlog) milestoneIssues(w http.ResponseWriter, r *http.Request) {
	var in struct{ Add []string }
	decode(r, &in)
	b.mu.Lock()
	defer b.mu.Unlock()
	m := b.findMilestone(r.PathValue("id"))
	if m == nil {
		Problem(w, 404, "not_found", "no milestone")
		return
	}
	if r.Header.Get("If-Match") != milestoneETag(m) {
		Problem(w, 412, "precondition_failed", "stale milestone")
		return
	}
	ids, _ := m["issues"].([]string)
	m["issues"] = append(ids, in.Add...)
	m["issueCount"] = len(m["issues"].([]string))
	m["version"] = milestoneVersion(m) + 1
	Reply(w, 200, m)
}

// PatchCriterionHandler is Orbit's criterion update, for a test that
// replaced it and wants it back.
func (b *Backlog) PatchCriterionHandler() http.HandlerFunc { return b.patchCriterion }

// ScopeHandler is Orbit's sprint scope change, for a test that replaced it
// and wants it back.
func (b *Backlog) ScopeHandler() http.HandlerFunc { return b.idempotent(b.sprintStep("scope")) }

func nonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func nilIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// histCheck applies ADR 0087 to one write on an issue. at is the request's
// occurredAt (nil for a live write). It answers the refusal itself and
// returns false, or returns true having recorded the history entry.
func (b *Backlog) histCheck(w http.ResponseWriter, it *Issue, at *string) bool {
	if at == nil {
		it.Live = true
		it.History = append(it.History, map[string]any{"id": b.next("hist"), "eventType": "write", "occurredAt": b.now().UTC().Format(time.RFC3339), "changes": []any{}})
		return true
	}
	t, ok := b.histTime(w, *at)
	if !ok {
		return false
	}
	if it.Live {
		Problem(w, 409, "live_history_exists", "the issue has history that was not written historically")
		return false
	}
	if t.Before(it.LastAt) {
		Problem(w, 422, "validation_failed", "before_previous: the time is before the issue's latest history")
		return false
	}
	it.LastAt = t
	it.History = append(it.History, map[string]any{"id": b.next("hist"), "eventType": "write", "occurredAt": t.Format(time.RFC3339), "changes": []any{},
		"importedFrom": map[string]any{"source": "api_history"}})
	return true
}

// histTime is the grant and time rules of a historical write.
func (b *Backlog) histTime(w http.ResponseWriter, at string) (time.Time, bool) {
	if b.NoHistory {
		Problem(w, 403, "forbidden", "history.write is required for a historical write")
		return time.Time{}, false
	}
	t, err := time.Parse(time.RFC3339, at)
	if err != nil {
		Problem(w, 422, "validation_failed", "occurredAt is not an RFC 3339 time")
		return time.Time{}, false
	}
	if t.After(b.now()) {
		Problem(w, 422, "validation_failed", "in_future: the time is in the future")
		return time.Time{}, false
	}
	return t.UTC(), true
}

// transitions are the workflow: To do and In progress both go to Done or to
// Cancelled, Done and Cancelled go back to To do — unless StrictWorkflow
// takes the shortcut away. Cancel asks for a resolution and has no default,
// as a workflow's drop does.
func (b *Backlog) transitionsFrom(it *Issue) []map[string]any {
	done := map[string]any{"id": "tr-done", "key": "done", "name": "Done", "toStatus": "Done", "toStatusCategory": "done",
		"requiresResolution": true, "defaultResolution": "done", "clearsResolution": false}
	start := map[string]any{"id": "tr-start", "key": "start", "name": "Start", "toStatus": "In progress", "toStatusCategory": "in_progress",
		"requiresResolution": false, "defaultResolution": nil, "clearsResolution": false}
	cancel := map[string]any{"id": "tr-cancel", "key": "cancel", "name": "Cancel", "toStatus": "Cancelled", "toStatusCategory": "cancelled",
		"requiresResolution": true, "defaultResolution": nil, "clearsResolution": false}
	reopen := map[string]any{"id": "tr-reopen", "key": "reopen", "name": "Reopen", "toStatus": "To do", "toStatusCategory": "todo",
		"requiresResolution": false, "defaultResolution": nil, "clearsResolution": true}
	switch it.StatusCategory {
	case "todo":
		if b.StrictWorkflow {
			// the drop is offered first: a migration heading for done must
			// not take it as its step
			return []map[string]any{cancel, start}
		}
		return []map[string]any{start, done, cancel}
	case "in_progress":
		return []map[string]any{done, cancel}
	}
	return []map[string]any{reopen}
}

func (b *Backlog) listTransitions(w http.ResponseWriter, r *http.Request) {
	b.mu.Lock()
	defer b.mu.Unlock()
	it := b.Find(r.PathValue("ref"))
	if it == nil {
		Problem(w, 404, "not_found", "no issue")
		return
	}
	items := []any{}
	for _, t := range b.transitionsFrom(it) {
		items = append(items, t)
	}
	Reply(w, 200, map[string]any{"items": items, "nextCursor": ""})
}

func (b *Backlog) transition(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Transition, Resolution string
		OccurredAt             *string
	}
	decode(r, &in)
	b.mu.Lock()
	defer b.mu.Unlock()
	it := b.Find(r.PathValue("ref"))
	if it == nil {
		Problem(w, 404, "not_found", "no issue")
		return
	}
	if r.Header.Get("If-Match") != fmt.Sprintf(`"v%d"`, it.Version) {
		Problem(w, 412, "precondition_failed", "stale")
		return
	}
	var pick map[string]any
	for _, t := range b.transitionsFrom(it) {
		if t["key"] == in.Transition {
			pick = t
		}
	}
	if pick == nil {
		Problem(w, 409, "transition_not_allowed", "no such transition from "+it.Status)
		return
	}
	if pick["toStatusCategory"] == "done" && b.awaitsReview(it.ID) {
		Problem(w, 409, "completion_requires_review", "the agent's work awaits its review")
		return
	}
	if pick["toStatusCategory"] == "done" {
		// Orbit completes nothing with a required criterion still open: the
		// require_checklist rule (internal/agents/completion.go) wants every
		// required criterion met or not_applicable on a transition into a done
		// category, and answers 409 checklist_incomplete otherwise. Cancelled
		// is not a done category, so the rule does not apply to it.
		for _, c := range it.Criteria {
			if c.Required && c.State == "open" {
				Problem(w, 409, "checklist_incomplete", "a required acceptance criterion is still open")
				return
			}
		}
	}
	if pick["requiresResolution"] == true && in.Resolution == "" {
		Problem(w, 422, "resolution_required", "the transition needs a resolution")
		return
	}
	if !b.histCheck(w, it, in.OccurredAt) {
		return
	}
	it.StatusCategory, it.Status = pick["toStatusCategory"].(string), pick["toStatus"].(string)
	it.Resolution = in.Resolution
	it.Version++
	w.Header().Set("ETag", fmt.Sprintf(`"v%d"`, it.Version))
	Reply(w, 200, it.view())
}

func (b *Backlog) patchMilestone(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name, Outcome, State *string
		OccurredAt           *string
	}
	decode(r, &in)
	b.mu.Lock()
	defer b.mu.Unlock()
	m := b.findMilestone(r.PathValue("id"))
	if m == nil {
		Problem(w, 404, "not_found", "no milestone")
		return
	}
	if r.Header.Get("If-Match") != milestoneETag(m) {
		Problem(w, 412, "precondition_failed", "stale milestone")
		return
	}
	if in.OccurredAt != nil {
		if _, ok := b.histTime(w, *in.OccurredAt); !ok {
			return
		}
		m["occurredAt"] = *in.OccurredAt
	}
	if in.State != nil {
		m["state"] = *in.State
	}
	if in.Outcome != nil {
		m["outcome"] = *in.Outcome
	}
	if in.Name != nil {
		m["name"] = *in.Name
	}
	m["version"] = milestoneVersion(m) + 1
	w.Header().Set("ETag", milestoneETag(m))
	Reply(w, 200, m)
}

func milestoneVersion(m map[string]any) int {
	v, _ := m["version"].(int)
	if v == 0 {
		return 1
	}
	return v
}

func milestoneETag(m map[string]any) string { return fmt.Sprintf(`"m%d"`, milestoneVersion(m)) }

// ExportMarkdown is documents/markdown:export: the text of a rich document,
// one line per block.
func (b *Backlog) exportMarkdown(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Document struct {
			Content []struct {
				Content []struct{ Text string }
			}
		}
	}
	decode(r, &in)
	var lines []string
	for _, p := range in.Document.Content {
		var sb strings.Builder
		for _, t := range p.Content {
			sb.WriteString(t.Text)
		}
		lines = append(lines, sb.String())
	}
	Reply(w, 200, map[string]any{"markdown": b.respell(strings.Join(lines, "\n"))})
}

// importMarkdown is the document a Markdown text becomes: one paragraph
// holding it, which exportMarkdown spells back through Respell.
func (b *Backlog) importMarkdown(w http.ResponseWriter, r *http.Request) {
	var in struct{ Markdown string }
	decode(r, &in)
	Reply(w, 200, map[string]any{"document": map[string]any{"schema": "orbit.doc/1", "content": []any{
		map[string]any{"type": "paragraph", "content": []any{map[string]any{"type": "text", "text": in.Markdown}}}}}})
}

// respell is md as Orbit would store it.
func (b *Backlog) respell(md string) string {
	if b.Respell == nil {
		return md
	}
	return b.Respell(md)
}

func (b *Backlog) listHistory(w http.ResponseWriter, r *http.Request) {
	b.mu.Lock()
	defer b.mu.Unlock()
	it := b.Find(r.PathValue("ref"))
	if it == nil {
		Problem(w, 404, "not_found", "no issue")
		return
	}
	items := []any{}
	for _, h := range it.History {
		items = append(items, h)
	}
	Reply(w, 200, map[string]any{"items": items, "nextCursor": ""})
}

func (b *Backlog) deleteEvidence(w http.ResponseWriter, r *http.Request) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, it := range b.Issues {
		for i, e := range it.Evidence {
			if e["id"] == r.PathValue("id") {
				it.Evidence = append(it.Evidence[:i], it.Evidence[i+1:]...)
				w.WriteHeader(204)
				return
			}
		}
	}
	Problem(w, 404, "not_found", "no evidence reference")
}

func (b *Backlog) patchDocument(w http.ResponseWriter, r *http.Request) {
	var in struct{ Title, BodyMarkdown *string }
	decode(r, &in)
	b.mu.Lock()
	defer b.mu.Unlock()
	d := b.findDoc(r.PathValue("id"))
	if d == nil {
		Problem(w, 404, "not_found", "no document")
		return
	}
	if r.Header.Get("If-Match") != fmt.Sprintf(`"d%d"`, d.Version) {
		Problem(w, 412, "precondition_failed", "stale document")
		return
	}
	if in.Title != nil {
		d.Title = *in.Title
	}
	if in.BodyMarkdown != nil {
		d.Body = b.respell(*in.BodyMarkdown)
	}
	d.Version++
	w.Header().Set("ETag", fmt.Sprintf(`"d%d"`, d.Version))
	Reply(w, 200, d.view())
}
