package migrate

import (
	"encoding/json"
	"fmt"
	"sort"
	"time"

	"github.com/azrtydxb/kuvryn-orbit-go/orbitclient"

	"procoder/internal/orbit"
)

// sprintDays is how far after its start a sprint may end: Orbit's 56-day
// limit counts both dates, so the end is at most start + 55 days.
const sprintDays = 55

// sprintDates is the start and end date a sprint is started with. A closed
// sprint ends on its close day, an open one on the date the operator stated
// (Item.End). Nothing is cut: a closed sprint Orbit cannot hold is a problem
// the dry run reports (see limits).
func sprintDates(it *Item) (start, end time.Time) {
	start = it.Events[0].At.Truncate(24 * time.Hour)
	if it.Done() && !it.Closed.IsZero() {
		end = it.Closed.Truncate(24 * time.Hour)
	} else {
		end = it.End
	}
	if end.Before(start) {
		end = start
	}
	return start, end
}

// SprintEnds applies the operator's --sprint-ends values (sprint id to
// YYYY-MM-DD) to the open sprints. Each open sprint needs one, and no date
// is ever invented: a missing, unparseable, early, over-long or unknown one
// is a problem naming the sprint.
func (inv *Inventory) SprintEnds(ends map[string]string) {
	used := map[string]bool{}
	for _, it := range inv.Items {
		if it.Kind != KSprint || it.Done() || len(it.Events) == 0 {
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
			inv.problem(it, "--sprint-ends %s=%s is more than 55 days after the sprint's start, %s — Orbit's 56-day limit counts both dates; it is refused, never cut", it.ID, raw, start.Format("2006-01-02"))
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
				page, _, err := rd(r.Ctx, r.sleep, c.C.ListSprints, orbitclient.ListSprintsParams{BoardId: ptr(c.BoardID), Cursor: cur})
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
		page, _, err := rd(r.Ctx, r.sleep, r.Conn.C.ListSprintIssues, orbitclient.ListSprintIssuesParams{SprintID: sprintID, Cursor: cur})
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
		_, resp, err := rd(r.Ctx, r.sleep, r.Conn.C.GetSprint, orbitclient.GetSprintParams{SprintID: *e.ID})
		if err != nil {
			return r.fail(it, "scope", err)
		}
		err = r.send(func() error {
			_, _, err := r.Conn.C.ChangeSprintScope(r.Ctx,
				orbitclient.ChangeSprintScopeParams{SprintID: *e.ID, IfMatch: resp.ETag, IdempotencyKey: r.key(e, "scope", orbit.Key(chunk...))},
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
	sp, resp, err := rd(r.Ctx, r.sleep, r.Conn.C.GetSprint, orbitclient.GetSprintParams{SprintID: *e.ID})
	if err != nil {
		return r.fail(it, "start", err)
	}
	if sp.State == "future" {
		start, end := sprintDates(it)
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
	if e.Has("close") || !it.Done() {
		return nil
	}
	sp, resp, err := rd(r.Ctx, r.sleep, r.Conn.C.GetSprint, orbitclient.GetSprintParams{SprintID: *e.ID})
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
			// Orbit's close expects exactly the unfinished members: a done or
			// a cancelled one finished in the sprint and is not among them.
			if m.RemovedAt == nil && classOf(m.StatusCategory) == classOpen {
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

// Against checks the inventory against what an earlier run already did.
// Orbit refuses a scope change on a closed sprint, so a story committed to a
// sprint that was migrated and closed, and that the run never scoped into it,
// can never be added: it is a problem naming both.
func (inv *Inventory) Against(m *Map) {
	for _, sp := range inv.Items {
		if sp.Kind != KSprint {
			continue
		}
		e := m.Items[sp.Ref()]
		if e == nil || !e.Has("scope") || !e.Has("start") || !sp.Done() {
			continue
		}
		for _, ref := range append(append([]string{}, sp.Committed...), sp.CarriedOut...) {
			if m.Items[ref] == nil {
				inv.problem(inv.Find(ref), "is committed to %s, which was already migrated and closed — Orbit refuses a scope change on a closed sprint, so it cannot be added; commit it to another sprint or leave it in the backlog", sp.Ref())
			}
		}
	}
}
