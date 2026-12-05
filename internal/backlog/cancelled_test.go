package backlog

import (
	"os"
	"strings"
	"testing"
)

const cancelledStoryBody = `# Dropped

Status: cancelled 2026-10-24
Created: 2026-08-19
Epic: auth
Sprint: %s

## Description

Was going to be built, then was not.

## Acceptance criteria

- [x] the part that shipped
- [ ] Dropped (owner, 2026-10-24)

## Evidence

nothing further to prove
`

func cancelled(t *testing.T, root, id, epic, sprint string) {
	t.Helper()
	body := strings.Replace(cancelledStoryBody, "%s", sprint, 1)
	body = strings.Replace(body, "Epic: auth", "Epic: "+epic, 1)
	writeItem(t, root, KindStory, id, body)
}

// proved by: an epic close that counts only `done` — a cancelled story then
// keeps the epic open for a story nobody is going to finish.
func TestEpicAndSprintClosesDoNotWaitOnACancelledStory(t *testing.T) {
	root := t.TempDir()
	writeItem(t, root, KindEpic, "auth", "# Auth\n\nStatus: open\n")
	cancelled(t, root, "20260819-dropped", "auth", "001-mvp")
	writeItem(t, root, KindStory, "20260819-shipped", "# shipped\n\nStatus: done 2026-08-19\nEpic: auth\nSprint: 001-mvp\n")
	sp := writeItem(t, root, KindSprint, "001-mvp", "# mvp\n\nStatus: active\nCreated: 2026-08-19\n\n## Goal\n\nship it\n")

	out, lines := collect()
	if code := SprintClose(root, out); code != 0 {
		t.Fatalf("sprint close with a cancelled committed story: exit %d %v", code, *lines)
	}
	raw, _ := os.ReadFile(sp)
	for _, want := range []string{"committed: 2", "done: 1 (20260819-shipped)", "cancelled: 1 (20260819-dropped)", "carried: 0"} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("the sprint's tally lacks %q:\n%s", want, raw)
		}
	}
	if strings.Contains(strings.Join(*lines, "\n"), "neither done nor carried") {
		t.Errorf("a cancelled story was called unfinished: %v", *lines)
	}

	out2, lines2 := collect()
	if code := CloseEpic(root, "auth", out2); code != 0 {
		t.Fatalf("epic close over a done and a cancelled story: exit %d %v", code, *lines2)
	}
}

// proved by: letting a cancelled story pass for a finished one in the
// places only done work may — an open story still blocks its epic, and a
// cancelled epic is not a finished epic for its milestone (only stories and
// todos take the status).
func TestACancelledStoryIsNotAnOpenOneButAnOpenOneStillBlocks(t *testing.T) {
	root := t.TempDir()
	writeItem(t, root, KindMilestone, "v1", "# V1\n\nStatus: open\n")
	writeItem(t, root, KindEpic, "auth", "# Auth\n\nStatus: open\nMilestone: v1\n")
	writeItem(t, root, KindEpic, "gone", "# Gone\n\nStatus: cancelled 2026-10-24\nMilestone: v1\n")
	cancelled(t, root, "20260819-dropped", "auth", "-")
	writeItem(t, root, KindStory, "20260819-open", "# open\n\nStatus: open\nEpic: auth\nSprint: -\n")
	out, lines := collect()
	if code := CloseEpic(root, "auth", out); code != 1 || !strings.Contains(strings.Join(*lines, "\n"), "20260819-open") {
		t.Fatalf("an open story must still block: exit %d %v", code, *lines)
	}
	if strings.Contains(strings.Join(*lines, "\n"), "20260819-dropped") {
		t.Errorf("the cancelled story was named as blocking: %v", *lines)
	}
	out2, lines2 := collect()
	if code := CloseMilestone(root, "v1", out2); code != 1 || !strings.Contains(strings.Join(*lines2, "\n"), "gone") {
		t.Fatalf("a cancelled epic is not a done one: exit %d %v", code, *lines2)
	}
}

// proved by: a close that stamps `done` over a cancelled story — it would
// erase the drop, and report a delivered story that never was.
func TestClosingACancelledStoryRefusesAndLeavesTheFile(t *testing.T) {
	root := t.TempDir()
	cancelled(t, root, "20260819-dropped", "auth", "-")
	p, _ := ItemFile(root, KindStory, "20260819-dropped")
	before, _ := os.ReadFile(p)
	out, lines := collect()
	if code := closeStory(root, "20260819-dropped", gate(true), out); code != 1 || !strings.Contains(strings.Join(*lines, "\n"), "is cancelled 2026-10-24") {
		t.Fatalf("exit %d %v", code, *lines)
	}
	if after, _ := os.ReadFile(p); string(after) != string(before) {
		t.Fatalf("the close rewrote a cancelled story:\n%s", after)
	}
}

