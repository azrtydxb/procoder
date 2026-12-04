package orbitcmd

import (
	"context"
	"fmt"

	"github.com/azrtydxb/kuvryn-orbit-go/orbitclient"

	"procoder/internal/adr"
	"procoder/internal/backlog"
	"procoder/internal/orbit"
	"procoder/internal/plan"
	"procoder/internal/spec"
)

// documents lists the project's documents of one kind. A 404 on the
// documents route is an Orbit without a document store (before Orbit
// #489), which is said as such — never read as "no documents".
func documents(ctx context.Context, c *orbit.Conn, kind string) ([]orbitclient.DocumentSummary, error) {
	return orbit.Pages(func(cur *string) ([]orbitclient.DocumentSummary, string, error) {
		page, _, err := c.C.ListDocuments(ctx, orbitclient.ListDocumentsParams{ProjectId: c.ProjectID, Kind: ptr(kind), Cursor: cur})
		if err != nil {
			return nil, "", err
		}
		return page.Items, page.NextCursor, nil
	})
}

func docsNotChecked(out func(string), what string, err error) int {
	if orbit.Code(err) == "not_found" {
		out(what + " NOT checked — this Orbit has no document store")
		return 1
	}
	return NotChecked(out, what, err)
}

// document is the one document of kind titled name (or with that ID).
func document(ctx context.Context, c *orbit.Conn, kind, name string) (*orbitclient.Document, error) {
	list, err := documents(ctx, c, kind)
	if err != nil {
		return nil, err
	}
	for _, d := range list {
		if d.Title == name || d.Id == name {
			full, _, err := c.C.GetDocument(ctx, orbitclient.GetDocumentParams{DocumentID: d.Id})
			return full, err
		}
	}
	return nil, nil
}

// DocList is `spec list` and `plan list`: the project's documents of kind.
func DocList(ctx context.Context, c *orbit.Conn, kind string, out func(string)) int {
	list, err := documents(ctx, c, kind)
	if err != nil {
		return docsNotChecked(out, kind+" list", err)
	}
	if len(list) == 0 {
		out("no " + kind + "s in " + c.ProjectKey + " — `procoder " + kind + " template <name>` drafts one to push")
		return 0
	}
	for _, d := range list {
		out(fmt.Sprintf("  %s  (updated %s, version %d)", d.Title, d.UpdatedAt, d.Version))
	}
	return 0
}

// DocCheck is `spec check` and `plan check` over Orbit documents: the
// file-mode controller, unchanged, applied to each document's Markdown.
func DocCheck(ctx context.Context, c *orbit.Conn, root, kind, name string, out func(string)) int {
	var targets []orbitclient.DocumentSummary
	list, err := documents(ctx, c, kind)
	if err != nil {
		return docsNotChecked(out, kind+" check", err)
	}
	for _, d := range list {
		if name == "" || name == "all" || d.Title == name || d.Id == name {
			targets = append(targets, d)
		}
	}
	if len(targets) == 0 {
		if name == "" || name == "all" {
			out("no " + kind + "s to check in " + c.ProjectKey)
			return 0
		}
		out("no " + kind + " " + name + " in " + c.ProjectKey + " — `procoder " + kind + " list` shows what exists")
		return 2
	}
	worst := 0
	for _, d := range targets {
		full, _, err := c.C.GetDocument(ctx, orbitclient.GetDocumentParams{DocumentID: d.Id})
		if err != nil {
			if code := docsNotChecked(out, d.Title, err); code > worst {
				worst = code
			}
			continue
		}
		var code int
		if kind == KindSpec {
			code, _ = spec.CheckText(root, docName(full.Title, full.BodyMarkdown), orbitText(full.BodyMarkdown), out)
		} else {
			code = plan.CheckText(full.Title, orbitText(full.BodyMarkdown), out)
		}
		if code > worst {
			worst = code
		}
	}
	return worst
}

