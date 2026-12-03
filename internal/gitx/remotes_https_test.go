package gitx

import "testing"

func TestHTTPSRepo(t *testing.T) {
	cases := map[string]string{
		"git@github.com:azrtydxb/procoder.git":     "https://github.com/azrtydxb/procoder",
		"https://github.com/azrtydxb/procoder.git": "https://github.com/azrtydxb/procoder",
		"https://x-token:secret@github.com/o/r":    "https://github.com/o/r",
		"ssh://git@github.com:22/o/r.git":          "https://github.com/o/r",
		"ssh://github.com/team/repo@v2.git":        "https://github.com/team/repo@v2",
		"https://github.com/o/r/":                  "https://github.com/o/r",
		"/srv/git/r.git":                           "",
		"file:///srv/git/r.git":                    "",
	}
	for in, want := range cases {
		if got := HTTPSRepo(in); got != want {
			t.Errorf("%s: got %q, want %q", in, got, want)
		}
	}
}
