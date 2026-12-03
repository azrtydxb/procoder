package migrate

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/azrtydxb/kuvryn-orbit-go/orbitclient"

	"procoder/internal/orbit"
)

// sprintDays is the longest a sprint may span, start and end both
// counted: Orbit refuses a sprint of 56 days or more.
const sprintDays = 55

// activeSprintDays is the length an unclosed sprint is given: procoder
// sprints carry no end date, and Orbit requires one to start a sprint.
const activeSprintDays = 14

// sprintDates is the start and end date a sprint is started with, and a
// note for each value the file did not state.
func sprintDates(it *Item) (start, end time.Time, notes []string) {
	start = it.Events[0].At.Truncate(24 * time.Hour)
	if it.Done && !it.Closed.IsZero() {
		end = it.Closed.Truncate(24 * time.Hour)
	} else {
		end = start.AddDate(0, 0, activeSprintDays)
		notes = append(notes, fmt.Sprintf("%s: an open sprint has no end date; Orbit requires one, so it is given %d days", it.Path, activeSprintDays))
	}
	if end.Before(start) {
		end = start
	}
	if end.Sub(start) > sprintDays*24*time.Hour {
		notes = append(notes, fmt.Sprintf("%s: the sprint ran longer than Orbit's 56 days, so its end date is cut to day %d; the close time stays true", it.Path, sprintDays+1))
		end = start.AddDate(0, 0, sprintDays)
	}
	return start, end, notes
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
