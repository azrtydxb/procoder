package ask

import (
	"os"
	"path/filepath"
	"testing"
)

// A spec kept both as a file and in Orbit yields the same question twice;
// it is asked once, and an extra question nobody else asks is added.
//
// proved by: appending extra without the seen check — the shared question
// is counted twice.
func TestCollectWithAsksEachQuestionOnce(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, ".procoder", "specs")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "two.md"), []byte("# two\n\n## Open questions\n\n- Ship first?\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	extra := []Question{{Source: "spec", Origin: "two", Text: "Ship first?"}, {Source: "spec", Origin: "three", Text: "Who owns it?"}}
	qs, _ := collectWith(root, extra)
	count := map[string]int{}
	for _, q := range qs {
		if q.Source == "spec" {
			count[q.Origin+"|"+q.Text]++
		}
	}
	if count["two|Ship first?"] != 1 || count["three|Who owns it?"] != 1 {
		t.Fatalf("spec questions: %v", count)
	}
}
