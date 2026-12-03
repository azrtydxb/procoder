package migrate

import (
	"fmt"

	"github.com/azrtydxb/kuvryn-orbit-go/orbitclient"

	"procoder/internal/orbit"
)

// changed is the items whose file is no longer the one that was applied.
// A pending item was never applied, so it is not one.
func (r *Runner) changed() []*Item {
	var out []*Item
	for _, it := range r.Inv.Items {
		if e := r.Map.Items[it.Ref()]; e != nil && e.State != StatePending && e.SourceSHA256 != it.SHA {
			out = append(out, it)
		}
	}
	return out
}

// replay brings an applied item in line with its edited file (spec
// orbit-migration, "a file changes after --apply"). Only what differs is
// written, and as an ordinary live edit dated now: the item's history is
// complete, and the edit is today's. A kind whose edit would rewrite history
// Orbit keeps immutable is refused, naming why.
func (r *Runner) replay(it *Item) error {
	e := r.Map.Items[it.Ref()]
	if e.State != StateComplete {
		// An unfinished item is finished by the normal run, from the file as
		// it stands now; its recorded content is then the file's.
		e.SourceSHA256 = it.SHA
		return r.step("sha:" + it.Ref())
	}
	switch it.Kind {
	case KStory, KTodo, KEpic:
		if err := r.replayIssue(it, e); err != nil {
			return err
		}
	case KSpec, KPlan:
		if err := r.replayDocument(it, e); err != nil {
			return err
		}
	default:
		return fmt.Errorf("%s changed after it was applied, and a %s cannot be edited in Orbit by a replay (%s) — "+
			"revert the file to what was applied, or make the change in Orbit", it.Path, it.Kind, replayRefusal(it.Kind))
	}
	e.SourceSHA256 = it.SHA
	r.Out("replayed the change to " + it.Path)
	return r.step("replay:" + it.Ref())
}

func replayRefusal(kind string) string {
	switch kind {
	case KADR:
		return "decision records are immutable; supersede the record instead"
	case KSprint:
		return "a closed sprint's history is fixed"
	}
	return "its dates and state were written historically"
}

func (r *Runner) replayIssue(it *Item, e *Entry) error {
	c := r.Conn.C
	iss, resp, err := c.GetIssue(r.Ctx, orbitclient.GetIssueParams{IssueRef: *e.ID})
	if err != nil {
		return r.fail(it, "replay", err)
	}
	var patch orbitclient.IssueUpdate
	var dirty bool
	if want := IssueSummary(it); iss.Summary != want {
		patch.Summary, dirty = &want, true
	}
	v := &Verifier{Ctx: r.Ctx, Conn: r.Conn}
	if md, err := v.export(it, iss.Description); err != nil {
		return r.fail(it, "replay", err)
	} else if NormaliseMarkdown(stripMarker(md)) != NormaliseMarkdown(Description(it)) {
		patch.DescriptionMarkdown, dirty = ptr(IssueDescription(it)), true
	}
	if want := Labels(it); !sameStrings(want, iss.Labels) {
		patch.Labels, dirty = want, true
	}
	if dirty {
		err = r.send(func() error {
			_, _, err := c.UpdateIssue(r.Ctx, orbitclient.UpdateIssueParams{IssueRef: *e.ID, IfMatch: resp.ETag}, &patch)
			return err
		})
		if err != nil {
			return r.fail(it, "replay", err)
		}
	}
	if it.Kind != KEpic {
		if err := r.replayCriteria(it, e); err != nil {
			return err
		}
		if err := r.replayEvidence(it, e); err != nil {
			return err
		}
	}
	if (iss.StatusCategory == "done") != it.Done {
		return r.transitionLive(it, *e.ID, it.Done, r.key(e, "replay", it.SHA))
	}
	return nil
}

func sameStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	seen := map[string]int{}
	for _, s := range a {
		seen[s]++
	}
	for _, s := range b {
		seen[s]--
	}
	for _, n := range seen {
		if n != 0 {
			return false
		}
	}
	return true
}

// replayCriteria rewrites the checklist when the criteria's text or number
// changed, keeping the IDs of the ones that did not, and otherwise corrects
// only the states.
func (r *Runner) replayCriteria(it *Item, e *Entry) error {
	c := r.Conn.C
	list, resp, err := c.GetAcceptanceCriteria(r.Ctx, orbitclient.GetAcceptanceCriteriaParams{IssueRef: *e.ID})
	if err != nil {
		return r.fail(it, "replay", err)
	}
	state := func(i int) string {
		if it.Criteria[i].Checked {
			return "met"
		}
		return "open"
	}
	if sameCriteria(it, list) {
		for i, cr := range list.Items {
			if cr.State == state(i) {
				continue
			}
			err := r.send(func() error {
				_, _, err := c.UpdateAcceptanceCriterion(r.Ctx,
					orbitclient.UpdateAcceptanceCriterionParams{IssueRef: *e.ID, CriterionID: cr.Id, IfMatch: resp.ETag},
					&orbitclient.AcceptanceCriterionPatch{State: ptr(state(i))})
				return err
			})
			if err != nil {
				return r.fail(it, "replay", err)
			}
			// Each update moves the checklist version.
			if _, resp, err = c.GetAcceptanceCriteria(r.Ctx, orbitclient.GetAcceptanceCriteriaParams{IssueRef: *e.ID}); err != nil {
				return r.fail(it, "replay", err)
			}
		}
		return nil
	}
	items := make([]orbitclient.AcceptanceCriterionInput, 0, len(it.Criteria))
	for i, cr := range it.Criteria {
		in := orbitclient.AcceptanceCriterionInput{Statement: plainDoc(cr.Text), Required: ptr(true), State: ptr(state(i))}
		if i < len(list.Items) && plain(list.Items[i].Statement) == plain(in.Statement) {
			in.Id = &list.Items[i].Id
		}
		items = append(items, in)
	}
	err = r.send(func() error {
		_, _, err := c.ReplaceAcceptanceCriteria(r.Ctx,
			orbitclient.ReplaceAcceptanceCriteriaParams{IssueRef: *e.ID, IfMatch: resp.ETag},
			&orbitclient.AcceptanceChecklistReplace{Items: items})
		return err
	})
	if err != nil {
		return r.fail(it, "replay", err)
	}
	return nil
}

