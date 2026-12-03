package migrate

import (
	"encoding/json"
	"fmt"
	"sort"
	"time"

	"github.com/azrtydxb/kuvryn-orbit-go/orbitclient"

	"procoder/internal/orbit"
)

// sprintDays is the longest a sprint may span, start and end both
// counted: Orbit refuses a sprint of 56 days or more.
const sprintDays = 55

// sprintDates is the start and end date a sprint is started with, and a
// note for each value that was cut. A closed sprint ends on its close day;
// an open one ends on the date the operator stated (Item.End), and has none
// until it does.
func sprintDates(it *Item) (start, end time.Time, notes []string) {
	start = it.Events[0].At.Truncate(24 * time.Hour)
	if it.Done && !it.Closed.IsZero() {
		end = it.Closed.Truncate(24 * time.Hour)
	} else {
		end = it.End
	}
	if end.Before(start) {
		end = start
	}
	if it.Done && end.Sub(start) > sprintDays*24*time.Hour {
		notes = append(notes, fmt.Sprintf("%s: the sprint ran longer than Orbit's 56 days, so its end date is cut to day %d; the close time stays true", it.Path, sprintDays+1))
		end = start.AddDate(0, 0, sprintDays)
	}
	return start, end, notes
}

// SprintEnds applies the operator's --sprint-ends values (sprint id to
// YYYY-MM-DD) to the open sprints. Each open sprint needs one, and no date
// is ever invented: a missing, unparseable, early, over-long or unknown one
// is a problem naming the sprint.
func (inv *Inventory) SprintEnds(ends map[string]string) {
	used := map[string]bool{}
	for _, it := range inv.Items {
		if it.Kind != KSprint || it.Done || len(it.Events) == 0 {
			continue
		}
		raw, ok := ends[it.ID]
		if !ok {
			inv.problem(it, "is an open sprint with no end date — Orbit starts a sprint only with one, and none is invented: pass --sprint-ends %s=YYYY-MM-DD", it.ID)
			continue
		}
		used[it.ID] = true
		d, err := time.Parse("2006-01-02", raw)
		start := it.Events[0].At.Truncate(24 * time.Hour)
		switch {
		case err != nil:
			inv.problem(it, "--sprint-ends %s=%s is not a YYYY-MM-DD date", it.ID, raw)
		case d.Before(start):
			inv.problem(it, "--sprint-ends %s=%s is before the sprint's start, %s", it.ID, raw, start.Format("2006-01-02"))
		case d.Sub(start) > sprintDays*24*time.Hour:
			inv.problem(it, "--sprint-ends %s=%s is more than 56 days after the sprint's start, %s — Orbit's limit; it is refused, never cut", it.ID, raw, start.Format("2006-01-02"))
		default:
			it.End = d.UTC()
		}
	}
	var unknown []string
	for id := range ends {
		if !used[id] {
			unknown = append(unknown, id)
		}
	}
	sort.Strings(unknown)
	for _, id := range unknown {
		inv.Problems = append(inv.Problems, "--sprint-ends "+id+": names no open sprint")
	}
}

func (r *Runner) sprintCreate(it *Item) error {
	c := r.Conn
	body := &orbitclient.SprintCreate{BoardId: c.BoardID, Name: SprintName(it), Goal: ptr(SprintGoal(it)),
		OccurredAt: ptr(rfc(it.Events[0].At))}
	return r.create(it,
		func(idem string) (string, string, error) {
			var sp *orbitclient.Sprint
			err := r.send(func() (err error) {
				sp, _, err = c.C.CreateSprint(r.Ctx, orbitclient.CreateSprintParams{IdempotencyKey: idem}, body)
				return err
			})
			if err != nil {
				return "", "", err
			}
			return sp.Id, "", nil
		},
		func() (string, string, bool, error) {
			list, err := orbit.Pages(func(cur *string) ([]orbitclient.Sprint, string, error) {
				page, _, err := c.C.ListSprints(r.Ctx, orbitclient.ListSprintsParams{BoardId: ptr(c.BoardID), Cursor: cur})
				if err != nil {
					return nil, "", err
				}
				return page.Items, page.NextCursor, nil
			})
			if err != nil {
				return "", "", false, err
			}
			for _, sp := range list {
				if MarkerOf(sp.Goal) == it.Ref() {
					return sp.Id, "", true, nil
				}
			}
			return "", "", false, nil
		})
}

func (r *Runner) members(sprintID string) ([]orbitclient.SprintMember, error) {
	return orbit.Pages(func(cur *string) ([]orbitclient.SprintMember, string, error) {
		page, _, err := r.Conn.C.ListSprintIssues(r.Ctx, orbitclient.ListSprintIssuesParams{SprintID: sprintID, Cursor: cur})
		if err != nil {
			return nil, "", err
		}
		return page.Items, page.NextCursor, nil
	})
}

