package migrate

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/azrtydxb/kuvryn-orbit-go/orbitclient"

	"procoder/internal/orbit"
)

// writesPerMinute is what the run paces itself to. Orbit's agent write
// limit is 300 a minute; staying under it, with room for the reads that
// share a window, means a 429 is the exception rather than the plan.
const writesPerMinute = 280

// idempotencyWindow is how long Orbit replays a create's key. A resend
// inside it is safe; outside it the item is found by its marker.
const idempotencyWindow = 23 * time.Hour

// Runner replays an inventory into Orbit.
type Runner struct {
	Ctx     context.Context
	Conn    *orbit.Conn
	Root    string
	Inv     *Inventory
	Map     *Map
	Out     func(string)
	RepoKey string

	// Hook is called after every recorded step; an error stops the run.
	// A test uses it to kill a run at a chosen point.
	Hook func(step string) error
	// Sleep and Now are the clock, replaceable so a test neither waits for
	// the pacing nor depends on the date.
	Sleep func(time.Duration)
	Now   func() time.Time

	window  []time.Time
	markers map[string]string // procoder-id marker → issue id, from the preflight read
}

func (r *Runner) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now()
}

func (r *Runner) sleep(d time.Duration) {
	if r.Sleep != nil {
		r.Sleep(d)
		return
	}
	time.Sleep(d)
}

// pace waits until a write fits under writesPerMinute.
func (r *Runner) pace() {
	n := r.now()
	cut := 0
	for cut < len(r.window) && n.Sub(r.window[cut]) >= time.Minute {
		cut++
	}
	r.window = r.window[cut:]
	if len(r.window) >= writesPerMinute {
		wait := time.Minute - n.Sub(r.window[0])
		if wait > 0 {
			r.sleep(wait)
			n = r.now()
		}
		r.window = r.window[1:]
	}
	r.window = append(r.window, n)
}

// busyRetries is how many 409 lock_timeout answers one write waits out.
const busyRetries = 6

// send runs one request that writes. It paces itself under the limit, and
// a 429 that the client's own retry gave up on is waited out and resent: a
// rate limit is never a failure of the run. A 409 lock_timeout is waited out
// the same way, up to busyRetries times.
func (r *Runner) send(fn func() error) error {
	busy := 0
	for attempt := 0; ; attempt++ {
		r.pace()
		err := fn()
		var p *orbitclient.Problem
		if errors.As(err, &p) && p.Status == 429 && attempt < 40 {
			wait := p.RetryAfter
			if wait <= 0 {
				wait = time.Second
			}
			r.Out(fmt.Sprintf("  Orbit asked for a pause of %s — waiting, then continuing", wait))
			r.sleep(wait)
			continue
		}
		// 409 lock_timeout: the row was held by another transaction past
		// Orbit's lock wait, so this statement did not run, and Orbit says
		// to retry shortly. Each write is keyed or If-Match guarded and its
		// body is built before send, so resending it is safe; if the holder
		// changed the row meanwhile, the retry gets 412 and the run stops,
		// resumable. Doubling from one second, a held row gets about a
		// minute before the run stops and says so.
		if errors.As(err, &p) && p.Status == 409 && p.Code == "lock_timeout" && busy < busyRetries {
			wait := min(time.Second<<busy, 16*time.Second)
			busy++
			r.Out(fmt.Sprintf("  Orbit was busy with the same object — retrying in %s", wait))
			r.sleep(wait)
			continue
		}
		return err
	}
}

// step records progress and gives the hook its turn.
func (r *Runner) step(name string) error {
	if err := r.Map.Save(); err != nil {
		return err
	}
	if r.Hook != nil {
		return r.Hook(name)
	}
	return nil
}

func (r *Runner) key(e *Entry, parts ...string) string {
	return orbit.Key(append([]string{e.IdempotencyKey}, parts...)...)
}

// CreateKey is the Idempotency-Key of an item's create: derived from the
// repository, the Orbit project and the procoder ID, so a rerun presents
// the same key for the same item and no other item ever shares one.
func CreateKey(repo, project, ref string) string {
	return orbit.Key("procoder-migrate", repo, project, ref)
}

// entry is the map entry of an item, recording the item pending.
func (r *Runner) entry(it *Item) *Entry {
	return r.Map.Entry(it.Ref(), CreateKey(r.RepoKey, r.Conn.ProjectKey, it.Ref()), it.SHA)
}

// ops are the operations an item is complete after.
func ops(it *Item) []string {
	switch it.Kind {
	case KMilestone:
		return []string{"create", "reached"}
	case KEpic:
		return []string{"create", "transitions", "milestone"}
	case KStory, KTodo:
		return []string{"create", "criteria", "states", "transitions", "evidence"}
	case KSprint:
		if it.Done() {
			return []string{"create", "scope", "start", "close"}
		}
		return []string{"create", "scope", "start"}
	case KSpec, KPlan:
		return []string{"create", "links"}
	}
	return []string{"create"}
}

// finish moves an entry to complete once every operation is recorded.
func (r *Runner) finish(it *Item, e *Entry) {
	for _, op := range ops(it) {
		if !e.Has(op) {
			return
		}
	}
	e.State = StateComplete
}

