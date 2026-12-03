// Package orbitcmd is Orbit mode: each command procoder offers over the
// backlog, implemented against Kuvryn Orbit through internal/orbit, with
// the same refusals file mode applies (spec orbit-backend). It writes
// nothing to the repository: an Orbit-mode draft is a file the agent keeps
// wherever it likes, and `backlog push` reads it without changing it.
package orbitcmd

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"procoder/internal/adr"
	"procoder/internal/backlog"
	"procoder/internal/textutil"
)

// The draft kinds `backlog push` accepts, as the `Kind:` header names them.
const (
	KindMilestone = "milestone"
	KindEpic      = "epic"
	KindStory     = "story"
	KindBug       = "bug"
	KindTodo      = "todo"
	KindADR       = "adr"
	KindSpec      = "spec"
	KindPlan      = "plan"
)

var kinds = []string{KindMilestone, KindEpic, KindStory, KindBug, KindTodo, KindADR, KindSpec, KindPlan}

// Draft is one parsed draft.
type Draft struct {
	Kind    string
	Title   string
	Headers map[string]string // the "Key: value" lines above the first section
	Text    string
}

// Header is a header's value, "" when absent or a bare "-".
func (d Draft) Header(key string) string {
	if v := d.Headers[key]; v != "-" {
		return v
	}
	return ""
}

// Section is a section's text with template comments removed.
func (d Draft) Section(name string) string {
	return strings.TrimSpace(textutil.StripComments(textutil.Section(d.Text, name)))
}

var (
	headerRe    = regexp.MustCompile(`^([A-Z][A-Za-z-]*):\s*(.*?)\s*$`)
	criterionRe = regexp.MustCompile(`(?m)^\s*- \[[ xX]\]\s+(.+?)\s*$`)
	dateOnlyRe  = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
)

// Template turns a file-mode template into an Orbit-mode draft: the same
// text with a `Kind:` header under the title, which is how push knows what
// the draft is without a directory to say it.
func Template(kind, body string) string {
	title, rest, ok := strings.Cut(body, "\n")
	if !ok {
		return body + "\n\nKind: " + kind + "\n"
	}
	return title + "\n\nKind: " + kind + "\n" + strings.TrimPrefix(rest, "\n")
}

// ParseDraft reads a draft and lists every gap that keeps it from being
// pushed. The checks are file mode's, applied to the same text.
func ParseDraft(text string) (Draft, []string) {
	d := Draft{Headers: map[string]string{}, Text: text}
	var gaps []string
	for _, line := range strings.Split(text, "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "## ") {
			break
		}
		if d.Title == "" && strings.HasPrefix(t, "# ") {
			d.Title = strings.TrimSpace(t[2:])
			continue
		}
		if m := headerRe.FindStringSubmatch(t); m != nil {
			d.Headers[m[1]] = m[2]
		}
	}
	d.Kind = strings.ToLower(d.Headers["Kind"])
	if d.Title == "" {
		gaps = append(gaps, "no `# title` line — a draft needs a title")
	}
	known := false
	for _, k := range kinds {
		known = known || d.Kind == k
	}
	if !known {
		return d, append(gaps, fmt.Sprintf("no Kind: header (or an unknown one, %q) — it is one of %s",
			d.Headers["Kind"], strings.Join(kinds, ", ")))
	}
	switch d.Kind {
	case KindMilestone:
		if d.Section("Goal") == "" {
			gaps = append(gaps, "Goal is empty — a milestone is an outcome, say which")
		}
		target := d.Header("Target")
		if target == "" {
			gaps = append(gaps, "no Target: YYYY-MM-DD — Orbit requires a milestone target date (until Orbit #511)")
		} else if _, err := time.Parse("2006-01-02", target); err != nil || !dateOnlyRe.MatchString(target) {
			gaps = append(gaps, "Target: "+target+" is not a date — write YYYY-MM-DD")
		}
	case KindEpic:
		if d.Section("Description") == "" {
			gaps = append(gaps, "Description is empty — a title is not a description")
		}
	case KindStory, KindBug, KindTodo:
		text := d.Text
		if d.Kind == KindBug && d.Header("Type") == "" {
			text = "Type: bug\n" + text
		}
		gaps = append(gaps, backlog.StoryTextGaps(text)...)
		if len(d.Criteria()) == 0 {
			gaps = append(gaps, "Acceptance criteria carry no `- [ ]` line — a story needs a testable criterion")
		}
		if d.Kind == KindStory && d.Header("Epic") == "" {
			gaps = append(gaps, "a story belongs to an epic — add Epic: <KEY>")
		}
	case KindADR:
		gaps = append(gaps, adr.SectionGaps(d.Text)...)
	}
	return d, gaps
}

// Criteria is the draft's acceptance criteria, one statement per line, in
// order. Checkbox state is ignored: in Orbit a criterion's state is set
// with `backlog criterion`, against its evidence, never by a pushed box.
func (d Draft) Criteria() []string {
	var out []string
	for _, m := range criterionRe.FindAllStringSubmatch(textutil.StripComments(textutil.Section(d.Text, "Acceptance criteria")), -1) {
		if c := strings.TrimSpace(m[1]); c != "..." {
			out = append(out, c)
		}
	}
	return out
}
