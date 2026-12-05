package orbitcmd

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/azrtydxb/kuvryn-orbit-go/orbitclient"

	"procoder/internal/config"
	"procoder/internal/orbit"
)

// TodoLabel marks the issues that are procoder todos: standalone work, an
// Orbit task with no parent.
const TodoLabel = "procoder-todo"

// project is one read of everything the list and the board show. A read
// that fails is an error the caller prints as NOT checked — never an
// empty project, which would read as "nothing open".
type project struct {
	issues     []orbitclient.Issue
	milestones []orbitclient.Milestone
	active     *orbitclient.Sprint
	sprintName map[string]string
}

func readProject(ctx context.Context, c *orbit.Conn) (*project, error) {
	p := &project{sprintName: map[string]string{}}
	var err error
	if p.issues, err = allIssues(ctx, c, orbitclient.ListIssuesParams{ProjectId: ptr(c.ProjectID)}); err != nil {
		return nil, err
	}
	if p.milestones, err = milestones(ctx, c); err != nil {
		return nil, err
	}
	sprints, err := boardSprints(ctx, c, "")
	if err != nil {
		return nil, err
	}
	for i := range sprints {
		p.sprintName[sprints[i].Id] = sprints[i].Name
		if sprints[i].State == "active" && p.active == nil {
			p.active = &sprints[i]
		}
	}
	return p, nil
}

// allIssues pages through listIssues until Orbit says there is no more.
func allIssues(ctx context.Context, c *orbit.Conn, params orbitclient.ListIssuesParams) ([]orbitclient.Issue, error) {
	return orbit.Pages(func(cur *string) ([]orbitclient.Issue, string, error) {
		params.Cursor = cur
		page, _, err := c.C.ListIssues(ctx, params)
		if err != nil {
			return nil, "", err
		}
		return page.Items, page.NextCursor, nil
	})
}

// milestones is every milestone of the project.
func milestones(ctx context.Context, c *orbit.Conn) ([]orbitclient.Milestone, error) {
	return orbit.Pages(func(cur *string) ([]orbitclient.Milestone, string, error) {
		page, _, err := c.C.ListMilestones(ctx, orbitclient.ListMilestonesParams{ProjectId: c.ProjectID, Cursor: cur})
		if err != nil {
			return nil, "", err
		}
		return page.Items, page.NextCursor, nil
	})
}

// boardSprints is every sprint on the configured board, in one state when
// state is not "".
func boardSprints(ctx context.Context, c *orbit.Conn, state string) ([]orbitclient.Sprint, error) {
	params := orbitclient.ListSprintsParams{BoardId: ptr(c.BoardID)}
	if state != "" {
		params.State = ptr(state)
	}
	return orbit.Pages(func(cur *string) ([]orbitclient.Sprint, string, error) {
		params.Cursor = cur
		page, _, err := c.C.ListSprints(ctx, params)
		if err != nil {
			return nil, "", err
		}
		return page.Items, page.NextCursor, nil
	})
}

// kindOf is procoder's word for an issue: epic, story, bug, todo, or task
// for an Orbit task that procoder did not create as a todo.
func (c connTypes) kindOf(it orbitclient.Issue) string {
	switch it.IssueTypeId {
	case c["epic"]:
		return "epic"
	case c["bug"]:
		return "bug"
	case c["task"]:
		if hasLabel(it, TodoLabel) {
			return "todo"
		}
		return "task"
	}
	return "story"
}

type connTypes map[string]string

func hasLabel(it orbitclient.Issue, label string) bool {
	for _, l := range it.Labels {
		if l == label {
			return true
		}
	}
	return false
}

func severity(it orbitclient.Issue) string {
	for _, l := range it.Labels {
		if s, ok := strings.CutPrefix(l, "severity-"); ok {
			return s
		}
	}
	return "s?"
}

// finishedCategory is whether a status category is an end: done, or
// cancelled (dropped — finished but not delivered). Every reader that asks
// "is anything left to do here" uses it, so a cancelled story does not read
// as work in progress, or as something a close should try to complete.
func finishedCategory(category string) bool { return category == "done" || category == "cancelled" }

func finished(it orbitclient.Issue) bool { return finishedCategory(it.StatusCategory) }

// NotChecked prints the line an unreadable Orbit gets and returns 1.
func NotChecked(out func(string), what string, err error) int {
	d := orbit.Describe(err)
	if rest, ok := strings.CutPrefix(d, "Orbit: not checked "); ok {
		out(what + " NOT checked " + rest) // "(timeout)", not "— not checked (timeout)"
	} else {
		out(what + " NOT checked — " + strings.TrimPrefix(d, "Orbit: "))
	}
	return 1
}

