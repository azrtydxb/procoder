package orbitcmd

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"procoder/internal/orbit"
	"procoder/internal/orbit/orbittest"
)

// fixture is a fake Orbit with a backlog, an open connection to it, and a
// repository directory to keep drafts in.
type fixture struct {
	t    *testing.T
	srv  *orbittest.Server
	b    *orbittest.Backlog
	conn *orbit.Conn
	root string
	out  []string
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	srv := orbittest.New(t)
	b := srv.WithBacklog()
	conn, err := orbit.Open(context.Background(), srv.Config(), srv.Env(), "test", nil)
	if err != nil {
		t.Fatal(err)
	}
	return &fixture{t: t, srv: srv, b: b, conn: conn, root: t.TempDir()}
}

func (f *fixture) draft(name, text string) string {
	f.t.Helper()
	p := filepath.Join(f.root, name)
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		f.t.Fatal(err)
	}
	return name
}

func (f *fixture) print(line string) { f.out = append(f.out, line) }

func (f *fixture) said(part string) bool {
	return strings.Contains(strings.Join(f.out, "\n"), part)
}

func (f *fixture) push(path string) int {
	f.out = nil
	return Push(context.Background(), f.root, f.conn, path, f.print)
}

// handshake is how many requests opening the connection costs; tests
// count what a command sent after it.
func (f *fixture) writes() []orbittest.Request { return f.srv.Writes() }

// proved by: removing the gap check before the switch (an empty draft
// reaches Orbit), dropping the duplicate search (a second push creates a
// second issue), or leaving the project out of the idempotency key.
func TestBacklogPushValidates(t *testing.T) {
	f := newFixture(t)
	epic := f.b.AddIssue("epic", "Orbit backend", "")

	empty := strings.Replace(goodStory, "An agent pushes a draft and Orbit gets an issue only when it is complete.", "", 1)
	empty = strings.Replace(empty, "PROC-1", epic.Key, 1)
	if code := f.push(f.draft("empty.md", empty)); code != 1 || !f.said("Description is empty") {
		t.Fatalf("empty draft: exit %d, said %q", code, f.out)
	}
	if n := len(f.writes()); n != 0 {
		t.Fatalf("an incomplete draft sent %d write(s)", n)
	}

	story := f.draft("story.md", strings.Replace(goodStory, "PROC-1", epic.Key, 1))
	if code := f.push(story); code != 0 || !f.said("created PROC-2") {
		t.Fatalf("complete draft: exit %d, said %q", code, f.out)
	}
	created := f.b.Find("PROC-2")
	if created == nil || created.ParentID != epic.ID || len(created.Criteria) != 2 || !created.Criteria[0].Required {
		t.Fatalf("issue not created as drafted: %+v", created)
	}
	creates := f.srv.Sent("POST", "/issues")
	if len(creates) != 1 || creates[0].Header.Get("Idempotency-Key") == "" {
		t.Fatalf("want one create carrying an Idempotency-Key, got %d", len(creates))
	}
	if puts := f.srv.Sent("PUT", "/issues/"+created.ID+"/acceptance-criteria"); len(puts) != 1 || puts[0].Header.Get("If-Match") == "" {
		t.Fatal("checklist replaced without If-Match")
	}

	if code := f.push(story); code != 1 || !f.said("already has a story") || !f.said("PROC-2") {
		t.Fatalf("second push: exit %d, said %q", code, f.out)
	}
	if n := len(f.srv.Sent("POST", "/issues")); n != 1 {
		t.Fatalf("pushing twice created %d issues", n)
	}

	// The key is the project's, not the draft's: another project gets its
	// own issue, never the first project's answer.
	other := orbit.Key("other-project", "story", "Push validates drafts", epic.ID)
	mine := orbit.Key(orbittest.ProjectID, "story", "Push validates drafts", epic.ID)
	if other == mine || creates[0].Header.Get("Idempotency-Key") != mine {
		t.Fatal("the idempotency key does not carry the project")
	}
}

// proved by: refusing every existing issue — an interrupted push could
// then never be finished, and its issue would stay without criteria.
func TestPushFinishesAnInterruptedCreate(t *testing.T) {
	f := newFixture(t)
	epic := f.b.AddIssue("epic", "Orbit backend", "")
	f.b.AddIssue("story", "Push validates drafts", epic.ID) // created, criteria never added
	if code := f.push(f.draft("s.md", strings.Replace(goodStory, "PROC-1", epic.Key, 1))); code != 0 || !f.said("completed PROC-2") {
		t.Fatalf("exit %d, said %q", code, f.out)
	}
	if got := f.b.Find("PROC-2"); len(got.Criteria) != 2 {
		t.Fatalf("criteria not added: %+v", got.Criteria)
	}
	if n := len(f.srv.Sent("POST", "/issues")); n != 0 {
		t.Fatalf("a duplicate was created (%d)", n)
	}
}

