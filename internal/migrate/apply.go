package migrate

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/azrtydxb/kuvryn-orbit-go/orbitclient"

	"procoder/internal/orbit"
	"procoder/internal/store"
)

// Apply replays the inventory into Orbit. It writes nothing while the
// inventory has a problem or a field it cannot carry, nor while the target
// project holds issues that are not this migration's. It returns 0 only
// when every item is complete.
func (r *Runner) Apply() int {
	out := r.Out
	r.Inv.Against(r.Map)
	if !r.Inv.Clean() {
		out("nothing was sent — the files have problems the dry run lists (`procoder backlog migrate`):")
		for _, p := range append(sortedCopy(r.Inv.Problems), sortedCopy(r.Inv.Uncarriable)...) {
			out("  - " + p)
		}
		return 1
	}
	if r.Map.Orbit != "" && (r.Map.Orbit != r.Conn.URL || r.Map.Project != r.Conn.ProjectKey) {
		out(fmt.Sprintf("%s records a migration into %s project %s, not %s project %s — nothing was sent",
			MapFile, r.Map.Orbit, r.Map.Project, r.Conn.URL, r.Conn.ProjectKey))
		return 1
	}
	// An edit to a file whose Orbit object cannot be edited is refused here,
	// before any write, never after the work.
	for _, it := range r.changed() {
		if !replayable(it.Kind) {
			out("nothing was sent — " + refusedReplay(it).Error())
			return 1
		}
	}
	foreign, err := r.preflight()
	if err != nil {
		out(orbit.Describe(err))
		return 1
	}
	if foreign > 0 {
		out(fmt.Sprintf("%s already holds %d issue(s) that this migration did not create — nothing was sent. "+
			"Migrate into an empty project, or one this migration filled", r.Conn.ProjectKey, foreign))
		return 1
	}
	r.Map.Orbit, r.Map.Project = r.Conn.URL, r.Conn.ProjectKey
	err = r.run()
	for _, it := range r.changed() {
		if err != nil {
			break
		}
		err = r.replay(it)
	}
	if err != nil {
		out("stopped: " + err.Error())
		n := r.incomplete()
		out(fmt.Sprintf("%d of %d items are not complete — every write so far is recorded in %s; rerun `procoder backlog migrate --apply` to resume",
			n, len(r.Inv.Items), MapFile))
		return 1
	}
	if n := r.incomplete(); n > 0 {
		out(fmt.Sprintf("%d of %d items are not complete", n, len(r.Inv.Items)))
		return 1
	}
	out(fmt.Sprintf("migrated %d items into %s — check them with `procoder backlog migrate --verify`", len(r.Inv.Items), r.Conn.ProjectKey))
	return 0
}

func (r *Runner) incomplete() int {
	n := 0
	for _, it := range r.Inv.Items {
		if e := r.Map.Items[it.Ref()]; e == nil || e.State != StateComplete {
			n++
		}
	}
	return n
}

// preflight reads the project's issues, remembers which carry a migration
// marker, and counts the ones that are not this migration's: neither in the
// map nor carrying the marker of an item the map holds pending.
func (r *Runner) preflight() (int, error) {
	list, err := orbit.Pages(func(cur *string) ([]orbitclient.Issue, string, error) {
		page, _, err := rd(r.Ctx, r.sleep, r.Conn.C.ListIssues, orbitclient.ListIssuesParams{ProjectId: ptr(r.Conn.ProjectID), Cursor: cur})
		if err != nil {
			return nil, "", err
		}
		return page.Items, page.NextCursor, nil
	})
	if err != nil {
		return 0, err
	}
	own := map[string]bool{}
	for _, e := range r.Map.Items {
		if e.ID != nil {
			own[*e.ID] = true
		}
	}
	r.markers = map[string]string{}
	foreign := 0
	for _, iss := range list {
		ref := MarkerOf(plain(iss.Description))
		if ref != "" {
			r.markers[Marker(ref)] = iss.Id
		}
		pending := ref != "" && r.Map.Items[ref] != nil && r.Map.Items[ref].State == StatePending
		if !own[iss.Id] && !pending {
			foreign++
		}
	}
	return foreign, nil
}

// kind lists the inventory's items of one kind, in file order.
func (r *Runner) kind(k string) []*Item {
	var out []*Item
	for _, it := range r.Inv.Items {
		if it.Kind == k {
			out = append(out, it)
		}
	}
	return out
}

