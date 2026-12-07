package migrate

import (
	"strings"
	"testing"
)

// cancelledRepo is the fixture plus a story and a todo that were dropped:
// `Status: cancelled <date>` with a criterion still open and one marked not
// applicable. The dates differ from the commit's, so the file's must win.
func cancelledRepo(t *testing.T) *repo {
	t.Helper()
	r := fixture(t)
	r.write(".procoder/backlog/stories/st3.md", story("`TestThree`: dropped", "cancelled 2026-10-24", "Created: 2026-09-01\nEpic: e1\nSprint: -",
		"- [ ] never built\n- [-] covered by st1 — not applicable", "- nothing run, the story was dropped"))
	r.write(".procoder/todo/t2.md", story("dropped chore", "cancelled 2026-10-20", "Created: 2026-09-02", "- [ ] never done", ""))
	r.commit("2026-10-26", "drop two items")
	return r
}

// proved by: sending the done transition for a cancelled item (Orbit refuses
// it for the open criterion), resolving the cancel as done, or dating it by
// the commit instead of the file's own date.
func TestMigrateCarriesACancelledStoryAndTodo(t *testing.T) {
	r := cancelledRepo(t)
	if got := problems(r); got != "" {
		t.Fatalf("a cancelled item with an open criterion is a clean read, got:\n%s", got)
	}
	o := newOrbit(t)
	if code := o.apply(r, nil); code != 0 {
		t.Fatalf("apply exit %d: %v", code, o.out)
	}
	for ref, day := range map[string]string{"story/st3": "2026-10-24", "todo/t2": "2026-10-20"} {
		it := o.issueOf(ref)
		if it == nil {
			t.Fatalf("%s was not created", ref)
		}
		if it.StatusCategory != "cancelled" || it.Resolution != "wont_do" {
			t.Errorf("%s is %q resolved %q, want cancelled / wont_do", ref, it.StatusCategory, it.Resolution)
		}
		var dated bool
		for _, h := range it.History {
			if at, _ := h["occurredAt"].(string); strings.HasPrefix(at, day) {
				dated = true
			}
		}
		if !dated {
			t.Errorf("%s: no history entry on %s: %v", ref, day, it.History)
		}
	}
	st3 := o.issueOf("story/st3")
	if len(st3.Criteria) != 2 || st3.Criteria[0].State != "open" || st3.Criteria[1].State != "not_applicable" {
		t.Errorf("criteria %+v: want open, not_applicable", st3.Criteria)
	}
	r.commit("2026-10-27", "the map")
	if code, out := o.verify(r); code != 0 {
		t.Fatalf("a cancelled item verifies %d:\n%s", code, out)
	}
	if !strings.Contains(Target(Read(r.root).Find("story/st3")), "cancelled 2026-10-24") {
		t.Errorf("the dry run does not say the story is cancelled on its date: %s", Target(Read(r.root).Find("story/st3")))
	}
}

// proved by: treating cancelled and done as one category in --verify — a
// file that says done passing against an issue Orbit holds cancelled, or the
// reverse.
func TestMigrateVerifySeparatesDoneFromCancelled(t *testing.T) {
	r := cancelledRepo(t)
	o := newOrbit(t)
	if code := o.apply(r, nil); code != 0 {
		t.Fatalf("apply exit %d: %v", code, o.out)
	}
	r.commit("2026-10-27", "the map")
	for name, c := range map[string]struct{ ref, orbitSays, want string }{
		"a cancelled file, a done issue": {"story/st3", "done", "the file is cancelled, Orbit's is done"},
		"a cancelled file, an open one":  {"story/st3", "todo", "the file is cancelled, Orbit's is todo"},
		"a done file, a cancelled issue": {"story/st1", "cancelled", "the file is done, Orbit's is cancelled"},
	} {
		t.Run(name, func(t *testing.T) {
			it := o.issueOf(c.ref)
			was := it.StatusCategory
			it.StatusCategory = c.orbitSays
			defer func() { it.StatusCategory = was }()
			code, out := o.verify(r)
			if code != 1 || !strings.Contains(out, c.want) {
				t.Fatalf("exit %d, want %q:\n%s", code, c.want, out)
			}
		})
	}
}

