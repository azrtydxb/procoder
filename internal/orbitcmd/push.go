package orbitcmd

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/azrtydxb/kuvryn-orbit-go/orbitclient"

	"procoder/internal/orbit"
	"procoder/internal/plan"
	"procoder/internal/spec"
)

// Push validates a draft and creates it in Orbit (spec orbit-backend
// [S-4]). A draft with any gap sends nothing. A draft whose kind, title
// and parent already exist in the project is refused with that key, so a
// push run twice never creates two of anything.
func Push(ctx context.Context, root string, c *orbit.Conn, path string, out func(string)) int {
	// A draft lives wherever its author keeps it (docs/orbit-backend.md,
	// "Creating work"); the command layer resolves where (resolveDraft).
	// It is read, parsed and judged before anything is sent, and the
	// controllers are what stand between a file and Orbit — the store's
	// containment guards what procoder writes, not what a person asks it
	// to read.
	raw, err := os.ReadFile(path)
	if err != nil {
		out("cannot read " + filepath.ToSlash(path) + ": " + err.Error())
		return 2
	}
	d, gaps := ParseDraft(string(raw))
	switch d.Kind {
	// The controllers' own reasons are the refusal. In Orbit mode `spec
	// check` and `plan check` read a document in the project, not a draft
	// file, so pointing at them instead would leave no way to see why.
	case KindSpec:
		var why []string
		if code, _ := spec.CheckText(root, d.Title, d.body(), func(l string) { why = append(why, l) }); code != 0 {
			gaps = append(gaps, controllerReasons("the spec controller", why)...)
		}
	case KindPlan:
		var why []string
		if plan.CheckText(d.Title, d.body(), func(l string) { why = append(why, l) }) != 0 {
			gaps = append(gaps, controllerReasons("the plan controller", why)...)
		}
	}
	if len(gaps) > 0 {
		out(filepath.ToSlash(path) + " is not ready to push — nothing was sent:")
		for _, g := range gaps {
			out("  - " + g)
		}
		return 1
	}
	p := pusher{ctx: ctx, c: c, out: out}
	switch d.Kind {
	case KindMilestone:
		return p.milestone(d)
	case KindADR:
		return p.decision(d)
	case KindSpec, KindPlan:
		return p.document(d)
	}
	return p.issue(d)
}

type pusher struct {
	ctx context.Context
	c   *orbit.Conn
	out func(string)
}

// refuse prints an Orbit failure in its one sentence and returns 1.
func (p pusher) refuse(err error) int {
	if orbit.Code(err) == "idempotency_conflict" {
		p.out("this draft was already pushed; find it with `procoder backlog list`")
		return 1
	}
	p.out(orbit.Describe(err))
	return 1
}

// body is the draft without its Kind: header: the text a file would hold,
// so a document read back is judged exactly like the file it came from.
func (d Draft) body() string {
	// Only the header's Kind: line: a section that quotes one keeps it.
	head, rest, cut := strings.Cut(d.Text, "\n## ")
	head = kindLineRe.ReplaceAllLiteralString(head, "")
	if cut {
		return head + "\n## " + rest
	}
	return head
}

var kindLineRe = regexp.MustCompile(`(?m)^Kind:[^\n]*(\n|$)`)

// issueType maps a draft kind to Orbit's issue-type key.
func issueType(kind string) string {
	switch kind {
	case KindEpic:
		return "epic"
	case KindBug:
		return "bug"
	case KindTodo:
		return "task"
	}
	return "story"
}