// Seed is `backlog seed <spec>` in Orbit mode: the spec document, judged
// by the spec controller, decomposed into an epic draft and one story
// draft per criterion. Nothing is created here — the drafts are pushed,
// epic first, the way every other Orbit-mode create is.
func Seed(ctx context.Context, c *orbit.Conn, root, name, milestone string, out func(string)) int {
	doc, err := document(ctx, c, KindSpec, name)
	if err != nil {
		return docsNotChecked(out, "spec "+name, err)
	}
	if doc == nil {
		out("no spec " + name + " in " + c.ProjectKey + " — push it first (`procoder backlog push <spec draft>`)")
		return 2
	}
	var gaps []string
	if code, _ := spec.CheckText(root, docName(doc.Title, doc.BodyMarkdown), orbitText(doc.BodyMarkdown), func(l string) { gaps = append(gaps, l) }); code != 0 {
		out("spec " + name + " is not COMPLETE — the backlog is built from finished specs:")
		for _, g := range gaps {
			out(g)
		}
		return code
	}
	text := []byte(orbitText(doc.BodyMarkdown))
	crits := backlog.SpecCriteria(text)
	if len(crits) == 0 {
		out("an epic with no stories is not a decomposition — the spec needs acceptance criteria")
		return 1
	}
	existing, err := pusher{ctx: ctx, c: c, out: out}.findIssue("epic", doc.Title, "")
	if err != nil {
		return NotChecked(out, "seed", err)
	}
	if existing != nil {
		out(c.ProjectKey + " already has the epic " + existing.Key + " for " + doc.Title +
			" — re-seeding after a spec change is a manual decision")
		return 2
	}
	out("== draft 1 — the epic; push it first:")
	ms := ""
	if milestone != "" {
		ms = "Milestone: " + milestone + "\n"
	}
	out(fmt.Sprintf("# %s\n\nKind: epic\n%sSpec: %s @ %s\n\n## Description\n\nSeeded from the spec document %s — one story per acceptance criterion.\n",
		doc.Title, ms, doc.Title, backlog.SpecFingerprint(text), doc.Title))
	for i, cr := range crits {
		cr = spec.StripScopeIDs(cr)
		out(fmt.Sprintf("== draft %d — a story; push it after the epic:", i+2))
		out(fmt.Sprintf("# %s\n\nKind: story\nEpic: %s\n\n## Description\n\n<!-- The user story: who needs what, and why. -->\n\n## Acceptance criteria\n\n- [ ] %s\n",
			cr, doc.Title, cr))
	}
	return 0
}

// ADRList is `adr list` in Orbit mode: the project's decision records.
func ADRList(ctx context.Context, c *orbit.Conn, out func(string)) int {
	list, err := documents(ctx, c, "decision")
	if err != nil {
		return docsNotChecked(out, "adr list", err)
	}
	if len(list) == 0 {
		out("no decision records in " + c.ProjectKey)
		return 0
	}
	for _, d := range list {
		key, status := d.Id, "?"
		if d.Record != nil {
			key, status = d.Record.Key, d.Record.Status
		}
		out(fmt.Sprintf("  %s  [%s]  %s", key, status, d.Title))
	}
	return 0
}

// ADRCheck is `adr check` in Orbit mode: the hollow-record rule on each
// record's sections, and every supersedes naming a record that exists.
func ADRCheck(ctx context.Context, c *orbit.Conn, out func(string)) int {
	list, err := documents(ctx, c, "decision")
	if err != nil {
		return docsNotChecked(out, "adr check", err)
	}
	if len(list) == 0 {
		out("no decision records")
		return 0
	}
	var findings []string
	proposed := 0
	for _, d := range list {
		full, _, err := c.C.GetDocument(ctx, orbitclient.GetDocumentParams{DocumentID: d.Id})
		if err != nil {
			findings = append(findings, d.Title+": unreadable — "+orbit.Describe(err))
			continue
		}
		r := recordOf(full)
		label := nonEmpty(r.Key, d.Title)
		if r.Status == "proposed" {
			proposed++
		}
		text := "## Context\n\n" + r.ContextMarkdown + "\n\n## Decision\n\n" + r.DecisionMarkdown +
			"\n\n## Consequences\n\n" + r.ConsequencesMarkdown + "\n"
		for _, g := range adr.SectionGaps(text) {
			findings = append(findings, label+": "+g)
		}
		if r.Supersedes != nil {
			target := nonEmpty(r.Supersedes.Key, r.Supersedes.Id)
			if _, _, err := c.C.GetDocument(ctx, orbitclient.GetDocumentParams{DocumentID: r.Supersedes.Id}); orbit.Code(err) == "not_found" {
				findings = append(findings, label+": supersedes "+target+", which does not exist")
			} else if err != nil {
				findings = append(findings, label+": supersedes "+target+", which is unreadable — "+orbit.Describe(err))
			}
		}
	}
	for _, f := range findings {
		out(f)
	}
	if proposed > 0 {
		out(fmt.Sprintf("%d record(s) still proposed — deciding takes a human, in Orbit", proposed))
	}
	if len(findings) > 0 {
		return 1
	}
	if proposed == 0 {
		out(fmt.Sprintf("%d decision record(s), all whole", len(list)))
	}
	return 0
}

// SpecQuestions is what each spec document in the project still has in its
// Open questions, by the name its answers are keyed under — the name `spec
// check` judges it by (docName), read in the author's spelling
// (orbitText). `procoder ask` puts them to a person; without them, a spec
// kept in Orbit had questions the gate refused on and nobody was asked.
func SpecQuestions(ctx context.Context, c *orbit.Conn) (map[string][]string, error) {
	list, err := documents(ctx, c, KindSpec)
	if err != nil {
		return nil, err
	}
	out := map[string][]string{}
	for _, d := range list {
		full, _, err := c.C.GetDocument(ctx, orbitclient.GetDocumentParams{DocumentID: d.Id})
		if err != nil {
			return nil, err
		}
		if qs := spec.QuestionsIn(orbitText(full.BodyMarkdown)); len(qs) > 0 {
			name := docName(full.Title, full.BodyMarkdown)
			out[name] = append(out[name], qs...)
		}
	}
	return out, nil
}
