package migrate

import (
	"github.com/azrtydxb/kuvryn-orbit-go/orbitclient"
)

// Orbit #510: historical documents, and decision records imported as
// accepted or superseded.
//
// Until it lands, a document takes no historical date and only a person can
// create an accepted decision record or set decidedAt, so a spec, plan or
// ADR migrated now would be dated migration day and every ADR would arrive
// proposed. That is a loss, so the dry run reports it and --apply refuses.
//
// debt: ceiling — specs, plans and ADRs cannot be migrated with their dates
// or an ADR's accepted/superseded status. Revisit when Orbit #510 is merged
// and the client regenerated: this file is then the whole change: make stampDocument send the historical time (and `actor`) the
// generated DocumentCreate then has, set documentHistory to true, and add
// the date assertions to TestMigrateHistoricalDates for documents.
var documentHistory = false

// stampDocument gives a spec or plan its historical creation time. It has
// nothing to set until the client has the field (#510).
func stampDocument(body *orbitclient.DocumentCreate, it *Item) {}

// stampDecision makes an ADR's record what the file says it is: accepted
// on the date it records, superseding the record it replaced.
func stampDecision(rec *orbitclient.DecisionRecordCreate, it *Item, supersedesID string) {
	rec.Status = ptr(decisionStatus(it))
	rec.DecidedAt = ptr(rfc(it.Events[0].At))
	if supersedesID != "" {
		rec.Supersedes = ptr(supersedesID)
	}
}

// decisionStatus is the status a record is created with. A superseded
// record is created accepted: it becomes superseded when the record that
// replaces it, created later in number order, takes effect.
func decisionStatus(it *Item) string {
	if it.Status == "proposed" {
		return "proposed"
	}
	return "accepted"
}

// checkDocuments reports every document Orbit cannot yet hold with its date.
func (inv *Inventory) checkDocuments() {
	if documentHistory {
		return
	}
	for _, it := range inv.Items {
		switch it.Kind {
		case KADR:
			inv.lost(it, "its date and its accepted/superseded status cannot be sent yet — waiting on Orbit #510")
		case KSpec, KPlan:
			inv.lost(it, "its creation date cannot be sent yet — waiting on Orbit #510")
		}
	}
}

// waiting is every check that stands on an Orbit change not yet merged.
func (inv *Inventory) waiting() {
	inv.checkMilestones()
	inv.checkDocuments()
}

func ptr[T any](v T) *T { return &v }

// decisionHistory compares what #510 makes carriable: the record's status
// and its decision date. Skipped while documentHistory is false, because
// nothing was sent to compare.
func (v *Verifier) decisionHistory(it *Item, rec Decision) {
	if !documentHistory {
		return
	}
	if want := decisionStatus(it); it.SupersededBy == "" && rec.Status != want {
		v.bad(it.Ref(), "status", "the file is %s, Orbit's record is %s", want, rec.Status)
	}
	if want := it.Events[0].At.Format("2006-01-02"); len(rec.DecidedAt) < 10 || rec.DecidedAt[:10] != want {
		v.bad(it.Ref(), "decision date", "the file dates it %s, Orbit has %s", want, rec.DecidedAt)
	}
}