// proved by: letting a done story with an open criterion through the dry
// run — it is the case --apply used to fail on mid-way, with half the
// backlog already in Orbit.
func TestMigrateFlagsADoneItemWithAnOpenCriterion(t *testing.T) {
	for name, c := range map[string]struct {
		file       string
		text       string
		wantProbem bool
	}{
		"a done story":          {".procoder/backlog/stories/st9.md", story("`TestNine`: x", "done 2026-09-03", "Created: 2026-08-19\nEpic: e1\nSprint: -", "- [x] one\n- [ ] two, dropped (owner)", ""), true},
		"a closed todo":         {".procoder/todo/t9.md", story("t9", "closed 2026-09-03", "Created: 2026-08-19", "- [ ] one", ""), true},
		"marked not applicable": {".procoder/backlog/stories/st9.md", story("`TestNine`: x", "done 2026-09-03", "Created: 2026-08-19\nEpic: e1\nSprint: -", "- [x] one\n- [-] two, dropped (owner)", ""), false},
		"made cancelled":        {".procoder/backlog/stories/st9.md", story("`TestNine`: x", "cancelled 2026-09-03", "Created: 2026-08-19\nEpic: e1\nSprint: -", "- [x] one\n- [ ] two, dropped (owner)", ""), false},
		"still open":            {".procoder/backlog/stories/st9.md", story("`TestNine`: x", "open", "Created: 2026-08-19\nEpic: e1\nSprint: -", "- [x] one\n- [ ] two", ""), false},
	} {
		t.Run(name, func(t *testing.T) {
			r := fixture(t)
			r.write(c.file, c.text)
			r.commit("2026-09-04", "edit")
			got := problems(r)
			if c.wantProbem {
				if !strings.Contains(got, c.file+": is done but acceptance criterion") || !strings.Contains(got, "`- [-]`") || !strings.Contains(got, "Status: cancelled") {
					t.Fatalf("want a problem naming %s and both ways out, got:\n%s", c.file, got)
				}
				o := newOrbit(t)
				if code := o.apply(r, nil); code != 1 || len(o.srv.Writes()) != 0 {
					t.Fatalf("apply exit %d with %d write(s); a flagged backlog sends nothing", code, len(o.srv.Writes()))
				}
				return
			}
			if got != "" {
				t.Fatalf("want a clean read, got:\n%s", got)
			}
		})
	}
}

// proved by: letting an epic or a milestone take `cancelled` — Orbit would
// receive it as open and the file's word would be lost in silence.
func TestMigrateOnlyStoriesAndTodosAreCancelled(t *testing.T) {
	r := fixture(t)
	r.write(".procoder/backlog/epics/e2.md", "# E Two\n\nStatus: cancelled 2026-09-01\nCreated: 2026-08-18\n\n## Description\n\nThe epic.\n")
	r.commit("2026-09-02", "cancel an epic")
	got := problems(r)
	if !strings.Contains(got, "e2.md: Status: cancelled 2026-09-01 — only a story or a todo can be cancelled") {
		t.Fatalf("got:\n%s", got)
	}
	if strings.Count(got, "e2.md") != 1 {
		t.Errorf("the epic is reported more than once:\n%s", got)
	}
	if got := problems(cancelledRepo(t)); got != "" {
		t.Errorf("the spelling cancelled is a clean read, got:\n%s", got)
	}
	r2 := fixture(t)
	r2.write(".procoder/backlog/stories/st9.md", story("`TestNine`: x", "canceled 2026-09-01", "Created: 2026-08-19\nEpic: e1\nSprint: -", "- [ ] one", ""))
	r2.commit("2026-09-02", "misspelt")
	if got := problems(r2); !strings.Contains(got, "Status: canceled 2026-09-01") {
		t.Errorf("a misspelt status must be reported, got:\n%s", got)
	}
}

