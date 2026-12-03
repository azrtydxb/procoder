package orbittest

import (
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
	// Submit is the submissions handler, so a test that wraps the route
	// can still reach Orbit's behaviour behind it.
	Submit  http.HandlerFunc
	replays map[string][]byte // Idempotency-Key → response body
	seq     int
}

// Issue is one fake issue.
type Issue struct {
	ID, Key, Type, Summary, Description, ParentID, StatusCategory, SprintID string
	Labels                                                                  []string
	Version                                                                 int64
	Criteria                                                                []*Criterion
	ChecklistVersion                                                        int64
	Evidence                                                                []map[string]any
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
	b := &Backlog{Claims: map[string]*Claim{}, replays: map[string][]byte{}}
	s.Handle("GET", "/issues", b.listIssues)
	s.Handle("POST", "/issues", b.idempotent(b.createIssue))
	s.Handle("GET", "/issues/{ref}", b.getIssue)
	s.Handle("PATCH", "/issues/{ref}", b.patchIssue)
	s.Handle("GET", "/issues/{ref}/acceptance-criteria", b.getChecklist)
	s.Handle("PUT", "/issues/{ref}/acceptance-criteria", b.putChecklist)
	s.Handle("PATCH", "/issues/{ref}/acceptance-criteria/{cid}", b.patchCriterion)
	s.Handle("GET", "/issues/{ref}/evidence-refs", b.listEvidence)
	s.Handle("POST", "/issues/{ref}/evidence-refs", b.idempotent(b.createEvidence))
	s.Handle("POST", "/issues/{ref}/claims", b.idempotent(b.claim))
	s.Handle("GET", "/issues/{ref}/claims", b.listClaims)
	b.Submit = b.idempotent(b.submit)
	s.Handle("POST", "/issues/{ref}/submissions", b.Submit)
	s.Handle("GET", "/issues/{ref}/submissions", b.listSubmissions)
	s.Handle("POST", "/claims/{id}/release", b.release)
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
	s.Handle("POST", "/milestones", b.idempotent(b.createMilestone))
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
		StatusCategory: "todo", Version: 1, Description: "a real description"}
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
// Orbit does for 24 hours, and refuses a missing key.
func (b *Backlog) idempotent(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		key := r.Header.Get("Idempotency-Key")
		if key == "" {
			Problem(w, 400, "idempotency_key_required", "the fake requires Idempotency-Key")
			return
		}
		b.mu.Lock()
		prev, ok := b.replays[r.URL.Path+"\x00"+key]
		b.mu.Unlock()
		if ok {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Idempotent-Replayed", "true")
			w.WriteHeader(201)
			_, _ = w.Write(prev)
			return
		}
		rec := &recorder{ResponseWriter: w}
		h(rec, r)
		if rec.status/100 == 2 {
			b.mu.Lock()
			b.replays[r.URL.Path+"\x00"+key] = rec.body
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
		"projectId": ProjectID, "statusCategory": it.StatusCategory, "status": it.StatusCategory,
		"labels": it.Labels, "version": it.Version, "descriptionMarkdown": it.Description,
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
	}
	decode(r, &in)
	b.mu.Lock()
	defer b.mu.Unlock()
	it := &Issue{ID: b.next("issue"), Type: strings.TrimPrefix(in.IssueTypeId, "type-"), Summary: in.Summary,
		Description: in.DescriptionMarkdown, StatusCategory: "todo", Version: 1, Labels: in.Labels}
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
		}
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
	it.Criteria = nil
	for _, c := range in.Items {
		it.Criteria = append(it.Criteria, &Criterion{ID: b.next("crit"), Statement: c.Statement.text(),
			State: "open", Required: c.Required != nil && *c.Required})
	}
	it.ChecklistVersion++
	w.Header().Set("ETag", it.checklistETag())
	Reply(w, 200, it.checklist())
}

