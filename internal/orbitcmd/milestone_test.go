package orbitcmd

import (
	"context"
	"strings"
	"testing"
)

// `backlog close milestone` said NOT checked and blamed Orbit #516 after
// Orbit had shipped listMilestoneIssues. It now reads the milestone's
// issues, and the one open issue sits on the second page, past the 50 a
// page Orbit returns.
//
// proved by: reading only the first page — the open PROC-51 is never named
// and the close passes; dropping the not-done check — the open milestone
// closes.
func TestOrbitCloseMilestone(t *testing.T) {
	f := newFixture(t)
	var ids []string
	for i := 0; i < 51; i++ {
		it := f.b.AddIssue("story", "s", "", "c")
		it.StatusCategory = "done"
		ids = append(ids, it.ID)
	}
	last := f.b.Find(ids[50])
	last.StatusCategory = "todo"
	f.b.Milestones = append(f.b.Milestones,
		map[string]any{"id": "ms-1", "name": "Orbit usable", "state": "open", "issues": ids, "issueCount": len(ids)},
		map[string]any{"id": "ms-2", "name": "Shipped", "state": "reached"})
	ctx := context.Background()

	if code := CloseMilestone(ctx, f.conn, "ms-1", f.print); code != 1 || !f.said("stays OPEN") || !f.said(last.Key+" [todo]") {
		t.Fatalf("an open issue on page two: exit %d\n%s", code, strings.Join(f.out, "\n"))
	}
	last.StatusCategory = "done"
	f.out = nil
	if code := CloseMilestone(ctx, f.conn, "ms-1", f.print); code != 0 || !f.said("all 51 issues are done") || !f.said("mark it reached in Orbit") {
		t.Fatalf("all done: exit %d\n%s", code, strings.Join(f.out, "\n"))
	}
	f.out = nil
	if code := CloseMilestone(ctx, f.conn, "ms-2", f.print); code != 0 || !f.said("already reached") {
		t.Fatalf("reached: exit %d %q", code, f.out)
	}
	f.out = nil
	if code := CloseMilestone(ctx, f.conn, "ms-404", f.print); code != 2 || !f.said("no milestone ms-404") {
		t.Fatalf("unknown: exit %d %q", code, f.out)
	}
	if n := len(f.srv.Sent("PATCH", "/milestones/ms-1")); n != 0 {
		t.Fatal("milestone close wrote to the milestone; a person marks it reached")
	}
}

// The board nested no epic under its milestone and printed a note blaming
// Orbit #516. Each epic now sits under the milestone that holds it, and an
// epic in no milestone follows at the top level.
//
// proved by: printing every epic at the top level — "  EPIC PROC-1" is
// never said; printing an epic under each milestone that holds it — PROC-1
// appears twice.
func TestOrbitBoardNestsEpicsUnderMilestones(t *testing.T) {
	f := newFixture(t)
	held := f.b.AddIssue("epic", "Held", "")
	f.b.AddIssue("story", "Under held", held.ID, "c")
	free := f.b.AddIssue("epic", "Free", "")
	f.b.Milestones = append(f.b.Milestones,
		map[string]any{"id": "ms-1", "name": "M1", "state": "open", "issues": []string{held.ID}, "issueCount": 1},
		map[string]any{"id": "ms-2", "name": "M2", "state": "open", "issues": []string{held.ID}, "issueCount": 1})

	if code := Board(context.Background(), f.conn, f.print); code != 0 {
		t.Fatalf("exit %d: %q", code, f.out)
	}
	board := strings.Join(f.out, "\n")
	if !strings.Contains(board, "MILESTONE M1") || !strings.Contains(board, "\n  EPIC "+held.Key+" — Held") ||
		!strings.Contains(board, "\nEPIC "+free.Key+" — Free") || strings.Count(board, "EPIC "+held.Key) != 1 {
		t.Fatalf("board:\n%s", board)
	}
	if strings.Contains(board, "516") {
		t.Fatalf("the board still blames Orbit #516:\n%s", board)
	}
	if strings.Index(board, "EPIC "+held.Key) > strings.Index(board, "MILESTONE M2") {
		t.Fatalf("the held epic is not under its first milestone:\n%s", board)
	}
}
