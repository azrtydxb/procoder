package orbitcmd

import (
	"context"
	"strings"
	"testing"
	"time"
)

// proved by: a close that moves a cancelled story to done (erasing the
// drop), or one that claims it first — it must say so and touch nothing.
func TestOrbitCloseLeavesACancelledStoryAlone(t *testing.T) {
	f := newFixture(t)
	gitRepo(t, f.root)
	s := f.readyStory()
	s.StatusCategory, s.Status = "cancelled", "Cancelled"
	before := len(f.writes())
	if code := f.closer(true).CloseStories([]string{s.Key}); code != 0 || !f.said(s.Key+" is cancelled") {
		t.Fatalf("exit %d: %q", code, f.out)
	}
	if len(f.writes()) != before || s.StatusCategory != "cancelled" {
		t.Fatalf("a close touched a cancelled story: %d new write(s), now %s", len(f.writes())-before, s.StatusCategory)
	}
}

// proved by: the epic and milestone closes testing for done only — a
// cancelled child would keep the parent open for work nobody will do.
func TestOrbitEpicAndMilestoneClosesTreatCancelledAsFinished(t *testing.T) {
	f := newFixture(t)
	epic := f.b.AddIssue("epic", "E", "")
	a := f.b.AddIssue("story", "A", epic.ID)
	a.StatusCategory = "done"
	b := f.b.AddIssue("story", "B", epic.ID)
	b.StatusCategory = "cancelled"
	if code := CloseEpic(context.Background(), f.conn, epic.Key, f.print); code != 0 || !f.said("close it in Orbit") {
		t.Fatalf("epic: exit %d: %q", code, f.out)
	}
	f.b.Milestones = append(f.b.Milestones, map[string]any{"id": "ms-1", "name": "M", "state": "open",
		"issues": []string{a.ID, b.ID}, "issueCount": 2, "projectId": f.conn.ProjectID})
	f.out = nil
	if code := CloseMilestone(context.Background(), f.conn, "ms-1", f.print); code != 0 || !f.said("mark it reached") {
		t.Fatalf("milestone: exit %d: %q", code, f.out)
	}
}

// proved by: the sprint close naming a cancelled member unfinished (the
// close is refused for a story that is finished), or status counting it as
// done or as open.
func TestOrbitSprintCloseAndStatusHandleACancelledStory(t *testing.T) {
	f := newFixture(t)
	a := f.b.AddIssue("story", "A", "", "c")
	b := f.b.AddIssue("story", "B", "", "c")
	sp := f.sprints()
	if code := sp.Open("ship", "2026-12-17"); code != 0 {
		t.Fatalf("open: %d %q", code, f.out)
	}
	if code := sp.Pull([]string{a.Key, b.Key}); code != 0 {
		t.Fatalf("pull: %d %q", code, f.out)
	}
	a.StatusCategory = "done"
	b.StatusCategory = "cancelled"

	f.out = nil
	if code := sp.Status(); code != 0 || !f.said("1 of 2 stories done, 1 cancelled") || !f.said("[-] "+b.Key) {
		t.Fatalf("status: exit %d %q", code, f.out)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if lines := strings.Join(StatusLines(ctx, f.srv.Config(), f.srv.Env(), "test"), "\n"); !strings.Contains(lines, "1 of 2 stories done, 1 cancelled") || strings.Contains(lines, "open: "+b.Key) {
		t.Errorf("status line:\n%s", lines)
	}
	// Pulling a cancelled story is refused, by its category.
	c := f.b.AddIssue("story", "C", "", "c")
	c.StatusCategory = "cancelled"
	f.out = nil
	if code := sp.Pull([]string{c.Key}); code != 1 || !f.said("already cancelled") {
		t.Fatalf("pull: exit %d %q", code, f.out)
	}
	f.out = nil
	if code := sp.Close(); code != 0 || !f.said("1 stories done, 1 cancelled") {
		t.Fatalf("close with a cancelled member: exit %d %q", code, f.out)
	}
}

// proved by: the draft pattern missing `-` (the criterion is dropped from the
// pushed checklist without a word) or pushing it as open.
func TestPushCarriesANotApplicableCriterion(t *testing.T) {
	f := newFixture(t)
	f.b.AddIssue("epic", "E", "")
	d := "# a story\n\nKind: story\nEpic: PROC-1\n\n## Description\n\nWhy it matters.\n\n## Acceptance criteria\n\n- [ ] the thing works\n- [-] the other thing — not applicable here\n"
	if code := f.push(f.draft("s.md", d)); code != 0 {
		t.Fatalf("exit %d, %q", code, f.out)
	}
	s := f.b.Find("PROC-2")
	if len(s.Criteria) != 2 || s.Criteria[0].State != "open" || s.Criteria[1].State != "not_applicable" ||
		!strings.HasPrefix(s.Criteria[1].Statement, "the other thing") {
		t.Fatalf("criteria %+v", s.Criteria)
	}
}