// replayEvidence replaces the story's evidence note when its text changed.
func (r *Runner) replayEvidence(it *Item, e *Entry) error {
	c := r.Conn.C
	refs, err := orbit.Pages(func(cur *string) ([]orbitclient.EvidenceRef, string, error) {
		page, _, err := c.ListEvidenceRefs(r.Ctx, orbitclient.ListEvidenceRefsParams{IssueRef: *e.ID, Cursor: cur})
		if err != nil {
			return nil, "", err
		}
		return page.Items, page.NextCursor, nil
	})
	if err != nil {
		return r.fail(it, "replay", err)
	}
	have := false
	for _, ref := range refs {
		if ref.Kind != "note" {
			continue
		}
		if it.Evidence != "" && deref(ref.Text) == it.Evidence && !have {
			have = true
			continue
		}
		err := r.send(func() error {
			_, err := c.DeleteEvidenceRef(r.Ctx, orbitclient.DeleteEvidenceRefParams{EvidenceRefID: ref.Id})
			return err
		})
		if err != nil {
			return r.fail(it, "replay", err)
		}
	}
	if it.Evidence == "" || have {
		return nil
	}
	err = r.send(func() error {
		_, _, err := c.CreateEvidenceRef(r.Ctx,
			orbitclient.CreateEvidenceRefParams{IssueRef: *e.ID, IdempotencyKey: r.key(e, "replay-evidence", it.SHA)},
			&orbitclient.EvidenceRefCreate{Kind: "note", Source: EvidenceSource(it.Evidence), Text: ptr(it.Evidence)})
		return err
	})
	if err != nil {
		return r.fail(it, "replay", err)
	}
	return nil
}

// transitionLive moves an issue across the done line as a live edit, for a
// status the file changed after the apply.
func (r *Runner) transitionLive(it *Item, issueID string, done bool, idem string) error {
	want := "todo"
	if done {
		want = "done"
	}
	page, _, err := r.Conn.C.ListIssueTransitions(r.Ctx, orbitclient.ListIssueTransitionsParams{IssueRef: issueID})
	if err != nil {
		return r.fail(it, "replay", err)
	}
	for _, t := range page.Items {
		if t.ToStatusCategory != want {
			continue
		}
		_, resp, err := r.Conn.C.GetIssue(r.Ctx, orbitclient.GetIssueParams{IssueRef: issueID})
		if err != nil {
			return r.fail(it, "replay", err)
		}
		body := &orbitclient.TransitionRequest{Transition: t.Key}
		if t.RequiresResolution {
			res := "done"
			if t.DefaultResolution != nil {
				res = *t.DefaultResolution
			}
			body.Resolution = &res
		}
		err = r.send(func() error {
			_, _, err := r.Conn.C.TransitionIssue(r.Ctx,
				orbitclient.TransitionIssueParams{IssueRef: issueID, IfMatch: resp.ETag, IdempotencyKey: idem}, body)
			return err
		})
		if err != nil {
			return r.fail(it, "replay", err)
		}
		return nil
	}
	return fmt.Errorf("%s (replay): the workflow offers no transition toward %s", it.Ref(), want)
}

// replayDocument rewrites a spec's or plan's body.
func (r *Runner) replayDocument(it *Item, e *Entry) error {
	d, resp, err := r.Conn.C.GetDocument(r.Ctx, orbitclient.GetDocumentParams{DocumentID: *e.ID})
	if err != nil {
		return r.fail(it, "replay", err)
	}
	if NormaliseMarkdown(stripMarker(d.BodyMarkdown)) == NormaliseMarkdown(it.Text) && d.Title == it.Title {
		return nil
	}
	err = r.send(func() error {
		_, _, err := r.Conn.C.UpdateDocument(r.Ctx,
			orbitclient.UpdateDocumentParams{DocumentID: *e.ID, IfMatch: resp.ETag},
			&orbitclient.DocumentUpdate{Title: &it.Title, BodyMarkdown: ptr(withMarker(it.Text, it.Ref()))})
		return err
	})
	if err != nil {
		return r.fail(it, "replay", err)
	}
	return nil
}
