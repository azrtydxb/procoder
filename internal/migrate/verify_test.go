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

// orbitSpelling is a stand-in for how Orbit stores Markdown: a soft line
// break inside a paragraph becomes a space and & is escaped. Lines that
// start a block (a list item, a heading, a table row) are left alone.
func orbitSpelling(md string) string {
	lines := strings.Split(strings.ReplaceAll(md, "&", `\&`), "\n")
	block := func(l string) bool {
		t := strings.TrimSpace(l)
		return t == "" || strings.HasPrefix(t, "-") || strings.HasPrefix(t, "*") ||
			strings.HasPrefix(t, "#") || strings.HasPrefix(t, "|") || strings.HasPrefix(t, "```") || (t[0] >= '0' && t[0] <= '9')
	}
	var out []string
	for _, l := range lines {
		if n := len(out); n > 0 && !block(l) && !block(out[n-1]) {
			out[n-1] += " " + strings.TrimSpace(l)
			continue
		}
		out = append(out, l)
	}
	return strings.Join(out, "\n")
}

// Orbit hands Markdown back in its own spelling, so on PROC every story,
// spec and retrospective failed --verify although nothing had changed.
//
// proved by: comparing the file's text with Orbit's directly — the
// respelled descriptions are then reported as mismatches.
func TestMigrateVerifyAcceptsOrbitsSpelling(t *testing.T) {
	r := fixture(t)
	r.write(".procoder/backlog/stories/20260820-st3.md", "# Spelling & breaks\n\nStatus: open\nCreated: 2026-08-20\nEpic: e1\n\n## Description\n\nA paragraph that wraps\nonto a second line, with an & in it.\n\n## Acceptance criteria\n\n- [ ] it verifies\n")
	r.commit("2026-08-20", "a story Orbit respells")
	o := newOrbit(t)
	o.b.Respell = orbitSpelling
	if code := o.apply(r, nil); code != 0 {
		t.Fatalf("apply exit %d: %v", code, o.out)
	}
	r.commit("2026-08-29", "the map")
	respelled := false
	for _, it := range o.b.Issues {
		if strings.Contains(it.Description, "&") && orbitSpelling(it.Description) != it.Description {
			respelled = true
		}
	}
	if !respelled {
		t.Fatal("the fake stored nothing in its own spelling, so this test would prove nothing")
	}
	if code, out := o.verify(r); code != 0 {
		t.Fatalf("Orbit's spelling of unchanged text was reported (exit %d):\n%s", code, out)
	}
	// An import Orbit refuses is not a verdict on the content.
	for _, it := range o.b.Issues {
		if strings.Contains(it.Description, "second line") {
			it.Description = strings.Replace(it.Description, "an &", "one &", 1)
		}
	}
	o.srv.Refuse("POST", "/documents/markdown:import", 1)
	if code, out := o.verify(r); code != 1 || !strings.Contains(out, "not compared") || strings.Contains(out, "the file has") {
		t.Fatalf("a failed conversion read as a content mismatch (exit %d):\n%s", code, out)
	}
	for _, it := range o.b.Issues {
		if strings.Contains(it.Description, "second line") {
			it.Description = strings.Replace(it.Description, "one &", "an &", 1)
		}
	}
	// A real edit is still a mismatch.
	for _, it := range o.b.Issues {
		if strings.Contains(it.Description, "second line") {
			it.Description = strings.Replace(it.Description, "second line", "third line", 1)
		}
	}
	if code, out := o.verify(r); code != 1 || !strings.Contains(out, "description") {
		t.Fatalf("an edited description passed (exit %d):\n%s", code, out)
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
