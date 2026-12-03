package migrate

import (
	"fmt"
	"strings"
	"testing"
)

// the three kinds whose Orbit object a replay cannot edit
var unreplayable = map[string]struct {
	ref, file, route, from, to string
}{
	"sprint":    {"sprint/001-sp", ".procoder/backlog/sprints/001-sp.md", "/sprints", "Get going.", "Get going, differently."},
	"milestone": {"milestone/m1", ".procoder/backlog/milestones/m1.md", "/milestones", "Ship it.", "Ship it properly."},
	"ADR":       {"adr/0001", ".procoder/adr/0001-first.md", "/documents", "d1", "d1 reworded"},
}

// proved by: leaving the entry at the content of the refused first attempt —
// the fixed file then reads as "changed after applied" and the replay
// refuses it forever.
func TestMigrateCreateRefusedThenFixedIsNotChanged(t *testing.T) {
	for name, c := range unreplayable {
		t.Run(name, func(t *testing.T) {
			r := fixture(t)
			o := newOrbit(t)
			o.srv.Refuse("POST", c.route, 1)
			if code := o.apply(r, nil); code != 1 {
				t.Fatalf("the refused run exits %d: %v", code, o.out)
			}
			r.write(c.file, strings.Replace(r.read(c.file), c.from, c.to, 1))
			r.commit("2026-08-29", "fix the file Orbit turned down")
			if code := o.apply(r, nil); code != 0 {
				t.Fatalf("the rerun exits %d: %v", code, o.out)
			}
			if e := mapOf(t, r).Items[c.ref]; e.State != StateComplete || e.SourceSHA256 != Read(r.root).Find(c.ref).SHA {
				t.Fatalf("%s: %+v", c.ref, e)
			}
		})
	}
}

// proved by: finding out after the work — the refusal must come before the
// first write of the rerun, naming the file.
func TestMigrateEditedUnfinishedItemIsRefusedUpFront(t *testing.T) {
	for name, c := range unreplayable {
		t.Run(name, func(t *testing.T) {
			r := fixture(t)
			o := newOrbit(t)
			if code := o.apply(r, killAfter("create:"+c.ref, 1)); code != 1 {
				t.Fatalf("the killed run exits %d", code)
			}
			r.write(c.file, strings.Replace(r.read(c.file), c.from, c.to, 1))
			r.commit("2026-08-29", "edit an item that was created and not finished")
			before := len(o.srv.Writes())
			if code := o.apply(r, nil); code != 1 || !o.said(c.file) || !o.said("nothing was sent") {
				t.Fatalf("exit %d: %v", code, o.out)
			}
			if len(o.srv.Writes()) != before {
				t.Fatal("a write was sent before the refusal")
			}
		})
	}
}

// proved by: a hop's key that does not name the transition — after a lost
// response on the first hop, the second hop reused its key with another body
// (409 idempotency_conflict).
func TestMigrateHopKeyNamesTheTransition(t *testing.T) {
	r := fixture(t)
	o := newOrbit(t)
	o.b.StrictWorkflow = true
	o.srv.DropResponse("POST", "/issues/*/transitions", 1000)
	if code := o.apply(r, nil); code != 1 {
		t.Fatalf("exit %d: %v", code, o.out)
	}
	o.srv.DropResponse("POST", "/issues/*/transitions", 0)
	if code := o.apply(r, nil); code != 0 {
		t.Fatalf("the rerun exits %d: %v", code, o.out)
	}
	if st := o.issueOf("story/st1"); st.StatusCategory != "done" {
		t.Fatalf("st1 is %s", st.StatusCategory)
	}
}

