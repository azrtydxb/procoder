package migrate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// proved by: an --apply that leaves an edited file's old content in Orbit
// (verify then still reports it), or one that rewrites an immutable record.
func TestMigrateReplaysAnEdit(t *testing.T) {
	r, o := applied(t)
	p := filepath.Join(r.root, ".procoder/backlog/stories/st1.md")
	raw, _ := os.ReadFile(p)
	edited := strings.Replace(string(raw), "green", "very green", 1)
	edited = strings.Replace(edited, "Why it matters.", "Why it matters, said better.", 1)
	edited = strings.Replace(edited, "- [x] second criterion\n  continued here", "- [x] second criterion\n  continued here\n- [-] a third one, not applicable — covered elsewhere", 1)
	r.write(".procoder/backlog/stories/st1.md", edited)
	r.commit("2026-08-30", "edit the story")
	if code, _ := o.verify(r); code != 1 {
		t.Fatal("verify must report the edit")
	}
	if code := o.apply(r, nil); code != 0 || !o.said("replayed the change to .procoder/backlog/stories/st1.md") {
		t.Fatalf("apply exit %d: %v", code, o.out)
	}
	st1 := o.issueOf("story/st1")
	if len(st1.Evidence) != 1 || !strings.Contains(st1.Evidence[0]["text"].(string), "very green") {
		t.Errorf("evidence after the replay: %v", st1.Evidence)
	}
	if len(st1.Criteria) != 3 || st1.Criteria[2].State != "not_applicable" || st1.Criteria[0].State != "met" {
		t.Errorf("criteria after the replay: %+v", st1.Criteria)
	}
	r.commit("2026-08-30", "the map")
	if code, out := o.verify(r); code != 0 {
		t.Fatalf("verify after the replay: %d\n%s", code, out)
	}
	// A second apply with nothing changed sends nothing.
	before := len(o.srv.Writes())
	if code := o.apply(r, nil); code != 0 || len(o.srv.Writes()) != before {
		t.Fatalf("a rerun over a clean state wrote %d request(s)", len(o.srv.Writes())-before)
	}

	// A spec's body is replayed (the fingerprint is of its criteria, so an
	// edit elsewhere in it does not move an epic's recorded one).
	r.write(".procoder/specs/s1.md", strings.Replace(specText, "Why.", "Why, more.", 1))
	r.commit("2026-08-31", "edit the spec")
	if code := o.apply(r, nil); code != 0 {
		t.Fatalf("apply after a spec edit: exit %d: %v", code, o.out)
	}
	for _, d := range o.b.Documents {
		if d.Kind == "spec" && !strings.Contains(d.Body, "Why, more.") {
			t.Errorf("the spec's body was not replayed: %q", d.Body)
		}
	}
}

func TestMigrateRefusesToReplayAnImmutableRecord(t *testing.T) {
	r, o := applied(t)
	r.write(".procoder/adr/0002-second.md", strings.Replace(r.read(".procoder/adr/0002-second.md"), "d2", "d2 reworded", 1))
	r.commit("2026-08-30", "edit an accepted record")
	if code := o.apply(r, nil); code != 1 || !o.said("decision records are immutable") {
		t.Fatalf("exit %d: %v", code, o.out)
	}
}
