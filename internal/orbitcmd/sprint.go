package orbitcmd

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/azrtydxb/kuvryn-orbit-go/orbitclient"

	"procoder/internal/orbit"
	"procoder/internal/textutil"
)

// strandedName is the name sprint open gives a sprint: NNN-<slug>.
var strandedName = regexp.MustCompile(`^\d{3}-`)

// maxSprintDays is the longest sprint Orbit starts (422
// sprint_dates_invalid), both dates counted: a sprint starting today ends
// at most maxSprintDays-1 days from now.
const maxSprintDays = 56

// Sprints is the sprint lifecycle in Orbit mode (spec orbit-backend
// [S-9]): one active sprint on the configured board, scope changed by pull
// and carry, a close that refuses to hide unfinished work. The
// retrospective is written in Orbit, by a person; procoder only reads it.
type Sprints struct {
	Ctx      context.Context
	Conn     *orbit.Conn
	Out      func(string)
	RetroOff bool // [sprint] retro = "off"
	// Today is the date sprints start on; time.Now in production.
	Today func() time.Time
}

func (sp *Sprints) today() time.Time {
	if sp.Today != nil {
		return sp.Today()
	}
	return time.Now().UTC()
}

// active is the board's active sprint, nil when none.
func (sp *Sprints) active() (*orbitclient.Sprint, error) {
	list, err := boardSprints(sp.Ctx, sp.Conn, "active")
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return &list[0], nil
}