func (p pusher) issue(d Draft) int {
	typeKey := issueType(d.Kind)
	parentID := ""
	if ref := d.Header("Epic"); ref != "" {
		parent, err := p.findEpic(ref)
		if err != nil {
			p.out("Epic: " + ref + " — " + orbit.Describe(err))
			return 1
		}
		if parent == nil {
			p.out("Epic: " + ref + " is neither an issue key nor the title of an epic in " + p.c.ProjectKey + " — push the epic first")
			return 1
		}
		if parent.IssueTypeId != p.c.Types["epic"] {
			p.out("Epic: " + ref + " is not an epic")
			return 1
		}
		parentID = parent.Id
	}
	var specDoc string
	if d.Kind == KindEpic {
		if name := specName(d.Header("Spec")); name != "" {
			doc, err := p.findDocument("spec", name)
			if err != nil {
				return p.refuse(err)
			}
			if doc == nil {
				p.out("Spec: " + name + " is not a spec document in " + p.c.ProjectKey + " — push the spec first")
				return 1
			}
			specDoc = doc.Id
		}
	}

	var milestone *orbitclient.Milestone
	if ref := d.Header("Milestone"); ref != "" && d.Kind == KindEpic {
		m, err := p.findMilestone(ref)
		if err != nil {
			return p.refuse(err)
		}
		if m == nil {
			p.out("Milestone: " + ref + " is not a milestone in " + p.c.ProjectKey + " — push it first")
			return 1
		}
		milestone = m
	}

	existing, err := p.findIssue(typeKey, d.Title, parentID)
	if err != nil {
		return p.refuse(err)
	}
	criteria := d.Criteria()
	if existing != nil {
		// A push interrupted between the create and the checklist leaves an
		// issue with no criteria. Finishing it is the same intent, so it is
		// finished rather than refused; anything else is a real duplicate.
		list, resp, err := p.c.C.GetAcceptanceCriteria(p.ctx, orbitclient.GetAcceptanceCriteriaParams{IssueRef: existing.Id})
		if err != nil {
			return p.refuse(err)
		}
		if len(criteria) == 0 || len(list.Items) > 0 {
			p.out(fmt.Sprintf("%s already has %s titled %q%s — rename the draft, or use %s",
				p.c.ProjectKey, withArticle(typeKey), d.Title, under(d.Header("Epic")), existing.Key))
			return 1
		}
		if code := p.replaceCriteria(existing, criteria, resp.ETag); code != 0 {
			return code
		}
		p.out("completed " + existing.Key + " " + p.c.URL + "/issue/" + existing.Key + " — it existed without its criteria")
		return 0
	}

	desc := d.Section("Description")
	if spec := d.Header("Spec"); spec != "" {
		desc += "\n\nSpec: " + spec
	}
	body := &orbitclient.IssueCreate{ProjectId: p.c.ProjectID, IssueTypeId: p.c.Types[typeKey],
		Summary: d.Title, DescriptionMarkdown: ptr(desc)}
	if parentID != "" {
		body.ParentId = ptr(parentID)
	}
	if sev := d.Header("Severity"); d.Kind == KindBug && sev != "" {
		body.Labels = append(body.Labels, "severity-"+sev)
	}
	if d.Kind == KindTodo {
		body.Labels = append(body.Labels, "procoder-todo")
	}
	created, _, err := p.c.C.CreateIssue(p.ctx,
		orbitclient.CreateIssueParams{IdempotencyKey: orbit.Key(p.c.ProjectID, typeKey, d.Title, parentID)}, body)
	if err != nil {
		return p.refuse(err)
	}
	if len(criteria) > 0 {
		_, resp, err := p.c.C.GetAcceptanceCriteria(p.ctx, orbitclient.GetAcceptanceCriteriaParams{IssueRef: created.Id})
		if err != nil {
			p.out("created " + created.Key + " but its criteria were not added: " + orbit.Describe(err) + " — push the draft again to add them")
			return 1
		}
		if code := p.replaceCriteria(created, criteria, resp.ETag); code != 0 {
			return code
		}
	}
	if specDoc != "" {
		if _, _, err := p.c.C.ChangeDocumentLinks(p.ctx,
			orbitclient.ChangeDocumentLinksParams{DocumentID: specDoc, IdempotencyKey: orbit.Key(specDoc, "link", created.Id)},
			&orbitclient.DocumentLinksChange{Add: []orbitclient.DocumentLinkRef{{Type: "issue", Id: created.Id, Relation: ptr("relates")}}}); err != nil {
			p.out("created " + created.Key + " but did not link it to its spec: " + orbit.Describe(err) +
				" — a rerun finds the epic and refuses as a duplicate, so link the spec document to " + created.Key + " in Orbit")
			return 1
		}
	}
	if milestone != nil {
		_, resp, err := p.c.C.GetMilestone(p.ctx, orbitclient.GetMilestoneParams{MilestoneID: milestone.Id})
		if err == nil {
			_, _, err = p.c.C.ChangeMilestoneIssues(p.ctx,
				orbitclient.ChangeMilestoneIssuesParams{MilestoneID: milestone.Id, IfMatch: resp.ETag,
					IdempotencyKey: orbit.Key(milestone.Id, "add", created.Id)},
				&orbitclient.ScopeChange{Add: []string{created.Id}})
		}
		if err != nil {
			p.out("created " + created.Key + " but did not add it to milestone " + milestone.Name + ": " + orbit.Describe(err) +
				" — a rerun finds the epic and refuses as a duplicate, so add " + created.Key + " to the milestone in Orbit")
			return 1
		}
	}
	p.out("created " + created.Key + " " + p.c.URL + "/issue/" + created.Key)
	return 0
}

// findMilestone is the project's milestone with this ID or exact name.
func (p pusher) findMilestone(ref string) (*orbitclient.Milestone, error) {
	list, err := milestones(p.ctx, p.c)
	if err != nil {
		return nil, err
	}
	for i := range list {
		if list[i].Id == ref || list[i].Name == ref {
			return &list[i], nil
		}
	}
	return nil, nil
}

