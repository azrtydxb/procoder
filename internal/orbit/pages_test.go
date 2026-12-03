package orbit_test

import (
	"errors"
	"strings"
	"testing"

	"procoder/internal/orbit"
)

// proved by: stopping before an empty cursor (a list read short), or
// following a cursor that repeats (a command held forever).
func TestPagesWalksToTheEndAndRefusesALoop(t *testing.T) {
	pages := map[string][]int{"": {1, 2}, "b": {3}, "c": {4}}
	next := map[string]string{"": "b", "b": "c", "c": ""}
	got, err := orbit.Pages(func(c *string) ([]int, string, error) {
		k := ""
		if c != nil {
			k = *c
		}
		return pages[k], next[k], nil
	})
	if err != nil || len(got) != 4 || got[3] != 4 {
		t.Fatalf("got %v, %v", got, err)
	}

	calls := 0
	_, err = orbit.Pages(func(*string) ([]int, string, error) { calls++; return []int{1}, "same", nil })
	if err == nil || !strings.Contains(err.Error(), "same cursor") || calls != 2 {
		t.Fatalf("a repeating cursor: %v after %d call(s)", err, calls)
	}

	boom := errors.New("boom")
	if _, err := orbit.Pages(func(*string) ([]int, string, error) { return nil, "", boom }); !errors.Is(err, boom) {
		t.Fatalf("the fetch error was not returned: %v", err)
	}
}