// phase runs fn over items and prints how far the kind got.
func (r *Runner) phase(label string, items []*Item, fn func(*Item) error) error {
	for _, it := range items {
		if err := fn(it); err != nil {
			return err
		}
	}
	if len(items) > 0 {
		r.Out(fmt.Sprintf("%s: %d/%d", label, len(items), len(items)))
	}
	return nil
}

// run is the replay, in dependency order. An issue's history is written
// create, checklist, then — once it is in its sprint — the decisions, the
// status changes and the evidence, each not before the one before (ADR
// 0087), and nothing live in between.
func (r *Runner) run() error {
	if err := r.Map.Save(); err != nil {
		return err
	}
	if err := r.phase("milestones", r.kind(KMilestone), r.milestoneCreate); err != nil {
		return err
	}
	if err := r.phase("epics", r.kind(KEpic), r.issueCreate); err != nil {
		return err
	}
	issues := append(r.kind(KStory), r.kind(KTodo)...)
	if err := r.phase("stories and todos", issues, func(it *Item) error {
		if err := r.issueCreate(it); err != nil {
			return err
		}
		return r.issueCriteria(it, r.Map.Items[it.Ref()])
	}); err != nil {
		return err
	}
	settled := map[string]bool{}
	if err := r.phase("sprints", r.kind(KSprint), func(it *Item) error {
		if err := r.sprintUp(it); err != nil {
			return err
		}
		refs := append([]string{}, it.Committed...)
		sort.Strings(refs)
		for _, ref := range refs {
			if err := r.settle(r.Inv.Find(ref)); err != nil {
				return err
			}
			settled[ref] = true
		}
		return r.sprintClose(it, r.Map.Items[it.Ref()])
	}); err != nil {
		return err
	}
	if err := r.phase("finishing stories and todos", issues, func(it *Item) error {
		if settled[it.Ref()] {
			return nil
		}
		return r.settle(it)
	}); err != nil {
		return err
	}
	if err := r.phase("finishing epics", r.kind(KEpic), func(it *Item) error {
		if err := r.settle(it); err != nil {
			return err
		}
		return r.epicMilestone(it, r.Map.Items[it.Ref()])
	}); err != nil {
		return err
	}
	if err := r.phase("reaching milestones", r.kind(KMilestone), r.milestoneReached); err != nil {
		return err
	}
	if err := r.phase("ADRs", r.kind(KADR), r.docCreate); err != nil {
		return err
	}
	docs := append(r.kind(KSpec), r.kind(KPlan)...)
	return r.phase("specs and plans", docs, func(it *Item) error {
		if err := r.docCreate(it); err != nil {
			return err
		}
		return r.docLinks(it)
	})
}

// Options is what a run needs besides the repository and the connection.
type Options struct {
	// Repo is the repository identity the idempotency keys derive from.
	Repo string
	// Hook, Sleep and Now are the test seams of Runner.
	Hook  func(step string) error
	Sleep func(time.Duration)
	Now   func() time.Time
	// SprintEnds is --sprint-ends: open sprint id to YYYY-MM-DD.
	SprintEnds map[string]string
}

// Apply reads the backlog and replays it into Orbit (see Runner.Apply).
func Apply(ctx context.Context, conn *orbit.Conn, root string, opt Options, out func(string)) int {
	if err := CheckAPI(conn); err != nil {
		out(err.Error())
		return 1
	}
	// One run at a time: two replays over one map would each create what the
	// other had only recorded as pending.
	release, err := store.Lock(root, MapFile)
	if err != nil {
		out("another `procoder backlog migrate --apply` holds " + MapFile + " (" + err.Error() + ") — wait for it, or if it died, rerun to take over")
		return 1
	}
	defer release()
	inv := Read(root)
	inv.SprintEnds(opt.SprintEnds)
	m, err := LoadMap(root)
	if err != nil {
		out(err.Error())
		return 1
	}
	r := &Runner{Ctx: ctx, Conn: conn, Root: root, Inv: inv, Map: m, Out: out, RepoKey: opt.Repo,
		Hook: opt.Hook, Sleep: opt.Sleep, Now: opt.Now}
	return r.Apply()
}

// Foreign is the number of issues in the target project that are neither
// this migration's nor pending in its map: the preflight --apply refuses
// on, readable on its own for the dry run. It writes nothing.
func Foreign(ctx context.Context, conn *orbit.Conn, root string) (int, error) {
	m, err := LoadMap(root)
	if err != nil {
		return 0, err
	}
	r := &Runner{Ctx: ctx, Conn: conn, Root: root, Map: m}
	return r.preflight()
}
