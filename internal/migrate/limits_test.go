package migrate

import (
	"os"
	"runtime"
	"strings"
	"testing"
)

func sprintFile(created, status string) string {
	return "# long one\n\nStatus: " + status + "\nCreated: " + created + "\n\n## Goal\n\nSlow.\n"
}

// proved by: cutting a long sprint's end silently (the old behaviour), or
// refusing one Orbit holds (55 days after the start is the last good end).
func TestMigrateSprintOverFiftyFiveDaysIsAProblem(t *testing.T) {
	r := fixture(t)
	r.write(".procoder/backlog/sprints/002-long.md", sprintFile("2026-07-01", "closed 2026-08-26")) // day 56
	r.write(".procoder/backlog/sprints/003-fits.md", sprintFile("2026-07-01", "closed 2026-08-25")) // day 55
	r.commit("2026-08-29", "long sprints")
	got := problems(r)
	if !strings.Contains(got, "002-long.md: ran from 2026-07-01 to 2026-08-26") || strings.Contains(got, "003-fits") {
		t.Fatalf("problems:\n%s", got)
	}
	inv := Read(r.root)
	for _, n := range inv.Notes {
		if strings.Contains(n, "002-long") {
			t.Errorf("the loss is a note: %s", n)
		}
	}
}

// proved by: verify comparing no sprint dates — a sprint whose end moved in
// Orbit passes.
func TestMigrateVerifyComparesSprintDates(t *testing.T) {
	for name, edit := range map[string]func(o *orbitFixture){
		"end date":   func(o *orbitFixture) { o.b.Sprints[0].EndDate = "2026-09-30" },
		"start date": func(o *orbitFixture) { o.b.Sprints[0].StartDate = "2026-08-01" },
	} {
		t.Run(name, func(t *testing.T) {
			r, o := applied(t)
			if o.b.Sprints[0].StartDate != "2026-08-19" || o.b.Sprints[0].EndDate != "2026-08-27" {
				t.Fatalf("sprint dates %s..%s", o.b.Sprints[0].StartDate, o.b.Sprints[0].EndDate)
			}
			edit(o)
			if code, out := o.verify(r); code != 1 || !strings.Contains(out, "sprint/001-sp: "+name) {
				t.Fatalf("exit %d:\n%s", code, out)
			}
		})
	}
}

// proved by: scoping a story into a sprint Orbit has closed — Orbit refuses,
// and the run would stop after its other writes.
func TestMigrateStoryInAnAlreadyClosedSprintIsRefusedUpFront(t *testing.T) {
	r, o := applied(t)
	r.write(".procoder/backlog/stories/st3.md", story("`TestThree`: late", "open", "Created: 2026-08-30\nEpic: e1\nSprint: 001-sp", "- [ ] one", ""))
	r.commit("2026-08-30", "a late story")
	before := len(o.srv.Writes())
	if code := o.apply(r, nil); code != 1 || !o.said("stories/st3.md") || !o.said("already migrated and closed") {
		t.Fatalf("exit %d: %v", code, o.out)
	}
	if len(o.srv.Writes()) != before {
		t.Fatal("a write was sent before the refusal")
	}
}

// proved by: a derived step (the evidence note, a hop) landing after now for
// an item finished today — the fake refuses a time in the future.
func TestMigrateDerivedStepsNeverPassNow(t *testing.T) {
	r := fixture(t)
	// Finished a second before the clock: the criteria's decisions, the status
	// change and the evidence note all derive from that moment.
	r.write(".procoder/backlog/stories/st3.md", story("`TestThree`: today", "done", "Created: 2026-12-03\nEpic: e1\nSprint: -", "- [x] one\n- [x] two", "- ran it"))
	r.commitAt("2026-12-03T11:59:59Z", "done today")
	o := newOrbit(t)
	if code := o.apply(r, nil); code != 0 {
		t.Fatalf("exit %d: %v", code, o.out)
	}
}

// proved by: leaving specs, plans and ADRs out of the future check.
func TestMigrateDocumentDatedInTheFutureIsAProblem(t *testing.T) {
	r := fixture(t)
	r.write(".procoder/specs/future.md", specText)
	r.commit("2027-01-05", "from the future")
	if got := problems(r); !strings.Contains(got, "specs/future.md: is dated 2027-01-05, which is in the future") {
		t.Fatalf("problems:\n%s", got)
	}
}

// proved by: git reading a pathspec as a glob — the file is then unknown to
// git (no date) and `git rm` cannot remove it.
func TestMigrateFileNameWithPathspecMagic(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows forbids * in a file name, so no backlog file there can carry pathspec magic")
	}
	r := fixture(t)
	name := ".procoder/backlog/stories/st*.md"
	r.write(name, strings.Replace(story("`TestWeird`: x", "open", "Created: 2026-08-30\nEpic: e1\nSprint: -", "- [ ] one", ""), "Created: 2026-08-30\n", "", 1))
	r.commit("2026-08-30", "a file name with magic")
	// Read as a glob, the path would also match st1.md and st2.md and the
	// file would take their older first commit as its own.
	if it := Read(r.root).Find("story/st*"); it == nil || it.Events[0].At.Format("2006-01-02") != "2026-08-30" {
		t.Fatalf("the file's creation is %v, want the day of its own commit", it)
	}
	o := newOrbit(t)
	if code := o.apply(r, nil); code != 0 {
		t.Fatalf("apply exit %d: %v", code, o.out)
	}
	r.commit("2026-08-31", "the map")
	if code, out := o.cleanup(r); code != 0 {
		t.Fatalf("cleanup exit %d:\n%s", code, out)
	}
	if _, err := os.Stat(r.root + "/" + name); err == nil {
		t.Fatal("the file was not removed")
	}
}
