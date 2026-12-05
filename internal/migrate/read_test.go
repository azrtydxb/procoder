package migrate

import (
	"strings"
	"testing"

	"procoder/internal/backlog"
)

func problems(r *repo) string {
	inv := Read(r.root)
	return strings.Join(append(inv.Problems, inv.Uncarriable...), "\n")
}

// proved by: skipping a check — each case is an edge the spec names, and
// each must be listed by the dry run, never dropped or guessed.
func TestMigrateReadEdges(t *testing.T) {
	cases := map[string]struct {
		edit func(r *repo)
		want string
	}{
		"a story naming an epic that does not exist": {func(r *repo) {
			r.write(".procoder/backlog/stories/st1.md", story("`TestOne`: x", "open", "Created: 2026-08-19\nEpic: nope\nSprint: -", "- [ ] one", ""))
		}, "Epic: nope names no epic"},
		"a story naming a sprint that does not exist": {func(r *repo) {
			r.write(".procoder/backlog/stories/st1.md", story("`TestOne`: x", "open", "Created: 2026-08-19\nEpic: e1\nSprint: 999-gone", "- [ ] one", ""))
		}, "Sprint: 999-gone names no sprint"},
		"a second open sprint": {func(r *repo) {
			r.write(".procoder/backlog/sprints/001-sp.md", "# one\n\nStatus: active\nCreated: 2026-08-19\n\n## Goal\n\ng\n")
			r.write(".procoder/backlog/sprints/002-sp.md", "# two\n\nStatus: active\nCreated: 2026-08-20\n\n## Goal\n\ng\n")
		}, "second open sprint"},
		"a file with no Created: and no git history": {func(r *repo) {
			r.write(".procoder/backlog/stories/st9.md", strings.Replace(story("`TestNine`: x", "open", "Created: 2026-08-19\nEpic: e1\nSprint: -", "- [ ] one", ""), "Created: 2026-08-19\n", "", 1))
		}, "st9.md: has no Created: header and no git history"},
		"a file with no title": {func(r *repo) {
			r.write(".procoder/backlog/stories/st9.md", "Status: open\n")
		}, "st9.md: has no `# title` line"},
		"a status Orbit has no name for": {func(r *repo) {
			r.write(".procoder/backlog/stories/st1.md", story("`TestOne`: x", "blocked", "Created: 2026-08-19\nEpic: e1\nSprint: -", "- [ ] one", ""))
		}, "Status: blocked"},
		"a done item with no date anywhere": {func(r *repo) {
			r.write(".procoder/backlog/stories/st9.md", story("`TestNine`: x", "done", "Created: 2026-08-19\nEpic: e1\nSprint: -", "- [x] one", ""))
		}, "differs from its last commit and carries no date"},
		"prose in the criteria": {func(r *repo) {
			r.write(".procoder/backlog/stories/st1.md", story("`TestOne`: x", "open", "Created: 2026-08-19\nEpic: e1\nSprint: -", "Some prose.\n- [ ] one", ""))
		}, "is not a `- [ ]` line"},
		"a future date": {func(r *repo) {
			r.write(".procoder/backlog/stories/st9.md", story("`TestNine`: x", "open", "Created: 2027-01-01\nEpic: e1\nSprint: -", "- [ ] one", ""))
		}, "in the future"},
		"a superseded record naming nothing": {func(r *repo) {
			r.write(".procoder/adr/0001-first.md", strings.Replace(r.read(".procoder/adr/0001-first.md"), "0002", "0007", 1))
		}, "names no record"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			r := fixture(t)
			c.edit(r)
			// Committed, except the cases that are about files git has not seen.
			if !strings.Contains(name, "no git history") && !strings.Contains(name, "no date anywhere") {
				r.commit("2026-08-29", "edit")
			}
			if got := problems(r); !strings.Contains(got, c.want) {
				t.Fatalf("want a problem containing %q, got:\n%s", c.want, got)
			}
		})
	}
}