// Open creates and starts a sprint. ends is required: Orbit starts a
// sprint only with an end date, and procoder does not invent one.
func (sp *Sprints) Open(goal, ends string, keys ...string) int {
	out := sp.Out
	if strings.TrimSpace(goal) == "" || textutil.Slug(goal) == "" {
		out("a sprint needs a goal — `procoder sprint open <goal words...> --ends YYYY-MM-DD`")
		return 2
	}
	end, err := time.Parse("2006-01-02", ends)
	if err != nil {
		out("Orbit starts a sprint only with an end date — pass --ends YYYY-MM-DD (procoder does not invent one)")
		return 2
	}
	today := sp.today()
	start := today.Format("2006-01-02")
	if ends < start {
		out("--ends " + ends + " is before today (" + start + ")")
		return 2
	}
	// Orbit refuses a sprint longer than 56 days, counting both the start
	// and the end date. Refused here, before
	// anything is created: refused at start, it would leave a future
	// sprint behind for every retry.
	if days := int(end.Sub(time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, time.UTC)).Hours() / 24); days >= maxSprintDays {
		out(fmt.Sprintf("--ends %s is %d days away; Orbit runs a sprint for at most %d days, today and the end date included, so --ends may be at most %d days away", ends, days, maxSprintDays, maxSprintDays-1))
		return 2
	}
	all, err := boardSprints(sp.Ctx, sp.Conn, "")
	if err != nil {
		return NotChecked(out, "sprint open", err)
	}
	var last, stranded *orbitclient.Sprint
	slug := textutil.Slug(goal)
	for i := range all {
		s := &all[i]
		// A sprint created by an earlier open whose start failed: start it
		// rather than strand a second one beside it.
		if s.State == "future" && s.Goal == goal && strandedName.MatchString(s.Name) &&
			strings.TrimLeft(s.Name, "0123456789") == "-"+slug {
			stranded = s
		}
		if s.State == "active" {
			out("sprint " + s.Name + " is still active — one sprint at a time; close it with `procoder sprint close` first")
			return 1
		}
		if s.State == "closed" && (last == nil || deref(s.ClosedAt) > deref(last.ClosedAt)) {
			last = s
		}
	}
	if last != nil && !sp.RetroOff && strings.TrimSpace(plainText(last.Retrospective)) == "" {
		out("sprint " + last.Name + " closed without a retrospective — write it in Orbit on that sprint first " +
			"(procoder never writes it; [sprint] retro = \"off\" turns this gate off)")
		return 1
	}
	// The stories this sprint commits to, judged before anything is
	// created: one that cannot be committed refuses the whole open, so a
	// refusal leaves no sprint behind.
	// A stranded sprint already holds what the failed open added: those
	// stories start with it too, so they are judged and named like the
	// ones given now — a story that went done since is not committed
	// silently.
	if stranded != nil {
		members, err := sprintMembers(sp.Ctx, sp.Conn, stranded.Id)
		if err != nil {
			return NotChecked(out, "sprint open", err)
		}
		for _, m := range members {
			keys = append(keys, m.IssueKey)
		}
	}
	stories, ok := sp.committable(keys, stranded)
	if !ok {
		out("sprint not opened — nothing was created")
		return 1
	}
	created := stranded
	name := ""
	if created != nil {
		name = created.Name
	} else {
		name = fmt.Sprintf("%03d-%s", len(all)+1, slug)
		created, _, err = sp.Conn.C.CreateSprint(sp.Ctx,
			orbitclient.CreateSprintParams{IdempotencyKey: orbit.Key(sp.Conn.BoardID, "sprint", name)},
			&orbitclient.SprintCreate{BoardId: sp.Conn.BoardID, Name: name, Goal: ptr(goal)})
		if err != nil {
			out("sprint not created: " + orbit.Describe(err))
			return 1
		}
	}
	// Added while the sprint is planned, Orbit counts them as committed at
	// start; added after StartSprint, every one is a late add, and the
	// sprint's committed scope and velocity read as nothing planned.
	var add, pulled []string
	for _, it := range stories {
		if it.SprintId == nil || *it.SprintId != created.Id {
			add = append(add, it.Id)
		}
		pulled = append(pulled, it.Key)
	}
	if len(add) > 0 {
		if err := sp.scope(created, add, nil); err != nil {
			out("sprint " + name + " created but its stories were not added (" + orbit.Describe(err) +
				") — not started; rerun the same `procoder sprint open` to finish it")
			return 1
		}
	}
	_, resp, err := sp.Conn.C.GetSprint(sp.Ctx, orbitclient.GetSprintParams{SprintID: created.Id})
	if err != nil {
		out("sprint " + name + " created but not started: " + orbit.Describe(err) + " — start it in Orbit")
		return 1
	}
	if _, _, err := sp.Conn.C.StartSprint(sp.Ctx,
		orbitclient.StartSprintParams{SprintID: created.Id, IfMatch: resp.ETag, IdempotencyKey: orbit.Key(created.Id, "start")},
		&orbitclient.SprintStart{StartDate: start, EndDate: end.Format("2006-01-02")}); err != nil {
		out("sprint " + name + " created but not started: " + orbit.Describe(err) + " — start it in Orbit")
		return 1
	}
	if len(pulled) > 0 {
		out("sprint " + name + " started, ends " + ends + ", with " + strings.Join(pulled, ", ") +
			" committed at start — a later `procoder sprint pull` is a late add")
		return 0
	}
	out("sprint " + name + " started, ends " + ends + " — pull the stories this goal needs with `procoder sprint pull <KEY>...`" +
		" (stories named on `sprint open` count as committed at start; pulled now, they are late adds)")
	return 0
}

// committable reads each story an open names and refuses, by name, one
// that does not exist, is done, or is already in another open sprint. A
// story already in the stranded sprint being resumed is fine. ok is false
// when any was refused.
func (sp *Sprints) committable(keys []string, stranded *orbitclient.Sprint) ([]orbitclient.Issue, bool) {
	var stories []orbitclient.Issue
	ok := true
	seen := map[string]bool{}
	for _, k := range keys {
		it, _, err := sp.Conn.C.GetIssue(sp.Ctx, orbitclient.GetIssueParams{IssueRef: k})
		switch {
		case err != nil:
			sp.Out(k + " cannot be committed: " + orbit.Describe(err))
			ok = false
		case finished(*it):
			sp.Out(k + " cannot be committed: already " + it.StatusCategory + " — nothing to commit to")
			ok = false
		case it.SprintId != nil && (stranded == nil || *it.SprintId != stranded.Id):
			sp.Out(k + " cannot be committed: it is already in another sprint — carry it out of that one first")
			ok = false
		case !seen[it.Id]:
			seen[it.Id] = true
			stories = append(stories, *it)
		}
	}
	return stories, ok
}

