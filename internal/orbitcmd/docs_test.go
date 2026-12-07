package orbitcmd

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"procoder/internal/backlog"
	"procoder/internal/spec"
)

// orbitBackendSpec is this repository's own spec: a real, COMPLETE spec,
// so the test compares the controller on a file and on a document over
// something worth checking.
func orbitBackendSpec(t *testing.T) []byte {
	t.Helper()
	// A copy of the spec as it was when procoder's own backlog moved to
	// Orbit: the repository no longer keeps specs as files.
	raw, err := os.ReadFile(filepath.Join("testdata", "orbit-backend.md"))
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// proved by: judging the document with anything but the file-mode
// controller, or fingerprinting it differently from a file seed.
func TestOrbitSpecSeed(t *testing.T) {
	f := newFixture(t)
	raw := orbitBackendSpec(t)
	f.b.AddDocument("spec", "orbit-backend", string(raw), nil)
	// The repository root carries the answers and the code the spec cites,
	// so file and document are checked against the same repository.
	repo, _ := filepath.Abs(filepath.Join("..", ".."))

	var fileOut, docOut []string
	fileCode, _ := spec.CheckText(repo, "orbit-backend", string(raw), func(l string) { fileOut = append(fileOut, l) })
	docCode := DocCheck(context.Background(), f.conn, repo, KindSpec, "orbit-backend", func(l string) { docOut = append(docOut, l) })
	if fileCode != docCode || strings.Join(fileOut, "\n") != strings.Join(docOut, "\n") {
		t.Fatalf("file and document disagree:\nfile (%d):\n%s\ndocument (%d):\n%s",
			fileCode, strings.Join(fileOut, "\n"), docCode, strings.Join(docOut, "\n"))
	}

	f.out = nil
	if code := Seed(context.Background(), f.conn, repo, "orbit-backend", "Orbit usable", f.print); code != 0 {
		t.Fatalf("seed: exit %d, %q", code, f.out)
	}
	crits := backlog.SpecCriteria(raw)
	stories := strings.Count(strings.Join(f.out, "\n"), "Kind: story")
	if stories != len(crits) {
		t.Fatalf("%d criteria, %d story drafts", len(crits), stories)
	}
	if !f.said("Spec: orbit-backend @ "+backlog.SpecFingerprint(raw)) || !f.said("Milestone: Orbit usable") {
		t.Fatalf("epic draft lacks the fingerprint or milestone:\n%s", strings.Join(f.out, "\n"))
	}
	if len(f.writes()) != 0 {
		t.Fatal("seed wrote to Orbit; it only prints drafts")
	}
}

// A spec read back from the live Orbit came with `\[S-1\]` escapes, its
// comments as escaped text, a `procoder-id:` line from migration, and an
// Orbit title that is not the name its answers are recorded under. Every
// migrated spec then read NOT ready although each passed as a file.
//
// proved by: dropping orbitText from DocCheck — the verdicts disagree;
// keying by full.Title — the verdict names "Spec: Orbit backend", not the
// file's name. (That the name finds recorded answers is
// TestDocNameIsTheMigratedFileName's to prove.)
func TestOrbitSpecCheckReadsOrbitsSpelling(t *testing.T) {
	f := newFixture(t)
	raw := string(orbitBackendSpec(t))
	served := regexp.MustCompile(`\[([A-Z]+-\d+)\]`).ReplaceAllString(raw, `\[$1\]`)
	served = strings.NewReplacer("<!--", `\<!--`, "-->", `--\>`).Replace(served)
	served += "\nprocoder-id: spec/orbit-backend\n"
	if served == raw {
		t.Fatal("the fixture carries nothing Orbit escapes — this test checks nothing")
	}
	f.b.AddDocument("spec", "Spec: Orbit backend", served, nil)
	repo, _ := filepath.Abs(filepath.Join("..", ".."))

	var fileOut, docOut []string
	fileCode, _ := spec.CheckText(repo, "orbit-backend", raw, func(l string) { fileOut = append(fileOut, l) })
	docCode := DocCheck(context.Background(), f.conn, repo, KindSpec, "Spec: Orbit backend", func(l string) { docOut = append(docOut, l) })
	if fileCode != docCode || strings.Join(fileOut, "\n") != strings.Join(docOut, "\n") {
		t.Fatalf("file and Orbit's spelling disagree:\nfile (%d):\n%s\ndocument (%d):\n%s",
			fileCode, strings.Join(fileOut, "\n"), docCode, strings.Join(docOut, "\n"))
	}
	f.out = nil
	if code := Seed(context.Background(), f.conn, repo, "Spec: Orbit backend", "", f.print); code != 0 {
		t.Fatalf("seed: exit %d, %q", code, f.out)
	}
	if f.said(`\[S-`) {
		t.Fatalf("a seeded draft carries Orbit's escapes:\n%s", strings.Join(f.out, "\n"))
	}
}

// The drafts seed prints push as they are: the epic, then its stories
// naming it by title, and the epic joins its milestone.
func TestSeededDraftsPush(t *testing.T) {
	f := newFixture(t)
	f.b.AddDocument("spec", "s", "# s\n", nil)
	f.b.Milestones = append(f.b.Milestones, map[string]any{"id": "ms-1", "name": "Orbit usable", "state": "open"})
	epic := "# s\n\nKind: epic\nMilestone: Orbit usable\nSpec: s @ 0123456789ab\n\n## Description\n\nSeeded.\n"
	if code := f.push(f.draft("e.md", epic)); code != 0 {
		t.Fatalf("epic: exit %d, %q", code, f.out)
	}
	story := "# `TestA`: x\n\nKind: story\nEpic: s\n\n## Description\n\nWhy.\n\n## Acceptance criteria\n\n- [ ] `TestA`: x\n"
	if code := f.push(f.draft("s.md", story)); code != 0 {
		t.Fatalf("story by epic title: exit %d, %q", code, f.out)
	}
	e := f.b.Find("PROC-1")
	if f.b.Find("PROC-2").ParentID != e.ID {
		t.Fatal("the story is not under the epic it named by title")
	}
	if got := f.b.MilestoneIssues("ms-1"); len(got) != 1 || got[0] != e.ID {
		t.Fatalf("epic not added to its milestone: %v", got)
	}
}

// proved by: skipping the supersedes lookup, or reading a 404 from the
// documents route as "no records".
func TestOrbitADRCheck(t *testing.T) {
	f := newFixture(t)
	gone := f.b.AddDocument("decision", "Old", "", map[string]any{"key": "PROC-ADR-1", "status": "superseded",
		"contextMarkdown": "c", "decisionMarkdown": "d", "consequencesMarkdown": "q"})
	f.b.AddDocument("decision", "New", "", map[string]any{"key": "PROC-ADR-2", "status": "accepted",
		"contextMarkdown": "c", "decisionMarkdown": "d", "consequencesMarkdown": "q",
		"supersedes": map[string]any{"id": gone.ID, "key": "PROC-ADR-1"}})
	if code := ADRCheck(context.Background(), f.conn, f.print); code != 0 {
		t.Fatalf("whole records: exit %d, %q", code, f.out)
	}

	f.b.Documents = f.b.Documents[1:] // the superseded record is gone
	f.b.AddDocument("decision", "Hollow", "", map[string]any{"key": "PROC-ADR-3", "status": "proposed",
		"contextMarkdown": "c", "decisionMarkdown": "", "consequencesMarkdown": "q"})
	f.out = nil
	if code := ADRCheck(context.Background(), f.conn, f.print); code != 1 ||
		!f.said("PROC-ADR-2: supersedes PROC-ADR-1, which does not exist") || !f.said("PROC-ADR-3: Decision is empty") {
		t.Fatalf("exit %d, %q", code, f.out)
	}

	f.out = nil
	if code := ADRList(context.Background(), f.conn, f.print); code != 0 || !f.said("PROC-ADR-3  [proposed]  Hollow") {
		t.Fatalf("list: exit %d, %q", code, f.out)
	}
}

func TestNoDocumentStoreIsNotChecked(t *testing.T) {
	srv := newFixture(t)
	srv.srv.Handle("GET", "/documents", nil) // fall through to the fake's 404
	srv.out = nil
	if code := ADRList(context.Background(), srv.conn, srv.print); code != 1 || !srv.said("no document store") {
		t.Fatalf("exit %d, %q", code, srv.out)
	}
}
