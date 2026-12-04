package orbitcmd

import "testing"

// Orbit exported a pushed spec as `- \[S-1\] ...` and its Open questions
// comment as `\<!-- none --\>`; spec check then refused every spec in the
// project although each passed before it was pushed.
//
// proved by: returning md unchanged — the first two cases fail; skipping
// migrate.StripMarker — the marker case fails; dropping
// the code-span or fence handling — the last three fail.
func TestOrbitTextUndoesOrbitsEscapes(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{"scope id", "- \\[S-1\\] Seed it.\n", "- [S-1] Seed it.\n"},
		{"html comment", "\\<!-- none — decided --\\>\n", "<!-- none — decided -->\n"},
		{"checkbox untouched", "- [ ] \\[S-2\\] close it\n", "- [ ] [S-2] close it\n"},
		{"a backslash before a letter stays", "C:\\path\n", "C:\\path\n"},
		{"code span kept", "run `a\\[b` then \\[x\\]\n", "run `a\\[b` then [x]\n"},
		{"double-backtick span kept", "``a\\*`b`` and \\*\n", "``a\\*`b`` and *\n"},
		{"migration marker dropped", "## Open questions\n\n\\<!-- none --\\>\n\nprocoder-id: spec/x\n", "## Open questions\n\n<!-- none -->\n"},
		{"fenced block kept", "```\n\\[S-1\\]\n```\n\\[S-1\\]\n", "```\n\\[S-1\\]\n```\n[S-1]\n"},
	}
	for _, c := range cases {
		if got := orbitText(c.in); got != c.want {
			t.Errorf("%s: orbitText(%q) = %q, want %q", c.name, c.in, got, c.want)
		}
	}
}

// A migrated spec's answers are keyed by its file name; its Orbit title is
// another string. Keyed by the title, "Spec: Multi-Marketplace Strategy"
// re-opened four questions its author had answered.
//
// proved by: returning title unconditionally — the first case fails.
func TestDocNameIsTheMigratedFileName(t *testing.T) {
	if got := docName("Spec: Multi-Marketplace Strategy", "body\n\nprocoder-id: spec/marketplace-strategy\n"); got != "marketplace-strategy" {
		t.Errorf("migrated: got %q", got)
	}
	if got := docName("born in orbit", "body\n"); got != "born in orbit" {
		t.Errorf("unmigrated: got %q", got)
	}
}
