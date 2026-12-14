// Package citation recognises model citation markers and emits them as tagged
// inline nodes.
//
// A numeric shortcut such as [1] or [1, 2] is a citation, not a link reference,
// so a stream does not pause waiting for a definition that model output will
// not send. [1](url) and [text][1] keep their CommonMark meanings: a marker
// followed by "(" or "[", or immediately preceded by "]", is left for the link
// rule. Fullwidth markers of the form 【1†source】 and 【4:0†source】 carry the
// index on the event text and the source on the destination. The source must
// fit on one line and contain 1–1024 UTF-8 bytes after trimming Unicode space.
//
// A defined numeric shortcut is still a citation. The capability is opt-in;
// enable it only on text where those markers are citations.
package citation

import (
	"html"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Wenrh2004/mdflow"
	"github.com/Wenrh2004/mdflow/extension"
	"github.com/Wenrh2004/mdflow/parser"
	"github.com/Wenrh2004/mdflow/renderer"
	"github.com/Wenrh2004/mdflow/token"
)

const (
	openMark  = "【"
	closeMark = '】'
	dagger    = "†"

	maxIndexBytes  = 64
	maxIndexCount  = 16
	maxSourceBytes = 1024
)

// Tag is the atomic inline tag on a citation.
//
// Event.Text is the index ("1", "1, 2", "4:0"). Event.Dest is the source
// carried by a fullwidth marker, or empty.
var Tag = token.NewAtomicTag("github.com/Wenrh2004/mdflow/extension/citation.citation")

var scanTag = token.NewTag("github.com/Wenrh2004/mdflow/extension/citation.scan")

// Citation is the citation syntax and its HTML output.
var Citation = extension.Capability{
	Name:   "citation",
	Syntax: Syntax,
	Output: output,
}

// Syntax registers the citation rule ahead of the core link rule.
func Syntax(p *parser.RuleSet) { p.PrependInlineRule(rule{}) }

// IsCitation reports whether e is a citation node.
func IsCitation(e mdflow.Event) bool {
	return e.Node == token.Custom && e.Tag == Tag
}

type rule struct{}

func (rule) Name() string { return "citation" }

func (rule) Triggers() []byte {
	return []byte{'[', openMark[0]}
}

func (rule) Match(s *parser.InlineState) bool {
	src, pos := s.Src(), s.Pos()
	if pos >= len(src) {
		return false
	}
	if src[pos] == '[' {
		return matchBracket(s)
	}
	if strings.HasPrefix(src[pos:], openMark) {
		return matchFullwidth(s)
	}
	return false
}

// Openers before stop share the same closer (or line ending). Cache the
// right-trimmed end too, so an overlong source with trailing whitespace
// cannot make each subsequent opener scan the same suffix again.
type citeMemo struct {
	stop, end int
}

func (m *citeMemo) CloneInlineMemo() parser.InlineMemo {
	clone := *m
	return &clone
}

func memo(s *parser.InlineState) *citeMemo {
	return s.Memo(scanTag, func() parser.InlineMemo { return &citeMemo{} }).(*citeMemo)
}

func matchBracket(s *parser.InlineState) bool {
	src, pos := s.Src(), s.Pos()
	if s.AtImageOpener() || s.IsInLinkLabel() || (pos > 0 && src[pos-1] == ']') {
		return false
	}
	index, n, ok := parseIndexList(src[pos+1:])
	s.AddWork(1 + n)
	if !ok {
		return false
	}
	end := pos + 1 + n
	if end >= len(src) || src[end] != ']' {
		return false
	}
	if end+1 < len(src) && (src[end+1] == '(' || src[end+1] == '[') {
		return false
	}
	s.Emit(token.Inline{Node: token.Custom, Tag: Tag, Text: index})
	s.Advance(end + 1 - pos)
	return true
}