// proved by: reading `- [-]` as an open or a met criterion, or losing the
// note that follows it.
func TestMigrateReadsANotApplicableCriterion(t *testing.T) {
	r := fixture(t)
	r.write(".procoder/backlog/stories/st9.md", story("`TestNine`: x", "open", "Created: 2026-08-19\nEpic: e1\nSprint: -",
		"- [ ] open one\n- [x] met one\n- [-] not applicable one — the reason\n  continued", ""))
	r.commit("2026-09-02", "criteria")
	inv := Read(r.root)
	it := inv.Find("story/st9")
	var got []string
	for _, c := range it.Criteria {
		got = append(got, c.State())
	}
	if strings.Join(got, ",") != "open,met,not_applicable" {
		t.Fatalf("states %v", got)
	}
	if want := "not applicable one — the reason continued"; it.Criteria[2].Text != want {
		t.Errorf("text %q, want %q", it.Criteria[2].Text, want)
	}
}

// proved by: a workflow without a straight To do -> Cancelled path leaving
// the item open, or taking the intermediate step into done instead.
func TestMigrateCancelsThroughAnIntermediateStep(t *testing.T) {
	r := cancelledRepo(t)
	o := newOrbit(t)
	o.b.StrictWorkflow = true
	if code := o.apply(r, nil); code != 0 {
		t.Fatalf("apply exit %d: %v", code, o.out)
	}
	if it := o.issueOf("story/st3"); it.StatusCategory != "cancelled" {
		t.Fatalf("st3 is %q after a strict workflow, want cancelled", it.StatusCategory)
	}
}

// proved by: a live replay that moves a file edited to cancelled only across
// the done line — leaving the issue open, or completing it.
func TestMigrateReplaysAnEditToCancelled(t *testing.T) {
	r, o := applied(t)
	r.write(".procoder/backlog/stories/st2.md", story("`TestTwo`: the second", "cancelled 2026-11-01", "Created: 2026-08-19\nEpic: e1\nSprint: -\nCarried: 001-sp — ran out of time", "- [ ] only criterion", ""))
	r.commit("2026-11-02", "drop st2")
	if code := o.apply(r, nil); code != 0 {
		t.Fatalf("apply exit %d: %v", code, o.out)
	}
	if it := o.issueOf("story/st2"); it.StatusCategory != "cancelled" || it.Resolution != "wont_do" {
		t.Fatalf("st2 is %q resolved %q after the replay", it.StatusCategory, it.Resolution)
	}
}

// proved by: a close that sends a cancelled member as unfinished (Orbit
// expects only the unfinished set and answers sprint_scope_changed), or a
// fake that counts cancelled as unfinished.
func TestMigrateClosesASprintHoldingACancelledStory(t *testing.T) {
	r := fixture(t)
	r.write(".procoder/backlog/stories/st3.md", story("`TestThree`: dropped", "cancelled 2026-08-24", "Created: 2026-08-20\nEpic: e1\nSprint: 001-sp",
		"- [ ] never built", ""))
	r.commit("2026-08-25", "drop a committed story")
	if got := problems(r); got != "" {
		t.Fatalf("a cancelled story committed to a closed sprint reads clean, got:\n%s", got)
	}
	o := newOrbit(t)
	if code := o.apply(r, nil); code != 0 {
		t.Fatalf("apply exit %d: %v", code, o.out)
	}
	if sp := o.b.Sprints[0]; sp.State != "closed" {
		t.Fatalf("the sprint is %q, want closed", sp.State)
	}
	if it := o.issueOf("story/st3"); it.StatusCategory != "cancelled" {
		t.Fatalf("st3 is %q", it.StatusCategory)
	}
}

