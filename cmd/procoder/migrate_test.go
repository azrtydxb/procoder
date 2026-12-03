package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"procoder/internal/host"
	"procoder/internal/orbit/orbittest"
)

// fileRepo is a file-mode repository whose backlog needs no git history:
// every date is in the files.
func fileRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	put := func(rel, text string) {
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put(".procoder/backlog/milestones/m1.md", "# M One\n\nStatus: done 2026-08-28\nCreated: 2026-08-18\nTarget: 2026-09-30\n\n## Goal\n\nShip it.\n")
	put(".procoder/backlog/epics/e1.md", "# E One\n\nStatus: done 2026-08-27\nCreated: 2026-08-18\nMilestone: m1\n\n## Description\n\nThe epic.\n")
	put(".procoder/backlog/stories/old-story.md", "# `TestOne`: the first\n\nStatus: done 2026-08-26\nCreated: 2026-08-19\nEpic: e1\nSprint: 001-sp\n\n## Description\n\nWhy.\n\n## Acceptance criteria\n\n- [x] one\n\n## Evidence\n\n- ran it\n")
	put(".procoder/backlog/sprints/001-sp.md", "# The first sprint\n\nStatus: closed 2026-08-27\nCreated: 2026-08-19\n\n## Goal\n\nGo.\n\n## Result\n\ncommitted: 1\n")
	put(".procoder/todo/t1.md", "# tidy up\n\nStatus: closed 2026-08-25\nCreated: 2026-08-19\n\n## Description\n\nTidy.\n\n## Acceptance criteria\n\n- [x] tidied\n\n## Evidence\n\n- done\n")
	return dir
}

func migrateEnv(srv *orbittest.Server) host.Env {
	return host.Env{"PROCODER_ORBIT_TOKEN": orbittest.Token, "PROCODER_ORBIT_URL": srv.URL}
}

var migrateTarget = []string{"--org", orbittest.Org, "--project", orbittest.Project, "--board", orbittest.Board}

func nonGets(srv *orbittest.Server) []string {
	var out []string
	for _, r := range srv.Writes() {
		out = append(out, r.Method+" "+r.Path)
	}
	return out
}

