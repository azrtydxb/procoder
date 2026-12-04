// Package ask is the half of the loop that was missing: every domain here
// already knows what it cannot decide, and until now those questions reached
// the AI coder as prose, which answered them itself. An invented answer is
// indistinguishable from a decision once it is written down.
//
// ask collects the questions, puts them to a person, and records what they
// said where the coder and the gate can both read it. It decides nothing.
package ask

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"procoder/internal/answers"
	"procoder/internal/docs"
	"procoder/internal/gitx"
	"procoder/internal/lint"
	"procoder/internal/security"
	"procoder/internal/spec"
)

// Dir holds the two files, beside the other state this repository keeps.
const Dir = answers.Dir

// Question is one thing a human has to decide. Origin is where it came from —
// a spec name, a file path — so an answer can be traced back to what asked.
type Question struct {
	Source string // spec | docs | security | lint
	Origin string
	Text   string
}

// Key identifies the question across runs — see answers.KeyStable for why
// it hashes the question's words rather than its line breaks, and answers.Key
// for the legacy identifier a store may still be written in.
func (q Question) Key() string { return answers.KeyStable(q.Source, q.Origin, q.Text) }

// LegacyKey is the pre-KeyStable identifier: the hash of the text as written.
// Stores recorded before the change hold answers under it, so a lookup that
// only knows Key would re-ask everything that was settled. Both readers of
// the store try the stable key first and this one second.
func (q Question) LegacyKey() string { return answers.Key(q.Source, q.Origin, q.Text) }

// Label is the one-line heading a question is filed under.
func (q Question) Label() string {
	origin := q.Origin
	if origin == "" {
		origin = "(no origin)"
	}
	return fmt.Sprintf("[%s] %s", q.Source, origin)
}

// Collect gathers every question the repository can currently pose, in a
// stable order so two runs produce the same file. Domains that cannot answer
// contribute nothing rather than failing the collection: a lint tool that is
// not installed is not a question, and losing the other three because of it
// would be the worst outcome.
func Collect(root string) ([]Question, []string) {
	var notes []string
	var qs []Question
	qs = append(qs, specQuestions(root)...)
	// The fifth source, and the only one the repository does not compute:
	// what the agent wrote down because it was not its call. Collected
	// before the changed-file read below, so a git failure cannot lose it.
	decisions, decisionNotes := decisionQuestions(root)
	qs = append(qs, decisions...)
	notes = append(notes, decisionNotes...)
	changed, err := gitx.ChangedFiles(root)
	if err != nil {
		// Three of the four domains work from the changed set. Losing them
		// silently would print "nothing to decide" while three collectors
		// were never run — a claim about a question nobody asked.
		notes = append(notes, "changed files NOT read ("+err.Error()+") — the docs, security and lint questions were not collected")
		return qs, notes
	}
	qs = append(qs, findingQuestions(root, "docs", docs.Obligation(root, changed, "", false),
		"is this documentation gap real, or does the change genuinely need no doc?")...)
	qs = append(qs, findingQuestions(root, "security", security.SecretsChangedFiles(root, changed),
		"is this a real credential, or a test value that only looks like one?")...)
	qs = append(qs, findingQuestions(root, "lint", lint.Files(root, changed, false),
		"is this finding worth fixing here, or a false positive to be explained?")...)
	sort.SliceStable(qs, func(i, j int) bool {
		if qs[i].Source != qs[j].Source {
			return qs[i].Source < qs[j].Source
		}
		return qs[i].Origin+qs[i].Text < qs[j].Origin+qs[j].Text
	})
	return qs, notes
}

// collectWith is Collect plus questions gathered elsewhere, each asked once:
// a spec kept both as a file and in Orbit yields the same key twice.
func collectWith(root string, extra []Question) ([]Question, []string) {
	qs, notes := Collect(root)
	if len(extra) == 0 {
		return qs, notes
	}
	seen := map[string]bool{}
	for _, q := range qs {
		seen[q.Key()] = true
	}
	for _, q := range extra {
		if !seen[q.Key()] {
			seen[q.Key()] = true
			qs = append(qs, q)
		}
	}
	sort.SliceStable(qs, func(i, j int) bool {
		if qs[i].Source != qs[j].Source {
			return qs[i].Source < qs[j].Source
		}
		if qs[i].Origin != qs[j].Origin {
			return qs[i].Origin < qs[j].Origin
		}
		return qs[i].Text < qs[j].Text
	})
	return qs, notes
}

// specQuestions reads what each spec still has undecided. It takes the WHOLE
// Open questions section, not the `OPEN:` prefix alone: spec.Check blocks on
// anything left in that section whatever it is called, and a collector that
// only saw the prefix would leave a human unable to answer what the gate is
// refusing on.
func specQuestions(root string) []Question {
	var qs []Question
	for _, path := range spec.Files(root) {
		name := strings.TrimSuffix(filepath.Base(path), ".md")
		for _, line := range spec.OpenQuestions(root, path) {
			qs = append(qs, Question{Source: "spec", Origin: name, Text: line})
		}
	}
	return qs
}

// findingQuestions turns a domain's findings into questions. The finding's
// message is the evidence; the question is the same for every finding of that
// domain, because what a human adds is judgement, not detail.
//
// A security finding's message is deliberately NOT trusted to be free of the
// value it flagged: only the location is carried through. The question is
// whether the flag is real, and answering it does not need the credential.
func findingQuestions(root, source string, findings []gitx.Finding, question string) []Question {
	var qs []Question
	for _, f := range findings {
		if f.File == "" {
			// A finding about the machinery rather than about the code — the
			// docs domain's "acknowledgment path unavailable" note is one —
			// is not a question a human can answer. Raising it would ask for
			// something no action can supply: the clearing route is a line in
			// a commit message this collector never sees.
			continue
		}
		// Relative, always: the key is hashed from the origin, and an
		// absolute path binds every answer to one machine's checkout. A
		// teammate, CI, or the same person after moving the clone would be
		// asked everything again.
		where := filepath.ToSlash(f.File)
		if rel, err := filepath.Rel(root, f.File); err == nil && !strings.HasPrefix(rel, "..") {
			where = filepath.ToSlash(rel)
		}
		if f.Line > 0 {
			where = fmt.Sprintf("%s:%d", where, f.Line)
		}
		text := question
		if source != "security" {
			text = f.Message + " — " + question
		}
		qs = append(qs, Question{Source: source, Origin: where, Text: text})
	}
	return qs
}
