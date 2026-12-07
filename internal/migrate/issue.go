package migrate

import (
	"fmt"
	"sort"
	"time"

	"github.com/azrtydxb/kuvryn-orbit-go/orbitclient"

	"procoder/internal/orbit"
)

// issueCreate creates an epic, story, bug or todo with every field it needs
// in the one request, dated to its creation (ADR 0087: create, then the
// rest in date order, with no live write between).
func (r *Runner) issueCreate(it *Item) error {
	c := r.Conn
	body := &orbitclient.IssueCreate{
		ProjectId:           c.ProjectID,
		IssueTypeId:         c.Types[IssueType(it)],
		Summary:             IssueSummary(it),
		DescriptionMarkdown: ptr(IssueDescription(it)),
		Labels:              Labels(it),
		OccurredAt:          ptr(rfc(TimelineOf(it).Create)),
	}
	if it.Kind == KStory && it.Parent != "" {
		parent, err := r.idOf(it.Parent)
		if err != nil {
			return fmt.Errorf("%s: %v — its epic must be created first", it.Ref(), err)
		}
		body.ParentId = &parent
	}
	return r.create(it,
		func(idem string) (string, string, error) {
			var created *orbitclient.Issue
			err := r.send(func() (err error) {
				created, _, err = c.C.CreateIssue(r.Ctx, orbitclient.CreateIssueParams{IdempotencyKey: idem}, body)
				return err
			})
			if err != nil {
				return "", "", err
			}
			return created.Id, created.Key, nil
		},
		func() (string, string, bool, error) {
			id, ok := r.markers[Marker(it.Ref())]
			if !ok {
				return "", "", false, nil
			}
			iss, _, err := rd(r.Ctx, r.sleep, c.C.GetIssue, orbitclient.GetIssueParams{IssueRef: id})
			if err != nil {
				return "", "", false, err
			}
			return iss.Id, iss.Key, true, nil
		})
}

// issueCriteria writes a story's checklist, dated just after its creation.
func (r *Runner) issueCriteria(it *Item, e *Entry) error {
	if e.Has("criteria") {
		return nil
	}
	if initial := it.initial(); len(initial) > 0 {
		id := *e.ID
		list, resp, err := rd(r.Ctx, r.sleep, r.Conn.C.GetAcceptanceCriteria, orbitclient.GetAcceptanceCriteriaParams{IssueRef: id})
		if err != nil {
			return r.fail(it, "criteria", err)
		}
		// A checklist already holding these criteria was written by a run
		// that stopped before recording it; writing it again would be a
		// second live-looking write, and is not needed.
		if !sameCriteria(it, list, initial) {
			items := make([]orbitclient.AcceptanceCriterionInput, 0, len(initial))
			for _, i := range initial {
				items = append(items, orbitclient.AcceptanceCriterionInput{Statement: plainDoc(it.Criteria[i].Text), Required: ptr(true)})
			}
			tl := TimelineOf(it)
			err = r.send(func() error {
				_, _, err := r.Conn.C.ReplaceAcceptanceCriteria(r.Ctx,
					orbitclient.ReplaceAcceptanceCriteriaParams{IssueRef: id, IfMatch: resp.ETag},
					&orbitclient.AcceptanceChecklistReplace{Items: items, OccurredAt: ptr(rfc(tl.Checklist))})
				return err
			})
			if err != nil {
				return r.fail(it, "criteria", err)
			}
		}
	}
	return r.did(it, e, "criteria")
}

// sameCriteria is whether the list holds exactly the item's criteria at the
// given file indices, in order.
func sameCriteria(it *Item, list *orbitclient.AcceptanceChecklist, idx []int) bool {
	if len(list.Items) != len(idx) {
		return false
	}
	for n, c := range list.Items {
		if plain(c.Statement) != plain(plainDoc(it.Criteria[idx[n]].Text)) {
			return false
		}
	}
	return true
}

