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
// do. A version it cannot read — empty, "0.5", "0.6.0-rc.1" — is refused too,
// naming it: the migration cannot know a pre-release or an unreported server
// has the documents and milestones it writes, and finding out a long way into
// a run is the failure this check exists to prevent. Numbers are compared as
// numbers, so 0.10.0 is newer than 0.6.0.
func CheckAPI(conn *orbit.Conn) error {
	have, ok := semver(conn.APIVersion)
	if !ok {
		return fmt.Errorf("this Orbit reports API version %q, which procoder cannot read, and procoder backlog migrate needs %s or newer (MAJOR.MINOR.PATCH) — check the server, or use a procoder built for it",
			conn.APIVersion, MinAPI)
	}
	need, _ := semver(MinAPI)
	if less(have, need) {
		return fmt.Errorf("this Orbit speaks API %s and procoder backlog migrate needs %s or newer (historical documents and decision records, milestones without a target date) — upgrade Orbit, or use a procoder built for that API",
			conn.APIVersion, MinAPI)
	}
	return nil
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
// which is what the dry run prints and verify expects: proposed, rejected and
// deprecated stay as they are, `superseded-by-NNNN` becomes superseded (when
// its successor is created accepted), and everything else is accepted. A
// record is never created superseded: see stampDecision.
func decisionStatus(it *Item) string {
	switch {
	case it.SupersededBy != "":
		return "superseded"
	case it.Status == "proposed", it.Status == "rejected", it.Status == "deprecated":
		return it.Status
	}
	return "accepted"
}

// stampDecision makes an ADR's record what the file says it is. The document
// carries the file's date as its creation time (stampDocument). A record
// that is proposed, rejected or deprecated is created so; any other is
// created accepted, and decidedAt defaults to its creation time. `supersedes`
// names the record it replaces whatever its own status: Orbit marks the
// older record superseded, as of this record's date, when this one is accepted
// (a proposed successor leaves it accepted until then). Orbit refuses a
// record created superseded, and `decidedAt` on a proposed one.
func stampDecision(body *orbitclient.DocumentCreate, rec *orbitclient.DecisionRecordCreate, it *Item, supersedesID string) {
	stampDocument(body, it)
	switch it.Status {
	case "proposed", "rejected", "deprecated":
		rec.Status = ptr(it.Status)
	default:
		rec.Status = ptr("accepted")
	}
	if supersedesID != "" {
		rec.Supersedes = ptr(supersedesID)
	}
}

// createdAccepted reports whether an ADR is created accepted: its file says
// accepted, or says it was later superseded (which Orbit does by accepting the
// record that supersedes it).
func createdAccepted(it *Item) bool { return it.Status == "accepted" || it.SupersededBy != "" }

// checkDocuments reports what Orbit refuses about a document or a record:
// a title over 200 characters, and a supersede chain it cannot build. A record
// supersedes only an accepted or deprecated one, a record is superseded only
// once, a successor must be decided no earlier than its predecessor's latest
// version, and an older record the file calls superseded needs a successor
// that is accepted — a proposed one would leave it accepted in Orbit, which
// is not what the file says.
func (inv *Inventory) checkDocuments() {
	successors := map[string][]*Item{}
	for _, it := range inv.Items {
		switch it.Kind {
		case KADR, KSpec, KPlan:
			if n := utf8.RuneCountInString(it.Title); n > 200 {
				inv.lost(it, "the title is %d characters; Orbit's document title holds 200", n)
			}
		}
		if it.Kind != KADR {
			continue
		}
		if it.SupersededBy != "" {
			if next := inv.byRef[KADR+"/"+it.SupersededBy]; next != nil && !createdAccepted(next) {
				inv.problem(it, "is superseded by %s, which is %s — Orbit marks a record superseded only when its successor is accepted, so it would stay accepted; accept %s first, or fix this status",
					next.ID, next.Status, next.ID)
			}
		}
		if it.Supersedes == "" {
			continue
		}
		old := inv.byRef[KADR+"/"+it.Supersedes]
		if old == nil {
			continue // a broken reference, already a problem
		}
		successors[old.ID] = append(successors[old.ID], it)
		if old.Status != "deprecated" && !createdAccepted(old) {
			inv.problem(it, "supersedes a record that is not accepted (%s is %s) — Orbit accepts a supersede only of an accepted or deprecated record", old.Path, old.Status)
		}
		if len(it.Events) > 0 && len(old.Events) > 0 && it.Events[0].At.Before(old.Events[0].At) {
			inv.problem(it, "is dated %s, before the record it supersedes (%s, %s) — Orbit refuses a record decided before its predecessor's latest version",
				it.Events[0].At.Format("2006-01-02"), old.Path, old.Events[0].At.Format("2006-01-02"))
		}
	}
	for _, next := range successors {
		for _, extra := range next[min(1, len(next)):] {
			inv.problem(extra, "supersedes %s, which %s already supersedes — Orbit refuses a second successor", extra.Supersedes, next[0].Path)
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

func ptr[T any](v T) *T { return &v }