// proved by: a dry run that sends any write — the fake records every
// non-GET — or one that exits 0 over a file it could not read.
func TestMigrateDryRunMakesNoWrites(t *testing.T) {
	srv := orbittest.New(t)
	srv.WithBacklog()
	dir := fileRepo(t)
	args := append([]string{"backlog", "migrate"}, migrateTarget...)
	code, out := runOrbit(t, dir, migrateEnv(srv), args...)
	if code != 0 {
		t.Fatalf("a clean dry run exits %d:\n%s", code, out)
	}
	for _, want := range []string{
		"milestone/m1 ->", "epic/e1 ->", "story/old-story ->", "sprint/001-sp ->", "todo/t1 ->",
		"would create: 1 milestone, 1 epic, 1 story, 1 todo, 1 sprint",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("the dry run does not print %q:\n%s", want, out)
		}
	}
	if w := nonGets(srv); len(w) != 0 {
		t.Fatalf("the dry run sent write request(s): %v", w)
	}
	// Without a target or a token the files are still read and mapped.
	code, out = runOrbit(t, dir, host.Env{}, "backlog", "migrate")
	if code != 0 || !strings.Contains(out, "story/old-story ->") || !strings.Contains(out, "Orbit: not checked") {
		t.Fatalf("no target: exit %d\n%s", code, out)
	}
	// An unparseable story: exit 1, naming the file, still no write.
	if err := os.WriteFile(filepath.Join(dir, ".procoder/backlog/stories/broken.md"), []byte("no title here\n\nStatus: open\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out = runOrbit(t, dir, migrateEnv(srv), args...)
	if code != 1 || !strings.Contains(out, ".procoder/backlog/stories/broken.md") {
		t.Fatalf("a broken story: exit %d\n%s", code, out)
	}
	if w := nonGets(srv); len(w) != 0 {
		t.Fatalf("write request(s): %v", w)
	}
}

// proved by: accepting two modes, a stray flag, or a missing target.
func TestMigrateFlags(t *testing.T) {
	srv := orbittest.New(t)
	srv.WithBacklog()
	dir := fileRepo(t)
	env := migrateEnv(srv)
	for name, c := range map[string]struct {
		args []string
		env  host.Env
		code int
		want string
	}{
		"two modes":        {[]string{"--apply", "--verify"}, env, 2, "different modes"},
		"a stray flag":     {[]string{"--force"}, env, 2, "not a flag of this command"},
		"no target":        {[]string{"--apply"}, env, 2, "--org, --project, --board"},
		"a flag's value":   {[]string{"--org"}, env, 2, "needs a value"},
		"no token":         {append([]string{"--apply"}, migrateTarget...), host.Env{"PROCODER_ORBIT_URL": srv.URL}, 1, "PROCODER_ORBIT_TOKEN"},
		"no url":           {append([]string{"--verify"}, migrateTarget...), host.Env{"PROCODER_ORBIT_TOKEN": orbittest.Token}, 1, "PROCODER_ORBIT_URL"},
		"cleanup no token": {append([]string{"--cleanup"}, migrateTarget...), host.Env{}, 1, "PROCODER_ORBIT_TOKEN"},
	} {
		t.Run(name, func(t *testing.T) {
			before := len(srv.Requests())
			code, out := runOrbit(t, dir, c.env, append([]string{"backlog", "migrate"}, c.args...)...)
			if code != c.code || !strings.Contains(out, c.want) {
				t.Fatalf("exit %d, want %d naming %q:\n%s", code, c.code, c.want, out)
			}
			if strings.Contains(out, orbittest.Token) {
				t.Fatalf("the token was printed:\n%s", out)
			}
			if len(srv.Requests()) != before {
				t.Fatal("a request went out")
			}
		})
	}
}

// proved by: sending the token to a URL the repository's orbit_url does not
// name — the env alone defines it only where config has none.
func TestMigrateBindsTheTokenToItsURL(t *testing.T) {
	srv := orbittest.New(t)
	srv.WithBacklog()
	dir := fileRepo(t)
	cfg := "[backlog]\norbit_url = \"https://orbit.example.com\"\n"
	if err := os.WriteFile(filepath.Join(dir, ".procoder/config.toml"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	before := len(srv.Requests())
	code, out := runOrbit(t, dir, migrateEnv(srv), append([]string{"backlog", "migrate", "--apply"}, migrateTarget...)...)
	if code != 1 || !strings.Contains(out, "is not [backlog] orbit_url") || strings.Contains(out, orbittest.Token) {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	if len(srv.Requests()) != before {
		t.Fatal("a request reached a URL the config does not name")
	}
}

// proved by: leaving old IDs to Orbit — the key is then reported unknown.
func TestOldIDResolves(t *testing.T) {
	srv := orbittest.New(t)
	b := srv.WithBacklog()
	story := b.AddIssue("story", "the first", "", "an open criterion")
	dir := orbitRepo(t, srv)
	mapJSON := `{"schema":1,"orbit":"` + srv.URL + `","project":"PROC","items":{
	  "story/old-story":{"key":"` + story.Key + `","id":"` + story.ID + `","idempotencyKey":"k","sourceSha256":"s","state":"complete","done":[]},
	  "story/half":{"key":"PROC-99","id":"nope","idempotencyKey":"k2","sourceSha256":"s","state":"pending","done":[]}}}`
	if err := os.WriteFile(filepath.Join(dir, ".procoder/orbit-map.json"), []byte(mapJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	env := migrateEnv(srv)
	code, out := runOrbit(t, dir, env, "backlog", "close", "story", "old-story")
	if !strings.Contains(out, "old-story is "+story.Key+" in Orbit") || !strings.Contains(out, story.Key+" stays OPEN") {
		t.Fatalf("exit %d: the old ID did not resolve to its key:\n%s", code, out)
	}
	if code, out := runOrbit(t, dir, env, "backlog", "criterion", "old-story"); code != 0 || !strings.Contains(out, "an open criterion") {
		t.Fatalf("criterion by the old ID: exit %d\n%s", code, out)
	}
	// A pending item has no identity yet: it is not resolved, and Orbit says it is unknown.
	if _, out := runOrbit(t, dir, env, "backlog", "criterion", "half"); strings.Contains(out, " in Orbit (from") {
		t.Fatalf("a pending item resolved:\n%s", out)
	}
	// A key is left alone.
	if code, out := runOrbit(t, dir, env, "backlog", "criterion", story.Key); code != 0 || strings.Contains(out, "in Orbit (from") {
		t.Fatalf("a key was rewritten: exit %d\n%s", code, out)
	}
}

// proved by: a migrate flag missing from the guide's section, or the section
// not naming the grants, the credential scope, the operator's permission and
// the resume step.
func TestMigrateGuideNamesEveryFlag(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "docs", "orbit-backend.md"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	_, section, ok := strings.Cut(text, "## Migrating an existing repository")
	if !ok {
		t.Fatal(`docs/orbit-backend.md has no "Migrating an existing repository" section`)
	}
	section, _, _ = strings.Cut(section, "\n## ")
	for _, flag := range migrateFlags {
		if !strings.Contains(section, flag) {
			t.Errorf("the migrate section does not mention %s", flag)
		}
	}
	for _, want := range []string{"`transition` grant", "`history` grant", "`history` credential scope", "`history.write`", "Resuming", "orbit-map.json"} {
		if !strings.Contains(section, want) {
			t.Errorf("the migrate section does not mention %s", want)
		}
	}
	// Every flag the table accepts for backlog is one of the section's or an older one.
	for _, f := range knownFlags["backlog"] {
		if !contains(migrateFlags, f) && !contains([]string{"--epic", "--milestone", "--severity"}, f) {
			t.Errorf("backlog accepts %s, which nobody documents", f)
		}
	}
}

// proved by: a dry run that lets an open sprint through without a stated end,
// or ignores the flag.
func TestMigrateDryRunWantsSprintEnds(t *testing.T) {
	srv := orbittest.New(t)
	srv.WithBacklog()
	dir := fileRepo(t)
	if err := os.WriteFile(filepath.Join(dir, ".procoder/backlog/sprints/002-now.md"), []byte("# now\n\nStatus: active\nCreated: 2026-08-29\n\n## Goal\n\nGo.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out := runOrbit(t, dir, migrateEnv(srv), "backlog", "migrate")
	if code != 1 || !strings.Contains(out, "--sprint-ends 002-now=YYYY-MM-DD") {
		t.Fatalf("without the flag: exit %d\n%s", code, out)
	}
	code, out = runOrbit(t, dir, migrateEnv(srv), "backlog", "migrate", "--sprint-ends", "002-now=2026-09-10")
	if code != 0 {
		t.Fatalf("with the flag: exit %d\n%s", code, out)
	}
	if w := nonGets(srv); len(w) != 0 {
		t.Fatalf("writes: %v", w)
	}
}

// proved by: a dry run that exits 0 over a project it would refuse to apply to.
func TestMigrateDryRunExitsOneOnForeignIssues(t *testing.T) {
	srv := orbittest.New(t)
	b := srv.WithBacklog()
	b.AddIssue("story", "somebody else's", "")
	dir := fileRepo(t)
	code, out := runOrbit(t, dir, migrateEnv(srv), append([]string{"backlog", "migrate"}, migrateTarget...)...)
	if code != 1 || !strings.Contains(out, "did not create") {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	if w := nonGets(srv); len(w) != 0 {
		t.Fatalf("writes: %v", w)
	}
}

// proved by: leaving a migrate flag out of the usage text.
func TestMigrateUsageNamesEveryFlag(t *testing.T) {
	for _, f := range migrateFlags {
		if !strings.Contains(usage, f) {
			t.Errorf("usage does not mention %s", f)
		}
	}
}

// proved by: resolving only what the first version did — each command that
// takes an old ID resolves it, a spec or plan name resolves to its document,
// and a name shared by a story and a todo is refused naming both.
func TestOldIDsResolveWhereCommandsTakeThem(t *testing.T) {
	srv := orbittest.New(t)
	b := srv.WithBacklog()
	story := b.AddIssue("story", "the story", "", "an open criterion")
	todo := b.AddIssue("task", "the todo", "")
	epic := b.AddIssue("epic", "the epic", "")
	doc := b.AddDocument("spec", "my-spec", "# my-spec\n\nStatus: draft\n", nil)
	dir := orbitRepo(t, srv)
	entry := func(key, id string) string {
		return `{"key":"` + key + `","id":"` + id + `","idempotencyKey":"k","sourceSha256":"s","state":"complete","done":[]}`
	}
	mapJSON := `{"schema":1,"orbit":"` + srv.URL + `","project":"PROC","items":{
	  "story/shared":` + entry(story.Key, story.ID) + `,
	  "todo/shared":` + entry(todo.Key, todo.ID) + `,
	  "story/only-story":` + entry(story.Key, story.ID) + `,
	  "todo/only-todo":` + entry(todo.Key, todo.ID) + `,
	  "epic/the-epic":` + entry(epic.Key, epic.ID) + `,
	  "spec/my-spec":{"key":null,"id":"` + doc.ID + `","idempotencyKey":"k","sourceSha256":"s","state":"complete","done":[]}}}`
	if err := os.WriteFile(filepath.Join(dir, ".procoder/orbit-map.json"), []byte(mapJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	env := migrateEnv(srv)
	for name, c := range map[string]struct {
		args []string
		want string
	}{
		"todo show":         {[]string{"todo", "show", "only-todo"}, "only-todo is " + todo.Key + " in Orbit"},
		"todo close":        {[]string{"todo", "close", "only-todo"}, "only-todo is " + todo.Key + " in Orbit"},
		"close epic":        {[]string{"backlog", "close", "epic", "the-epic"}, "the-epic is " + epic.Key + " in Orbit"},
		"close story":       {[]string{"backlog", "close", "story", "only-story"}, "only-story is " + story.Key + " in Orbit"},
		"criterion":         {[]string{"backlog", "criterion", "only-story"}, "only-story is " + story.Key + " in Orbit"},
		"sprint pull":       {[]string{"sprint", "pull", "only-story"}, "only-story is " + story.Key + " in Orbit"},
		"sprint carry":      {[]string{"sprint", "carry", "only-story", "why"}, "only-story is " + story.Key + " in Orbit"},
		"spec check":        {[]string{"spec", "check", "my-spec"}, "my-spec is " + doc.ID + " in Orbit"},
		"an ambiguous name": {[]string{"backlog", "criterion", "shared"}, "shared is ambiguous"},
	} {
		t.Run(name, func(t *testing.T) {
			code, out := runOrbit(t, dir, env, c.args...)
			if !strings.Contains(out, c.want) {
				t.Fatalf("exit %d, want %q:\n%s", code, c.want, out)
			}
			if name == "an ambiguous name" && (code != 2 || !strings.Contains(out, "story/shared") || !strings.Contains(out, "todo/shared")) {
				t.Fatalf("exit %d:\n%s", code, out)
			}
		})
	}
}