// issueStates decides each checked criterion, in order, each dated. A late
// criterion (Item.late) is not in the checklist yet; it is added, and
// decided, after the status changes.
func (r *Runner) issueStates(it *Item, e *Entry) error {
	if e.Has("states") {
		return nil
	}
	tl := TimelineOf(it)
	pos := map[int]int{} // file index -> position in the written checklist
	for n, i := range it.initial() {
		pos[i] = n
	}
	for i := e.Progress("states"); i < len(it.Criteria); i++ {
		n, written := pos[i]
		if st := it.Criteria[i].State(); written && st != "open" {
			list, resp, err := rd(r.Ctx, r.sleep, r.Conn.C.GetAcceptanceCriteria, orbitclient.GetAcceptanceCriteriaParams{IssueRef: *e.ID})
			if err != nil {
				return r.fail(it, "states", err)
			}
			if n >= len(list.Items) {
				return fmt.Errorf("%s (states): Orbit holds %d criteria, the file %d — they diverged", it.Ref(), len(list.Items), len(it.Criteria))
			}
			if list.Items[n].State != st {
				err = r.send(func() error {
					_, _, err := r.Conn.C.UpdateAcceptanceCriterion(r.Ctx,
						orbitclient.UpdateAcceptanceCriterionParams{IssueRef: *e.ID, CriterionID: list.Items[n].Id, IfMatch: resp.ETag},
						&orbitclient.AcceptanceCriterionPatch{State: ptr(st), OccurredAt: ptr(rfc(tl.States[i]))})
					return err
				})
				if err != nil {
					return r.fail(it, "states", err)
				}
			}
		}
		if i+1 < len(it.Criteria) {
			if err := r.progress(it, e, "states", i+1); err != nil {
				return err
			}
		}
	}
	return r.did(it, e, "states")
}

// issueTransitions moves the issue through every status change the file's
// history recorded, oldest first, each with its own time.
func (r *Runner) issueTransitions(it *Item, e *Entry) error {
	if e.Has("transitions") {
		return nil
	}
	tl := TimelineOf(it)
	for k := e.Progress("transitions"); k < len(tl.Transitions); k++ {
		if err := r.transitionTo(it, *e.ID, it.Events[k+1].Class, &tl.Transitions[k], r.key(e, "transition", fmt.Sprint(k))); err != nil {
			return err
		}
		if k+1 < len(tl.Transitions) {
			if err := r.progress(it, e, "transitions", k+1); err != nil {
				return err
			}
		}
	}
	if err := r.addLateCriteria(it, e, tl); err != nil {
		return err
	}
	return r.did(it, e, "transitions")
}

// addLateCriteria adds, oldest first, the criteria git first saw after the
// item's last done step, each as a dated write of the checklist on the day
// the line appeared, and decides the ones the file has not left open. That
// is what happened: the work was done against the criteria it had, and the
// later ones came with what was done next. A resumed run skips what is
// already there.
func (r *Runner) addLateCriteria(it *Item, e *Entry, tl Timeline) error {
	order := it.lateOrder()
	for _, i := range order {
		if err := r.addLateCriterion(it, e, tl, i); err != nil {
			return err
		}
	}
	decide := order[:0:0]
	for _, i := range order {
		if !tl.Late[i].Decide.IsZero() {
			decide = append(decide, i)
		}
	}
	sort.SliceStable(decide, func(a, b int) bool { return tl.Late[decide[a]].Decide.Before(tl.Late[decide[b]].Decide) })
	for _, i := range decide {
		if err := r.decideLateCriterion(it, e, tl, i); err != nil {
			return err
		}
	}
	return nil
}

