package migrate

import (
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/azrtydxb/kuvryn-orbit-go/orbitclient"

	"procoder/internal/orbit"
)

// MinAPI is the oldest Orbit API the migration speaks: 0.6.0 is the contract
// with historical documents and decision records (ADR 0091) and a milestone
// without a target date. An older Orbit would answer the first historical
// document with a validation error about a field it does not know.
const MinAPI = "0.6.0"

// CheckAPI refuses an Orbit older than MinAPI, in a sentence that says what to
// do. A server that reports no version is not refused: the handshake already
// accepts it, and the first write says what it cannot do.
func CheckAPI(conn *orbit.Conn) error {
	have, ok := semver(conn.APIVersion)
	need, _ := semver(MinAPI)
	if !ok || !less(have, need) {
		return nil
	}
	return fmt.Errorf("this Orbit speaks API %s and procoder backlog migrate needs %s or newer (historical documents and decision records, milestones without a target date) — upgrade Orbit, or use a procoder built for that API",
		conn.APIVersion, MinAPI)
}

func semver(v string) ([3]int, bool) {
	var out [3]int
	parts := strings.Split(strings.TrimPrefix(strings.TrimSpace(v), "v"), ".")
	if len(parts) != 3 {
		return out, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil {
			return out, false
		}
		out[i] = n
	}
	return out, true
}

func less(a, b [3]int) bool {
	for i := range a {
		if a[i] != b[i] {
			return a[i] < b[i]
		}
	}
	return false
}

// stampDocument gives a spec or plan its historical creation time (ADR 0091).
func stampDocument(body *orbitclient.DocumentCreate, it *Item) {
	body.OccurredAt = ptr(rfc(it.Events[0].At))
}

// decisionStatus is the status a record has once the whole log is replayed,
// which is what the dry run prints and verify expects: procoder's accepted
// stays accepted, `superseded-by-NNNN` becomes superseded, proposed stays
// proposed. (A record is never created superseded: see stampDecision.)
func decisionStatus(it *Item) string {
	switch {
	case it.Status == "proposed":
		return "proposed"
	case it.SupersededBy != "":
		return "superseded"
	}
	return "accepted"
}

// stampDecision makes an ADR's record what the file says it is. The document
// carries the file's date as its creation time (stampDocument); a record that
// is not proposed is created accepted, decided at its creation time (decidedAt defaults to it), and — when it
// replaces an older one — with `supersedes`, which is what makes Orbit mark
// the older record superseded as of this record's date. Orbit refuses a record
// created superseded, and refuses `decidedAt` on a proposed one.
func stampDecision(body *orbitclient.DocumentCreate, rec *orbitclient.DecisionRecordCreate, it *Item, supersedesID string) {
	stampDocument(body, it)
	if it.Status == "proposed" {
		rec.Status = ptr("proposed")
		return
	}
	rec.Status = ptr("accepted")
	if supersedesID != "" {
		rec.Supersedes = ptr(supersedesID)
	}
}

// checkDocuments reports what Orbit refuses about a document or a record:
// a title over 200 characters, and a supersede chain that does not run
// forward in time (Orbit refuses a successor decided before the record it
// replaces last changed).
func (inv *Inventory) checkDocuments() {
	for _, it := range inv.Items {
		switch it.Kind {
		case KADR, KSpec, KPlan:
			if n := utf8.RuneCountInString(it.Title); n > 200 {
				inv.lost(it, "the title is %d characters; Orbit's document title holds 200", n)
			}
		}
		if it.Kind != KADR || it.Supersedes == "" || len(it.Events) == 0 {
			continue
		}
		old := inv.byRef[KADR+"/"+it.Supersedes]
		if old != nil && len(old.Events) > 0 && it.Events[0].At.Before(old.Events[0].At) {
			inv.problem(it, "is dated %s, before the record it supersedes (%s, %s) — Orbit refuses a record decided before its predecessor's latest version",
				it.Events[0].At.Format("2006-01-02"), old.Path, old.Events[0].At.Format("2006-01-02"))
		}
	}
}

// milestoneTarget is a milestone's target date and whether the file states one.
func milestoneTarget(it *Item) (string, bool) {
	t := it.Headers["Target"]
	return t, t != ""
}

// checkMilestones reports a malformed target and the sizes Orbit holds. A
// milestone with no target is created without one.
func (inv *Inventory) checkMilestones() {
	for _, it := range inv.Items {
		if it.Kind != KMilestone {
			continue
		}
		if t, ok := milestoneTarget(it); ok {
			if _, err := time.Parse("2006-01-02", t); err != nil {
				inv.problem(it, "Target: %s is not a YYYY-MM-DD date", t)
			}
		}
		if n := utf8.RuneCountInString(it.Title); n > 120 {
			inv.lost(it, "the title is %d characters; Orbit's milestone name holds 120", n)
		}
		if n := utf8.RuneCountInString(MilestoneOutcome(it)); n > 4000 {
			inv.lost(it, "the milestone's outcome is %d characters; Orbit's holds 4000", n)
		}
	}
}

// waiting is every check that depends on what Orbit's contract allows.
func (inv *Inventory) waiting() {
	inv.checkMilestones()
	inv.checkDocuments()
}

func ptr[T any](v T) *T { return &v }