// scope adds or removes issues from the active sprint, with If-Match.
func (sp *Sprints) scope(active *orbitclient.Sprint, add, remove []string) error {
	_, resp, err := sp.Conn.C.GetSprint(sp.Ctx, orbitclient.GetSprintParams{SprintID: active.Id})
	if err != nil {
		return err
	}
	change := &orbitclient.SprintScopeChange{Add: add, Remove: remove}
	_, _, err = sp.Conn.C.ChangeSprintScope(sp.Ctx,
		orbitclient.ChangeSprintScopeParams{SprintID: active.Id, IfMatch: resp.ETag,
			IdempotencyKey: orbit.Key(active.Id, "scope", strings.Join(add, ","), strings.Join(remove, ","), resp.ETag)},
		change)
	return err
}

// Pull commits stories to the active sprint.
func (sp *Sprints) Pull(keys []string) int {
	out := sp.Out
	active, err := sp.active()
	if err != nil {
		return NotChecked(out, "sprint pull", err)
	}
	if active == nil {
		out("no active sprint — `procoder sprint open <goal> --ends YYYY-MM-DD` starts one")
		return 1
	}
	// Each story is judged on its own, as in file mode: a bad key is
	// refused by name and the rest still pull.
	var ids, pulled []string
	code := 0
	for _, k := range keys {
		it, _, err := sp.Conn.C.GetIssue(sp.Ctx, orbitclient.GetIssueParams{IssueRef: k})
		switch {
		case err != nil:
			out(k + " not pulled: " + orbit.Describe(err))
			code = 1
		case finished(*it):
			out(k + " not pulled: already " + it.StatusCategory + " — nothing to commit to")
			code = 1
		case it.SprintId != nil && *it.SprintId == active.Id:
			out(k + " is already in sprint " + active.Name)
		default:
			ids = append(ids, it.Id)
			pulled = append(pulled, k)
		}
	}
	if len(ids) == 0 {
		return code
	}
	if err := sp.scope(active, ids, nil); err != nil {
		return sp.scopeRefused(err)
	}
	out(fmt.Sprintf("pulled %s into sprint %s", strings.Join(pulled, ", "), active.Name))
	return code
}

func (sp *Sprints) scopeRefused(err error) int {
	switch orbit.Code(err) {
	case "precondition_failed":
		sp.Out("the sprint changed in Orbit since read; rerun")
	case "issue_in_other_sprint":
		sp.Out("already committed to another open sprint — carry it out of that one first")
	default:
		sp.Out("sprint scope not changed: " + orbit.Describe(err))
	}
	return 1
}

