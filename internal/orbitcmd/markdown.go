package orbitcmd

import (
	"strings"

	"procoder/internal/migrate"
)

// orbitText undoes the backslash escapes Orbit adds when it exports a
// stored document back to Markdown, so procoder's controllers read the
// text the author wrote.
//
// Orbit stores Markdown as a document and serialises it conservatively:
// `[S-1]` comes back as `\[S-1\]`, and an HTML comment it does not keep as
// HTML comes back as `\<!-- ... --\>`. The controllers match the literal
// `[S-1]` and `<!--`, and without this every spec in an Orbit project read
// as NOT ready although each one passed before it was pushed.
//
// The result is for reading, not for rendering: an escape at the start of
// a line (`\#`, `\-`) is a literal character to the controllers, but would
// become a heading or a bullet if the text were rendered again. Code is
// left exactly as it is: inside a code span or a fenced block a backslash
// is a literal backslash, and Orbit does not add escapes there. Indented
// code blocks, raw HTML and autolinks are not recognised; Orbit does not
// escape inside them either, and a spec carries its code fenced.
func orbitText(md string) string {
	// A migrated document ends in a plain `procoder-id:` line, which in
	// a spec's last section reads as one more open question.
	if stripped := migrate.StripMarker(md); stripped != strings.TrimRight(md, "\n \t") {
		md = stripped + "\n"
	}
	lines := strings.SplitAfter(md, "\n")
	var fence string // the opening fence while inside a fenced block
	for i, line := range lines {
		if fence != "" {
			if closesFence(line, fence) {
				fence = ""
			}
			continue
		}
		if f := opensFence(line); f != "" {
			fence = f
			continue
		}
		lines[i] = unescapeLine(line)
	}
	return strings.Join(lines, "")
}

// indentOf answers a line's leading spaces and the rest; a fence indented
// four or more is an indented code line, not a fence.
func indentOf(line string) (int, string) {
	rest := strings.TrimLeft(line, " ")
	return len(line) - len(rest), rest
}

// opensFence answers the fence a line opens — three or more backticks or
// tildes, indented under four — or "". A backtick fence's info string may
// not hold a backtick: "```a``` b" is a code span on an ordinary line.
func opensFence(line string) string {
	n, rest := indentOf(line)
	if n >= 4 {
		return ""
	}
	for _, c := range []byte{'`', '~'} {
		run := 0
		for run < len(rest) && rest[run] == c {
			run++
		}
		if run < 3 {
			continue
		}
		if c == '`' && strings.Contains(rest[run:], "`") {
			return ""
		}
		return rest[:run]
	}
	return ""
}

// closesFence reports whether line closes fence: the same character, at
// least as many, indented under four, and nothing after it but spaces.
// "```go" inside a block is a line of code, not the end of the block.
func closesFence(line, fence string) bool {
	n, rest := indentOf(line)
	if n >= 4 {
		return false
	}
	run := 0
	for run < len(rest) && rest[run] == fence[0] {
		run++
	}
	return run >= len(fence) && strings.TrimSpace(rest[run:]) == ""
}

// unescapeLine drops the backslash before ASCII punctuation outside code
// spans. A code span opens with a run of backticks and closes with a run
// of the same length; an unclosed run is ordinary text.
func unescapeLine(line string) string {
	var b strings.Builder
	for i := 0; i < len(line); i++ {
		c := line[i]
		if c == '`' {
			n := 1
			for i+n < len(line) && line[i+n] == '`' {
				n++
			}
			if end := closingRun(line[i+n:], n); end >= 0 {
				b.WriteString(line[i : i+n+end+n])
				i += n + end + n - 1
				continue
			}
			b.WriteString(line[i : i+n])
			i += n - 1
			continue
		}
		if c == '\\' && i+1 < len(line) && isASCIIPunct(line[i+1]) {
			b.WriteByte(line[i+1])
			i++
			continue
		}
		b.WriteByte(c)
	}
	return b.String()
}

// closingRun finds a run of exactly n backticks in s and answers its
// offset, or -1.
func closingRun(s string, n int) int {
	for i := 0; i < len(s); i++ {
		if s[i] != '`' {
			continue
		}
		j := i
		for j < len(s) && s[j] == '`' {
			j++
		}
		if j-i == n {
			return i
		}
		i = j - 1
	}
	return -1
}

func isASCIIPunct(c byte) bool {
	return strings.IndexByte("!\"#$%&'()*+,-./:;<=>?@[\\]^_`{|}~", c) >= 0
}

// docName is the name the spec controller keys a document's answers by.
// A migrated spec's answers were recorded in file mode under its file
// name, which its `procoder-id:` marker still carries (spec/<name>); keyed
// by its Orbit title instead, every question a human had already decided
// read as unanswered again. The marker is read in Orbit's spelling too —
// `my\_spec` is `my_spec`. Anything but a one-segment spec name falls back
// to the title, which is all a document born in Orbit has.
func docName(title, md string) string {
	ref := unescapeLine(migrate.MarkerOf(md))
	if name, ok := strings.CutPrefix(ref, "spec/"); ok && name != "" && !strings.ContainsAny(name, `/\`) {
		return name
	}
	return title
}
