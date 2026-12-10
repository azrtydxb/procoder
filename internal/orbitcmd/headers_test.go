package orbitcmd

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/azrtydxb/kuvryn-orbit-go/orbitclient"

	"procoder/internal/orbit"
	"procoder/internal/orbit/orbittest"
)

// conditional is the writes Orbit guards with an ETag: an update to
// something that exists. Everything else that writes creates, and carries
// an Idempotency-Key so a retry cannot create twice.
var conditional = regexp.MustCompile(`^(PATCH|PUT) |^POST /sprints/[^/]+/(start|scope|close)$|^POST /milestones/[^/]+/issues$`)

// keyed is the writes that must carry an Idempotency-Key: every POST but
// a claim's release, which Orbit fences by the claim instead.
var keyed = regexp.MustCompile(`^POST `)
var unkeyed = regexp.MustCompile(`^POST /claims/[^/]+/release$`)

// proved by: dropping Idempotency-Key from any create, transition, claim
// or submission, or If-Match from any update — the walk over every write
// a full Orbit-mode session sends names the request; accepting a
// different major apiVersion, refusing a newer minor, or requiring the
// client at anything but a release tag.
func TestOrbitClientHeaders(t *testing.T) {
	f := newFixture(t)
	sha := gitRepo(t, f.root)
	ctx := context.Background()

	// A whole session: every kind of create, a criterion with evidence, a
	// close, and a sprint from open to close.
	f.b.Milestones = append(f.b.Milestones, map[string]any{"id": "ms-1", "name": "M", "state": "open"})
	drafts := []string{
		"# M2\n\nKind: milestone\nTarget: 2027-03-01\n\n## Goal\n\nShip.\n",
		"# E\n\nKind: epic\nMilestone: M\n\n## Description\n\nWhy.\n",
		"# `TestA`: a\n\nKind: story\nEpic: E\n\n## Description\n\nWhy.\n\n## Acceptance criteria\n\n- [ ] `TestA`: a\n",
		"# Use Orbit\n\nKind: adr\n\n## Context\n\nTeams.\n\n## Decision\n\nOrbit.\n\n## Consequences\n\nNetwork.\n",
	}
	for i, d := range drafts {
		if code := f.push(f.draft("d"+string(rune('0'+i))+".md", d)); code != 0 {
			t.Fatalf("push %d: exit %d, %q", i, code, f.out)
		}
	}
	story := f.b.Find("PROC-2")
	if code := Criterion(ctx, f.conn, f.root, story.Key, 1, "met",
		[]Evidence{{"commit", sha}, {"note", "suite green"}}, f.print); code != 0 {
		t.Fatalf("criterion: exit %d, %q", code, f.out)
	}
	if code := f.closer(true).CloseStories([]string{story.Key}); code != 0 {
		t.Fatalf("close: exit %d, %q", code, f.out)
	}
	other := f.b.AddIssue("story", "B", "", "c")
	sp := f.sprints()
	if sp.Open("g", "2026-12-17") != 0 || sp.Pull([]string{other.Key}) != 0 ||
		sp.Carry(other.Key, "later") != 0 || sp.Close() != 0 {
		t.Fatalf("sprint: %q", f.out)
	}

	seen := map[string]bool{}
	for _, r := range f.writes() {
		line := r.Method + " " + r.Path
		seen[r.Method] = true
		if keyed.MatchString(line) && !unkeyed.MatchString(line) && r.Header.Get("Idempotency-Key") == "" {
			t.Errorf("%s sent without Idempotency-Key", line)
		}
		if conditional.MatchString(line) && r.Header.Get("If-Match") == "" {
			t.Errorf("%s sent without If-Match", line)
		}
	}
	for _, m := range []string{"POST", "PATCH", "PUT"} {
		if !seen[m] {
			t.Errorf("the session sent no %s; the walk proves nothing about it", m)
		}
	}

	t.Run("a different major apiVersion refuses, naming both", func(t *testing.T) {
		s := orbittest.New(t)
		s.APIVersion = "1.0.0"
		_, err := orbit.Open(ctx, s.Config(), s.Env(), "test")
		if err == nil || !strings.Contains(err.Error(), "1.0.0") || !strings.Contains(err.Error(), orbitclient.SpecVersion) {
			t.Fatalf("want a refusal naming 1.0.0 and %s, got %v", orbitclient.SpecVersion, err)
		}
	})
	t.Run("a newer minor continues, reading the server's version", func(t *testing.T) {
		s := orbittest.New(t)
		// One minor past the client's own version, so the case stays
		// "newer" through every client bump (it was a literal 0.9.0, which
		// the v0.9.0 client made equal).
		var major, minor int
		if _, err := fmt.Sscanf(orbitclient.SpecVersion, "%d.%d", &major, &minor); err != nil {
			t.Fatalf("client SpecVersion %q: %v", orbitclient.SpecVersion, err)
		}
		newer := fmt.Sprintf("%d.%d.0", major, minor+1)
		s.APIVersion = newer
		// No warning: a newer minor is compatible, and the client update
		// rides along to the next release instead of forcing one.
		conn, err := orbit.Open(ctx, s.Config(), s.Env(), "test")
		if err != nil {
			t.Fatalf("a server one minor ahead must open, got %v", err)
		}
		if conn.APIVersion != newer {
			t.Fatalf("Conn.APIVersion = %q, want the server's %s", conn.APIVersion, newer)
		}
	})
	t.Run("go.mod requires the client at a release tag", func(t *testing.T) {
		raw, err := os.ReadFile(filepath.Join("..", "..", "go.mod"))
		if err != nil {
			t.Fatal(err)
		}
		tag := regexp.MustCompile(`(?m)^require github\.com/azrtydxb/kuvryn-orbit-go v\d+\.\d+\.\d+\s*$`)
		if !tag.Match(raw) {
			t.Fatal("go.mod does not require github.com/azrtydxb/kuvryn-orbit-go at a release tag")
		}
		if strings.Contains(string(raw), "replace github.com/azrtydxb/kuvryn-orbit-go") {
			t.Fatal("go.mod replaces github.com/azrtydxb/kuvryn-orbit-go; it must be required at a release tag, unreplaced")
		}
	})
}