// did records an operation done and saves.
func (r *Runner) did(it *Item, e *Entry, op string) error {
	e.Done = slices.DeleteFunc(e.Done, func(d string) bool { return strings.HasPrefix(d, op+":") })
	if !e.Has(op) {
		e.Done = append(e.Done, op)
	}
	r.finish(it, e)
	return r.step(op + ":" + it.Ref())
}

// progress records how far a stepped operation got.
func (r *Runner) progress(it *Item, e *Entry, op string, n int) error {
	e.Done = slices.DeleteFunc(e.Done, func(d string) bool { return strings.HasPrefix(d, op+":") })
	e.Done = append(e.Done, fmt.Sprintf("%s:%d", op, n))
	return r.step(fmt.Sprintf("%s:%d:%s", op, n, it.Ref()))
}

// fail is the one sentence a stopped run ends on.
func (r *Runner) fail(it *Item, op string, err error) error {
	return fmt.Errorf("%s (%s): %s", it.Ref(), op, orbit.Describe(err))
}

// create runs an item's create exactly once. The item is recorded pending,
// with its key and the time, before the request; the identity is recorded
// after the response. A pending item found on a rerun is resent with its
// recorded key while Orbit still replays it, and found by its marker once
// it no longer does.
func (r *Runner) create(it *Item, send func(idemKey string) (id, orbitKey string, err error), find func() (id, orbitKey string, found bool, err error)) error {
	e := r.entry(it)
	if e.State != StatePending {
		return nil
	}
	// The content a create sends is the file as it stands now, so that is the
	// content the entry records, saved before the request: a create that was
	// refused, the file fixed and the create sent again is not "changed".
	was := e.SourceSHA256
	switch {
	case e.SentAt == "":
		e.SentAt = rfc(r.now())
		e.SourceSHA256 = it.SHA
		if err := r.step("pending:" + it.Ref()); err != nil {
			return err
		}
	default:
		if sent, err := time.Parse(time.RFC3339, e.SentAt); err != nil || r.now().Sub(sent) > idempotencyWindow {
			id, key, found, err := find()
			if err != nil {
				return r.fail(it, "find", err)
			}
			if found {
				return r.adopt(it, e, id, key)
			}
		}
		if e.SourceSHA256 != it.SHA {
			e.SourceSHA256 = it.SHA
			if err := r.step("pending:" + it.Ref()); err != nil {
				return err
			}
		}
	}
	id, key, err := send(e.IdempotencyKey)
	if orbit.Code(err) == "idempotency_conflict" {
		// The key was used for this item with other content: the file was
		// edited between the lost response and the rerun. The create did
		// land, so it is found by its marker rather than sent again, and the
		// entry goes back to the content that landed so a replay corrects it.
		if fid, fkey, found, ferr := find(); ferr == nil && found {
			e.SourceSHA256 = was
			return r.adopt(it, e, fid, fkey)
		}
	}
	if err != nil {
		return r.fail(it, "create", err)
	}
	return r.adopt(it, e, id, key)
}

func (r *Runner) adopt(it *Item, e *Entry, id, key string) error {
	e.ID = &id
	if key != "" {
		e.Key = &key
	}
	e.State = StateCreated
	return r.did(it, e, "create")
}

// idOf is the Orbit ID of an already-created item.
func (r *Runner) idOf(ref string) (string, error) {
	e := r.Map.Items[ref]
	if e == nil || e.ID == nil {
		return "", fmt.Errorf("%s has no Orbit ID yet — its create is not recorded", ref)
	}
	return *e.ID, nil
}

// plain is a rich-text document as text, one line per block.
func plain(doc *orbitclient.RichTextDoc) string {
	if doc == nil {
		return ""
	}
	var lines []string
	for _, n := range doc.Content {
		lines = append(lines, nodeText(n))
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

func nodeText(n orbitclient.RichTextNode) string {
	if n.Text != nil {
		return *n.Text
	}
	var b strings.Builder
	for _, c := range n.Content {
		b.WriteString(nodeText(c))
	}
	return b.String()
}

func plainDoc(text string) *orbitclient.RichTextDoc {
	doc := &orbitclient.RichTextDoc{Schema: "orbit.doc/1"}
	for _, line := range strings.Split(strings.TrimSpace(text), "\n") {
		if line = strings.TrimSpace(line); line == "" {
			continue
		}
		doc.Content = append(doc.Content, orbitclient.RichTextNode{Type: "paragraph",
			Content: []orbitclient.RichTextNode{{Type: "text", Text: &line}}})
	}
	return doc
}

// rd is a read: a list or a get, resent after Retry-After when Orbit answers
// 429 past the client's own retries. A read is not a write, so it is not
// paced; but a rate limit never stops the run.
func rd[P, T any](ctx context.Context, sleep func(time.Duration), f func(context.Context, P) (*T, *orbitclient.Response, error), p P) (*T, *orbitclient.Response, error) {
	for attempt := 0; ; attempt++ {
		v, resp, err := f(ctx, p)
		var pr *orbitclient.Problem
		if errors.As(err, &pr) && pr.Status == 429 && attempt < 40 {
			wait := pr.RetryAfter
			if wait <= 0 {
				wait = time.Second
			}
			sleep(wait)
			continue
		}
		return v, resp, err
	}
}
