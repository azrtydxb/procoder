package migrate

import (
	"time"

	"github.com/azrtydxb/kuvryn-orbit-go/orbitclient"
)

// Orbit #511: an optional milestone targetDate.
//
// Until it lands, Orbit requires a target date on every milestone and a
// procoder milestone file has none. A milestone file that states one
// (`Target: YYYY-MM-DD`, the header Orbit-mode drafts use) is carried; one
// that does not is a field the mapping cannot carry, so the dry run says so
// and --apply refuses, rather than inventing a date.
//
// debt: ceiling — milestones without a target date cannot be migrated.
// Revisit when Orbit #511 is merged and the client regenerated: this file
// is then the whole change: set milestoneTargetOptional to true and send no TargetDate for a
// milestone without one (the generated field becomes a pointer).
var milestoneTargetOptional = false

// milestoneTarget is the target date a milestone is created with and
// whether it has one.
func milestoneTarget(it *Item) (string, bool) {
	t := it.Headers["Target"]
	return t, t != ""
}

// setMilestoneTarget puts the milestone's target date on its create body.
func setMilestoneTarget(body *orbitclient.MilestoneCreate, it *Item) {
	body.TargetDate, _ = milestoneTarget(it)
}

// checkMilestones reports every milestone Orbit cannot yet hold.
func (inv *Inventory) checkMilestones() {
	for _, it := range inv.Items {
		if it.Kind != KMilestone {
			continue
		}
		t, ok := milestoneTarget(it)
		switch {
		case ok:
			if _, err := time.Parse("2006-01-02", t); err != nil {
				inv.problem(it, "Target: %s is not a YYYY-MM-DD date", t)
			}
		case !milestoneTargetOptional:
			inv.lost(it, "has no Target: date, and Orbit requires one on every milestone until Orbit #511 makes it optional")
		}
	}
}
