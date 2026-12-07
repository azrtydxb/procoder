package migrate

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"procoder/internal/format"
	"procoder/internal/security"
)

// --cleanup refuses until orbit-map.json is committed, and the first real
// map (418 items into PROC) could not be committed: the gate read every
// "idempotencyKey": "<sha256>" as a leaked credential and found the file
// unformatted.
//
// proved by: writing the key on a complete entry (the secret scan flags
// it), or dropping inlineShortArrays (prettier collapses "done").
func TestTheMapOfACompleteRunCanBeCommitted(t *testing.T) {
	r, _ := applied(t)
	path := filepath.Join(r.root, MapFile)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "idempotencyKey") {
		t.Fatalf("a complete map still carries idempotency keys:\n%s", raw)
	}
	if _, err := exec.LookPath("gitleaks"); err == nil {
		if got := security.SecretsChangedFiles(r.root, []string{path}); len(got) != 0 {
			t.Fatalf("the secret scan flags the map: %v", got)
		}
	}
	if _, err := exec.LookPath("prettier"); err == nil {
		if res := format.Check(path); res.Verdict != format.Clean {
			t.Fatalf("the map is not as prettier writes it: %v %s", res.Verdict, res.Reason)
		}
	}
}

// A complete entry read back without its key gets it derived again, so a
// rerun over a committed map sends the same keys it sent the first time.
//
// proved by: not restoring the key in Entry — the entry keeps "".
func TestACompleteEntryGetsItsKeyBack(t *testing.T) {
	m := &Map{Schema: 1, Items: map[string]*Entry{"story/s": {State: StateComplete, Done: []string{"create"}}}}
	if got := m.Entry("story/s", "k1", "sha").IdempotencyKey; got != "k1" {
		t.Fatalf("key %q, want the derived one", got)
	}
}

// proved by: inlining every array — a long one then runs past prettier's
// width, where prettier keeps one element per line.
func TestOnlyShortArraysGoOnOneLine(t *testing.T) {
	short := "{\n  \"done\": [\n    \"create\",\n    \"criteria\"\n  ]\n}"
	if got := string(inlineShortArrays([]byte(short))); !strings.Contains(got, `"done": ["create", "criteria"]`) {
		t.Fatalf("a short array stayed split:\n%s", got)
	}
	var b strings.Builder
	b.WriteString("{\n  \"done\": [\n")
	for i := range 12 {
		if i > 0 {
			b.WriteString(",\n")
		}
		b.WriteString("    \"transitions:operation\"")
	}
	b.WriteString("\n  ]\n}")
	if got := string(inlineShortArrays([]byte(b.String()))); strings.Contains(got, `["transitions`) {
		t.Fatalf("a long array was put on one line:\n%s", got)
	}
}
