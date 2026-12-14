package mdflow

import (
	"strings"

	"github.com/Wenrh2004/mdflow/token"
)

// TOC folds headings into a nested list of fragment links. It preserves each
// supplied [Heading.ID], even in a filtered or reordered outline. Only missing
// fragments are generated, avoiding all supplied ids. An empty slice folds to
// an empty string.
//
// Levels that the outline skips still produce valid HTML: the missing level
// is an item with no link, wrapping the deeper list. Heading text is escaped
// with CommonMark's four escapes (&, <, >, ").
func TOC(headings []Heading) string {
	if len(headings) == 0 {
		return ""
	}
	var b strings.Builder
	var ids Slugger
	depth := 0
	for _, h := range headings {
		lvl := h.Level
		if lvl < 1 {
			lvl = 1
		} else if lvl > 6 {
			lvl = 6
		}
		id := h.ID
		if id == "" {
			// The common case (all ids supplied by Headings) needs no map.
			if ids.seen == nil {
				ids.seen = make(map[string]int, len(headings))
				for _, entry := range headings {
					if entry.ID != "" {
						ids.seen[entry.ID] = 0
					}
				}
			}
			id = ids.ID(h.Text)
		}
		switch {
		case depth == 0 || lvl > depth:
			for depth < lvl {
				// A link that stays open nests the next list on the following
				// line. A placeholder item already ended with a newline.
				if depth > 0 && !strings.HasSuffix(b.String(), "\n") {
					b.WriteByte('\n')
				}
				b.WriteString("<ul>\n")
				depth++
				if depth < lvl {
					b.WriteString("<li>\n")
				}
			}
		case lvl < depth:
			for depth > lvl {
				b.WriteString("</li>\n</ul>\n")
				depth--
			}
			b.WriteString("</li>\n")
		default:
			b.WriteString("</li>\n")
		}
		b.WriteString(`<li><a href="#`)
		writeTOCEscaped(&b, id)
		b.WriteString(`">`)
		writeTOCEscaped(&b, h.Text)
		b.WriteString("</a>")
	}
	for depth > 0 {
		b.WriteString("</li>\n</ul>\n")
		depth--
	}
	return b.String()
}

// headingInlineText is the heading string [Slugify] sees at render time: the
// same characters [collectHeadings] gathers (literal text, code spans, and
// breaks as newlines). Extension inlines that keep their label only on the
// custom token are absent from both, so the anchor and [Heading.Text] agree.
func headingInlineText(inlines []token.Inline) string {
	var b strings.Builder
	for _, t := range inlines {
		switch t.Node {
		case token.Text, token.CodeSpan:
			b.WriteString(t.Text)
		case token.SoftBreak, token.HardBreak:
			b.WriteByte('\n')
		}
	}
	return b.String()
}

func writeTOCEscaped(b *strings.Builder, s string) {
	start := 0
	for i := 0; i < len(s); i++ {
		var escaped string
		switch s[i] {
		case '&':
			escaped = "&amp;"
		case '<':
			escaped = "&lt;"
		case '>':
			escaped = "&gt;"
		case '"':
			escaped = "&quot;"
		default:
			continue
		}
		if start < i {
			b.WriteString(s[start:i])
		}
		b.WriteString(escaped)
		start = i + 1
	}
	if start < len(s) {
		b.WriteString(s[start:])
	}
}
