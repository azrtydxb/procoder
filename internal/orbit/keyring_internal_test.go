package orbit

import "testing"

// proved by: reading any non-zero exit as "nothing stored" — a locked
// Secret Service or a missing session bus then says no credential exists
// instead of that the keychain could not be read.
func TestKeyringAnswer(t *testing.T) {
	for _, c := range []struct {
		name, goos, out string
		code            int
		stderred        bool
		want            string
		fails           bool
	}{
		{"found", "darwin", "tok\n", 0, false, "tok", false},
		{"mac not stored", "darwin", "", 44, false, "", false},
		{"mac other failure", "darwin", "", 51, true, "", true},
		{"linux not stored", "linux", "", 1, false, "", false},
		{"linux no bus", "linux", "", 1, true, "", true},
		{"linux other exit", "linux", "", 2, false, "", true},
	} {
		got, err := keyringAnswer(c.goos, c.code, c.out, c.stderred)
		if got != c.want || (err != nil) != c.fails {
			t.Errorf("%s: %q, %v", c.name, got, err)
		}
	}
}
