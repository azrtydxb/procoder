package migrate

import (
	"strings"
	"testing"
)

// proved by: dropping the Evidence section (no note arrives), splitting it
// (two notes), rewording it (the Fingerprint: line is kept as written), or
// dropping the Carried:/Blocked-by: headers from the description.
func TestMigrateEvidenceAndCarried(t *testing.T) {
	r := fixture(t)
	r.write(".procoder/backlog/stories/st3.md", story("`TestThree`: waits", "open", "Created: 2026-08-30\nEpic: e1\nSprint: -\nBlocked-by: the decision about X", "- [ ] one", ""))
	r.commit("2026-08-30", "a blocked story")
	o := newOrbit(t)
	if code := o.apply(r, nil); code != 0 {
		t.Fatalf("exit %d: %v", code, o.out)
	}
	st1 := o.issueOf("story/st1")
	if len(st1.Evidence) != 1 {
		t.Fatalf("%d evidence refs, want one note for the whole Evidence section", len(st1.Evidence))
	}
	ev := st1.Evidence[0]
	want := "- `go test ./...` green\n- Fingerprint: 0123456789ab"
	if ev["kind"] != "note" || ev["text"] != want {
		t.Errorf("evidence %v, want a note holding %q unchanged", ev, want)
	}
	if _, linked := ev["criterionId"]; linked && ev["criterionId"] != nil {
		t.Errorf("the note is linked to a criterion (%v), but an Evidence section belongs to the whole story", ev["criterionId"])
	}
	if src, _ := ev["source"].(string); src == "" || len([]rune(src)) > 200 {
		t.Errorf("source %q", src)
	}
	st2 := o.issueOf("story/st2")
	if !strings.Contains(st2.Description, "## Carried\n\n- 001-sp — ran out of time") {
		t.Errorf("st2's description lost its Carried line:\n%s", st2.Description)
	}
	st3 := o.issueOf("story/st3")
	if !strings.Contains(st3.Description, "## Blocked by\n\nthe decision about X") {
		t.Errorf("st3's description lost its Blocked-by line:\n%s", st3.Description)
	}
	if !strings.HasSuffix(st3.Description, Marker("story/st3")) {
		t.Errorf("the marker is not the description's last line:\n%s", st3.Description)
	}
}

// A story carried out of a sprint and pulled back into it names the sprint
// twice, as Sprint: and as Carried:. Orbit's scope holds it once.
// proved by: counting the story once per list — verify then expects it twice
// and reports a scope mismatch that is not there, which also blocks --cleanup.
func TestMigrateStoryCarriedAndFinishedInOneSprintIsScopedOnce(t *testing.T) {
	r := fixture(t)
	r.write(".procoder/backlog/stories/st2.md", story("`TestTwo`: the second", "done", "Created: 2026-08-19\nEpic: e1\nSprint: 001-sp\nCarried: 001-sp — ran out of time, then pulled back in", "- [x] only criterion", "- finished after all"))
	r.commit("2026-08-30", "st2 pulled back into its sprint and done")
	o := newOrbit(t)
	if code := o.apply(r, nil); code != 0 {
		t.Fatalf("exit %d: %v", code, o.out)
	}
	if n := len(o.b.Sprints[0].Members); n != 2 {
		t.Errorf("the sprint's scope holds %d issues, want 2", n)
	}
	r.commit("2026-08-30", "the map")
	if code, out := o.verify(r); code != 0 {
		t.Fatalf("verify: %d\n%s", code, out)
	}
}

// proved by: refusing a title over Orbit's 500 characters (the migration
// would then never finish on a backlog seeded from long criteria), or cutting
// it without keeping the whole title in the description.
func TestMigrateLongTitleIsCarried(t *testing.T) {
	r := fixture(t)
	long := strings.TrimSpace("`TestLong`: " + strings.Repeat("a long criterion ", 40))
	r.write(".procoder/backlog/stories/st3.md", story(long, "open", "Created: 2026-08-30\nEpic: e1\nSprint: -", "- [ ] one", ""))
	r.commit("2026-08-30", "a story with a long title")
	o := newOrbit(t)
	if code := o.apply(r, nil); code != 0 {
		t.Fatalf("exit %d: %v", code, o.out)
	}
	st3 := o.issueOf("story/st3")
	if n := len([]rune(st3.Summary)); n != 500 {
		t.Errorf("the summary is %d characters, want 500", n)
	}
	if !strings.HasPrefix(st3.Description, "Title: "+long) {
		t.Errorf("the description does not start with the full title:\n%.120s", st3.Description)
	}
	r.commit("2026-08-30", "the map")
	if code, out := o.verify(r); code != 0 {
		t.Fatalf("verify: %d\n%s", code, out)
	}
}
