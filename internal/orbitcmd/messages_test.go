package orbitcmd

import (
	"testing"

	"github.com/azrtydxb/kuvryn-orbit-go/orbitclient"
)

// The live run on PROC printed "already has a epic" and "evidence: commit
// commit d867f644f10a".
//
// proved by: returning "a " + word — the epic case fails; prefixing Kind
// unconditionally in describeRef — the commit case fails.
func TestOrbitMessagesReadAsEnglish(t *testing.T) {
	if got := withArticle("epic"); got != "an epic" {
		t.Errorf("withArticle(epic) = %q", got)
	}
	if got := withArticle("story"); got != "a story" {
		t.Errorf("withArticle(story) = %q", got)
	}
	if got := describeRef(orbitclient.EvidenceRef{Kind: "commit", Source: "commit d867f644f10a"}); got != "commit d867f644f10a" {
		t.Errorf("commit ref = %q", got)
	}
	if got := describeRef(orbitclient.EvidenceRef{Kind: "note", Source: "suite green"}); got != "note suite green" {
		t.Errorf("note ref = %q", got)
	}
}