// addLateCriterion writes the dated replace that adds criterion i, unless
// the checklist already holds it.
func (r *Runner) addLateCriterion(it *Item, e *Entry, tl Timeline, i int) error {
	list, resp, err := rd(r.Ctx, r.sleep, r.Conn.C.GetAcceptanceCriteria, orbitclient.GetAcceptanceCriteriaParams{IssueRef: *e.ID})
	if err != nil {
		return r.fail(it, "transitions", err)
	}
	want := plain(plainDoc(it.Criteria[i].Text))
	for _, c := range list.Items {
		if plain(c.Statement) == want {
			return nil
		}
	}
	// The whole checklist as it stands plus this criterion, in file order
	// among the ones already written; the written ones keep their IDs and
	// their states.
	items := make([]orbitclient.AcceptanceCriterionInput, 0, len(list.Items)+1)
	used := 0
	for j := range it.Criteria {
		if j == i {
			items = append(items, orbitclient.AcceptanceCriterionInput{Statement: plainDoc(it.Criteria[j].Text), Required: ptr(true)})
			continue
		}
		if used < len(list.Items) && plain(list.Items[used].Statement) == plain(plainDoc(it.Criteria[j].Text)) {
			c := list.Items[used]
			items = append(items, orbitclient.AcceptanceCriterionInput{Id: &c.Id, Statement: plainDoc(it.Criteria[j].Text), Required: ptr(true), State: ptr(c.State)})
			used++
		}
	}
	err = r.send(func() error {
		_, _, err := r.Conn.C.ReplaceAcceptanceCriteria(r.Ctx,
			orbitclient.ReplaceAcceptanceCriteriaParams{IssueRef: *e.ID, IfMatch: resp.ETag},
			&orbitclient.AcceptanceChecklistReplace{Items: items, OccurredAt: ptr(rfc(tl.Late[i].Add))})
		return err
	})
	if err != nil {
		return r.fail(it, "transitions", err)
	}
	return nil
}

// decideLateCriterion sets criterion i to the state the file gives it, dated
// by the commit git first saw it so.
func (r *Runner) decideLateCriterion(it *Item, e *Entry, tl Timeline, i int) error {
	list, resp, err := rd(r.Ctx, r.sleep, r.Conn.C.GetAcceptanceCriteria, orbitclient.GetAcceptanceCriteriaParams{IssueRef: *e.ID})
	if err != nil {
		return r.fail(it, "transitions", err)
	}
	want, st := plain(plainDoc(it.Criteria[i].Text)), it.Criteria[i].State()
	for _, c := range list.Items {
		if plain(c.Statement) != want {
			continue
		}
		if c.State == st {
			return nil
		}
		err = r.send(func() error {
			_, _, err := r.Conn.C.UpdateAcceptanceCriterion(r.Ctx,
				orbitclient.UpdateAcceptanceCriterionParams{IssueRef: *e.ID, CriterionID: c.Id, IfMatch: resp.ETag},
				&orbitclient.AcceptanceCriterionPatch{State: ptr(st), OccurredAt: ptr(rfc(tl.Late[i].Decide))})
			return err
		})
		if err != nil {
			return r.fail(it, "transitions", err)
		}
		return nil
	}
	return fmt.Errorf("%s (transitions): the checklist lost %q before it was decided", it.Ref(), firstLine(it.Criteria[i].Text, 40))
}

// categoryOf is the Orbit status category a class is reached by: open is
// the workflow's to-do category.
func categoryOf(class string) string {
	if class == classOpen {
		return "todo"
	}
	return class
}

// transitionTo moves an issue to the done or cancelled category (or back
// out of it) with the workflow's own transition. When no transition goes
// straight there it takes one intermediate step, a second later. A nil at is
// a live edit, which carries no time.
func (r *Runner) transitionTo(it *Item, issueID string, class string, at *time.Time, idem string) error {
	want := categoryOf(class)
	for hop := range 3 {
		iss, resp, err := rd(r.Ctx, r.sleep, r.Conn.C.GetIssue, orbitclient.GetIssueParams{IssueRef: issueID})
		if err != nil {
			return r.fail(it, "transitions", err)
		}
		if iss.StatusCategory == want {
			return nil
		}
		page, _, err := rd(r.Ctx, r.sleep, r.Conn.C.ListIssueTransitions, orbitclient.ListIssueTransitionsParams{IssueRef: issueID})
		if err != nil {
			return r.fail(it, "transitions", err)
		}
		var pick *orbitclient.Transition
		for i, t := range page.Items {
			if t.ToStatusCategory == want {
				pick = &page.Items[i]
				break
			}
		}
		if pick == nil && hop < 2 {
			for i, t := range page.Items {
				if t.ToStatusCategory != "done" && t.ToStatusCategory != "cancelled" && t.ToStatusCategory != iss.StatusCategory {
					pick = &page.Items[i]
					break
				}
			}
		}
		if pick == nil {
			return fmt.Errorf("%s (transitions): the workflow offers no transition from %q toward %s", it.Ref(), iss.Status, want)
		}
		var stepAt *time.Time
		if at != nil { // a historical write; a live edit passes no time
			t := at.Add(time.Duration(hop) * time.Second)
			stepAt = &t
		}
		body := transitionBody(pick, stepAt)
		err = r.send(func() error {
			_, _, err := r.Conn.C.TransitionIssue(r.Ctx,
				orbitclient.TransitionIssueParams{IssueRef: issueID, IfMatch: resp.ETag, IdempotencyKey: orbit.Key(idem, pick.Key)}, body)
			return err
		})
		if err != nil {
			return r.fail(it, "transitions", err)
		}
	}
	return fmt.Errorf("%s (transitions): still not %s after three steps", it.Ref(), want)
}