// proved by: a close that counts `- [-]` as unchecked (refuses a story whose
// criterion does not apply) or as checked (lets a story close on nothing met).
func TestANotApplicableCriterionIsSatisfiedWithoutBeingMet(t *testing.T) {
	root := t.TempDir()
	body := strings.Replace(solidStory, "- [x] bad credentials show an error", "- [-] bad credentials show an error — no such path in this build", 1)
	writeItem(t, root, KindStory, "20260819-login-form", body)
	out, lines := collect()
	if code := closeStory(root, "20260819-login-form", gate(true), out); code != 0 {
		t.Fatalf("a not-applicable criterion must not hold a close: exit %d %v", code, *lines)
	}

	all := strings.Replace(solidStory, "- [x] the form submits", "- [-] the form submits — n/a", 1)
	all = strings.Replace(all, "- [x] bad credentials show an error", "- [-] bad credentials show an error — n/a", 1)
	writeItem(t, root, KindStory, "20260819-all-na", all)
	out2, lines2 := collect()
	if code := closeStory(root, "20260819-all-na", gate(true), out2); code != 1 || !strings.Contains(strings.Join(*lines2, "\n"), "no acceptance criterion is checked") {
		t.Fatalf("nothing met must keep the story open: exit %d %v", code, *lines2)
	}

	// An open box next to a not-applicable one still counts.
	mixed := strings.Replace(solidStory, "- [x] bad credentials show an error", "- [ ] bad credentials show an error\n- [-] not a thing here", 1)
	writeItem(t, root, KindStory, "20260819-mixed", mixed)
	out3, lines3 := collect()
	if code := closeStory(root, "20260819-mixed", gate(true), out3); code != 1 || !strings.Contains(strings.Join(*lines3, "\n"), "1 acceptance criterion(s) unchecked") {
		t.Fatalf("exit %d %v", code, *lines3)
	}
}

// proved by: the board and the list showing a cancelled story as open (or as
// done), or the summary folding it into either count.
func TestTheBoardAndListShowACancelledStoryAsCancelled(t *testing.T) {
	root := t.TempDir()
	writeItem(t, root, KindEpic, "auth", "# Auth\n\nStatus: open\n")
	cancelled(t, root, "20260819-dropped", "auth", "-")
	writeItem(t, root, KindStory, "20260819-open", "# open\n\nStatus: open\nEpic: auth\nSprint: -\n")
	out, lines := collect()
	Board(root, out)
	joined := strings.Join(*lines, "\n")
	if !strings.Contains(joined, "[-] 20260819-dropped") {
		t.Errorf("the board must mark the story [-]:\n%s", joined)
	}
	if !strings.Contains(joined, "1 open · 0 done · 1 cancelled · 0 unreadable stories") {
		t.Errorf("the summary must count it apart:\n%s", joined)
	}
	out2, lines2 := collect()
	List(root, out2)
	var openAt, dropAt int
	for i, l := range *lines2 {
		if strings.Contains(l, "20260819-open") {
			openAt = i
		}
		if strings.Contains(l, "[cancelled 2026-10-24]") {
			dropAt = i
		}
	}
	if dropAt == 0 || openAt > dropAt {
		t.Errorf("list: open work reads before the cancelled story, which prints its own status: %v", *lines2)
	}
}

// proved by: the sprint status counting a cancelled story as open or done,
// or pull taking a cancelled story into a sprint.
func TestSprintStatusAndPullTreatACancelledStoryAsFinished(t *testing.T) {
	root := t.TempDir()
	writeItem(t, root, KindSprint, "001-mvp", "# mvp\n\nStatus: active\nCreated: 2026-08-19\n\n## Goal\n\nship it\n")
	cancelled(t, root, "20260819-dropped", "auth", "001-mvp")
	cancelled(t, root, "20260819-dropped2", "auth", "-")
	out, lines := collect()
	SprintStatus(root, out)
	joined := strings.Join(*lines, "\n")
	if !strings.Contains(joined, "[-] 20260819-dropped") || !strings.Contains(joined, "0 of 1 stories done, 1 cancelled") {
		t.Errorf("sprint status:\n%s", joined)
	}
	out2, lines2 := collect()
	if code := SprintPull(root, []string{"20260819-dropped2"}, out2); code != 1 || !strings.Contains(strings.Join(*lines2, "\n"), "already cancelled") {
		t.Errorf("pull: exit %d %v", code, *lines2)
	}
}

// proved by: seed reading `- [-]` as a criterion — a spec criterion that does
// not apply would become a story, and the fingerprint would move with it.
func TestSeedReadsNoStoryForANotApplicableSpecLine(t *testing.T) {
	spec := []byte("# s\n\nStatus: complete\n\n## Acceptance criteria\n\n- [ ] one thing works\n- [-] another does not apply\n")
	if got := SpecCriteria(spec); len(got) != 1 || got[0] != "one thing works" {
		t.Fatalf("criteria %q", got)
	}
}

// proved by: Cancelled() honouring any kind — an epic's `Status: cancelled`
// would sort as finished in the list while its milestone still waits on it.
func TestOnlyAStoryCanBeCancelled(t *testing.T) {
	if (Item{Kind: KindEpic, Status: "cancelled 2026-10-24"}).Cancelled() || (Item{Kind: KindEpic, Status: "cancelled"}).Finished() {
		t.Error("an epic was read as cancelled")
	}
	if !(Item{Kind: KindStory, Status: "cancelled 2026-10-24"}).Cancelled() {
		t.Error("a story was not read as cancelled")
	}
}

// proved by: an epic close that stamps `done` on an epic whose every story
// was dropped without saying so — it would read as delivered.
func TestClosingAnEpicOfOnlyCancelledStoriesSaysSo(t *testing.T) {
	root := t.TempDir()
	writeItem(t, root, KindEpic, "auth", "# Auth\n\nStatus: open\n")
	cancelled(t, root, "20260819-dropped", "auth", "-")
	out, lines := collect()
	if code := CloseEpic(root, "auth", out); code != 0 || !strings.Contains(strings.Join(*lines, "\n"), "every one of its 1 stories was cancelled") {
		t.Fatalf("exit %d %v", code, *lines)
	}
}