func matchFullwidth(s *parser.InlineState) bool {
	src, pos := s.Src(), s.Pos()
	i := pos + len(openMark)
	index, n := parseCompound(src[i:])
	if n == 0 || !strings.HasPrefix(src[i+n:], dagger) {
		s.AddWork(i + n - pos)
		return false
	}
	sourceAt := i + n + len(dagger)
	s.AddWork(sourceAt - pos)
	m := memo(s)
	if sourceAt > m.stop {
		m.stop, m.end = closer(src, sourceAt)
		s.AddWork(m.stop - sourceAt)
	}
	if sourceAt >= m.end {
		return false
	}
	// Leading whitespace ends no later than the next opener.
	source := strings.TrimLeftFunc(src[sourceAt:m.end], unicode.IsSpace)
	s.AddWork(m.end - sourceAt - len(source))
	if len(source) > maxSourceBytes {
		return false
	}
	s.Emit(token.Inline{Node: token.Custom, Tag: Tag, Text: index, Dest: source})
	s.Advance(m.stop + utf8.RuneLen(closeMark) - pos)
	return true
}

// closer returns the index of 】 and the end of the last non-space rune.
// A missing closer or whitespace-only source has end zero.
func closer(src string, from int) (stop, end int) {
	for i := from; i < len(src); {
		r, size := utf8.DecodeRuneInString(src[i:])
		switch r {
		case '\n', '\r':
			return i, 0
		case closeMark:
			return i, end
		}
		i += size
		if !unicode.IsSpace(r) {
			end = i
		}
	}
	return len(src), 0
}

func parseIndexList(src string) (index string, n int, ok bool) {
	var b strings.Builder
	i := 0
	count := 0
	for {
		if count == maxIndexCount || b.Len() > maxIndexBytes {
			return "", i, false
		}
		j := skipSpace(src, i)
		num, m := parseNumber(src[j:])
		if m == 0 {
			return "", j, false
		}
		if count > 0 {
			b.WriteString(", ")
		}
		b.WriteString(num)
		count++
		i = j + m
		k := skipSpace(src, i)
		if k < len(src) && src[k] == ',' {
			i = k + 1
			if i > maxIndexBytes {
				return "", i, false
			}
			continue
		}
		if b.Len() > maxIndexBytes {
			return "", k, false
		}
		return b.String(), k, true
	}
}

func parseCompound(src string) (string, int) {
	num, n := parseNumber(src)
	if n == 0 {
		return "", 0
	}
	if n < len(src) && src[n] == ':' {
		num2, m := parseNumber(src[n+1:])
		if m > 0 {
			return num + ":" + num2, n + 1 + m
		}
	}
	return num, n
}

func parseNumber(src string) (string, int) {
	var b strings.Builder
	i := 0
	for i < len(src) && b.Len() < 32 {
		if src[i] >= '0' && src[i] <= '9' {
			b.WriteByte(src[i])
			i++
			continue
		}
		if i+3 <= len(src) && src[i] == 0xEF && src[i+1] == 0xBC && src[i+2] >= 0x90 && src[i+2] <= 0x99 {
			b.WriteByte('0' + (src[i+2] - 0x90))
			i += 3
			continue
		}
		break
	}
	if b.Len() == 0 {
		return "", 0
	}
	return b.String(), i
}

func skipSpace(src string, i int) int {
	n := 0
	for i < len(src) && n < 16 && (src[i] == ' ' || src[i] == '\t') {
		i++
		n++
	}
	return i
}

func output(r renderer.Renderer) {
	renderer.RegisterCustom(r, Tag, func(w renderer.Writer, t token.Inline) {
		w.WriteString(`<sup class="citation" data-index="`)
		w.WriteString(html.EscapeString(t.Text))
		w.WriteByte('"')
		if t.Dest != "" {
			w.WriteString(` data-source="`)
			w.WriteString(html.EscapeString(t.Dest))
			w.WriteByte('"')
		}
		w.WriteByte('>')
		w.WriteString(html.EscapeString(t.Text))
		w.WriteString("</sup>")
	})
}
