package migrate

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"procoder/internal/backlog"
	"procoder/internal/orbit"
	"procoder/internal/orbit/orbittest"
)

// runDay is the day the fixture's clock says it is: every historical date
// in the fixture is earlier, and a write that carries this day instead of
// its own is a write that lost its history.
const runDay = "2026-12-03"

var runNow = time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)

// repo is a git repository holding a backlog, built commit by commit with
// the dates the history should have.
type repo struct {
	date string
	t    *testing.T
	root string
}

func newRepo(t *testing.T) *repo {
	t.Helper()
	r := &repo{t: t, root: t.TempDir()}
	r.git("init", "-q", "-b", "main")
	r.git("config", "user.email", "t@example.com")
	r.git("config", "user.name", "t")
	prev := now
	now = func() time.Time { return runNow }
	t.Cleanup(func() { now = prev })
	return r
}

func (r *repo) git(args ...string) string {
	r.t.Helper()
	cmd := exec.Command("git", append([]string{"-C", r.root}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_DATE="+r.date, "GIT_COMMITTER_DATE="+r.date)
	out, err := cmd.CombinedOutput()
	if err != nil {
		r.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}

func (r *repo) write(rel, text string) {
	r.t.Helper()
	p := filepath.Join(r.root, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		r.t.Fatal(err)
	}
}

// commit commits everything as of a date.
func (r *repo) commit(date, msg string) {
	r.t.Helper()
	r.date = date + "T10:00:00Z"
	r.git("add", "-A")
	r.git("commit", "-q", "-m", msg)
}

// commitAt commits everything at an exact moment.
func (r *repo) commitAt(moment, msg string) {
	r.t.Helper()
	r.date = moment
	r.git("add", "-A")
	r.git("commit", "-q", "-m", msg)
}

// commitOnly commits just the named paths as of a date, leaving everything
// else — a file that must stay untracked — as it is.
func (r *repo) commitOnly(date, msg string, paths ...string) {
	r.t.Helper()
	r.date = date + "T10:00:00Z"
	r.git(append([]string{"add", "--"}, paths...)...)
	r.git("commit", "-q", "-m", msg)
}

const specText = `# s1

Status: complete

## Problem

Why.

## Acceptance criteria

- [ ] one thing works
- [ ] another thing works
`

// fixture is the backlog the migration tests share: a milestone, an epic
// seeded from a spec, two stories (one finished in a sprint, one carried
// back), a closed sprint, a todo, two ADRs where the second supersedes the
// first, a spec and a plan, each with the history git should date.
func fixture(t *testing.T) *repo {
	r := newRepo(t)
	fp := backlog.SpecFingerprint([]byte(specText))
	r.write(".procoder/specs/s1.md", specText)
	r.write(".procoder/backlog/milestones/m1.md", "# M One\n\nStatus: open\nCreated: 2026-08-18\nTarget: 2026-09-30\n\n## Goal\n\nShip it.\n")
	r.write(".procoder/backlog/epics/e1.md", "# E One\n\nStatus: open\nCreated: 2026-08-18\nMilestone: m1\nSpec: s1 @ "+fp+"\n\n## Description\n\nThe epic.\n")
	r.write(".procoder/plans/p1.md", "# p1\n\nStatus: complete\nSpec: .procoder/specs/s1.md\n\n## Goal\n\nBuild.\n")
	r.commit("2026-08-18", "start")

	r.write(".procoder/backlog/stories/st1.md", story("`TestOne`: the first", "open", "Created: 2026-08-19\nEpic: e1\nSprint: 001-sp", "- [ ] first criterion\n- [ ] second criterion\n  continued here", ""))
	r.write(".procoder/backlog/stories/st2.md", story("`TestTwo`: the second", "open", "Created: 2026-08-19\nEpic: e1\nSprint: 001-sp", "- [ ] only criterion", ""))
	r.write(".procoder/backlog/sprints/001-sp.md", "# The first sprint\n\nStatus: active\nCreated: 2026-08-19\n\n## Goal\n\nGet going.\n\n## Stories\n\n<!-- pulled below -->\n")
	r.write(".procoder/todo/t1.md", story("tidy up", "open", "Created: 2026-08-19", "- [ ] tidied", ""))
	r.commit("2026-08-19", "work")

	r.write(".procoder/adr/0001-first.md", "# 0001 — first\n\nStatus: superseded-by-0002\nDate: 2026-08-20\n\n## Context\n\nc1\n\n## Decision\n\nd1\n\n## Consequences\n\nq1\n")
	r.write(".procoder/adr/0002-second.md", "# 0002 — second\n\nStatus: accepted\nDate: 2026-08-21\n\n## Context\n\nc2\n\n## Decision\n\nd2\n\n## Consequences\n\nq2\n")
	r.commit("2026-08-21", "adrs")

	r.write(".procoder/todo/t1.md", strings.Replace(story("tidy up", "open", "Created: 2026-08-19", "- [x] tidied", "- ran the suite\n- Fingerprint: abc123"), "Status: open", "Status: closed", 1))
	r.commit("2026-08-25", "close todo")

	r.write(".procoder/backlog/stories/st1.md", story("`TestOne`: the first", "done", "Created: 2026-08-19\nEpic: e1\nSprint: 001-sp", "- [x] first criterion\n- [x] second criterion\n  continued here", "- `go test ./...` green\n- Fingerprint: 0123456789ab"))
	r.write(".procoder/backlog/stories/st2.md", story("`TestTwo`: the second", "open", "Created: 2026-08-19\nEpic: e1\nSprint: -\nCarried: 001-sp — ran out of time", "- [ ] only criterion", ""))
	r.commit("2026-08-26", "finish")

	r.write(".procoder/backlog/sprints/001-sp.md", "# The first sprint\n\nStatus: done\nCreated: 2026-08-19\n\n## Goal\n\nGet going.\n\n## Stories\n\n<!-- pulled below -->\n\n## Result\n\ncommitted: 2\ndone: 1\ncarried: 1\n\n## Retro\n\nIt went fine.\n")
	r.write(".procoder/backlog/epics/e1.md", "# E One\n\nStatus: done 2026-08-27\nCreated: 2026-08-18\nMilestone: m1\nSpec: s1 @ "+fp+"\n\n## Description\n\nThe epic.\n")
	r.commit("2026-08-27", "close sprint")

	r.write(".procoder/backlog/milestones/m1.md", "# M One\n\nStatus: done 2026-08-28\nCreated: 2026-08-18\nTarget: 2026-09-30\n\n## Goal\n\nShip it.\n")
	r.commit("2026-08-28", "close milestone")
	return r
}

func story(title, status, headers, criteria, evidence string) string {
	return fmt.Sprintf("# %s\n\nStatus: %s\n%s\n\n## Description\n\nWhy it matters.\n\n## Acceptance criteria\n\n%s\n\n## Evidence\n\n%s\n", title, status, headers, criteria, evidence)
}

// orbitFixture is a fake Orbit with its backlog, an open connection, and
// the clock the fixture's runs use.
type orbitFixture struct {
	srv  *orbittest.Server
	b    *orbittest.Backlog
	conn *orbit.Conn
	out  []string
	// sprintEnds is what --sprint-ends would have said.
	sprintEnds map[string]string
}

func newOrbit(t *testing.T) *orbitFixture {
	t.Helper()
	srv := orbittest.New(t)
	b := srv.WithBacklog()
	b.Now = func() time.Time { return runNow }
	conn, err := orbit.Open(context.Background(), srv.Config(), srv.Env(), "test", nil)
	if err != nil {
		t.Fatal(err)
	}
	prev := documentHistory
	documentHistory = true // the rest of the pipeline is tested with documents carried; TestMigrateWaitsForOrbit510 covers the refusal
	t.Cleanup(func() { documentHistory = prev })
	return &orbitFixture{srv: srv, b: b, conn: conn}
}

func (o *orbitFixture) print(l string) { o.out = append(o.out, l) }

func (o *orbitFixture) said(part string) bool {
	return strings.Contains(strings.Join(o.out, "\n"), part)
}

func (o *orbitFixture) opts(hook func(string) error) Options {
	return Options{Repo: "test-repo", Hook: hook, Sleep: func(time.Duration) {}, Now: func() time.Time { return runNow }, SprintEnds: o.sprintEnds}
}

func (o *orbitFixture) apply(r *repo, hook func(string) error) int {
	o.out = nil
	return Apply(context.Background(), o.conn, r.root, o.opts(hook), o.print)
}

// body decodes a recorded request body into a generic map.
func body(t *testing.T, raw []byte) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("not JSON: %s", raw)
	}
	return m
}

func (r *repo) read(rel string) string {
	r.t.Helper()
	raw, err := os.ReadFile(filepath.Join(r.root, rel))
	if err != nil {
		r.t.Fatal(err)
	}
	return string(raw)
}
