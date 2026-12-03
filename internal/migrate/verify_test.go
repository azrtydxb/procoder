package migrate

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"procoder/internal/orbit/orbittest"
)

// applied is a fixture that has been applied cleanly and whose map is
// committed: the state --verify and --cleanup start from.
func applied(t *testing.T) (*repo, *orbitFixture) {
	t.Helper()
	r := fixture(t)
	o := newOrbit(t)
	if code := o.apply(r, nil); code != 0 {
		t.Fatalf("apply exit %d: %v", code, o.out)
	}
	r.commit("2026-08-29", "the map")
	return r, o
}

func (o *orbitFixture) verify(r *repo) (int, string) {
	o.out = nil
	code := Verify(context.Background(), o.conn, r.root, o.print)
	return code, strings.Join(o.out, "\n")
}

// proved by: comparing nothing — a criterion changed on the server passes.
func TestMigrateVerifyReportsMismatch(t *testing.T) {
	r, o := applied(t)
	if code, out := o.verify(r); code != 0 {
		t.Fatalf("a clean apply verifies %d:\n%s", code, out)
	}
	// Every carried field is compared: change them one by one.
	for name, c := range map[string]struct {
		change func()
		want   string
	}{
		"a criterion's state": {func() { o.issueOf("story/st1").Criteria[0].State = "open" }, "story/st1: criterion 1 state"},
		"a criterion's text":  {func() { o.issueOf("story/st1").Criteria[1].Statement = "something else" }, "story/st1: criterion 2 text"},
		"a title":             {func() { o.issueOf("story/st1").Summary = "renamed" }, "story/st1: title"},
		"a description":       {func() { o.issueOf("story/st2").Description = "edited in Orbit\n\nprocoder-id: story/st2" }, "story/st2: description"},
		"a status":            {func() { o.issueOf("story/st1").StatusCategory = "todo" }, "story/st1: status category"},
		"an evidence note": {func() {
			o.issueOf("story/st1").Evidence[0]["text"] = "forged"
		}, "story/st1: evidence"},
		"a sprint's goal":     {func() { o.b.Sprints[0].Goal = "another goal\n\nprocoder-id: sprint/001-sp" }, "sprint/001-sp: goal"},
		"a sprint's state":    {func() { o.b.Sprints[0].State = "active" }, "sprint/001-sp: state"},
		"a sprint's scope":    {func() { o.b.Sprints[0].Members = o.b.Sprints[0].Members[:1] }, "sprint/001-sp: scope"},
		"the retrospective":   {func() { o.b.Sprints[0].Retrospective = "different" }, "sprint/001-sp: retrospective"},
		"a milestone's state": {func() { o.b.Milestones[0]["state"] = "open" }, "milestone/m1: state"},
		"an ADR's decision":   {func() { o.b.Documents[0].Record["decisionMarkdown"] = "changed" }, "adr/0001: decision"},
		"an ADR's supersedes": {func() { o.b.Documents[1].Record["supersedes"] = nil }, "adr/0002: supersedes"},
		"a spec's body":       {func() { o.b.Documents[2].Body = "rewritten\n\nprocoder-id: spec/s1" }, "spec/s1: body"},
	} {
		t.Run(name, func(t *testing.T) {
			c.change()
			code, out := o.verify(r)
			if code != 1 || !strings.Contains(out, c.want) {
				t.Fatalf("exit %d, want a mismatch naming %q:\n%s", code, c.want, out)
			}
		})
		// Undo by re-applying nothing: rebuild a clean state for the next case.
		r, o = applied(t)
	}
}

// proved by: skipping the SHA-256 comparison (an edit to only the Evidence
// text passes), or skipping the inventory (a new committed file passes).
func TestMigrateVerifyContentAndInventory(t *testing.T) {
	t.Run("an edit to only the evidence text", func(t *testing.T) {
		r, o := applied(t)
		p := filepath.Join(r.root, ".procoder/backlog/stories/st1.md")
		raw, _ := os.ReadFile(p)
		r.write(".procoder/backlog/stories/st1.md", strings.Replace(string(raw), "green", "very green", 1))
		r.commit("2026-08-30", "edit the evidence")
		code, out := o.verify(r)
		if code != 1 || !strings.Contains(out, ".procoder/backlog/stories/st1.md") || !strings.Contains(out, "changed since it was applied") {
			t.Fatalf("exit %d:\n%s", code, out)
		}
	})
	t.Run("a new story file", func(t *testing.T) {
		r, o := applied(t)
		r.write(".procoder/backlog/stories/st3.md", story("`TestThree`: later", "open", "Created: 2026-08-30\nEpic: e1\nSprint: -", "- [ ] one", ""))
		r.commit("2026-08-30", "a new story")
		code, out := o.verify(r)
		if code != 1 || !strings.Contains(out, ".procoder/backlog/stories/st3.md") || !strings.Contains(out, "not migrated") {
			t.Fatalf("exit %d:\n%s", code, out)
		}
	})
	t.Run("a file with no entry and an entry with no file", func(t *testing.T) {
		r, o := applied(t)
		if err := os.Remove(filepath.Join(r.root, ".procoder/todo/t1.md")); err != nil {
			t.Fatal(err)
		}
		code, out := o.verify(r)
		if code != 1 || !strings.Contains(out, "todo/t1") || !strings.Contains(out, "its file is gone") {
			t.Fatalf("exit %d:\n%s", code, out)
		}
	})
	t.Run("a stray file under a migrated directory", func(t *testing.T) {
		r, o := applied(t)
		r.write(".procoder/backlog/stories/notes.txt", "x")
		code, out := o.verify(r)
		if code != 1 || !strings.Contains(out, "notes.txt") {
			t.Fatalf("exit %d:\n%s", code, out)
		}
	})
}

// proved by: describing Orbit as unreachable as clean.
func TestMigrateVerifyNotCheckedWhenUnreadable(t *testing.T) {
	r, o := applied(t)
	o.srv.Handle("GET", "/issues/{ref}", func(w http.ResponseWriter, _ *http.Request) {
		orbittest.Problem(w, 500, "internal", "down")
	})
	if code, out := o.verify(r); code != 1 || !strings.Contains(out, "not read") {
		t.Fatalf("exit %d:\n%s", code, out)
	}
}
