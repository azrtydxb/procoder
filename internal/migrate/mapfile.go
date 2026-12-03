package migrate

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"

	"procoder/internal/store"
)

// MapFile is where the map lives; it stays committed after cleanup so an
// old procoder ID still resolves (spec orbit-migration [S-7]).
const MapFile = ".procoder/orbit-map.json"

// An entry's state.
const (
	StatePending  = "pending"  // create sent, response not recorded
	StateCreated  = "created"  // identity known, operations left
	StateComplete = "complete" // every operation done
)

// Entry is one item's replay state.
type Entry struct {
	Key            *string  `json:"key"`
	ID             *string  `json:"id"`
	IdempotencyKey string   `json:"idempotencyKey"`
	SourceSHA256   string   `json:"sourceSha256"`
	State          string   `json:"state"`
	Done           []string `json:"done"`
	// SentAt is when the create was first sent. Orbit replays a create's
	// Idempotency-Key for 24 hours, so a resend is only safe inside that
	// window; past it the item is found by its procoder-id marker.
	SentAt string `json:"sentAt,omitempty"`
}

// Has reports whether the operation is recorded as done.
func (e *Entry) Has(op string) bool {
	for _, d := range e.Done {
		if d == op {
			return true
		}
	}
	return false
}

// Progress is how far a stepped operation got: "transitions:2" records two
// steps done. The finished operation is recorded as plain "transitions".
func (e *Entry) Progress(op string) int {
	n := 0
	for _, d := range e.Done {
		if rest, ok := strings.CutPrefix(d, op+":"); ok {
			n, _ = strconv.Atoi(rest)
		}
	}
	return n
}

// Map is .procoder/orbit-map.json.
type Map struct {
	Schema  int               `json:"schema"`
	Orbit   string            `json:"orbit"`
	Project string            `json:"project"`
	Items   map[string]*Entry `json:"items"`

	root string
}

// LoadMap reads the map, or starts an empty one when there is none. A map
// that exists and cannot be read is an error: starting over would send
// every create again.
func LoadMap(root string) (*Map, error) {
	raw, err := store.ReadFile(root, MapFile)
	if errors.Is(err, os.ErrNotExist) {
		return &Map{Schema: 1, Items: map[string]*Entry{}, root: root}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("%s is unreadable: %v — it is the record of what was already created; fix it before any run", MapFile, err)
	}
	m := &Map{root: root}
	if err := json.Unmarshal(raw, m); err != nil {
		return nil, fmt.Errorf("%s is not valid JSON: %v — it is the record of what was already created; fix it before any run", MapFile, err)
	}
	if m.Schema != 1 {
		return nil, fmt.Errorf("%s has schema %d; this procoder reads schema 1", MapFile, m.Schema)
	}
	if m.Items == nil {
		m.Items = map[string]*Entry{}
	}
	return m, nil
}

// Save writes the map atomically. Every write to Orbit is bracketed by a
// Save, and an unwritable map stops the run: an unmapped create would be
// duplicated on resume.
func (m *Map) Save() error {
	raw, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	if err := store.WriteFile(m.root, MapFile, append(raw, '\n'), 0o644); err != nil {
		return fmt.Errorf("cannot write %s: %v — stopping before the next write, since an unmapped create would be duplicated on resume", MapFile, err)
	}
	return nil
}

// Entry is the entry for ref, created pending when absent.
func (m *Map) Entry(ref, createKey, sha string) *Entry {
	e := m.Items[ref]
	if e == nil {
		e = &Entry{IdempotencyKey: createKey, SourceSHA256: sha, State: StatePending, Done: []string{}}
		m.Items[ref] = e
	}
	return e
}

// Refs is every mapped ref, sorted.
func (m *Map) Refs() []string {
	out := make([]string, 0, len(m.Items))
	for r := range m.Items {
		out = append(out, r)
	}
	sort.Strings(out)
	return out
}

// Resolve is the Orbit key (or, for items with none, the id) of a procoder
// ID, and whether the map knows it. kind narrows a bare name: "story" and
// "todo" can share a file name.
func (m *Map) Resolve(kind, id string) (string, bool) {
	e := m.Items[kind+"/"+id]
	if e == nil || e.State == StatePending {
		return "", false
	}
	switch {
	case e.Key != nil && *e.Key != "":
		return *e.Key, true
	case e.ID != nil:
		return *e.ID, true
	}
	return "", false
}

// Resolve reads the map at root and resolves one procoder ID. A missing
// map is "not found", not an error: most repositories were never migrated.
func Resolve(root, kind, id string) (string, bool) {
	m, err := LoadMap(root)
	if err != nil {
		return "", false
	}
	return m.Resolve(kind, strings.TrimSuffix(id, ".md"))
}