func (b *Backlog) patchCriterion(w http.ResponseWriter, r *http.Request) {
	var in struct{ State *string }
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
	for _, c := range it.Criteria {
		if c.ID == r.PathValue("cid") {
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
	in["id"] = b.next("ev")
	in["issueId"] = it.ID
	in["recordedAt"] = "2026-12-03T00:00:00Z"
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
	if id, _ := in["claimId"].(string); b.Claims[id] != nil {
		b.Claims[id].State = "submitted"
	}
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
	in["id"] = b.next("ms")
	in["state"] = "open"
	b.Milestones = append(b.Milestones, in)
	Reply(w, 201, in)
}

// AddDocument puts a document in the backlog directly, for a test's setup.
func (b *Backlog) AddDocument(kind, title, body string, record map[string]any) *Doc {
	b.mu.Lock()
	defer b.mu.Unlock()
	d := &Doc{ID: b.next("doc"), Kind: kind, Title: title, Body: body, Record: record, Version: 1}
	b.Documents = append(b.Documents, d)
	return d
}

func (d *Doc) view() map[string]any {
	v := map[string]any{"id": d.ID, "kind": d.Kind, "title": d.Title, "bodyMarkdown": d.Body,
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
		Kind, Title  string
		BodyMarkdown *string
		Record       map[string]any
	}
	decode(r, &in)
	b.mu.Lock()
	defer b.mu.Unlock()
	d := &Doc{ID: b.next("doc"), Kind: in.Kind, Title: in.Title, Version: 1}
	if in.BodyMarkdown != nil {
		d.Body = *in.BodyMarkdown
	}
	if in.Kind == "decision" {
		n := 0
		for _, o := range b.Documents {
			if o.Kind == "decision" {
				n++
			}
		}
		d.Record = in.Record
		if d.Record == nil {
			d.Record = map[string]any{}
		}
		d.Record["number"] = n + 1
		d.Record["key"] = fmt.Sprintf("%s-ADR-%d", Project, n+1)
		if sup, ok := d.Record["supersedes"].(string); ok {
			old := b.findDoc(sup)
			if old == nil {
				Problem(w, 422, "document_invalid", "supersedes names no record")
				return
			}
			d.Record["supersedes"] = map[string]any{"id": old.ID, "key": old.Record["key"], "status": old.Record["status"]}
		}
	}
	b.Documents = append(b.Documents, d)
	Reply(w, 201, d.view())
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
	Members                              []string // issue IDs in scope
}

// AddSprint puts a sprint on the board directly, for a test's setup.
func (b *Backlog) AddSprint(name, state string, members ...*Issue) *Sprint {
	b.mu.Lock()
	defer b.mu.Unlock()
	sp := &Sprint{ID: b.next("sprint"), Name: name, Goal: "goal of " + name, State: state, Version: 1}
	for _, m := range members {
		sp.Members = append(sp.Members, m.ID)
	}
	b.Sprints = append(b.Sprints, sp)
	return sp
}

func (sp *Sprint) view() map[string]any {
	v := map[string]any{"id": sp.ID, "name": sp.Name, "goal": sp.Goal, "state": sp.State, "boardId": Board,
		"projectId": ProjectID, "version": sp.Version, "retrospective": nil}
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
			items = append(items, map[string]any{"issueId": it.ID, "issueKey": it.Key,
				"statusCategory": it.StatusCategory, "addedAt": "2026-12-03T00:00:00Z", "addedReason": "planned"})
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
	var in struct{ Name, Goal, BoardId string }
	decode(r, &in)
	b.mu.Lock()
	defer b.mu.Unlock()
	sp := &Sprint{ID: b.next("sprint"), Name: in.Name, Goal: in.Goal, State: "future", Version: 1}
	b.Sprints = append(b.Sprints, sp)
	Reply(w, 201, sp.view())
}

// sprintStep is start, scope or close, each behind the sprint's ETag.
func (b *Backlog) sprintStep(step string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Add, Remove        []string
			ExpectedUnfinished []string
			Destination        map[string]any
			StartDate, EndDate string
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
			sp.State = "active"
		case "scope":
			for _, id := range in.Add {
				sp.Members = append(sp.Members, id)
				if it := b.Find(id); it != nil {
					it.SprintID = sp.ID
				}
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
				if it := b.Find(id); it != nil && it.StatusCategory != "done" {
					unfinished = append(unfinished, id)
				}
			}
			if len(unfinished) != len(in.ExpectedUnfinished) {
				Problem(w, 409, "sprint_scope_changed", "the unfinished set changed")
				return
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
	w.Header().Set("ETag", `"m1"`)
	Reply(w, 200, m)
}

// MilestoneIssues is what each milestone was given, by milestone ID —
// write-only in Orbit (Orbit #516), so a test reads it here.
func (b *Backlog) MilestoneIssues(id string) []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	if m := b.findMilestone(id); m != nil {
		ids, _ := m["issues"].([]string)
		return ids
	}
	return nil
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
	if r.Header.Get("If-Match") != `"m1"` {
		Problem(w, 412, "precondition_failed", "stale milestone")
		return
	}
	ids, _ := m["issues"].([]string)
	m["issues"] = append(ids, in.Add...)
	Reply(w, 200, m)
}

// PatchCriterionHandler is Orbit's criterion update, for a test that
// replaced it and wants it back.
func (b *Backlog) PatchCriterionHandler() http.HandlerFunc { return b.patchCriterion }

// ScopeHandler is Orbit's sprint scope change, for a test that replaced it
// and wants it back.
func (b *Backlog) ScopeHandler() http.HandlerFunc { return b.idempotent(b.sprintStep("scope")) }
