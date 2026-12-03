package migrate

import (
	"os/exec"
	"strings"
	"time"
)

// now is the run's clock. A historical write is refused when it names the
// future, so every date is judged against it; a test pins it.
var now = time.Now

// gitStatus is one Status: line git recorded for a file.
type gitStatus struct {
	At     time.Time
	Status string
}

// gitFacts is what a file's git history says: when it first appeared and
// each Status: value it held, oldest first.
type gitFacts struct {
	First    time.Time
	Statuses []gitStatus
}

// gitHistory reads one file's history in a single `git log -p`. A file git
// does not know (untracked, or no repository) yields no facts, and the
// caller says so instead of inventing a date.
func gitHistory(root, rel string) gitFacts {
	var f gitFacts
	cmd := exec.Command("git", "--literal-pathspecs", "-C", root, "log", "--follow", "--reverse", "-p", "-U0",
		"--format=@@%aI", "--", rel)
	cmd.Env = append(cmd.Environ(), "GIT_OPTIONAL_LOCKS=0")
	out, err := cmd.Output()
	if err != nil {
		return f
	}
	var at time.Time
	for _, l := range strings.Split(string(out), "\n") {
		switch {
		case strings.HasPrefix(l, "@@"):
			t, err := time.Parse(time.RFC3339, strings.TrimSpace(l[2:]))
			if err != nil {
				continue
			}
			at = t.UTC()
			if f.First.IsZero() {
				f.First = at
			}
		case strings.HasPrefix(l, "+Status:"):
			f.Statuses = append(f.Statuses, gitStatus{At: at, Status: strings.TrimSpace(l[len("+Status:"):])})
		}
	}
	return f
}

// History dates every item: each item's creation, and each change of its
// Status that git recorded, with the file's own dates winning over git's
// (spec orbit-migration [S-3]). An item with no source for a date it needs
// is a problem, never a guess and never today.
func (inv *Inventory) History(root string) {
	for _, it := range inv.Items {
		facts := gitHistory(root, it.Path)
		created, ok := createdAt(it, facts)
		if !ok {
			inv.problem(it, "has no Created: header and no git history — there is no date to carry (commit it, or add Created: YYYY-MM-DD)")
			continue
		}
		it.Events = []Event{{At: created}}
		if it.Kind == KSpec || it.Kind == KPlan || it.Kind == KADR {
			if created.After(now().UTC()) {
				inv.problem(it, "is dated %s, which is in the future — Orbit refuses a historical write after now", created.Format("2006-01-02"))
			}
			continue
		}
		if !inv.statusEvents(it, facts) {
			continue
		}
		prev := created
		for i := range it.Events {
			if i > 0 && !it.Events[i].At.After(prev) {
				it.Events[i].At = prev.Add(time.Second)
			}
			prev = it.Events[i].At
		}
		if prev.After(now().UTC()) {
			inv.problem(it, "is dated %s, which is in the future — Orbit refuses a historical write after now", prev.Format("2006-01-02"))
		}
		if it.Done {
			it.Closed = prev
		}
	}
}

func createdAt(it *Item, f gitFacts) (time.Time, bool) {
	hdr := it.Headers["Created"]
	if it.Kind == KADR {
		hdr = it.Headers["Date"]
	}
	if d, err := time.Parse("2006-01-02", hdr); err == nil {
		return d.UTC(), true
	}
	if !f.First.IsZero() {
		return f.First, true
	}
	return time.Time{}, false
}

// closeTime is the moment a date-only close happens. A sprint closes at the
// end of its day, so the stories finished that day fall inside it; anything
// else at the start. A date today is held at the present, never after it.
func closeTime(it *Item, day time.Time) time.Time {
	if it.Kind == KSprint {
		day = day.Add(24*time.Hour - time.Second)
	}
	if n := now().UTC().Truncate(time.Second); day.After(n) && day.Truncate(24*time.Hour).Equal(n.Truncate(24*time.Hour)) {
		return n
	}
	return day
}

// statusEvents appends the item's status changes to its events. It
// reports false, with the problem recorded, when a change cannot be dated.
func (inv *Inventory) statusEvents(it *Item, f gitFacts) bool {
	// The categories git saw, consecutive repeats dropped, the initial
	// open state (the creation) not repeated.
	type cat struct {
		At       time.Time
		Done     bool
		DateOnly bool // the time came from a date in the file, not a commit
	}
	var cats []cat
	state := false
	for _, s := range f.Statuses {
		done := statusDone.MatchString(s.Status)
		if done == state {
			continue
		}
		cats = append(cats, cat{At: s.At, Done: done})
		state = done
	}
	var fileDay time.Time
	if m := statusDone.FindStringSubmatch(it.Status); m != nil && m[2] != "" {
		fileDay, _ = time.Parse("2006-01-02", m[2])
		fileDay = fileDay.UTC()
	}
	switch {
	case it.Done != state:
		// The file's status is not the last committed one: a working-tree
		// edit. It can be dated only by the file itself.
		if fileDay.IsZero() {
			inv.problem(it, "Status: %s differs from its last commit and carries no date — commit it, or write `Status: done YYYY-MM-DD`", it.Status)
			return false
		}
		cats = append(cats, cat{At: fileDay, Done: it.Done, DateOnly: true})
	case it.Done && !fileDay.IsZero():
		// The file's date wins over the commit's for the last done event.
		cats[len(cats)-1].At, cats[len(cats)-1].DateOnly = fileDay, true
	}
	if it.Done && len(cats) == 0 {
		inv.problem(it, "is done but git does not say when and the file carries no date — write `Status: done YYYY-MM-DD`")
		return false
	}
	for _, c := range cats {
		at := c.At
		if c.DateOnly {
			at = closeTime(it, c.At)
		}
		it.Events = append(it.Events, Event{At: at, Status: statusName(c.Done), Done: c.Done})
	}
	return true
}

func statusName(done bool) string {
	if done {
		return "done"
	}
	return "open"
}