// proved by: a live replay that takes only a straight transition — a file
// edited from done to cancelled (the workflow reopens first) or back would
// stop with "no transition", and the run with it.
func TestMigrateReplaysDoneToCancelledAndBack(t *testing.T) {
	r, o := applied(t)
	st1 := func(status string) string {
		return story("`TestOne`: the first", status, "Created: 2026-08-19\nEpic: e1\nSprint: 001-sp", "- [x] first criterion\n- [x] second criterion\n  continued here", "- `go test ./...` green\n- Fingerprint: 0123456789ab")
	}
	r.write(".procoder/backlog/stories/st1.md", st1("cancelled 2026-11-01"))
	r.commit("2026-11-02", "drop st1")
	if code := o.apply(r, nil); code != 0 {
		t.Fatalf("done to cancelled: exit %d: %v", code, o.out)
	}
	if it := o.issueOf("story/st1"); it.StatusCategory != "cancelled" {
		t.Fatalf("st1 is %q, want cancelled", it.StatusCategory)
	}
	r.write(".procoder/backlog/stories/st1.md", st1("done 2026-11-03"))
	r.commit("2026-11-04", "reinstate st1")
	if code := o.apply(r, nil); code != 0 {
		t.Fatalf("cancelled to done: exit %d: %v", code, o.out)
	}
	if it := o.issueOf("story/st1"); it.StatusCategory != "done" {
		t.Fatalf("st1 is %q, want done", it.StatusCategory)
	}
}

// proved by: writing a criterion added after the done step into the
// checklist before that step replays (Orbit refuses the step with
// checklist_incomplete mid-apply), marking something met that the file never
// had checked, or dating the addition by anything but the day git first saw
// the line.
func TestMigrateAddsACriterionThatCameAfterTheDoneStep(t *testing.T) {
	for name, final := range map[string]string{"reopened": "open", "dropped": "cancelled 2026-09-06"} {
		t.Run(name, func(t *testing.T) {
			r := fixture(t)
			st1 := func(criteria string) string {
				return story("`TestOne`: the first", final, "Created: 2026-08-19\nEpic: e1\nSprint: 001-sp", criteria, "- `go test ./...` green\n- Fingerprint: 0123456789ab")
			}
			r.write(".procoder/backlog/stories/st1.md", st1("- [x] first criterion\n- [x] second criterion\n  continued here"))
			r.commit("2026-09-05", "st1 is reopened")
			r.write(".procoder/backlog/stories/st1.md", st1("- [x] first criterion\n- [x] second criterion\n  continued here\n- [ ] a third one, found later"))
			r.commit("2026-09-10", "st1 gains a criterion")
			if got := problems(r); got != "" {
				t.Fatalf("a criterion added after the done step reads clean, got:\n%s", got)
			}
			o := newOrbit(t)
			if code := o.apply(r, nil); code != 0 {
				t.Fatalf("apply exit %d: %v", code, o.out)
			}
			it := o.issueOf("story/st1")
			if want := map[string]string{"reopened": "todo", "dropped": "cancelled"}[name]; it.StatusCategory != want {
				t.Errorf("st1 is %q, want %q", it.StatusCategory, want)
			}
			if len(it.Criteria) != 3 || it.Criteria[0].State != "met" || it.Criteria[1].State != "met" || it.Criteria[2].State != "open" {
				t.Fatalf("criteria %+v: want met, met, open", it.Criteria)
			}
			var added bool
			for _, h := range it.History {
				if at, _ := h["occurredAt"].(string); strings.HasPrefix(at, "2026-09-10") {
					added = true
				}
			}
			if !added {
				t.Errorf("no history entry on 2026-09-10, the day the criterion was added: %v", it.History)
			}
			r.commit("2026-09-07", "the map")
			if code, out := o.verify(r); code != 0 {
				t.Fatalf("verify %d:\n%s", code, out)
			}
		})
	}
}

// proved by: letting a story that was done with a criterion open through the
// dry run, or writing that criterion met to get past Orbit's refusal — the
// record would say something the file never did.
func TestMigrateFlagsAStoryThatWasDoneWithAnOpenCriterion(t *testing.T) {
	for name, final := range map[string]string{"reopened": "open", "dropped": "cancelled 2026-09-06"} {
		t.Run(name, func(t *testing.T) {
			r := fixture(t)
			r.write(".procoder/backlog/stories/st1.md", story("`TestOne`: the first", final, "Created: 2026-08-19\nEpic: e1\nSprint: 001-sp",
				"- [x] first criterion\n- [ ] second criterion\n  continued here", "- `go test ./...` green\n- Fingerprint: 0123456789ab"))
			r.commit("2026-09-05", "st1 unticks a criterion")
			got := problems(r)
			for _, want := range []string{"stories/st1.md: was done on 2026-08-26 with acceptance criterion 2", "`- [-]`", "Status: cancelled"} {
				if !strings.Contains(got, want) {
					t.Fatalf("want %q in:\n%s", want, got)
				}
			}
			o := newOrbit(t)
			if code := o.apply(r, nil); code != 1 || len(o.srv.Writes()) != 0 {
				t.Fatalf("apply exit %d with %d write(s); a flagged backlog sends nothing", code, len(o.srv.Writes()))
			}
		})
	}
}

