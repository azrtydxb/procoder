package orbitcmd

import (
	"context"
	"fmt"
	"net/http"
	"os/exec"
	"strings"
	"testing"
	"time"

	"procoder/internal/orbit/orbittest"
)

// proved by: printing an empty board (or exiting 0) when the read fails —
// "nothing open" and "could not look" must never read the same.
func TestOrbitBoardUnreachable(t *testing.T) {
	f := newFixture(t)
	epic := f.b.AddIssue("epic", "Orbit backend", "")
	open := f.b.AddIssue("story", "Push validates", epic.ID, "c1")
	doneStory := f.b.AddIssue("story", "Config keys", epic.ID, "c1")
	doneStory.StatusCategory = "done"
	sp := f.b.AddSprint("Sprint 1", "active", open)
	open.SprintID = sp.ID

	if code := Board(context.Background(), f.conn, f.print); code != 0 {
		t.Fatalf("exit %d: %q", code, f.out)
	}
	for _, want := range []string{"EPIC PROC-1 — Orbit backend", "[ ] PROC-2  Push validates  → sprint Sprint 1",
		"[x] PROC-3  Config keys", "1 of 2 stories open", "sprint Sprint 1 active"} {
		if !f.said(want) {
			t.Errorf("board lacks %q:\n%s", want, strings.Join(f.out, "\n"))
		}
	}

	f.out = nil
	f.srv.Close()
	if code := Board(context.Background(), f.conn, f.print); code != 1 || !f.said("NOT checked") {
		t.Fatalf("unreachable Orbit: exit %d, said %q", code, f.out)
	}
	if f.said("EPIC") || f.said("empty") {
		t.Fatalf("an unreachable Orbit printed a board: %q", f.out)
	}
}

func TestOrbitStatusLines(t *testing.T) {
	f := newFixture(t)
	a := f.b.AddIssue("story", "A", "")
	b := f.b.AddIssue("story", "B", "")
	b.StatusCategory = "done"
	f.b.AddSprint("Sprint 7", "active", a, b)
	todo := f.b.AddIssue("task", "Rotate the key", "")
	todo.Labels = []string{TodoLabel}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	lines := strings.Join(StatusLines(ctx, f.srv.Config(), f.srv.Env(), "test"), "\n")
	for _, want := range []string{"sprint: Sprint 7", "1 of 2 stories done", "open: PROC-1", "open tasks: 1 (PROC-3)"} {
		if !strings.Contains(lines, want) {
			t.Errorf("status lacks %q:\n%s", want, lines)
		}
	}

	f.srv.Close()
	lines = strings.Join(StatusLines(ctx, f.srv.Config(), f.srv.Env(), "test"), "\n")
	if !strings.Contains(lines, "not checked") || strings.Contains(lines, "none active") {
		t.Fatalf("unreachable Orbit: %s", lines)
	}
}

func TestOrbitStalledNotChecked(t *testing.T) {
	var out []string
	if code := Stalled(func(l string) { out = append(out, l) }); code != 1 || !strings.Contains(out[0], "NOT checked") {
		t.Fatalf("exit %d, %q", code, out)
	}
}

