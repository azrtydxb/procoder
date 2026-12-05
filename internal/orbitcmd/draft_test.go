package orbitcmd

import (
	"strings"
	"testing"
)

func gapsOf(text string) []string {
	_, gaps := ParseDraft(text)
	return gaps
}

func hasGap(gaps []string, part string) bool {
	for _, g := range gaps {
		if strings.Contains(g, part) {
			return true
		}
	}
	return false
}

const goodStory = `# Push validates drafts

Kind: story
Epic: PROC-1

## Description

An agent pushes a draft and Orbit gets an issue only when it is complete.

## Acceptance criteria

- [ ] an empty description is refused before any request
- [x] a complete draft is created

## Evidence
`

// proved by: dropping StoryTextGaps from the story case, or the criteria
// count — an empty description or a criterion-less story would then reach
// Orbit.
func TestDraftStoryRigor(t *testing.T) {
	d, gaps := ParseDraft(goodStory)
	if len(gaps) != 0 {
		t.Fatalf("complete draft refused: %v", gaps)
	}
	if d.Kind != KindStory || d.Title != "Push validates drafts" || d.Header("Epic") != "PROC-1" {
		t.Fatalf("parsed wrong: %+v", d)
	}
	if got := d.Criteria(); len(got) != 2 || got[1].Text != "a complete draft is created" {
		t.Fatalf("criteria: %+v", got)
	}

	empty := strings.Replace(goodStory, "An agent pushes a draft and Orbit gets an issue only when it is complete.", "<!-- later -->", 1)
	if !hasGap(gapsOf(empty), "Description is empty") {
		t.Fatal("empty description accepted")
	}
	noCrit := strings.Replace(goodStory, "- [ ] an empty description is refused before any request\n- [x] a complete draft is created\n", "- [ ] ...\n", 1)
	g := gapsOf(noCrit)
	if !hasGap(g, "placeholder") || !hasGap(g, "carry no") {
		t.Fatalf("placeholder criteria accepted: %v", g)
	}
	if !hasGap(gapsOf(strings.Replace(goodStory, "Epic: PROC-1\n", "", 1)), "belongs to an epic") {
		t.Fatal("story without an epic accepted")
	}
}

func TestDraftKindRequired(t *testing.T) {
	if !hasGap(gapsOf(strings.Replace(goodStory, "Kind: story\n", "", 1)), "Kind:") {
		t.Fatal("a draft without Kind: was accepted")
	}
	if !hasGap(gapsOf(strings.Replace(goodStory, "Kind: story", "Kind: saga", 1)), "unknown") {
		t.Fatal("an unknown kind was accepted")
	}
}

// proved by: requiring a Target, or accepting a non-date one.
func TestOrbitMilestoneDraftTargetIsOptional(t *testing.T) {
	const m = "# Orbit usable\n\nKind: milestone\n%s\n## Goal\n\nThe team runs its backlog in Orbit.\n"
	if g := gapsOf(strings.Replace(m, "%s", "", 1)); len(g) != 0 {
		t.Fatalf("a milestone without a target was refused: %v", g)
	}
	if !hasGap(gapsOf(strings.Replace(m, "%s", "Target: next spring", 1)), "not a date") {
		t.Fatal("non-date target accepted")
	}
	if g := gapsOf(strings.Replace(m, "%s", "Target: 2027-03-01", 1)); len(g) != 0 {
		t.Fatalf("dated milestone refused: %v", g)
	}
}

func TestDraftBugNeedsSeverity(t *testing.T) {
	bug := strings.Replace(goodStory, "Kind: story", "Kind: bug", 1)
	if !hasGap(gapsOf(bug), "severity") {
		t.Fatal("bug without severity accepted")
	}
	if g := gapsOf(strings.Replace(bug, "Kind: bug", "Kind: bug\nSeverity: s2", 1)); len(g) != 0 {
		t.Fatalf("bug with severity refused: %v", g)
	}
}

func TestDraftADRHollow(t *testing.T) {
	const rec = "# Use Orbit\n\nKind: adr\n\n## Context\n\nTeams need one board.\n\n## Decision\n\n\n## Consequences\n\nA network dependency.\n"
	if !hasGap(gapsOf(rec), "Decision is empty") {
		t.Fatal("hollow record accepted")
	}
}

func TestTemplateAddsKind(t *testing.T) {
	d, _ := ParseDraft(Template(KindEpic, "# An epic\n\nStatus: open\n\n## Description\n\nWhy.\n"))
	if d.Kind != KindEpic || d.Title != "An epic" {
		t.Fatalf("got %+v", d)
	}
}

// proved by: stripping every line-start Kind: rather than the header's —
// a spec that quotes one in a section would lose it on push.
func TestDraftBodyKeepsQuotedKindLines(t *testing.T) {
	d := Draft{Text: "# t\n\nKind: spec\n\n## Problem\n\nKind: example, quoted\n"}
	got := d.body()
	if strings.Contains(got, "Kind: spec") || !strings.Contains(got, "Kind: example, quoted") {
		t.Fatalf("body %q", got)
	}
}