// lateFixture is st1 done on 2026-08-26 and reopened on 2026-09-05, gaining
// a third criterion on 2026-09-10.
func lateFixture(t *testing.T) (*repo, func(third string) string) {
	t.Helper()
	r := fixture(t)
	st1 := func(third string) string {
		crit := "- [x] first criterion\n- [x] second criterion\n  continued here"
		if third != "" {
			crit += "\n" + third
		}
		return story("`TestOne`: the first", "open", "Created: 2026-08-19\nEpic: e1\nSprint: 001-sp", crit, "- `go test ./...` green\n- Fingerprint: 0123456789ab")
	}
	r.write(".procoder/backlog/stories/st1.md", st1(""))
	r.commit("2026-09-05", "st1 is reopened")
	r.write(".procoder/backlog/stories/st1.md", st1("- [ ] a third one, found later"))
	r.commit("2026-09-10", "st1 gains a criterion")
	return r, st1
}

func daysOf(history []map[string]any) string {
	var days []string
	for _, h := range history {
		if at, _ := h["occurredAt"].(string); len(at) >= 10 {
			days = append(days, at[:10])
		}
	}
	return strings.Join(days, " ")
}

// proved by: dating a late criterion's met state at its addition (or a few
// seconds after) instead of at the commit that first ticked it, or dating it
// before the commit that added it.
func TestMigrateDatesALateCriterionByTheCommitThatTickedIt(t *testing.T) {
	r, st1 := lateFixture(t)
	r.write(".procoder/backlog/stories/st1.md", st1("- [x] a third one, found later"))
	r.commit("2026-09-15", "st1 ticks the criterion")
	o := newOrbit(t)
	if code := o.apply(r, nil); code != 0 {
		t.Fatalf("apply exit %d: %v", code, o.out)
	}
	it := o.issueOf("story/st1")
	if len(it.Criteria) != 3 || it.Criteria[2].State != "met" {
		t.Fatalf("criteria %+v", it.Criteria)
	}
	days := daysOf(it.History)
	if !strings.Contains(days, "2026-09-10") || !strings.Contains(days, "2026-09-15") {
		t.Errorf("history days %q: want the addition on 2026-09-10 and the tick on 2026-09-15", days)
	}
	r.commit("2026-09-16", "the map")
	if code, out := o.verify(r); code != 0 {
		t.Fatalf("verify %d:\n%s", code, out)
	}
}

// proved by: dating a criterion ticked in the working tree only (never
// committed ticked) before the file's last commit, or at its addition.
func TestMigrateDatesAnUncommittedTickByTheFilesLastCommit(t *testing.T) {
	r, st1 := lateFixture(t)
	r.write(".procoder/backlog/stories/st1.md", strings.Replace(st1("- [ ] a third one, found later"), "Why it matters.", "Why it matters, said better.", 1))
	r.commit("2026-09-12", "reword")
	r.write(".procoder/backlog/stories/st1.md", strings.Replace(st1("- [x] a third one, found later"), "Why it matters.", "Why it matters, said better.", 1))
	o := newOrbit(t)
	if code := o.apply(r, nil); code != 0 {
		t.Fatalf("apply exit %d: %v", code, o.out)
	}
	it := o.issueOf("story/st1")
	if it.Criteria[2].State != "met" || !strings.Contains(daysOf(it.History), "2026-09-12") {
		t.Fatalf("criteria %+v, history days %q: want the tick dated 2026-09-12", it.Criteria, daysOf(it.History))
	}
}