// List prints every milestone and issue on one line, open before done,
// the file-mode shape with Orbit keys as IDs.
func List(ctx context.Context, c *orbit.Conn, out func(string)) int {
	p, err := readProject(ctx, c)
	if err != nil {
		return NotChecked(out, "backlog", err)
	}
	if len(p.issues) == 0 && len(p.milestones) == 0 {
		out("the backlog in " + c.ProjectKey + " is empty — `procoder backlog epic <title>` drafts one to push")
		return 0
	}
	for _, m := range p.milestones {
		out(fmt.Sprintf("  [%s %s]  milestone  %s  %s", m.State, targetOf(m), m.Id, m.Name))
	}
	types := connTypes(c.Types)
	issues := append([]orbitclient.Issue(nil), p.issues...)
	sort.SliceStable(issues, func(a, b int) bool { return !finished(issues[a]) && finished(issues[b]) })
	for _, it := range issues {
		out(fmt.Sprintf("  [%s]  %s  %s  %s", it.StatusCategory, types.kindOf(it), it.Key, it.Summary))
	}
	return 0
}

// Board prints the tree: each milestone with its epics, each epic with its
// stories, then the epics no milestone holds, then stories without an epic.
// Membership is read through listMilestoneIssues (API 0.7.0); an epic is
// printed once, under the first milestone that holds it.
func Board(ctx context.Context, c *orbit.Conn, out func(string)) int {
	p, err := readProject(ctx, c)
	if err != nil {
		return NotChecked(out, "board", err)
	}
	types := connTypes(c.Types)
	var epics, stories []orbitclient.Issue
	for _, it := range p.issues {
		switch types.kindOf(it) {
		case "epic":
			epics = append(epics, it)
		case "story", "bug":
			stories = append(stories, it)
		}
	}
	if len(epics) == 0 && len(stories) == 0 && len(p.milestones) == 0 {
		out("the backlog in " + c.ProjectKey + " is empty — `procoder backlog epic <title>` drafts one to push")
		return 0
	}
	epicIDs := map[string]bool{}
	for _, e := range epics {
		epicIDs[e.Id] = true
	}
	printed := map[string]bool{}
	epic := func(e orbitclient.Issue, indent string) {
		printed[e.Id] = true
		out(fmt.Sprintf("%sEPIC %s — %s  [%s]", indent, e.Key, e.Summary, e.StatusCategory))
		for _, s := range stories {
			if s.ParentId != nil && *s.ParentId == e.Id {
				out(indent + p.storyLine(types, s))
			}
		}
	}
	code := 0
	for _, m := range p.milestones {
		out(fmt.Sprintf("MILESTONE %s — target %s, %d issue(s)  [%s]", m.Name, targetOf(m), m.IssueCount, m.State))
		if m.IssueCount == 0 {
			continue
		}
		members, err := milestoneIssues(ctx, c, m.Id)
		if err != nil {
			// One unreadable milestone is said where it stands; the rest of
			// the board is still the board. Its epics print below, unnested.
			out("  (its issues NOT checked — " + orbit.Describe(err) + ")")
			code = 1
			continue
		}
		for _, it := range members {
			for _, e := range epics {
				if e.Id == it.Id && !printed[e.Id] {
					epic(e, "  ")
				}
			}
		}
	}
	for _, e := range epics {
		if !printed[e.Id] {
			epic(e, "")
		}
	}
	headed := false
	for _, s := range stories {
		if s.ParentId == nil || !epicIDs[*s.ParentId] {
			if !headed {
				out("ORPHANS (no epic)")
				headed = true
			}
			out(p.storyLine(types, s))
		}
	}
	open, total := 0, 0
	for _, s := range stories {
		total++
		if !finished(s) {
			open++
		}
	}
	summary := fmt.Sprintf("%d epic(s), %d of %d stories open", len(epics), open, total)
	if p.active != nil {
		summary += " — sprint " + p.active.Name + " active"
	}
	out(summary)
	return code
}

func (p *project) storyLine(types connTypes, s orbitclient.Issue) string {
	mark := " "
	switch s.StatusCategory {
	case "done":
		mark = "x"
	case "cancelled":
		mark = "-"
	}
	bug := ""
	if types.kindOf(s) == "bug" {
		bug = "B/" + severity(s) + " "
	}
	tag := ""
	if s.SprintId != nil && *s.SprintId != "" {
		tag = "  → sprint " + nonEmpty(p.sprintName[*s.SprintId], *s.SprintId)
	}
	return fmt.Sprintf("    [%s] %s%s  %s%s", mark, bug, s.Key, s.Summary, tag)
}

// TodoList prints the procoder todos: Orbit tasks carrying TodoLabel.
func TodoList(ctx context.Context, c *orbit.Conn, out func(string)) int {
	issues, err := allIssues(ctx, c, orbitclient.ListIssuesParams{ProjectId: ptr(c.ProjectID),
		Q: ptr("type = task AND labels = " + TodoLabel)})
	if err != nil {
		return NotChecked(out, "todo list", err)
	}
	var todos []orbitclient.Issue
	for _, it := range issues {
		if it.IssueTypeId == c.Types["task"] && hasLabel(it, TodoLabel) {
			todos = append(todos, it)
		}
	}
	if len(todos) == 0 {
		out("no tasks — `procoder todo add <title>` drafts one to push")
		return 0
	}
	for _, t := range todos {
		out(fmt.Sprintf("  [%s]  %s  %s", t.StatusCategory, t.Key, t.Summary))
	}
	return 0
}

