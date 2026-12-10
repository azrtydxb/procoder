package migrate

import (
	"fmt"

	"github.com/azrtydxb/kuvryn-orbit-go/orbitclient"

	"procoder/internal/orbit"
)

// docCreate creates an ADR as a decision record, or a spec or plan as a
// document; the body carries the marker as its last line.
func (r *Runner) docCreate(it *Item) error {
	c := r.Conn
	body := &orbitclient.DocumentCreate{ProjectId: ptr(c.ProjectID), Title: it.Title}
	switch it.Kind {
	case KADR:
		body.Kind = "decision"
		var supersedes string
		if it.Supersedes != "" {
			id, err := r.idOf(KADR + "/" + it.Supersedes)
			if err != nil {
				return fmt.Errorf("%s: %v — the record it supersedes is created first", it.Ref(), err)
			}
			supersedes = id
		}
		rec := &orbitclient.DecisionRecordCreate{
			ContextMarkdown:      ptr(it.Section("Context")),
			DecisionMarkdown:     ptr(it.Section("Decision")),
			ConsequencesMarkdown: ptr(withMarker(it.Section("Consequences"), it.Ref())),
		}
		stampDecision(body, rec, it, supersedes)
		body.Record = rec
	default:
		body.Kind = it.Kind
		body.BodyMarkdown = ptr(withMarker(it.Text, it.Ref()))
		stampDocument(body, it)
	}
	kind := string(body.Kind)
	return r.create(it,
		func(idem string) (string, string, error) {
			var d *orbitclient.Document
			err := r.send(func() (err error) {
				d, _, err = c.C.CreateDocument(r.Ctx, orbitclient.CreateDocumentParams{IdempotencyKey: idem}, body)
				return err
			})
			if err != nil {
				return "", "", err
			}
			return d.Id, recordKey(d), nil
		},
		func() (string, string, bool, error) {
			list, err := orbit.Pages(func(cur *string) ([]orbitclient.DocumentSummary, string, error) {
				page, _, err := rd(r.Ctx, r.sleep, c.C.ListDocuments, orbitclient.ListDocumentsParams{ProjectId: c.ProjectID, Kind: ptr(kind), Cursor: cur})
				if err != nil {
					return nil, "", err
				}
				return page.Items, page.NextCursor, nil
			})
			if err != nil {
				return "", "", false, err
			}
			for _, s := range list {
				d, _, err := rd(r.Ctx, r.sleep, c.C.GetDocument, orbitclient.GetDocumentParams{DocumentID: s.Id})
				if err != nil {
					return "", "", false, err
				}
				if docMarker(d) == it.Ref() {
					return d.Id, recordKey(d), true, nil
				}
			}
			return "", "", false, nil
		})
}

// recordKey is a decision record's key (PROC-ADR-n), "" for other documents.
func recordKey(d *orbitclient.Document) string { return DecisionOf(d).Key }

// docMarker is the procoder ID a document's body or record ends with.
func docMarker(d *orbitclient.Document) string {
	if d.Kind == "decision" {
		return MarkerOf(DecisionOf(d).ConsequencesMarkdown)
	}
	return MarkerOf(d.BodyMarkdown)
}

// docLinks links a spec or plan to the epics seeded from the spec, so the
// work and the document it came from find each other in Orbit.
func (r *Runner) docLinks(it *Item) error {
	e := r.Map.Items[it.Ref()]
	if e.Has("links") {
		return nil
	}
	spec := it.ID
	if it.Kind == KPlan {
		spec = ""
		if it.SpecRef != "" {
			spec = it.SpecRef[len(KSpec)+1:]
		}
	}
	var add []orbitclient.DocumentLinkRef
	if spec != "" {
		for _, o := range r.Inv.Items {
			if o.Kind == KEpic && o.SpecName == spec {
				id, err := r.idOf(o.Ref())
				if err != nil {
					return fmt.Errorf("%s (links): %v", it.Ref(), err)
				}
				add = append(add, orbitclient.DocumentLinkRef{Type: "issue", Id: id, Relation: ptr("relates")})
			}
		}
	}
	if len(add) > 0 {
		err := r.send(func() error {
			_, _, err := r.Conn.C.ChangeDocumentLinks(r.Ctx,
				orbitclient.ChangeDocumentLinksParams{DocumentID: *e.ID, IdempotencyKey: r.key(e, "links")},
				&orbitclient.DocumentLinksChange{Add: add})
			return err
		})
		if err != nil {
			return r.fail(it, "links", err)
		}
	}
	return r.did(it, e, "links")
}