// issueEvidence carries the Evidence section as one note.
func (r *Runner) issueEvidence(it *Item, e *Entry) error {
	if e.Has("evidence") {
		return nil
	}
	if it.Evidence != "" {
		src := EvidenceSource(it.Evidence)
		have, err := orbit.Pages(func(cur *string) ([]orbitclient.EvidenceRef, string, error) {
			page, _, err := rd(r.Ctx, r.sleep, r.Conn.C.ListEvidenceRefs, orbitclient.ListEvidenceRefsParams{IssueRef: *e.ID, Cursor: cur})
			if err != nil {
				return nil, "", err
			}
			return page.Items, page.NextCursor, nil
		})
		if err != nil {
			return r.fail(it, "evidence", err)
		}
		found := false
		for _, h := range have {
			if h.Kind == "note" && h.Text != nil && *h.Text == it.Evidence {
				found = true
			}
		}
		if !found {
			at := rfc(TimelineOf(it).Evidence)
			err = r.send(func() error {
				_, _, err := r.Conn.C.CreateEvidenceRef(r.Ctx,
					orbitclient.CreateEvidenceRefParams{IssueRef: *e.ID, IdempotencyKey: r.key(e, "evidence")},
					&orbitclient.EvidenceRefCreate{Kind: "note", Source: src, Text: ptr(it.Evidence), OccurredAt: &at, CollectedAt: &at})
				return err
			})
			if err != nil {
				return r.fail(it, "evidence", err)
			}
		}
	}
	return r.did(it, e, "evidence")
}

// settle runs the operations that finish an issue: the criteria's
// decisions, the status changes, the evidence. They run after the issue is
// in its sprint, so the history reads create, scope, finish.
func (r *Runner) settle(it *Item) error {
	e := r.Map.Items[it.Ref()]
	if e == nil || e.State == StatePending {
		return fmt.Errorf("%s: cannot be finished before it is created", it.Ref())
	}
	if it.Kind == KStory || it.Kind == KTodo {
		if err := r.issueStates(it, e); err != nil {
			return err
		}
	}
	if err := r.issueTransitions(it, e); err != nil {
		return err
	}
	if it.Kind == KStory || it.Kind == KTodo {
		return r.issueEvidence(it, e)
	}
	return nil
}

// transitionBody is the request that takes a transition: its key, the
// resolution it requires (its default, else "done" — "wont_do" for one into
// the cancelled category, which is a drop and never a completion), and — for a historical
// write — when it happened. A live edit passes no time.
func transitionBody(pick *orbitclient.Transition, at *time.Time) *orbitclient.TransitionRequest {
	body := &orbitclient.TransitionRequest{Transition: pick.Key}
	if at != nil {
		body.OccurredAt = ptr(rfc(*at))
	}
	if pick.RequiresResolution {
		res := "done"
		if pick.ToStatusCategory == "cancelled" {
			res = "wont_do"
		}
		if pick.DefaultResolution != nil {
			res = *pick.DefaultResolution
		}
		body.Resolution = &res
	}
	return body
}
