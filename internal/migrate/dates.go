package migrate

import (
	"os/exec"
	"regexp"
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
	// Criteria is when each criterion line (its first line's text, whatever
	// its box) was first added to the file.
	Criteria map[string]time.Time
	// Decided is when each criterion line (key as in Criteria) was first
	// seen with its box ticked, "met" or "na" for `- [-]`.
	Decided map[decidedKey]time.Time
	// Last is the file's last commit.
	Last time.Time
}

type decidedKey struct {
	Text  string
	State string // met | not_applicable
}

var criterionAddedRe = regexp.MustCompile(`^\+\s*- \[([ xX-])\]\s*(.+?)\s*$`)

// criterionAdded is when git first saw criterion text: the earliest line
// whose text is the criterion's first line, or the start of it when the
// criterion is continued over several lines. The zero time when git never
// saw it.
func (f gitFacts) criterionAdded(text string) time.Time {
	return f.Criteria[f.criterionKey(text)]
}

// criterionKey is the recorded line text a criterion's text starts with: the
// longest, so a continued criterion finds its first line.
func (f gitFacts) criterionKey(text string) string {
	var best string
	for k := range f.Criteria {
		if (text == k || strings.HasPrefix(text, k+" ")) && len(k) > len(best) {
			best = k
		}
	}
	return best
}

// criterionDecided is when the criterion's line first read as its final
// state (met or not applicable), from git; failing that the file's last
// commit, which is when the file was last known to say so. Never earlier
// than added.
func (f gitFacts) criterionDecided(text, state string, added time.Time) time.Time {
	at, ok := f.Decided[decidedKey{f.criterionKey(text), state}]
	if !ok {
		at = f.Last
	}
	if at.Before(added) {
		at = added
	}
	return at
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
			f.Last = at
			if f.First.IsZero() {
				f.First = at
			}
		case criterionAddedRe.MatchString(l):
			m := criterionAddedRe.FindStringSubmatch(l)
			k := m[2]
			if f.Criteria == nil {
				f.Criteria = map[string]time.Time{}
				f.Decided = map[decidedKey]time.Time{}
			}
			if _, seen := f.Criteria[k]; !seen {
				f.Criteria[k] = at
			}
			state := map[string]string{"x": "met", "X": "met", "-": "not_applicable"}[m[1]]
			if _, seen := f.Decided[decidedKey{k, state}]; state != "" && !seen {
				f.Decided[decidedKey{k, state}] = at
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
		for _, c := range it.Criteria {
			added := facts.criterionAdded(c.Text)
			it.CriterionAdded = append(it.CriterionAdded, added)
			decided := time.Time{}
			if st := c.State(); st != "open" && !added.IsZero() {
				decided = facts.criterionDecided(c.Text, st, added)
			}
			it.CriterionDecided = append(it.CriterionDecided, decided)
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
		if it.Finished() {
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
	// The classes git saw, consecutive repeats dropped, the initial open
	// state (the creation) not repeated.
	type cat struct {
		At       time.Time
		Class    string
		DateOnly bool // the time came from a date in the file, not a commit
	}
	var cats []cat
	state := classOpen
	for _, s := range f.Statuses {
		class := statusClass(s.Status)
		if class == state {
			continue
		}
		cats = append(cats, cat{At: s.At, Class: class})
		state = class
	}
	var fileDay time.Time
	if d := statusDate(it.Status); d != "" {
		fileDay, _ = time.Parse("2006-01-02", d)
		fileDay = fileDay.UTC()
	}
	finished := it.Finished()
	switch {
	case it.Class != state:
		// The file's status is not the last committed one: a working-tree
		// edit. It can be dated only by the file itself.
		if fileDay.IsZero() {
			inv.problem(it, "Status: %s differs from its last commit and carries no date — commit it, or write `Status: %s YYYY-MM-DD`", it.Status, closedWord(it))
			return false
		}
		cats = append(cats, cat{At: fileDay, Class: it.Class, DateOnly: true})
	case finished && !fileDay.IsZero():
		// The file's date wins over the commit's for the last finishing event.
		cats[len(cats)-1].At, cats[len(cats)-1].DateOnly = fileDay, true
	}
	if finished && len(cats) == 0 {
		inv.problem(it, "is %s but git does not say when and the file carries no date — write `Status: %s YYYY-MM-DD`", closedWord(it), closedWord(it))
		return false
	}
	for _, c := range cats {
		at := c.At
		if c.DateOnly {
			at = closeTime(it, c.At)
		}
		it.Events = append(it.Events, Event{At: at, Class: c.Class})
	}
	return true
}

// statusClass is the class a Status: line puts an item in.
func statusClass(status string) string {
	switch {
	case statusDone.MatchString(status):
		return classDone
	case statusCancelled.MatchString(status):
		return classCancelled
	}
	return classOpen
}

// statusDate is the YYYY-MM-DD a done or cancelled status carries, "" when
// it carries none.
func statusDate(status string) string {
	if m := statusDone.FindStringSubmatch(status); m != nil {
		return m[2]
	}
	if m := statusCancelled.FindStringSubmatch(status); m != nil {
		return m[1]
	}
	return ""
}
