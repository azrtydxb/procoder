package migrate

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// kindOrder is the order counts and targets are printed in.
var kindOrder = []string{KMilestone, KEpic, KStory, KTodo, KSprint, KADR, KSpec, KPlan}

// Target is the Orbit object an item becomes, in one line.
func Target(it *Item) string {
	day := func(t time.Time) string { return t.Format("2006-01-02") }
	dates := "no date"
	if len(it.Events) > 0 {
		dates = "created " + day(it.Events[0].At)
	}
	if it.Finished() && !it.Closed.IsZero() {
		dates += ", " + closedWord(it) + " " + day(it.Closed)
	}
	var what string
	switch it.Kind {
	case KMilestone:
		what = "milestone"
	case KEpic:
		what = "epic issue"
		if it.Parent != "" {
			what += " in milestone " + it.Parent
		}
	case KStory:
		what = IssueType(it) + " issue"
		if it.Parent != "" {
			what += " under " + it.Parent
		}
		if len(it.Criteria) > 0 {
			what += fmt.Sprintf(", %d criteria", len(it.Criteria))
		}
		if it.Evidence != "" {
			what += ", 1 evidence note"
		}
	case KTodo:
		what = "task issue (procoder-todo)"
		if len(it.Criteria) > 0 {
			what += fmt.Sprintf(", %d criteria", len(it.Criteria))
		}
		if it.Evidence != "" {
			what += ", 1 evidence note"
		}
	case KSprint:
		if it.Done() {
			what = "closed sprint"
		} else {
			what = "active sprint"
		}
		what += fmt.Sprintf(" with %d stories", len(it.Committed)+len(it.CarriedOut))
	case KADR:
		what = "decision record " + decisionStatus(it)
		if it.Supersedes != "" {
			what += ", supersedes adr/" + it.Supersedes
		}
	case KSpec:
		what = "spec document"
	case KPlan:
		what = "plan document"
	}
	return fmt.Sprintf("%s -> %s (%s)", it.Ref(), what, dates)
}

// closedWord is how the item's finished state is written in a file.
func closedWord(it *Item) string {
	if it.Kind == KSprint {
		return "closed"
	}
	if it.Cancelled() {
		return "cancelled"
	}
	return "done"
}

// DryRun prints what --apply would create and what it cannot carry. It
// reads files only. target is the Orbit line, "" when none. It returns the
// exit code: 0 when clean, 1 on any problem, uncarriable field, or a target
// that would stop an apply (targetBad).
func DryRun(inv *Inventory, target string, targetBad bool, out func(string)) int {
	counts := map[string]int{}
	bugs := 0
	for _, it := range inv.Items {
		counts[it.Kind]++
		if it.Bug {
			bugs++
		}
		out(Target(it))
	}
	out("")
	var parts []string
	for _, k := range kindOrder {
		if counts[k] > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", counts[k], plural(k, counts[k])))
		}
	}
	if len(parts) == 0 {
		parts = []string{"nothing"}
	}
	line := "would create: " + strings.Join(parts, ", ")
	if bugs > 0 {
		line += fmt.Sprintf(" (%d of the stories are bugs)", bugs)
	}
	out(line)
	for _, n := range sortedCopy(inv.Notes) {
		out("note: " + n)
	}
	if len(inv.Problems) > 0 {
		out("")
		out(fmt.Sprintf("%d problem(s) — fix these, nothing is sent while any stands:", len(inv.Problems)))
		for _, p := range sortedCopy(inv.Problems) {
			out("  - " + p)
		}
	}
	if len(inv.Uncarriable) > 0 {
		out("")
		out(fmt.Sprintf("%d field(s) Orbit cannot carry — --apply refuses while any stands, so nothing is quietly dropped:", len(inv.Uncarriable)))
		for _, p := range sortedCopy(inv.Uncarriable) {
			out("  - " + p)
		}
	}
	if target != "" {
		out("")
		out(target)
	}
	if !inv.Clean() || targetBad {
		return 1
	}
	return 0
}

func plural(kind string, n int) string {
	switch kind {
	case KStory:
		if n == 1 {
			return "story"
		}
		return "stories"
	case KADR:
		return "ADR"
	}
	if n == 1 {
		return kind
	}
	return kind + "s"
}

func sortedCopy(s []string) []string {
	c := append([]string(nil), s...)
	sort.Strings(c)
	return c
}