// Show prints one issue the way its file would read: title, status, the
// description, and each criterion with its state and linked evidence.
func Show(ctx context.Context, c *orbit.Conn, key string, out func(string)) int {
	v, err := readIssue(ctx, c, key)
	if err != nil {
		return NotChecked(out, key, err)
	}
	out("# " + v.issue.Summary)
	out("")
	out("Key: " + v.issue.Key + "  " + c.URL + "/issue/" + v.issue.Key)
	out("Status: " + v.issue.StatusCategory + " (" + v.issue.Status + ")")
	out("")
	out("## Description")
	out("")
	out(plainText(v.issue.Description))
	out("")
	out("## Acceptance criteria")
	out("")
	for i, cr := range v.criteria {
		out(fmt.Sprintf("%d. [%s] %s", i+1, cr.State, plainText(cr.Statement)))
		for _, e := range v.evidence[cr.Id] {
			out("     evidence: " + describeRef(e))
		}
	}
	return 0
}

// Stalled is `backlog stalled` in Orbit mode. The stall report reads how
// backlog files changed in git; Orbit mode has no such files, and saying
// "nothing stalled" about a history nobody read would be a silent green.
func Stalled(out func(string)) int {
	out("stalled NOT checked — Orbit mode keeps the backlog in Orbit, and the stall report reads backlog files' git history")
	return 1
}

// StatusLines is the project layer of `procoder status` in Orbit mode: the
// active sprint and the open todos. ctx carries the status budget; running
// out of it reads "Orbit: not checked (timeout)".
func StatusLines(ctx context.Context, cfg config.Config, env func(string) string, version string) []string {
	if env == nil {
		return []string{"Orbit: not checked (no environment to read the credential from)"}
	}
	c, err := orbit.Open(ctx, cfg, env, version, nil)
	if err != nil {
		return []string{"sprint: " + notChecked(err)}
	}
	sprints, err := boardSprints(ctx, c, "active")
	if err != nil {
		return []string{"sprint: " + notChecked(err)}
	}
	var lines []string
	if len(sprints) == 0 {
		lines = append(lines, "sprint: none active in "+c.ProjectKey+" — `procoder sprint open <goal>` starts one")
	} else {
		s := sprints[0]
		members, err := sprintMembers(ctx, c, s.Id)
		if err != nil {
			lines = append(lines, "sprint: "+s.Name+" — stories "+notChecked(err))
		} else {
			doneN, droppedN := 0, 0
			var open []string
			for _, m := range members {
				switch m.StatusCategory {
				case "done":
					doneN++
				case "cancelled":
					droppedN++
				default:
					open = append(open, m.IssueKey)
				}
			}
			line := fmt.Sprintf("sprint: %s  %s — %d of %d stories done", s.Name, s.Goal, doneN, len(members))
			if droppedN > 0 {
				line += fmt.Sprintf(", %d cancelled", droppedN)
			}
			if len(open) > 0 {
				line += " (open: " + strings.Join(capList(open, 5), ", ") + ")"
			}
			lines = append(lines, line)
		}
	}
	todos, err := allIssues(ctx, c, orbitclient.ListIssuesParams{ProjectId: ptr(c.ProjectID),
		Q: ptr("type = task AND labels = " + TodoLabel + " AND statusCategory != done")})
	if err != nil {
		return append(lines, "open tasks: "+notChecked(err))
	}
	var keys []string
	for _, t := range todos {
		if hasLabel(t, TodoLabel) && !finished(t) {
			keys = append(keys, t.Key)
		}
	}
	if len(keys) == 0 {
		return append(lines, "open tasks: none")
	}
	return append(lines, fmt.Sprintf("open tasks: %d (%s)", len(keys), strings.Join(capList(keys, 5), ", ")))
}

func notChecked(err error) string {
	d := orbit.Describe(err)
	if strings.Contains(d, "not checked") {
		return strings.TrimPrefix(d, "Orbit: ")
	}
	return "not checked — " + d
}

func capList(s []string, n int) []string {
	if len(s) <= n {
		return s
	}
	return append(append([]string(nil), s[:n]...), fmt.Sprintf("… %d more", len(s)-n))
}

// sprintMembers is the sprint's current members (removed ones excluded).
func sprintMembers(ctx context.Context, c *orbit.Conn, sprintID string) ([]orbitclient.SprintMember, error) {
	all, err := orbit.Pages(func(cur *string) ([]orbitclient.SprintMember, string, error) {
		page, _, err := c.C.ListSprintIssues(ctx, orbitclient.ListSprintIssuesParams{SprintID: sprintID, Cursor: cur})
		if err != nil {
			return nil, "", err
		}
		return page.Items, page.NextCursor, nil
	})
	if err != nil {
		return nil, err
	}
	var out []orbitclient.SprintMember
	for _, m := range all {
		if m.RemovedAt == nil {
			out = append(out, m)
		}
	}
	return out, nil
}

// targetOf is a milestone's target date, or "no target date" for one defined
// by its outcome.
func targetOf(m orbitclient.Milestone) string {
	if m.TargetDate == nil || *m.TargetDate == "" {
		return "no target date"
	}
	return *m.TargetDate
}
