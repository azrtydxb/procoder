package config

import (
	"strings"
	"testing"
)

func problemTexts(cfg Config) string {
	var b strings.Builder
	for _, p := range cfg.Problems {
		b.WriteString(p.String() + "\n")
	}
	return b.String()
}

// proved by: dropping the companion-key loop, or accepting any backend
// value, turns one of these into a silent acceptance.
func TestOrbitConfigProblems(t *testing.T) {
	t.Run("missing project names the backend line", func(t *testing.T) {
		cfg := Load(write(t, t.TempDir(), `[backlog]
backend = "orbit"
orbit_url = "https://orbit.azrty.com"
orbit_org = "org-1"
orbit_board = "board-1"
`))
		if len(cfg.Problems) != 1 {
			t.Fatalf("want one problem, got:\n%s", problemTexts(cfg))
		}
		p := cfg.Problems[0]
		if p.Line != 2 || !strings.Contains(p.Reason, "orbit_project") {
			t.Fatalf("want line 2 naming orbit_project, got %+v", p)
		}
	})
	t.Run("unknown backend", func(t *testing.T) {
		cfg := Load(write(t, t.TempDir(), "[backlog]\nbackend = \"jira\"\n"))
		if len(cfg.Problems) != 1 || !strings.Contains(cfg.Problems[0].Reason, "files, orbit") {
			t.Fatalf("want the unknown-value problem, got:\n%s", problemTexts(cfg))
		}
		if cfg.BacklogBackend != "files" {
			t.Fatalf("an unknown backend must leave files in force, got %q", cfg.BacklogBackend)
		}
	})
	t.Run("complete orbit config is clean", func(t *testing.T) {
		cfg := Load(write(t, t.TempDir(), `[backlog]
backend = "orbit"
orbit_url = "https://orbit.azrty.com"
orbit_org = "org-1"
orbit_project = "PROC"
orbit_board = "board-1"
`))
		if len(cfg.Problems) != 0 {
			t.Fatalf("want clean, got:\n%s", problemTexts(cfg))
		}
		if cfg.BacklogBackend != "orbit" || cfg.OrbitProject != "PROC" || cfg.OrbitURL != "https://orbit.azrty.com" {
			t.Fatalf("values not read: %+v", cfg)
		}
	})
}

// proved by: allowing plain http to any host, or userinfo, passes a URL
// that would send the bearer token in clear text or to another host.
func TestOrbitURLScheme(t *testing.T) {
	cases := map[string]bool{ // url → acceptable
		"https://orbit.azrty.com":                 true,
		"http://127.0.0.1:8080":                   true,
		"http://localhost:9000":                   true,
		"http://[::1]:9000":                       true,
		"http://orbit.azrty.com":                  false,
		"https://orbit.azrty.com@evil.example":    false,
		"https://user:pw@orbit.azrty.com":         false,
		"https://orbit.azrty.com/?x=1":            false,
		"https://orbit.azrty.com/#frag":           false,
		"https://orbit.azrty.com/?":               false,
		"ftp://orbit.azrty.com":                   false,
		"orbit.azrty.com":                         false,
		"https://orbit.azrty.com/tenant/instance": true,
	}
	for u, ok := range cases {
		if got := orbitURLProblem(u) == ""; got != ok {
			t.Errorf("%s: acceptable=%v, want %v (%s)", u, got, ok, orbitURLProblem(u))
		}
	}
}

// proved by: printing the line verbatim in the Problem leaks the token
// into every gate run and CI log.
func TestOrbitTokenInConfigBlocksAndIsRedacted(t *testing.T) {
	const secret = "orb_agt_s3cr3tVALUEdoNotPrint"
	cfg := Load(write(t, t.TempDir(), "[backlog]\ntoken = \""+secret+"\"\n"))
	if len(cfg.Problems) != 1 || !strings.Contains(cfg.Problems[0].Reason, "PROCODER_ORBIT_TOKEN") {
		t.Fatalf("want the token problem, got:\n%s", problemTexts(cfg))
	}
	for _, f := range cfg.Findings() {
		if !f.Blocking && strings.Contains(f.Message, "token") {
			t.Fatalf("token finding must block: %+v", f)
		}
		if strings.Contains(f.Message, secret) {
			t.Fatalf("finding echoes the token: %s", f.Message)
		}
	}
	if strings.Contains(problemTexts(cfg), secret) {
		t.Fatal("problem text echoes the token")
	}
}

// proved by: printing the key side of a line that has no "=" (it is the
// whole line), skipping comments before the token check, or matching only
// agent and personal tokens.
func TestOrbitTokenShapesAreNeverEchoed(t *testing.T) {
	secret := "s3cr3t" + "VALUEdoNotPrint"
	for _, line := range []string{
		"orb_agt_" + secret,
		"[orb_agt_" + secret + "]",
		"# old token: orb_ext_" + secret,
		"orbit_token = \"orb_ext_" + secret + "\"",
		"orb_scim_" + secret + " = 1",
	} {
		cfg := Load(write(t, t.TempDir(), "[backlog]\n"+line+"\n"))
		got := problemTexts(cfg)
		if !strings.Contains(got, "PROCODER_ORBIT_TOKEN") {
			t.Errorf("%q: no token problem:\n%s", line, got)
		}
		if strings.Contains(got, secret) {
			t.Errorf("%q: the problem echoes the token:\n%s", line, got)
		}
	}
}