// findEpic resolves an Epic: header: an issue key, or the exact title of
// an epic in the project — which is how drafts seeded together name their
// epic before it has a key.
func (p pusher) findEpic(ref string) (*orbitclient.Issue, error) {
	if issueKeyRe.MatchString(ref) {
		it, _, err := p.c.C.GetIssue(p.ctx, orbitclient.GetIssueParams{IssueRef: ref})
		if err == nil || orbit.Code(err) != "not_found" {
			return it, err
		}
	}
	return p.findIssue("epic", ref, "")
}

var issueKeyRe = regexp.MustCompile(`^[A-Z][A-Z0-9_]*-\d+$`)

func (p pusher) replaceCriteria(issue *orbitclient.Issue, criteria []DraftCriterion, etag string) int {
	items := make([]orbitclient.AcceptanceCriterionInput, 0, len(criteria))
	for _, c := range criteria {
		in := orbitclient.AcceptanceCriterionInput{Statement: plainDoc(c.Text), Required: ptr(true)}
		if c.NotApplicable {
			in.State = ptr("not_applicable")
		}
		items = append(items, in)
	}
	if _, _, err := p.c.C.ReplaceAcceptanceCriteria(p.ctx,
		orbitclient.ReplaceAcceptanceCriteriaParams{IssueRef: issue.Id, IfMatch: etag},
		&orbitclient.AcceptanceChecklistReplace{Items: items}); err != nil {
		if orbit.Code(err) == "precondition_failed" {
			p.out(issue.Key + " changed in Orbit since read; rerun")
			return 1
		}
		p.out("created " + issue.Key + " but its criteria were not added: " + orbit.Describe(err) + " — push the draft again to add them")
		return 1
	}
	return 0
}

// findIssue is the project's issue of this type with exactly this title
// under this parent, or nil. Orbit's search matches loosely, so the hits
// are compared exactly here.
func (p pusher) findIssue(typeKey, title, parentID string) (*orbitclient.Issue, error) {
	q := fmt.Sprintf("type = %s AND summary ~ %s", typeKey, oqlString(title))
	params := orbitclient.ListIssuesParams{ProjectId: ptr(p.c.ProjectID), Q: ptr(q)}
	if parentID != "" {
		params.ParentId = ptr(parentID)
	}
	list, err := allIssues(p.ctx, p.c, params)
	if err != nil {
		return nil, err
	}
	for i := range list {
		it := list[i]
		sameParent := (it.ParentId == nil && parentID == "") || (it.ParentId != nil && *it.ParentId == parentID)
		if it.Summary == title && it.IssueTypeId == p.c.Types[typeKey] && sameParent {
			return &it, nil
		}
	}
	return nil, nil
}

// findDocument is the project's document of this kind titled exactly
// title, or nil.
func (p pusher) findDocument(kind, title string) (*orbitclient.DocumentSummary, error) {
	list, err := orbit.Pages(func(cur *string) ([]orbitclient.DocumentSummary, string, error) {
		page, _, err := p.c.C.ListDocuments(p.ctx, orbitclient.ListDocumentsParams{ProjectId: p.c.ProjectID, Kind: ptr(kind), Q: ptr(title), Cursor: cur})
		if err != nil {
			return nil, "", err
		}
		return page.Items, page.NextCursor, nil
	})
	if err != nil {
		return nil, err
	}
	for i := range list {
		if list[i].Title == title {
			return &list[i], nil
		}
	}
	return nil, nil
}

func (p pusher) milestone(d Draft) int {
	body := &orbitclient.MilestoneCreate{ProjectId: p.c.ProjectID, Name: d.Title,
		Outcome: ptr(d.Section("Goal"))}
	if t := d.Header("Target"); t != "" {
		body.TargetDate = &t
	}
	existing, err := p.findMilestone(d.Title)
	if err != nil {
		return p.refuse(err)
	}
	if existing != nil {
		p.out(fmt.Sprintf("%s already has a milestone named %q — rename the draft, or use it", p.c.ProjectKey, d.Title))
		return 1
	}
	created, _, err := p.c.C.CreateMilestone(p.ctx,
		orbitclient.CreateMilestoneParams{IdempotencyKey: orbit.Key(p.c.ProjectID, "milestone", d.Title)}, body)
	if err != nil {
		return p.refuse(err)
	}
	p.out("created milestone " + created.Name + " (" + created.Id + ")")
	return 0
}