// proved by: sending the epic without its parent or the story's criterion
// as anything but the checklist.
func TestSeedPushCreatesEpicAndStories(t *testing.T) {
	f := newFixture(t)
	f.b.AddDocument("spec", "orbit-backend", "# orbit-backend\n", nil)
	epicDraft := "# orbit-backend\n\nKind: epic\nSpec: orbit-backend @ e6c3d221d38b\n\n## Description\n\nOrbit as the backlog backend.\n"
	if code := f.push(f.draft("epic.md", epicDraft)); code != 0 {
		t.Fatalf("epic: exit %d, %q", code, f.out)
	}
	epic := f.b.Find("PROC-1")
	if epic.Type != "epic" || !strings.HasSuffix(epic.Description, "Spec: orbit-backend @ e6c3d221d38b") {
		t.Fatalf("epic wrong: %+v", epic)
	}
	if links := f.b.Documents[0].Links; len(links) != 1 || links[0]["id"] != epic.ID || links[0]["relation"] != "relates" {
		t.Fatalf("epic not linked to its spec: %v", links)
	}
	for i, crit := range []string{"`TestA`: a thing happens", "`TestB`: another thing happens"} {
		d := "# " + crit + "\n\nKind: story\nEpic: PROC-1\n\n## Description\n\nWhy it matters.\n\n## Acceptance criteria\n\n- [ ] " + crit + "\n"
		if code := f.push(f.draft("s"+string(rune('a'+i))+".md", d)); code != 0 {
			t.Fatalf("story %d: exit %d, %q", i, code, f.out)
		}
	}
	for _, key := range []string{"PROC-2", "PROC-3"} {
		s := f.b.Find(key)
		if s.ParentID != epic.ID || len(s.Criteria) != 1 || !strings.HasPrefix(s.Criteria[0].Statement, "`Test") {
			t.Fatalf("%s: %+v", key, s)
		}
	}
}

func TestPushEpicRefusesAnUnknownSpec(t *testing.T) {
	f := newFixture(t)
	d := "# e\n\nKind: epic\nSpec: nowhere @ 0\n\n## Description\n\nWhy.\n"
	if code := f.push(f.draft("e.md", d)); code != 1 || !f.said("push the spec first") {
		t.Fatalf("exit %d, %q", code, f.out)
	}
	if n := len(f.writes()); n != 0 {
		t.Fatalf("%d write(s) for an epic whose spec is missing", n)
	}
}

// proved by: sending the draft's target as anything else, requiring one again,
// or sending an empty targetDate for a milestone with none.
func TestOrbitMilestoneTargetIsOptional(t *testing.T) {
	f := newFixture(t)
	if code := f.push(f.draft("m.md", "# Orbit usable\n\nKind: milestone\n\n## Goal\n\nThe team runs on Orbit.\n")); code != 0 {
		t.Fatalf("an undated milestone: exit %d, %q", code, f.out)
	}
	if raw := string(f.srv.Sent("POST", "/milestones")[0].Body); strings.Contains(raw, "targetDate") {
		t.Fatalf("an undated milestone sent a targetDate: %s", raw)
	}
	if code := f.push(f.draft("m2.md", "# Orbit dated\n\nKind: milestone\nTarget: 2027-03-01\n\n## Goal\n\nThe team runs on Orbit.\n")); code != 0 {
		t.Fatalf("exit %d, %q", code, f.out)
	}
	var body struct{ TargetDate, Name string }
	f.srv.Sent("POST", "/milestones")[1].JSON(t, &body)
	if body.TargetDate != "2027-03-01" || body.Name != "Orbit dated" {
		t.Fatalf("sent %+v", body)
	}
}

// proved by: sending status accepted, writing the old record, or resolving
// Supersedes: to anything but the old record's ID.
func TestOrbitADRSupersedePush(t *testing.T) {
	f := newFixture(t)
	old := f.b.AddDocument("decision", "Files backlog", "", map[string]any{"key": "PROC-ADR-2", "status": "accepted", "number": 2})
	d := "# Orbit backlog\n\nKind: adr\nSupersedes: PROC-ADR-2\n\n## Context\n\nTeams.\n\n## Decision\n\nOrbit.\n\n## Consequences\n\nNetwork.\n"
	if code := f.push(f.draft("adr.md", d)); code != 0 || !f.said("(proposed)") {
		t.Fatalf("exit %d, %q", code, f.out)
	}
	writes := f.writes()
	if len(writes) != 1 || writes[0].Path != "/documents" {
		t.Fatalf("want exactly one createDocument, got %d write(s)", len(writes))
	}
	var body struct {
		Kind   string
		Record struct{ Status, Supersedes, DecisionMarkdown string }
	}
	writes[0].JSON(t, &body)
	if body.Kind != "decision" || body.Record.Status != "proposed" || body.Record.Supersedes != old.ID || body.Record.DecisionMarkdown != "Orbit." {
		t.Fatalf("sent %+v", body)
	}
}

// The refusal carries the controller's own reasons: in Orbit mode `spec
// check` reads a document in the project, not the draft, so a refusal that
// only pointed there left no way to learn what was missing.
//
// proved by: discarding the controller's lines — "section missing: Users"
// is never said.
func TestPushSpecRunsTheController(t *testing.T) {
	f := newFixture(t)
	d := "# half-spec\n\nKind: spec\n\nStatus: draft\n\n## Problem\n\n"
	if code := f.push(f.draft("spec.md", d)); code != 1 || !f.said("the spec controller: section missing: Users") {
		t.Fatalf("exit %d, %q", code, f.out)
	}
	if len(f.writes()) != 0 {
		t.Fatal("an incomplete spec reached the server")
	}
}