// sprintScope puts the stories committed to the sprint, and those it
// carried back out, in its scope — before it starts, so they are its
// baseline.
func (r *Runner) sprintScope(it *Item, e *Entry) error {
	if e.Has("scope") {
		return nil
	}
	have, err := r.members(*e.ID)
	if err != nil {
		return r.fail(it, "scope", err)
	}
	in := map[string]bool{}
	for _, m := range have {
		in[m.IssueId] = true
	}
	var add []string
	for _, ref := range append(append([]string{}, it.Committed...), it.CarriedOut...) {
		id, err := r.idOf(ref)
		if err != nil {
			return fmt.Errorf("%s (scope): %v", it.Ref(), err)
		}
		if !in[id] {
			add = append(add, id)
			in[id] = true
		}
	}
	for i := 0; i < len(add); i += 200 {
		chunk := add[i:min(i+200, len(add))]
		_, resp, err := r.Conn.C.GetSprint(r.Ctx, orbitclient.GetSprintParams{SprintID: *e.ID})
		if err != nil {
			return r.fail(it, "scope", err)
		}
		err = r.send(func() error {
			_, _, err := r.Conn.C.ChangeSprintScope(r.Ctx,
				orbitclient.ChangeSprintScopeParams{SprintID: *e.ID, IfMatch: resp.ETag, IdempotencyKey: r.key(e, "scope", fmt.Sprint(i))},
				&orbitclient.SprintScopeChange{Add: chunk})
			return err
		})
		if err != nil {
			return r.fail(it, "scope", err)
		}
	}
	return r.did(it, e, "scope")
}

func (r *Runner) sprintStart(it *Item, e *Entry) error {
	if e.Has("start") {
		return nil
	}
	sp, resp, err := r.Conn.C.GetSprint(r.Ctx, orbitclient.GetSprintParams{SprintID: *e.ID})
	if err != nil {
		return r.fail(it, "start", err)
	}
	if sp.State == "future" {
		start, end, _ := sprintDates(it)
		at := rfc(it.Events[0].At.Add(gap))
		err = r.send(func() error {
			_, _, err := r.Conn.C.StartSprint(r.Ctx,
				orbitclient.StartSprintParams{SprintID: *e.ID, IfMatch: resp.ETag, IdempotencyKey: r.key(e, "start")},
				&orbitclient.SprintStart{StartDate: start.Format("2006-01-02"), EndDate: end.Format("2006-01-02"), StartedAt: &at})
			return err
		})
		if err != nil {
			return r.fail(it, "start", err)
		}
	}
	return r.did(it, e, "start")
}

// sprintClose closes a finished sprint: its stories are done by now, and
// the ones it carried back are the unfinished set it hands to the backlog.
func (r *Runner) sprintClose(it *Item, e *Entry) error {
	if e.Has("close") || !it.Done {
		return nil
	}
	sp, resp, err := r.Conn.C.GetSprint(r.Ctx, orbitclient.GetSprintParams{SprintID: *e.ID})
	if err != nil {
		return r.fail(it, "close", err)
	}
	if sp.State != "closed" {
		have, err := r.members(*e.ID)
		if err != nil {
			return r.fail(it, "close", err)
		}
		unfinished := []string{}
		for _, m := range have {
			if m.RemovedAt == nil && m.StatusCategory != "done" {
				unfinished = append(unfinished, m.IssueId)
			}
		}
		dest, _ := json.Marshal(map[string]string{"kind": "backlog"})
		closed := rfc(it.Closed)
		body := &orbitclient.SprintClose{Destination: dest, ExpectedUnfinished: unfinished, ClosedAt: &closed}
		if retro := SprintRetro(it); retro != "" {
			body.RetrospectiveMarkdown = &retro
		}
		err = r.send(func() error {
			_, _, err := r.Conn.C.CloseSprint(r.Ctx,
				orbitclient.CloseSprintParams{SprintID: *e.ID, IfMatch: resp.ETag, IdempotencyKey: r.key(e, "close")}, body)
			return err
		})
		if err != nil {
			return r.fail(it, "close", err)
		}
	}
	return r.did(it, e, "close")
}

func (r *Runner) sprintUp(it *Item) error {
	if err := r.sprintCreate(it); err != nil {
		return err
	}
	e := r.Map.Items[it.Ref()]
	if err := r.sprintScope(it, e); err != nil {
		return err
	}
	return r.sprintStart(it, e)
}