// gitRepo makes root a repository with one commit and an origin remote.
func gitRepo(t *testing.T, root string) string {
	t.Helper()
	run := func(args ...string) string {
		cmd := exec.Command("git", args...)
		cmd.Dir = root
		cmd.Env = append(cmd.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com",
			"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	run("init", "-q")
	run("commit", "-q", "--allow-empty", "-m", "evidence")
	run("remote", "add", "origin", "git@github.com:azrtydxb/procoder.git")
	return run("rev-parse", "HEAD")
}

// proved by: sending a ref without the criterion's ID, setting met with no
// evidence, truncating a long note, or patching before every ref is valid.
func TestOrbitCriterionEvidence(t *testing.T) {
	f := newFixture(t)
	sha := gitRepo(t, f.root)
	story := f.b.AddIssue("story", "S", "", "one", "two", "three")
	crit2 := story.Criteria[1]

	code := Criterion(context.Background(), f.conn, f.root, "PROC-1", 2, "met",
		[]Evidence{{"commit", sha[:10]}, {"note", "suite green"}}, f.print)
	if code != 0 {
		t.Fatalf("exit %d: %q", code, f.out)
	}
	refs := f.srv.Sent("POST", "/issues/"+story.ID+"/evidence-refs")
	if len(refs) != 2 {
		t.Fatalf("want 2 evidence refs, got %d", len(refs))
	}
	var first, second struct{ CriterionId, Kind, Url, Source string }
	refs[0].JSON(t, &first)
	refs[1].JSON(t, &second)
	if first.CriterionId != crit2.ID || second.CriterionId != crit2.ID {
		t.Fatalf("refs not linked to criterion 2: %+v %+v", first, second)
	}
	if first.Kind != "commit" || first.Url != "https://github.com/azrtydxb/procoder/commit/"+sha || second.Kind != "note" || second.Source != "suite green" {
		t.Fatalf("refs wrong: %+v %+v", first, second)
	}
	patches := f.srv.Sent("PATCH", "/issues/"+story.ID+"/acceptance-criteria/"+crit2.ID)
	if len(patches) != 1 || patches[0].Header.Get("If-Match") == "" || crit2.State != "met" {
		t.Fatalf("criterion not set met with If-Match: %d patch(es), state %s", len(patches), crit2.State)
	}

	before := len(f.writes())
	f.out = nil
	if code := Criterion(context.Background(), f.conn, f.root, "PROC-1", 3, "met", nil, f.print); code != 1 || !f.said("needs evidence") {
		t.Fatalf("met without evidence: exit %d, %q", code, f.out)
	}
	long := strings.Repeat("x", 8193)
	f.out = nil
	if code := Criterion(context.Background(), f.conn, f.root, "PROC-1", 3, "met",
		[]Evidence{{"commit", sha}, {"note", long}}, f.print); code != 1 || !f.said("holds 8192") {
		t.Fatalf("over-long note: exit %d, %q", code, f.out)
	}
	if after := len(f.writes()); after != before {
		t.Fatalf("refused criteria still wrote %d request(s)", after-before)
	}
	if story.Criteria[2].State != "open" {
		t.Fatal("criterion 3 changed state")
	}
}

func TestOrbitCriterionRefusesAForeignCommit(t *testing.T) {
	f := newFixture(t)
	gitRepo(t, f.root)
	f.b.AddIssue("story", "S", "", "one")
	if code := Criterion(context.Background(), f.conn, f.root, "PROC-1", 1, "met",
		[]Evidence{{"commit", "deadbeefdeadbeef"}}, f.print); code != 1 || !f.said("not a commit") {
		t.Fatalf("exit %d, %q", code, f.out)
	}
	if len(f.writes()) != 0 {
		t.Fatal("an unknown commit was sent")
	}
}

// proved by: sending a long note in source (Orbit refuses past 200
// characters), or dropping its body.
func TestOrbitLongNoteCarriesItsBody(t *testing.T) {
	f := newFixture(t)
	story := f.b.AddIssue("story", "S", "", "c1")
	body := "suite green on darwin and linux\n" + strings.Repeat("ok  procoder/internal/x\n", 200)
	if code := Criterion(context.Background(), f.conn, f.root, story.Key, 1, "met",
		[]Evidence{{"note", body}}, f.print); code != 0 {
		t.Fatalf("exit %d, %q", code, f.out)
	}
	ev := story.Evidence[0]
	if ev["source"] != "suite green on darwin and linux" || ev["text"] != strings.TrimSpace(body) {
		t.Fatalf("note sent as source %q, text %d bytes", ev["source"], len(fmt.Sprint(ev["text"])))
	}
}

// proved by: resending evidence that is already linked — Orbit answers
// the replayed key with idempotency_conflict, since collectedAt moved.
func TestOrbitCriterionRerunSkipsLinkedEvidence(t *testing.T) {
	f := newFixture(t)
	story := f.b.AddIssue("story", "S", "", "c1")
	// The first run links the note, then its state change is refused.
	f.srv.Handle("PATCH", "/issues/{ref}/acceptance-criteria/{cid}", func(w http.ResponseWriter, r *http.Request) {
		orbittest.Problem(w, 412, "precondition_failed", "stale")
	})
	if code := Criterion(context.Background(), f.conn, f.root, story.Key, 1, "met", []Evidence{{"note", "suite green"}}, f.print); code != 1 {
		t.Fatalf("first run: exit %d, %q", code, f.out)
	}
	f.srv.Handle("PATCH", "/issues/{ref}/acceptance-criteria/{cid}", f.b.PatchCriterionHandler())
	f.out = nil
	if code := Criterion(context.Background(), f.conn, f.root, story.Key, 1, "met", []Evidence{{"note", "suite green"}}, f.print); code != 0 {
		t.Fatalf("rerun: exit %d, %q", code, f.out)
	}
	if n := len(f.srv.Sent("POST", "/issues/"+story.ID+"/evidence-refs")); n != 1 || len(story.Evidence) != 1 {
		t.Fatalf("the note was sent %d times, %d linked", n, len(story.Evidence))
	}
	if story.Criteria[0].State != "met" {
		t.Fatal("the rerun did not set the state")
	}
}

// proved by: reading only the first page of milestones — Orbit pages 50 to
// a page, and the 51st would vanish from list with nothing said.
func TestOrbitListPagesMilestones(t *testing.T) {
	f := newFixture(t)
	for i := range 51 {
		f.b.Milestones = append(f.b.Milestones, map[string]any{"id": fmt.Sprintf("ms-%d", i), "name": fmt.Sprintf("M%d", i),
			"state": "open", "targetDate": "2027-01-01"})
	}
	if code := List(context.Background(), f.conn, f.print); code != 0 {
		t.Fatalf("exit %d, %q", code, f.out)
	}
	if !f.said("ms-50") {
		t.Fatal("the 51st milestone, on the second page, is missing from the list")
	}
}
