package orbitcmd

import "testing"

// Orbit exported a pushed spec as `- \[S-1\] ...` and its Open questions
// comment as `\<!-- none --\>`; spec check then refused every spec in the
// project although each passed before it was pushed.
//
// proved by: returning md unchanged — every "undone" case fails; dropping
// the code-span check — "code span kept" fails; treating any line that
// starts with the fence as its close — "```go inside a block" fails;
// treating "```a``` b" as a fence — "inline triple backticks" fails;
// skipping the marker — "migration marker dropped" fails.
func TestOrbitTextUndoesOrbitsEscapes(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{"undone: scope id", "- \\[S-1\\] Seed it.\n", "- [S-1] Seed it.\n"},
		{"undone: html comment", "\\<!-- none — decided --\\>\n", "<!-- none — decided -->\n"},
		{"undone: beside a checkbox", "- [ ] \\[S-2\\] close it\n", "- [ ] [S-2] close it\n"},
		{"a backslash before a letter stays", "C:\\path\n", "C:\\path\n"},
		{"code span kept", "run `a\\[b` then \\[x\\]\n", "run `a\\[b` then [x]\n"},
		{"double-backtick span kept", "``a\\*`b`` and \\*\n", "``a\\*`b`` and *\n"},
		{"fenced block kept", "```\n\\[S-1\\]\n```\n\\[S-1\\]\n", "```\n\\[S-1\\]\n```\n[S-1]\n"},
		{"tilde fence kept", "~~~\n\\[a\\]\n~~~\n\\[b\\]\n", "~~~\n\\[a\\]\n~~~\n[b]\n"},
		{"```go inside a block", "```\n```go\n\\[a\\]\n```\n\\[b\\]\n", "```\n```go\n\\[a\\]\n```\n[b]\n"},
		{"inline triple backticks", "```a``` b \\[c\\]\n\\[d\\]\n", "```a``` b [c]\n[d]\n"},
		{"unclosed fence keeps the rest", "```\n\\[a\\]\n", "```\n\\[a\\]\n"},
		{"migration marker dropped", "## Open questions\n\n\\<!-- none --\\>\n\nprocoder-id: spec/x\n", "## Open questions\n\n<!-- none -->\n"},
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
// proved by: returning title unconditionally — "migrated" fails; reading
// the marker without unescaping — "escaped" fails; accepting any kind —
// "another kind" fails.
func TestDocNameIsTheMigratedFileName(t *testing.T) {
	cases := []struct{ name, title, md, want string }{
		{"migrated", "Spec: Multi-Marketplace Strategy", "body\n\nprocoder-id: spec/marketplace-strategy\n", "marketplace-strategy"},
		{"escaped", "T", "body\n\nprocoder-id: spec/my\\_spec\n", "my_spec"},
		{"another kind", "T", "body\n\nprocoder-id: story/x\n", "T"},
		{"born in orbit", "born in orbit", "body\n", "born in orbit"},
	}
	for _, c := range cases {
		if got := docName(c.title, c.md); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}
