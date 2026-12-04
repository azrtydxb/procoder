package orbitcmd

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"procoder/internal/orbit/orbittest"
)

// `backlog close milestone` said NOT checked and blamed Orbit #516 after
// Orbit had shipped listMilestoneIssues. It now reads the milestone's
// issues, and the one open issue sits on the second page, past the 50 a
// page Orbit returns.
//
// proved by: reading only the first page — the open PROC-51 is never named
// and the close passes; dropping the not-done check — the open milestone
// closes; dropping the project check — ms-other is judged; dropping the
// count check — ms-partial reads "all done".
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
		map[string]any{"id": "ms-1", "name": "Orbit usable", "state": "open", "issues": ids, "issueCount": len(ids), "projectId": f.conn.ProjectID},
		map[string]any{"id": "ms-2", "name": "Shipped", "state": "reached", "projectId": f.conn.ProjectID},
		map[string]any{"id": "ms-other", "name": "Elsewhere", "state": "open", "projectId": "another-project"},
		map[string]any{"id": "ms-partial", "name": "Partial", "state": "open", "issues": ids[:2], "issueCount": 3, "projectId": f.conn.ProjectID})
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
	// Another project's milestone is not this project's to judge.
	f.out = nil
	if code := CloseMilestone(ctx, f.conn, "ms-other", f.print); code != 2 || !f.said("no milestone ms-other in") {
		t.Fatalf("another project's: exit %d %q", code, f.out)
	}
	// Fewer issues readable than the milestone counts: no verdict.
	f.out = nil
	if code := CloseMilestone(ctx, f.conn, "ms-partial", f.print); code != 1 || !f.said("NOT checked") || f.said("are done") {
		t.Fatalf("partial: exit %d %q", code, f.out)
	}
	for _, r := range f.srv.Requests() {
		if r.Method != "GET" && strings.Contains(r.Path, "/milestones") {
			t.Fatalf("milestone close wrote (%s %s); a person marks it reached", r.Method, r.Path)
		}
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
		map[string]any{"id": "ms-2", "name": "M2", "state": "open", "issues": []string{held.ID}, "issueCount": 1},
		map[string]any{"id": "ms-0", "name": "M0", "state": "open", "issueCount": 0})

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

// One milestone whose issues cannot be read is said under it; the rest of
// the board still prints, and the board exits 1.
//
// proved by: returning NotChecked on the first failure — the free epic is
// never printed.
func TestOrbitBoardSurvivesAnUnreadableMilestone(t *testing.T) {
	f := newFixture(t)
	free := f.b.AddIssue("epic", "Free", "")
	f.b.Milestones = append(f.b.Milestones, map[string]any{"id": "ms-1", "name": "M1", "state": "open", "issueCount": 1})
	f.srv.Handle("GET", "/milestones/{id}/issues", func(w http.ResponseWriter, r *http.Request) {
		orbittest.Problem(w, 503, "unavailable", "down")
	})
	code := Board(context.Background(), f.conn, f.print)
	if code != 1 || !f.said("its issues NOT checked") || !f.said("EPIC "+free.Key+" — Free") {
		t.Fatalf("exit %d:\n%s", code, strings.Join(f.out, "\n"))
	}
}
