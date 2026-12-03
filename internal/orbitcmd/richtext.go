package orbitcmd

import (
	"strings"

	"github.com/azrtydxb/kuvryn-orbit-go/orbitclient"
)

// docSchema is the rich-text document version Orbit reads and writes.
const docSchema = "orbit.doc/1"

// plainDoc is an orbit.doc/1 document of one paragraph per line of text —
// the shape a criterion statement, which has no Markdown form, is sent in.
func plainDoc(text string) *orbitclient.RichTextDoc {
	doc := &orbitclient.RichTextDoc{Schema: docSchema}
	for _, line := range strings.Split(strings.TrimSpace(text), "\n") {
		line := strings.TrimSpace(line)
		if line == "" {
			continue
		}
		doc.Content = append(doc.Content, orbitclient.RichTextNode{Type: "paragraph",
			Content: []orbitclient.RichTextNode{{Type: "text", Text: &line}}})
	}
	return doc
}

// plainText is a rich-text document read back as text: its text nodes in
// order, one line per block. Formatting is dropped; the words are what the
// controllers judge.
func plainText(doc *orbitclient.RichTextDoc) string {
	if doc == nil {
		return ""
	}
	var lines []string
	for _, n := range doc.Content {
		lines = append(lines, nodeText(n))
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

func nodeText(n orbitclient.RichTextNode) string {
	if n.Text != nil {
		return *n.Text
	}
	var b strings.Builder
	for _, c := range n.Content {
		b.WriteString(nodeText(c))
	}
	return b.String()
}

func ptr[T any](v T) *T { return &v }