// Carry takes a story out of the active sprint with a reason, which stays
// with the story under `## Carried` in its description: procoder writes
// no comments.
func (sp *Sprints) Carry(key, reason string) int {
	out := sp.Out
	if strings.TrimSpace(reason) == "" {
		out("a carry needs a reason — `procoder sprint carry <KEY> <reason...>`")
		return 2
	}
	active, err := sp.active()
	if err != nil {
		return NotChecked(out, "sprint carry", err)
	}
	if active == nil {
		out("no active sprint to carry from")
		return 1
	}
	it, resp, err := sp.Conn.C.GetIssue(sp.Ctx, orbitclient.GetIssueParams{IssueRef: key})
	if err != nil {
		return NotChecked(out, key, err)
	}
	if it.SprintId == nil || *it.SprintId != active.Id {
		out(key + " is not in sprint " + active.Name)
		return 1
	}
	// A submitted story is Orbit's to hold until its reviewer decides: every
	// agent write to it is refused (fence_required, or claim_not_current
	// with the fence), and Orbit has no way to take a submission back.
	// Say so, instead of relaying the refusal of the first write.
	if pending, err := (&Closer{Ctx: sp.Ctx, Conn: sp.Conn}).awaitingReview(it.Id); err != nil {
		return NotChecked(out, key, err)
	} else if pending {
		out(key + " is submitted and awaiting review — Orbit holds it until a reviewer approves or requests changes, so it cannot be carried before then; " + reviewerNote)
		return 1
	}
	// The reason first: a carry whose reason was lost is the silent kind
	// this command exists to prevent. If the scope change then fails, the
	// reason is still true and the rerun finds it already written.
	line := fmt.Sprintf("%s, from sprint %s: %s", sp.today().Format("2006-01-02"), active.Name, strings.TrimSpace(reason))
	desc := withCarried(it.Description, line)
	if _, _, err := sp.Conn.C.UpdateIssue(sp.Ctx, orbitclient.UpdateIssueParams{IssueRef: it.Id, IfMatch: resp.ETag},
		&orbitclient.IssueUpdate{Description: desc}); err != nil {
		if orbit.Code(err) == "precondition_failed" {
			out(key + " changed in Orbit since read; rerun")
			return 1
		}
		out(key + ": the carry reason was not written (" + orbit.Describe(err) + ") — nothing was carried")
		return 1
	}
	if err := sp.scope(active, nil, []string{it.Id}); err != nil {
		return sp.scopeRefused(err)
	}
	out("carried " + key + " out of sprint " + active.Name + " — the reason is under ## Carried in its description")
	return 0
}

// withCarried is doc with line added under a "Carried" heading, created
// when absent. The rest of the document is kept node for node: rewriting
// it from plain text would throw away its formatting.
func withCarried(doc *orbitclient.RichTextDoc, line string) *orbitclient.RichTextDoc {
	out := &orbitclient.RichTextDoc{Schema: docSchema}
	if doc != nil {
		out.Content = append(out.Content, doc.Content...)
	}
	has := false
	for _, n := range out.Content {
		if n.Type == "heading" && nodeText(n) == "Carried" {
			has = true
		}
		if has && n.Type == "paragraph" && nodeText(n) == line {
			return out // a rerun after the scope change failed: already written
		}
	}
	if !has {
		level, _ := json.Marshal(2)
		out.Content = append(out.Content, orbitclient.RichTextNode{Type: "heading",
			Attrs:   map[string]json.RawMessage{"level": level},
			Content: []orbitclient.RichTextNode{{Type: "text", Text: ptr("Carried")}}})
	}
	out.Content = append(out.Content, orbitclient.RichTextNode{Type: "paragraph",
		Content: []orbitclient.RichTextNode{{Type: "text", Text: ptr(line)}}})
	return out
}

// Status prints the active sprint and where each committed story stands.
func (sp *Sprints) Status() int {
	out := sp.Out
	active, err := sp.active()
	if err != nil {
		return NotChecked(out, "sprint status", err)
	}
	if active == nil {
		out("no active sprint — `procoder sprint open <goal> --ends YYYY-MM-DD` starts one")
		return 0
	}
	members, err := sprintMembers(sp.Ctx, sp.Conn, active.Id)
	if err != nil {
		return NotChecked(out, "sprint status", err)
	}
	doneN, droppedN := 0, 0
	for _, m := range members {
		switch m.StatusCategory {
		case "done":
			doneN++
		case "cancelled":
			droppedN++
		}
	}
	progress := fmt.Sprintf("%d of %d stories done", doneN, len(members))
	if droppedN > 0 {
		progress += fmt.Sprintf(", %d cancelled", droppedN)
	}
	out(fmt.Sprintf("sprint %s  %s — %s, ends %s", active.Name, active.Goal, progress, deref(active.EndDate)))
	sort.SliceStable(members, func(a, b int) bool { return members[a].IssueKey < members[b].IssueKey })
	for _, m := range members {
		mark := " "
		switch m.StatusCategory {
		case "done":
			mark = "x"
		case "cancelled":
			mark = "-"
		}
		out(fmt.Sprintf("  [%s] %s  %s", mark, m.IssueKey, m.StatusCategory))
	}
	return 0
}

