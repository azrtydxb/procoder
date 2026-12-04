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
// HTML comes back as `\<!-- ... --\>`. In CommonMark a backslash before
// ASCII punctuation means that character and nothing else, so removing it
// changes no meaning — but the controllers match the literal `[S-1]` and
// `<!--`, and without this every spec in an Orbit project read as NOT
// ready although each one passed before it was pushed.
//
// Code is left exactly as it is: inside a code span or a fenced block a
// backslash is a literal backslash, and Orbit does not add escapes there.
func orbitText(md string) string {
	// A migrated document ends in a plain `procoder-id:` line, which in
	// a spec's last section reads as one more open question.
	if migrate.MarkerOf(md) != "" {
		md = migrate.StripMarker(md) + "\n"
	}
	if !strings.Contains(md, `\`) {
		return md
	}
	lines := strings.SplitAfter(md, "\n")
	fence := "" // the opening fence while inside a fenced block
	for i, line := range lines {
		trimmed := strings.TrimLeft(line, " ")
		if fence != "" {
			if strings.HasPrefix(strings.TrimSpace(trimmed), fence) {
				fence = ""
			}
			continue
		}
		if f := fenceOf(trimmed); f != "" && len(line)-len(trimmed) < 4 {
			fence = f
			continue
		}
		lines[i] = unescapeLine(line)
	}
	return strings.Join(lines, "")
}

// fenceOf answers the fence a line opens — a run of three or more
// backticks or tildes — or "".
func fenceOf(line string) string {
	for _, c := range []byte{'`', '~'} {
		n := 0
		for n < len(line) && line[n] == c {
			n++
		}
		if n >= 3 {
			return strings.Repeat(string(c), n)
		}
	}
	return ""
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
			run := line[i : i+n]
			if end := closingRun(line[i+n:], n); end >= 0 {
				b.WriteString(line[i : i+n+end+n])
				i += n + end + n - 1
				continue
			}
			b.WriteString(run)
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
// A migrated document's answers were recorded in file mode under its file
// name, which its `procoder-id:` marker still carries (spec/<name>); keyed
// by its Orbit title instead, every question a human had already decided
// read as unanswered again. A document born in Orbit has only its title.
func docName(title, md string) string {
	if ref := migrate.MarkerOf(md); ref != "" {
		if _, name, ok := strings.Cut(ref, "/"); ok && name != "" {
			return name
		}
	}
	return title
}
