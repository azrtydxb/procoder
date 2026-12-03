package store

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// allowedDeps is every module procoder may require, each with why. A
// module joins this list only when it is itself standard-library only, so
// procoder's transitive set stays exactly this list.
var allowedDeps = map[string]string{
	// The Orbit backend's client (spec orbit-backend, decided 2026-12-02):
	// generated from Orbit's contract, no dependencies of its own.
	"github.com/azrtydxb/kuvryn-orbit-go": "Orbit client, standard library only",
}

var requireLine = regexp.MustCompile(`(?m)^\s*(?:require\s+)?([a-z0-9.\-]+\.[a-z]+/\S+)\s+v\S+`)

// proved by: requiring any module outside allowedDeps fails this, and so
// does an allowed module that brings one in transitively.
//
// The lockfile in this package is an O_EXCL file rather than flock because
// a portable flock/LockFileEx pair costs golang.org/x/sys. That reasoning
// holds only while procoder's dependencies stay this short, standard-
// library-only list, so the claim gets a test rather than a comment.
func TestNoModuleDependencies(t *testing.T) {
	raw, err := os.ReadFile("../../go.mod")
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range requireLine.FindAllStringSubmatch(string(raw), -1) {
		if _, ok := allowedDeps[m[1]]; !ok {
			t.Errorf("go.mod requires %s, which is not in allowedDeps — the reason the lock is a lockfile no longer holds", m[1])
		}
	}
	// The whole module graph, not only the direct requires: an allowed
	// module that grows a dependency of its own puts it here.
	cmd := exec.Command("go", "list", "-m", "all")
	cmd.Dir = filepath.Join("..", "..")
	graph, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list -m all: %v", err)
	}
	for _, line := range strings.Split(strings.TrimSpace(string(graph)), "\n") {
		mod := strings.Fields(line)[0]
		if _, ok := allowedDeps[mod]; !ok && mod != "procoder" {
			t.Errorf("the module graph holds %s, which is not in allowedDeps", mod)
		}
	}
}
