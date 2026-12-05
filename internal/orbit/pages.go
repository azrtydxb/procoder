package orbit

import (
	"fmt"

	"github.com/azrtydxb/kuvryn-orbit-go/orbitclient"
)

// Pages collects every item of a cursor-paged Orbit list. fetch asks for
// the page after cursor (nil for the first) and returns its items and the
// next cursor. The walk ends at an empty cursor. A cursor that repeats, or
// more than orbitclient.MaxPages pages, is an error: a server that keeps
// paging must neither hold a command forever nor have its list read as
// whole.
func Pages[T any](fetch func(cursor *string) ([]T, string, error)) ([]T, error) {
	var out []T
	var cursor *string
	for range orbitclient.MaxPages {
		items, next, err := fetch(cursor)
		if err != nil {
			return nil, err
		}
		out = append(out, items...)
		if next == "" {
			return out, nil
		}
		if cursor != nil && next == *cursor {
			return nil, fmt.Errorf("the list answered the same cursor twice (%q)", next)
		}
		cursor = &next
	}
	return nil, fmt.Errorf("the list ran past %d pages", orbitclient.MaxPages)
}