// proved by: treating drift as a problem (it blocks --apply), or dropping
// the recorded line from the epic's description.
func TestMigrateSpecDriftIsANote(t *testing.T) {
	r := fixture(t)
	o := newOrbit(t)
	r.write(".procoder/specs/s1.md", specText+"- [ ] a new criterion\n")
	r.commit("2026-08-29", "the spec moved on")
	inv := Read(r.root)
	if !inv.Clean() || !strings.Contains(strings.Join(inv.Notes, "\n"), "was seeded at fingerprint") {
		t.Fatalf("problems %v, notes %v", inv.Problems, inv.Notes)
	}
	if code := o.apply(r, nil); code != 0 {
		t.Fatalf("exit %d: %v", code, o.out)
	}
	e := o.issueOf("epic/e1")
	if !strings.Contains(e.Description, "Spec: s1 @ "+backlog.SpecFingerprint([]byte(specText))) {
		t.Errorf("the epic lost its recorded line:\n%s", e.Description)
	}
}

// proved by: migrating an active sprint as closed, or failing on it.
func TestMigrateActiveSprintStaysActive(t *testing.T) {
	r := fixture(t)
	r.write(".procoder/backlog/sprints/002-now.md", "# the current sprint\n\nStatus: active\nCreated: 2026-08-29\n\n## Goal\n\nCarry on.\n")
	r.write(".procoder/backlog/stories/st3.md", story("`TestThree`: now", "open", "Created: 2026-08-29\nEpic: e1\nSprint: 002-now", "- [ ] one", ""))
	r.commit("2026-08-29", "an open sprint")
	o := newOrbit(t)
	o.sprintEnds = map[string]string{"002-now": "2026-09-10"}
	if code := o.apply(r, nil); code != 0 {
		t.Fatalf("exit %d: %v", code, o.out)
	}
	var cur *struct{ state, closed string }
	for _, sp := range o.b.Sprints {
		if strings.Contains(sp.Goal, "sprint/002-now") {
			cur = &struct{ state, closed string }{sp.State, sp.ClosedAt}
		}
	}
	if cur == nil || cur.state != "active" || cur.closed != "" || o.b.Sprints[1].EndDate != "2026-09-10" || o.b.Sprints[1].StartDate != "2026-08-29" {
		t.Fatalf("the open sprint is %+v", cur)
	}
	if e := mapOf(t, r).Items["sprint/002-now"]; e.State != StateComplete || e.Has("close") {
		t.Errorf("the open sprint's entry: %+v", e)
	}
}

// proved by: swallowing a refused grant — the run must stop at the first
// refused write, name Orbit's code, keep what it did, and resume after the
// grant is given.
func TestMigrateMissingHistoryGrant(t *testing.T) {
	r := fixture(t)
	o := newOrbit(t)
	o.b.NoHistory = true
	if code := o.apply(r, nil); code != 1 || !o.said("forbidden") || !o.said("rerun") {
		t.Fatalf("exit %d: %v", code, o.out)
	}
	m := mapOf(t, r)
	if e := m.Items["milestone/m1"]; e == nil || e.State != StateCreated {
		t.Errorf("the milestone, written before the first refused write, is %+v", e)
	}
	if e := m.Items["epic/e1"]; e == nil || e.State != StatePending {
		t.Errorf("the epic, whose create was refused, is %+v", e)
	}
	o.b.NoHistory = false
	if code := o.apply(r, nil); code != 0 {
		t.Fatalf("the rerun exits %d: %v", code, o.out)
	}
}

// proved by: letting a live write reach a migrated issue — the fake refuses
// the next historical write with live_history_exists, so a run that edits an
// issue between its historical writes fails here.
func TestMigrateNeverWritesLiveToAMigratedIssue(t *testing.T) {
	r := fixture(t)
	o := newOrbit(t)
	if code := o.apply(r, nil); code != 0 {
		t.Fatalf("exit %d: %v", code, o.out)
	}
	for _, it := range o.b.Issues {
		if it.Live {
			t.Errorf("%s has live history; the migration wrote to it outside the historical path", it.Key)
		}
	}
	for _, w := range o.srv.Writes() {
		if !strings.HasPrefix(w.Path, "/issues/") {
			continue
		}
		var b map[string]any
		w.JSON(t, &b)
		if _, ok := b["occurredAt"]; !ok {
			t.Errorf("%s %s carries no occurredAt: a live write to a migrated issue", w.Method, w.Path)
		}
	}
}

