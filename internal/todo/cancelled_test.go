package todo

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const cancelledTask = `# Dropped chore

Status: cancelled 2026-10-24
Created: 2026-08-19

## Description

A chore nobody will do now.

## Acceptance criteria

- [ ] Dropped (owner, 2026-10-24)

## Evidence

<!-- nothing -->
`

// proved by: the close falling through to "already <status>" and exit 0 for
// a cancelled task, or stamping closed over it — either reads a dropped
// task as finished work.
func TestClosingACancelledTaskRefusesAndLeavesTheFile(t *testing.T) {
	root := t.TempDir()
	writeTask(t, root, "c", cancelledTask)
	out, lines := collect()
	if code := closeTask(root, "c", func() bool { return true }, out); code != 1 || !strings.Contains(strings.Join(*lines, "\n"), "is cancelled") {
		t.Fatalf("exit %d %v", code, *lines)
	}
	raw, _ := os.ReadFile(filepath.Join(root, Dir, "c.md"))
	if string(raw) != cancelledTask {
		t.Fatalf("the close rewrote a cancelled task:\n%s", raw)
	}
}

// proved by: the close counting `- [-]` as an unchecked box, or as a checked
// one (a task whose every criterion does not apply would close on nothing).
func TestANotApplicableCriterionClosesATaskWithoutEvidenceForIt(t *testing.T) {
	root := t.TempDir()
	writeTask(t, root, "na", strings.Replace(completeTask, "- [x] go test ./... passes", "- [-] go test ./... passes — nothing to build here", 1))
	out, lines := collect()
	if code := closeTask(root, "na", func() bool { return true }, out); code != 0 {
		t.Fatalf("exit %d %v", code, *lines)
	}

	writeTask(t, root, "none", strings.Replace(strings.Replace(completeTask, "- [x] widget", "- [-] widget", 1), "- [x] go test", "- [-] go test", 1))
	out2, lines2 := collect()
	if code := closeTask(root, "none", func() bool { return true }, out2); code != 1 || !strings.Contains(strings.Join(*lines2, "\n"), "no acceptance criterion is checked") {
		t.Fatalf("exit %d %v", code, *lines2)
	}
}
