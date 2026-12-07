package migrate

import (
	"fmt"

	"github.com/azrtydxb/kuvryn-orbit-go/orbitclient"

	"procoder/internal/orbit"
)

func (r *Runner) milestoneCreate(it *Item) error {
	c := r.Conn
	body := &orbitclient.MilestoneCreate{ProjectId: c.ProjectID, Name: it.Title, Outcome: ptr(MilestoneOutcome(it))}
	if t, ok := milestoneTarget(it); ok {
		body.TargetDate = &t
	}
	return r.create(it,
		func(idem string) (string, string, error) {
			var m *orbitclient.Milestone
			err := r.send(func() (err error) {
				m, _, err = c.C.CreateMilestone(r.Ctx, orbitclient.CreateMilestoneParams{IdempotencyKey: idem}, body)
				return err
			})
			if err != nil {
				return "", "", err
			}
			return m.Id, "", nil
		},
		func() (string, string, bool, error) {
			list, err := orbit.Pages(func(cur *string) ([]orbitclient.Milestone, string, error) {
				page, _, err := rd(r.Ctx, r.sleep, c.C.ListMilestones, orbitclient.ListMilestonesParams{ProjectId: c.ProjectID, Cursor: cur})
				if err != nil {
					return nil, "", err
				}
				return page.Items, page.NextCursor, nil
			})
			if err != nil {
				return "", "", false, err
			}
			for _, m := range list {
				if MarkerOf(m.Outcome) == it.Ref() {
					return m.Id, "", true, nil
				}
			}
			return "", "", false, nil
		})
}

// epicMilestone adds a finished epic to its milestone.
func (r *Runner) epicMilestone(it *Item, e *Entry) error {
	if e.Has("milestone") {
		return nil
	}
	if it.Parent != "" {
		mid, err := r.idOf(it.Parent)
		if err != nil {
			return fmt.Errorf("%s (milestone): %v", it.Ref(), err)
		}
		_, resp, err := rd(r.Ctx, r.sleep, r.Conn.C.GetMilestone, orbitclient.GetMilestoneParams{MilestoneID: mid})
		if err != nil {
			return r.fail(it, "milestone", err)
		}
		err = r.send(func() error {
			_, _, err := r.Conn.C.ChangeMilestoneIssues(r.Ctx,
				orbitclient.ChangeMilestoneIssuesParams{MilestoneID: mid, IfMatch: resp.ETag, IdempotencyKey: r.key(e, "milestone")},
				&orbitclient.ScopeChange{Add: []string{*e.ID}})
			return err
		})
		if err != nil {
			return r.fail(it, "milestone", err)
		}
	}
	return r.did(it, e, "milestone")
}

// reached is when a milestone was reached, and whether it was: the
// milestone says it is done, or every epic under it is.
func (r *Runner) reached(it *Item) (bool, string) {
	var epics, finished int
	var last string
	for _, o := range r.Inv.Items {
		if o.Kind == KEpic && o.Parent == it.Ref() {
			epics++
			if o.Done() {
				finished++
				if t := rfc(o.Closed); t > last {
					last = t
				}
			}
		}
	}
	switch {
	case it.Done() && !it.Closed.IsZero():
		return true, rfc(it.Closed)
	case epics > 0 && finished == epics:
		return true, last
	}
	return false, ""
}

func (r *Runner) milestoneReached(it *Item) error {
	e := r.Map.Items[it.Ref()]
	if e.Has("reached") {
		return nil
	}
	if ok, at := r.reached(it); ok {
		m, resp, err := rd(r.Ctx, r.sleep, r.Conn.C.GetMilestone, orbitclient.GetMilestoneParams{MilestoneID: *e.ID})
		if err != nil {
			return r.fail(it, "reached", err)
		}
		if m.State != "reached" {
			err = r.send(func() error {
				_, _, err := r.Conn.C.UpdateMilestone(r.Ctx,
					orbitclient.UpdateMilestoneParams{MilestoneID: *e.ID, IfMatch: resp.ETag},
					&orbitclient.MilestoneUpdate{State: ptr("reached"), OccurredAt: &at})
				return err
			})
			if err != nil {
				return r.fail(it, "reached", err)
			}
		}
	}
	return r.did(it, e, "reached")
}