// proved by: inventing an end date for an open sprint, or accepting one that
// does not parse, precedes the start, is 56 days out out, or names no open
// sprint.
func TestMigrateOpenSprintNeedsAStatedEnd(t *testing.T) {
	setup := func() (*repo, *orbitFixture) {
		r := fixture(t)
		r.write(".procoder/backlog/sprints/002-now.md", "# the current sprint\n\nStatus: active\nCreated: 2026-08-29\n\n## Goal\n\nCarry on.\n")
		r.commit("2026-08-29", "an open sprint")
		return r, newOrbit(t)
	}
	cases := map[string]struct {
		ends map[string]string
		want string
	}{
		"no flag":            {nil, "pass --sprint-ends 002-now=YYYY-MM-DD"},
		"not a date":         {map[string]string{"002-now": "soon"}, "is not a YYYY-MM-DD date"},
		"before the start":   {map[string]string{"002-now": "2026-08-28"}, "is before the sprint's start"},
		"56 days out":        {map[string]string{"002-now": "2026-10-24"}, "more than 55 days after"},
		"an unknown id":      {map[string]string{"002-now": "2026-09-10", "999-gone": "2026-09-10"}, "999-gone: names no open sprint"},
		"a closed sprint id": {map[string]string{"002-now": "2026-09-10", "001-sp": "2026-09-10"}, "001-sp: names no open sprint"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			r, o := setup()
			o.sprintEnds = c.ends
			if code := o.apply(r, nil); code != 1 || !o.said(c.want) {
				t.Fatalf("exit %d, want a refusal naming %q: %v", code, c.want, o.out)
			}
			if n := len(o.srv.Writes()); n != 0 {
				t.Fatalf("%d write(s) before the refusal", n)
			}
		})
	}
	t.Run("exactly 55 days after is allowed", func(t *testing.T) {
		r, o := setup()
		o.sprintEnds = map[string]string{"002-now": "2026-10-23"}
		if code := o.apply(r, nil); code != 0 {
			t.Fatalf("exit %d: %v", code, o.out)
		}
	})
}

// proved by: dropping any of these shapes silently — verify would pass and
// cleanup would delete the file with the text in it.
func TestMigrateReportsTextItWouldDrop(t *testing.T) {
	base := story("`TestOne`: x", "open", "Created: 2026-08-19\nEpic: e1\nSprint: -", "- [ ] one", "")
	cases := map[string]struct{ text, want string }{
		"text before the title":     {"stray words\n\n" + base, "the text before the `# title` line"},
		"prose before the sections": {strings.Replace(base, "\n## Description", "\nA paragraph nobody carries.\n\n## Description", 1), "between the header block and the first ## section"},
		"a duplicate section":       {base + "\n## Evidence\n\nsecond evidence\n", "## Evidence appears twice"},
		"a lowercase header":        {strings.Replace(base, "Created:", "status: weird\nCreated:", 1), "between the header block and the first ## section"},
		"a duplicate Description":   {base + "\n## Description\n\nagain\n", "## Description appears twice"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			r := fixture(t)
			r.write(".procoder/backlog/stories/st9.md", c.text)
			r.commit("2026-08-29", "edit")
			if got := problems(r); !strings.Contains(got, "st9.md") || !strings.Contains(got, c.want) {
				t.Fatalf("want a problem naming st9.md with %q, got:\n%s", c.want, got)
			}
		})
	}
	// Comments are not text, and a spec's whole body is carried.
	r := fixture(t)
	r.write(".procoder/backlog/stories/st9.md", "<!-- note -->\n"+base)
	r.commit("2026-08-29", "edit")
	if got := problems(r); strings.Contains(got, "st9.md") {
		t.Errorf("a comment was reported: %s", got)
	}
}
