package orbitclient

import (
	"context"
	"encoding/json"
	"fmt"
)

// MaxPages bounds Iterate, so a server that keeps answering a cursor cannot
// hold a caller forever.
const MaxPages = 10000

// ListPage is the shape of every list answer: {items, nextCursor}.
type ListPage struct {
	Items      []json.RawMessage `json:"items"`
	NextCursor *string           `json:"nextCursor"`
}

// Iterate walks a cursor-paginated list. fetch returns the page for a cursor
// (empty for the first page); yield receives each item and stops the walk by
// returning an error.
func Iterate(ctx context.Context, fetch func(ctx context.Context, cursor string) (*Response, error), yield func(item json.RawMessage) error) error {
	cursor := ""
	for page := 0; page < MaxPages; page++ {
		resp, err := fetch(ctx, cursor)
		if err != nil {
			return err
		}
		var lp ListPage
		if err := json.Unmarshal(resp.Body, &lp); err != nil {
			return fmt.Errorf("orbitclient: decode list page: %w", err)
		}
		for _, it := range lp.Items {
			if err := yield(it); err != nil {
				return err
			}
		}
		if lp.NextCursor == nil || *lp.NextCursor == "" || *lp.NextCursor == cursor {
			return nil
		}
		cursor = *lp.NextCursor
	}
	return fmt.Errorf("orbitclient: more than %d pages", MaxPages)
}