// proved by: a chunk key by index — after a lost response on the first 200,
// the remaining one became chunk 0 with the first chunk's key (409).
func TestMigrateScopeChunkKeyNamesItsIssues(t *testing.T) {
	r := fixture(t)
	for i := range 201 {
		r.write(fmt.Sprintf(".procoder/backlog/stories/bulk%03d.md", i), story(fmt.Sprintf("`TestBulk%d`: x", i), "open", "Created: 2026-08-19\nEpic: e1\nSprint: 001-sp", "- [ ] one", ""))
	}
	r.commit("2026-08-20", "many stories")
	o := newOrbit(t)
	o.srv.DropResponse("POST", "/sprints/*/scope", 1000)
	if code := o.apply(r, nil); code != 1 {
		t.Fatalf("exit %d", code)
	}
	o.srv.DropResponse("POST", "/sprints/*/scope", 0)
	if code := o.apply(r, nil); code != 0 {
		t.Fatalf("the rerun exits %d: %v", code, o.out)
	}
	if n := len(o.b.Sprints[0].Members); n != 203 {
		t.Fatalf("the sprint holds %d, want 203", n)
	}
}

// proved by: a read outside the 429 handling — the run stops on a list or a
// get that Orbit rate-limits past the client's own retries.
func TestMigrateReadsWaitOutRateLimits(t *testing.T) {
	r := fixture(t)
	o := newOrbit(t)
	o.srv.Throttle("GET", "/issues", 6)
	o.srv.Throttle("GET", "/issues/*", 6)
	o.srv.Throttle("GET", "/sprints/*", 6)
	o.srv.Throttle("GET", "/issues/*/acceptance-criteria", 6)
	if code := o.apply(r, nil); code != 0 {
		t.Fatalf("exit %d: %v", code, o.out)
	}
}

// proved by: a story carried out of one sprint and finished in another being
// refused (the fake now refuses a scope onto a second open sprint), or an
// off-board issue being scoped.
func TestMigrateScopeAcrossSprints(t *testing.T) {
	t.Run("a story carried across two sprints", func(t *testing.T) {
		r := fixture(t)
		r.write(".procoder/backlog/sprints/002-next.md", "# The second sprint\n\nStatus: closed 2026-08-30\nCreated: 2026-08-28\n\n## Goal\n\nFinish.\n")
		r.write(".procoder/backlog/stories/st2.md", story("`TestTwo`: the second", "done 2026-08-29", "Created: 2026-08-19\nEpic: e1\nSprint: 002-next\nCarried: 001-sp — ran out of time", "- [x] only criterion", "- done"))
		r.commit("2026-08-30", "carried and finished")
		o := newOrbit(t)
		if code := o.apply(r, nil); code != 0 {
			t.Fatalf("exit %d: %v", code, o.out)
		}
		st2 := o.issueOf("story/st2")
		if st2.StatusCategory != "done" || len(o.b.Sprints) != 2 {
			t.Fatalf("st2 %s, %d sprints", st2.StatusCategory, len(o.b.Sprints))
		}
	})
	t.Run("an off-board issue", func(t *testing.T) {
		r := fixture(t)
		o := newOrbit(t)
		hook := func(step string) error {
			if strings.HasPrefix(step, "create:story/st1") {
				o.issueOf("story/st1").OffBoard = true
			}
			return nil
		}
		if code := o.apply(r, hook); code != 1 || !o.said("not_on_board") {
			t.Fatalf("exit %d: %v", code, o.out)
		}
	})
}

// proved by: skipping a complete entry that has no ID, and by not reading the
// milestone's issue count.
func TestMigrateVerifyReportsMapAndMilestoneGaps(t *testing.T) {
	t.Run("a complete entry with no ID", func(t *testing.T) {
		r, o := applied(t)
		m := mapOf(t, r)
		m.Items["story/st1"].ID = nil
		if err := m.Save(); err != nil {
			t.Fatal(err)
		}
		if code, out := o.verify(r); code != 1 || !strings.Contains(out, "story/st1: map entry") {
			t.Fatalf("exit %d:\n%s", code, out)
		}
	})
	t.Run("an epic missing from its milestone", func(t *testing.T) {
		r, o := applied(t)
		o.b.Milestones[0]["issueCount"] = 0
		if code, out := o.verify(r); code != 1 || !strings.Contains(out, "milestone/m1: epics") {
			t.Fatalf("exit %d:\n%s", code, out)
		}
	})
}
