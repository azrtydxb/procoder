package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"procoder/internal/host"
	"procoder/internal/orbit/orbittest"
)

// orbitRepo is a repository configured for Orbit mode against srv.
func orbitRepo(t *testing.T, srv *orbittest.Server) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".procoder"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := "[backlog]\nbackend = \"orbit\"\norbit_url = \"" + srv.URL + "\"\norbit_org = \"" + orbittest.Org +
		"\"\norbit_project = \"" + orbittest.Project + "\"\norbit_board = \"" + orbittest.Board + "\"\n"
	if err := os.WriteFile(filepath.Join(dir, ".procoder", "config.toml"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func runOrbit(t *testing.T, dir string, env host.Env, args ...string) (int, string) {
	t.Helper()
	var out, errs bytes.Buffer
	code := run(args, session{stdin: strings.NewReader(""), stdout: &out, stderr: &errs, cwd: dir, env: env})
	return code, out.String() + errs.String()
}

// proved by: dropping an orbitRoute call from run's dispatch — the
// command then reads the empty file backlog and reports nothing open.
func TestOrbitModeRoutesTheCLI(t *testing.T) {
	srv := orbittest.New(t)
	b := srv.WithBacklog()
	b.AddIssue("epic", "Orbit backend", "")
	dir := orbitRepo(t, srv)
	env := host.Env{"PROCODER_ORBIT_TOKEN": orbittest.Token, "PROCODER_ORBIT_URL": srv.URL}

	if code, out := runOrbit(t, dir, env, "backlog", "list"); code != 0 || !strings.Contains(out, "epic  PROC-1  Orbit backend") {
		t.Fatalf("backlog list: exit %d\n%s", code, out)
	}
	if code, out := runOrbit(t, dir, env, "backlog", "story", "A", "story", "--epic", "PROC-1"); code != 0 ||
		!strings.Contains(out, "Kind: story") || !strings.Contains(out, "backlog push") || strings.Contains(out, ".procoder/backlog") {
		t.Fatalf("story template: exit %d\n%s", code, out)
	}
	if code, out := runOrbit(t, dir, env, "sprint", "open", "goal"); code != 2 || !strings.Contains(out, "--ends") {
		t.Fatalf("sprint open without --ends: exit %d\n%s", code, out)
	}

	// No credential: refused by name, nothing sent.
	before := len(srv.Requests())
	if code, out := runOrbit(t, dir, host.Env{}, "backlog", "board"); code != 1 || !strings.Contains(out, "PROCODER_ORBIT_TOKEN") {
		t.Fatalf("no token: exit %d\n%s", code, out)
	}
	if len(srv.Requests()) != before {
		t.Fatal("a request went out without a credential")
	}
}

// proved by: echoing the token in any command's output.
func TestOrbitTokenNeverPrinted(t *testing.T) {
	srv := orbittest.New(t)
	srv.WithBacklog()
	dir := orbitRepo(t, srv)
	env := host.Env{"PROCODER_ORBIT_TOKEN": orbittest.Token, "PROCODER_ORBIT_URL": srv.URL}
	for _, args := range [][]string{
		{"backlog", "list"}, {"backlog", "board"}, {"backlog", "criterion", "PROC-404"},
		{"backlog", "close", "story", "PROC-404"}, {"sprint", "status"}, {"todo", "list"},
		{"adr", "list"}, {"spec", "list"}, {"status"},
	} {
		if _, out := runOrbit(t, dir, env, args...); strings.Contains(out, orbittest.Token) {
			t.Fatalf("%v printed the token:\n%s", args, out)
		}
	}
	// And a URL mismatch says both URLs, never the token.
	bad := host.Env{"PROCODER_ORBIT_TOKEN": orbittest.Token, "PROCODER_ORBIT_URL": "https://evil.example"}
	if _, out := runOrbit(t, dir, bad, "backlog", "list"); strings.Contains(out, orbittest.Token) || !strings.Contains(out, "evil.example") {
		t.Fatalf("mismatch output:\n%s", out)
	}
}

func TestFileModeRefusesOrbitOnlyCommands(t *testing.T) {
	dir := t.TempDir()
	if code, out := runOrbit(t, dir, host.Env{}, "backlog", "push", "x.md"); code != 2 || !strings.Contains(out, "Orbit mode only") {
		t.Fatalf("exit %d\n%s", code, out)
	}
}

// A draft lives wherever its author keeps it: an absolute path outside the
// repository, or a path relative to the directory the command runs in.
// Both were joined onto the repository root, so the live run on PROC could
// not read a draft at all.
//
// proved by: passing args[1] to Push unresolved — every case says
// "cannot read"; dropping resolveDraft's root fallback — the root-relative
// case does; trying the root before the caller's directory — the
// subdirectory case reads the root's spec.md.
func TestOrbitPushReadsTheDraftWhereItIs(t *testing.T) {
	srv := orbittest.New(t)
	srv.WithBacklog()
	dir := orbitRepo(t, srv)
	env := host.Env{"PROCODER_ORBIT_TOKEN": orbittest.Token, "PROCODER_ORBIT_URL": srv.URL}
	draft := "# half\n\nKind: spec\n\n## Problem\n\n"

	outside := filepath.Join(t.TempDir(), "spec.md")
	if err := os.WriteFile(outside, []byte(draft), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, out := runOrbit(t, dir, env, "backlog", "push", outside); code != 1 || !strings.Contains(out, "not ready to push") {
		t.Fatalf("absolute: exit %d\n%s", code, out)
	}

	// From a subdirectory: the repository root is found through git.
	if err := exec.Command("git", "init", "-q", dir).Run(); err != nil {
		t.Skip("git is not available")
	}
	sub := filepath.Join(dir, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "spec.md"), []byte(draft), 0o644); err != nil {
		t.Fatal(err)
	}
	// The same name at the repository root: the caller's directory wins.
	if err := os.WriteFile(filepath.Join(dir, "spec.md"), []byte(draft), 0o644); err != nil {
		t.Fatal(err)
	}
	var out, errs bytes.Buffer
	code := run([]string{"backlog", "push", "spec.md"}, session{stdin: strings.NewReader(""), stdout: &out, stderr: &errs, cwd: sub, env: env})
	if code != 1 || !strings.Contains(out.String()+errs.String(), filepath.ToSlash(filepath.Join(sub, "spec.md"))+" is not ready to push") {
		t.Fatalf("relative to a subdirectory: exit %d\n%s%s", code, out.String(), errs.String())
	}

	// A path written from the repository root still finds the draft when
	// the command runs in a subdirectory.
	if err := os.WriteFile(filepath.Join(dir, "root-draft.md"), []byte(draft), 0o644); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errs.Reset()
	code = run([]string{"backlog", "push", "root-draft.md"}, session{stdin: strings.NewReader(""), stdout: &out, stderr: &errs, cwd: sub, env: env})
	if code != 1 || !strings.Contains(out.String()+errs.String(), "not ready to push") {
		t.Fatalf("root-relative from a subdirectory: exit %d\n%s%s", code, out.String(), errs.String())
	}
}

// An Orbit spec is named by its title, and titles have spaces. seed refused
// every such name with its usage text.
//
// proved by: restoring the `strings.Contains(pos, " ")` refusal — the
// output is the usage, not the lookup.
func TestOrbitSeedTakesATitleWithSpaces(t *testing.T) {
	srv := orbittest.New(t)
	srv.WithBacklog()
	dir := orbitRepo(t, srv)
	env := host.Env{"PROCODER_ORBIT_TOKEN": orbittest.Token, "PROCODER_ORBIT_URL": srv.URL}
	code, out := runOrbit(t, dir, env, "backlog", "seed", "Spec: Two Words")
	if strings.Contains(out, "usage:") || !strings.Contains(out, "no spec Spec: Two Words in") {
		t.Fatalf("exit %d\n%s", code, out)
	}
}

// What follows `--ends <date>` is the stories the sprint commits to; a word
// there that is not an issue key is refused rather than joined to the goal.
//
// proved by: treating the words after the date as goal — the bogus word is
// accepted.
func TestOrbitSprintOpenTakesStoriesAfterTheDate(t *testing.T) {
	srv := orbittest.New(t)
	b := srv.WithBacklog()
	story := b.AddIssue("story", "S", "", "c")
	dir := orbitRepo(t, srv)
	env := host.Env{"PROCODER_ORBIT_TOKEN": orbittest.Token, "PROCODER_ORBIT_URL": srv.URL}
	if code, out := runOrbit(t, dir, env, "sprint", "open", "ship", "it", "--ends", "2099-01-01", story.Key, "oops"); code != 2 || !strings.Contains(out, `"oops" after --ends is not an issue key`) {
		t.Fatalf("exit %d\n%s", code, out)
	}
	if len(b.Sprints) != 0 {
		t.Fatal("a refused open reached Orbit")
	}
	ends := time.Now().AddDate(0, 0, 7).Format("2006-01-02")
	code, out := runOrbit(t, dir, env, "sprint", "open", "ship", "it", "--ends", ends, story.Key)
	if code != 0 || !strings.Contains(out, story.Key+" committed at start") || len(b.Sprints) != 1 || b.Sprints[0].Goal != "ship it" {
		t.Fatalf("exit %d\n%s\nsprints %+v", code, out, b.Sprints)
	}
}

// After the cutover `procoder ask` read only .procoder/specs, which no
// longer exists: a spec kept in Orbit had open questions the gate refused
// on and nobody was asked, and recording any answer relabelled the specs'
// earlier answers "(no longer asked)".
//
// proved by: dropping the Orbit questions from askCmd — QA.md lacks the
// question and the recorded answer's heading is "(no longer asked)";
// passing no Keep while Orbit is unreadable — the label is lost; returning
// Run's own code when Orbit was not read — the unreadable round exits 0.
func TestAskCollectsOrbitSpecQuestions(t *testing.T) {
	srv := orbittest.New(t)
	b := srv.WithBacklog()
	b.AddDocument("spec", "Spec: Two Names", "# Two\n\n## Open questions\n\n- Should \\[S-1\\] ship first?\n\nprocoder-id: spec/two-names\n", nil)
	dir := orbitRepo(t, srv)
	env := host.Env{"PROCODER_ORBIT_TOKEN": orbittest.Token, "PROCODER_ORBIT_URL": srv.URL}

	code, out := runOrbit(t, dir, env, "ask")
	qa := filepath.Join(dir, ".procoder", "ask", "QA.md")
	raw, err := os.ReadFile(qa)
	if code != 1 || err != nil || !strings.Contains(string(raw), "[spec] two-names") || !strings.Contains(string(raw), "Should [S-1] ship first?") {
		t.Fatalf("ask: exit %d\n%s\nQA.md (%v):\n%s", code, out, err, raw)
	}
	answered := strings.Replace(string(raw), "\nAnswer:", "\nAnswer: yes, first", 1)
	if err := os.WriteFile(qa, []byte(answered), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, out := runOrbit(t, dir, env, "ask", "--file", qa); code == 2 || !strings.Contains(out, "1 answer(s) recorded") {
		t.Fatalf("ask --file: exit %d\n%s", code, out)
	}
	got, _ := os.ReadFile(filepath.Join(dir, ".procoder", "ask", "answers.md"))
	if !strings.Contains(string(got), "## [spec] two-names") || strings.Contains(string(got), "(no longer asked)") {
		t.Fatalf("answers.md:\n%s", got)
	}

	// Orbit unreadable: said, the rest of ask still runs, and the round is
	// not reported clean — exit 1, never "nothing to decide".
	code, out = runOrbit(t, dir, host.Env{}, "ask")
	if code != 1 || !strings.Contains(out, "spec documents in Orbit were NOT read") || strings.Contains(out, "nothing to decide") {
		t.Fatalf("no credential: exit %d\n%s", code, out)
	}
	// Recording another answer while Orbit is unreadable keeps the Orbit
	// spec's label: whether its question is still asked is unknown.
	other := filepath.Join(t.TempDir(), "other.md")
	if err := os.WriteFile(other, []byte("## x\n\nKey: unrelated-answer\nQuestion: q\n\nAnswer: a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, out := runOrbit(t, dir, host.Env{}, "ask", "--file", other); code != 1 || !strings.Contains(out, "was not read") {
		t.Fatalf("--file without Orbit: exit %d\n%s", code, out)
	}
	got, _ = os.ReadFile(filepath.Join(dir, ".procoder", "ask", "answers.md"))
	if !strings.Contains(string(got), "## [spec] two-names") {
		t.Fatalf("the Orbit spec's answer lost its label while Orbit was unreadable:\n%s", got)
	}
}