// decision creates an ADR draft as a proposed decision record. An agent
// cannot accept one — Orbit refuses it — so a person accepts it in Orbit,
// and that acceptance is what makes a supersede take effect.
func (p pusher) decision(d Draft) int {
	if doc, err := p.findDocument("decision", d.Title); err != nil {
		return p.refuse(err)
	} else if doc != nil {
		key := doc.Id
		if doc.Record != nil {
			key = doc.Record.Key
		}
		p.out(fmt.Sprintf("%s already has a decision record titled %q — %s", p.c.ProjectKey, d.Title, key))
		return 1
	}
	rec := &orbitclient.DecisionRecordCreate{Status: ptr("proposed"),
		ContextMarkdown:      ptr(d.Section("Context")),
		DecisionMarkdown:     ptr(d.Section("Decision")),
		ConsequencesMarkdown: ptr(d.Section("Consequences"))}
	if ref := d.Header("Supersedes"); ref != "" {
		old, _, err := p.c.C.GetDocument(p.ctx, orbitclient.GetDocumentParams{DocumentID: ref})
		if err != nil {
			p.out("Supersedes: " + ref + " — " + orbit.Describe(err))
			return 1
		}
		if old.Kind != "decision" {
			p.out("Supersedes: " + ref + " is not a decision record")
			return 1
		}
		rec.Supersedes = ptr(old.Id)
	}
	created, _, err := p.c.C.CreateDocument(p.ctx,
		orbitclient.CreateDocumentParams{IdempotencyKey: orbit.Key(p.c.ProjectID, "decision", d.Title)},
		&orbitclient.DocumentCreate{ProjectId: ptr(p.c.ProjectID), Kind: "decision", Title: d.Title, Record: rec})
	if err != nil {
		return p.refuse(err)
	}
	p.out("created " + nonEmpty(recordOf(created).Key, created.Id) + " (proposed) — a person accepts it in Orbit")
	return 0
}

func (p pusher) document(d Draft) int {
	if doc, err := p.findDocument(d.Kind, d.Title); err != nil {
		return p.refuse(err)
	} else if doc != nil {
		p.out(fmt.Sprintf("%s already has %s titled %q (%s) — edit it in Orbit", p.c.ProjectKey, withArticle(d.Kind), d.Title, doc.Id))
		return 1
	}
	created, _, err := p.c.C.CreateDocument(p.ctx,
		orbitclient.CreateDocumentParams{IdempotencyKey: orbit.Key(p.c.ProjectID, d.Kind, d.Title)},
		&orbitclient.DocumentCreate{ProjectId: ptr(p.c.ProjectID), Kind: d.Kind, Title: d.Title, BodyMarkdown: ptr(d.body())})
	if err != nil {
		return p.refuse(err)
	}
	p.out("created " + d.Kind + " " + d.Title + " (" + created.Id + ")")
	return 0
}

// specName is the name half of an epic's `Spec: <name> @ <fp>` header.
func specName(header string) string {
	name, _, _ := strings.Cut(header, "@")
	return strings.TrimSpace(name)
}

func under(epic string) string {
	if epic == "" {
		return ""
	}
	return " under " + epic
}

// oqlString quotes s as an OQL string literal.
func oqlString(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}

func nonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// record is the part of a decision record procoder reads. The client keeps
// Document.record as raw JSON (it is null on other kinds), so it is decoded
// here, once.
type record struct {
	Key                  string     `json:"key"`
	Number               int64      `json:"number"`
	Status               string     `json:"status"`
	ContextMarkdown      string     `json:"contextMarkdown"`
	DecisionMarkdown     string     `json:"decisionMarkdown"`
	ConsequencesMarkdown string     `json:"consequencesMarkdown"`
	Supersedes           *recordRef `json:"supersedes"`
	SupersededBy         *recordRef `json:"supersededBy"`
}

type recordRef struct {
	Id     string `json:"id"`
	Key    string `json:"key"`
	Status string `json:"status"`
}

func recordOf(d *orbitclient.Document) record {
	var r record
	if d != nil && len(d.Record) > 0 {
		_ = json.Unmarshal(d.Record, &r)
	}
	return r
}

// controllerReasons turns a controller's finding lines — its "- "
// bullets — into gaps, each naming the controller, and drops its
// headline, which names a file the draft is not. A controller that refused
// without a bullet still refuses: then every line it printed is a gap.
func controllerReasons(who string, lines []string) []string {
	var bullets, all []string
	for _, l := range lines {
		t := strings.TrimSpace(l)
		if t == "" {
			continue
		}
		all = append(all, who+": "+t)
		if rest, ok := strings.CutPrefix(t, "- "); ok {
			bullets = append(bullets, who+": "+rest)
		}
	}
	if len(bullets) > 0 {
		return bullets
	}
	return all
}

// withArticle is word with its indefinite article: "an epic", "a story".
func withArticle(word string) string {
	if word != "" && strings.ContainsRune("aeiou", rune(word[0])) {
		return "an " + word
	}
	return "a " + word
}