// Close closes the active sprint. It refuses while a committed story is
// neither done nor carried out, naming any that is waiting on a review —
// Orbit counts a submitted-but-unapproved story as unfinished, and so does
// procoder. With nothing unfinished, it closes with destination backlog
// and expectedUnfinished as read (empty), so a story added in Orbit since
// the read makes Orbit refuse rather than silently move it.
func (sp *Sprints) Close() int {
	out := sp.Out
	active, err := sp.active()
	if err != nil {
		return NotChecked(out, "sprint close", err)
	}
	if active == nil {
		out("no active sprint to close")
		return 1
	}
	members, err := sprintMembers(sp.Ctx, sp.Conn, active.Id)
	if err != nil {
		return NotChecked(out, "sprint close", err)
	}
	var unfinished []string
	waiting := false
	cl := &Closer{Ctx: sp.Ctx, Conn: sp.Conn}
	for _, m := range members {
		// Orbit's close expects only the unfinished: a cancelled member is
		// finished, as a done one is.
		if finishedCategory(m.StatusCategory) {
			continue
		}
		why := "neither done nor carried"
		if pending, err := cl.awaitingReview(m.IssueId); err == nil && pending {
			why = "submitted, awaiting review in Orbit"
			waiting = true
		}
		unfinished = append(unfinished, m.IssueKey+" — "+why)
	}
	if len(unfinished) > 0 {
		out("sprint " + active.Name + " stays ACTIVE — committed stories are unfinished:")
		for _, u := range unfinished {
			out("  - " + u)
		}
		out("  finish each, or `procoder sprint carry <KEY> <reason>` it back to the backlog")
		if waiting {
			out("  a story awaiting review is decided by its reviewer in Orbit and cannot be carried while it waits; " + reviewerNote)
		}
		return 1
	}
	_, resp, err := sp.Conn.C.GetSprint(sp.Ctx, orbitclient.GetSprintParams{SprintID: active.Id})
	if err != nil {
		return NotChecked(out, "sprint close", err)
	}
	dest, _ := json.Marshal(map[string]string{"kind": "backlog"})
	if _, _, err := sp.Conn.C.CloseSprint(sp.Ctx,
		orbitclient.CloseSprintParams{SprintID: active.Id, IfMatch: resp.ETag, IdempotencyKey: orbit.Key(active.Id, "close")},
		&orbitclient.SprintClose{Destination: dest, ExpectedUnfinished: []string{}}); err != nil {
		switch orbit.Code(err) {
		case "sprint_scope_changed", "precondition_failed":
			out("the sprint changed in Orbit since read; rerun")
		default:
			out("sprint not closed: " + orbit.Describe(err))
		}
		return 1
	}
	tally := fmt.Sprintf("%d stories done", len(members))
	if n := cancelledCount(members); n > 0 {
		tally = fmt.Sprintf("%d stories done, %d cancelled", len(members)-n, n)
	}
	out(fmt.Sprintf("sprint %s closed — %s. Write its retrospective in Orbit: the next `sprint open` reads it", active.Name, tally))
	return 0
}

// reviewerNote is the one thing about Orbit's review a person needs before
// waiting on it: who may decide is the project's agent policy, and where it
// allows agent review a rerun close decides it without anyone.
const reviewerNote = "who may decide is the project's agent policy in Orbit — where it allows agent review, rerun the close and the agent approves its own submission"

// cancelledCount is how many members were dropped rather than done.
func cancelledCount(members []orbitclient.SprintMember) int {
	n := 0
	for _, m := range members {
		if m.StatusCategory == "cancelled" {
			n++
		}
	}
	return n
}
