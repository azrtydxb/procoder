package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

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
