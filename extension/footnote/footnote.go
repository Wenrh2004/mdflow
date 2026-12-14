// Package footnote implements GitHub Markdown footnotes. The all profile
// includes this capability alongside the official GFM extensions.
package footnote

import (
	"html"
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/Wenrh2004/mdflow/extension"
	"github.com/Wenrh2004/mdflow/parser"
	"github.com/Wenrh2004/mdflow/renderer"
	"github.com/Wenrh2004/mdflow/token"
)

const kind = "github.com/Wenrh2004/mdflow/extension/footnote"

var (
	definitionTag = token.NewTag(kind + ".definition")
	referenceTag  = token.NewAtomicTag(kind + ".reference")
	sectionTag    = token.NewTag(kind + ".section")
	itemTag       = token.NewTag(kind + ".item")
	backrefsTag   = token.NewTag(kind + ".backrefs")
	usageTag      = token.NewTag(kind + ".usage")
)

// Footnote is GitHub footnote syntax and its HTML output.
var Footnote = extension.Capability{Name: "footnote", Syntax: Syntax, Output: output}

// Syntax registers footnote references, definitions, and the document closer.
func Syntax(p *parser.RuleSet) {
	p.PrependInlineRule(referenceRule{})
	p.PrependLeafRule(definitionRule{})
	p.AddContinuation(continueDefinition)
	parser.AddFinalise(p, definitionTag, finishDefinition)
	p.AddDocumentCloser(closeDocument)
}

// GitHub documents the marker and multiline syntax. For unspecified labels
// and image-like calls, accept a single non-whitespace label and leave images
// to the image rule. Match labels with CommonMark's reference case folding.
// https://docs.github.com/en/get-started/writing-on-github/getting-started-with-writing-and-formatting-on-github/basic-writing-and-formatting-syntax#footnotes
// https://github.blog/changelog/2021-09-30-footnotes-now-supported-in-markdown-fields/
func scanLabel(src string) (label string, end int) {
	if !strings.HasPrefix(src, "[^") {
		return "", 0
	}
	for i, r := range src[2:] {
		switch {
		case r == ']':
			return src[2 : i+2], i + 3
		case unicode.IsSpace(r):
			return "", i + 2
		}
	}
	return "", len(src)
}

type referenceRule struct{}

func (referenceRule) Name() string     { return "footnote_reference" }
func (referenceRule) Triggers() []byte { return []byte{'['} }

// A failed scan through a run of label characters also rules out every
// nested opener in that run. Remember its end so such input is scanned once.
type failedScan struct{ end int }

func (f *failedScan) CloneInlineMemo() parser.InlineMemo {
	copy := *f
	return &copy
}

func (referenceRule) Match(s *parser.InlineState) bool {
	pos := s.Pos()
	src := s.Src()[pos:]
	if !strings.HasPrefix(src, "[^") || s.AtImageOpener() || s.IsInLinkLabel() {
		return false
	}
	if failed, _ := s.Memo(referenceTag, nil).(*failedScan); failed != nil && pos < failed.end {
		return false
	}
	label, end := scanLabel(src)
	s.AddWork(end)
	if label == "" {
		if end > 3 {
			s.Memo(referenceTag, func() parser.InlineMemo { return &failedScan{} }).(*failedScan).end = pos + end
		}
		return false
	}

	key := parser.NormalizeReferenceLabel(label)
	defs := s.Definitions()
	if _, ok := defs.Lookup(kind, key); ok {
		usage := s.DocumentMemo(usageTag, newUsage).(*usage)
		if !usage.frozen {
			note := usage.record(key, label)
			id := note.refs[0]
			s.Emit(token.Inline{Node: token.Custom, Tag: referenceTag,
				Text: strconv.Itoa(note.number), Dest: id, Title: strings.TrimPrefix(note.refs[len(note.refs)-1], id)})
			s.Advance(end)
			return true
		}
	} else if !defs.Sealed() {
		s.Suspend(kind, key)
		return true
	}
	s.AddText(src[:end])
	s.Advance(end)
	return true
}

type definitionRule struct{}

func (definitionRule) Name() string       { return "footnote_definition" }
func (definitionRule) StartBytes() []byte { return footnoteStartBytes }

var footnoteStartBytes = []byte{'['}

func definitionStart(line parser.Line) (label, body string) {
	src, indent := stripIndent(line)
	if indent == 4 {
		return "", ""
	}
	label, end := scanLabel(src)
	if label == "" || end == len(src) || src[end] != ':' {
		return "", ""
	}
	return label, strings.TrimPrefix(src[end+1:], " ")
}

func (definitionRule) InterruptsParagraph(line parser.Line) bool {
	label, _ := definitionStart(line)
	return label != ""
}

func (definitionRule) Open(s *parser.BlockState, line parser.Line) bool {
	label, body := definitionStart(line)
	if label == "" {
		return false
	}
	parser.StartAccumulator(s, definitionTag, strings.Clone(parser.NormalizeReferenceLabel(label)))
	s.AppendLine(body)
	return true
}

func continueDefinition(s *parser.BlockState, line parser.Line) bool {
	if s.AccumulatorTag() != definitionTag {
		return false
	}
	body, indent := stripIndent(line)
	switch {
	case indent == 4:
		s.AppendLine(body)
	case body == "":
		s.AppendLine("")
	case strings.Trim(s.LastAccumulatorLine(definitionTag), " \t") != "" && !s.StartsBlock(line):
		s.AppendLine(line.Text)
	default:
		s.CloseLeaf()
		return false
	}
	return true
}

// stripIndent consumes up to four visual columns, preserving the unused
// part of a tab when the line starts inside a list or quote prefix.
func stripIndent(line parser.Line) (rest string, indent int) {
	for i := 0; i < len(line.Text); i++ {
		switch line.Text[i] {
		case ' ':
			indent++
		case '\t':
			indent += 4 - (line.Column+indent)%4
		default:
			return line.Text[i:], indent
		}
		if indent >= 4 {
			return "   "[:indent-4] + line.Text[i+1:], 4
		}
	}
	return "", indent
}

func finishDefinition(s *parser.BlockState, lines []string, key string) {
	for len(lines) > 0 && strings.Trim(lines[len(lines)-1], " \t") == "" {
		lines = lines[:len(lines)-1]
	}
	s.Define(kind, key, strings.Clone(strings.Join(lines, "\n")))
}

type call struct {
	refs   []string
	number int
}

type usage struct {
	order  []string
	calls  map[string]call
	ids    map[string]int // claimed reference IDs and their next disambiguating suffix
	frozen bool
}

func newUsage() parser.DocumentMemo {
	return &usage{calls: make(map[string]call), ids: make(map[string]int)}
}

func (u *usage) CloneDocumentMemo() parser.DocumentMemo {
	calls := maps.Clone(u.calls)
	for key, note := range calls {
		note.refs = slices.Clone(note.refs)
		calls[key] = note
	}
	return &usage{order: slices.Clone(u.order), calls: calls, ids: maps.Clone(u.ids), frozen: u.frozen}
}

func (u *usage) record(key, label string) call {
	note, ok := u.calls[key]
	var preferred string
	if ok {
		preferred = note.refs[0] + referenceSuffix(len(note.refs)+1)
	} else {
		u.order = append(u.order, strings.Clone(key))
		note.number = len(u.order)
		preferred = labelID(label)
	}
	note.refs = append(note.refs, u.claimID(preferred))
	u.calls[key] = note
	return note
}

// First calls and repeats share an ID namespace. Keep the first claim and
// append a numeric suffix to later collisions, including URI-escaped aliases.
func (u *usage) claimID(preferred string) string {
	if next := u.ids[preferred]; next != 0 {
		for ; ; next++ {
			id := preferred + referenceSuffix(next)
			if u.ids[id] == 0 {
				u.ids[preferred] = next + 1
				u.ids[id] = 2
				return id
			}
		}
	}
	u.ids[preferred] = 2
	return preferred
}

func closeDocument(s *parser.BlockState) {
	u, _ := s.Memo(usageTag, nil).(*usage)
	if u == nil || len(u.order) == 0 {
		return
	}
	// Treat calls in definitions as literals during the section pass. GitHub
	// does not document nesting, and freezing counts preserves every backlink
	// to the main document. See micromark's separate definition buffers.
	u.frozen = true
	order := slices.Clone(u.order)
	s.Emit(token.BlockEvent{Type: token.OpenBlock, Container: token.CustomContainer, Tag: sectionTag})
	for _, key := range order {
		note := u.calls[key]
		body, _ := s.Lookup(kind, key)
		s.Emit(token.BlockEvent{Type: token.OpenBlock, Container: token.CustomContainer, Tag: itemTag,
			Leaf: token.Leaf{Info: note.refs[0]}})
		events := s.ParseFragment(body.(string))
		last := token.Leaf{}
		if n := len(events); n > 0 && events[n-1].Type == token.LeafBlock && events[n-1].Leaf.Node == token.Paragraph {
			last = events[n-1].Leaf
			events = events[:n-1]
		}
		for _, event := range events {
			s.Emit(event)
		}
		// labelID escapes spaces, so Info can carry the exact backlink targets.
		last.Node, last.Tag, last.Info = token.CustomLeaf, backrefsTag, strings.Join(note.refs, " ")
		s.EmitLeaf(last)
		s.Emit(token.BlockEvent{Type: token.CloseBlock, Container: token.CustomContainer, Tag: itemTag})
	}
	s.Emit(token.BlockEvent{Type: token.CloseBlock, Container: token.CustomContainer, Tag: sectionTag})
}

// Use the first source spelling for each label, with micromark's URI escaping.
// https://github.com/micromark/micromark-extension-gfm-footnote
func labelID(label string) string {
	const hex = "0123456789ABCDEF"
	var id strings.Builder
	for i := 0; i < len(label); i++ {
		c := label[i]
		switch {
		case idAlphanumeric(c) || strings.ContainsRune("!#$&'()*+,-./:;=?@_~", rune(c)):
			id.WriteByte(c)
		case c == '%' && i+2 < len(label) && idAlphanumeric(label[i+1]) && idAlphanumeric(label[i+2]):
			id.WriteByte(c)
		default:
			id.WriteByte('%')
			id.WriteByte(hex[c>>4])
			id.WriteByte(hex[c&15])
		}
	}
	return id.String()
}

func idAlphanumeric(c byte) bool {
	return '0' <= c && c <= '9' || 'A' <= c && c <= 'Z' || 'a' <= c && c <= 'z'
}

func referenceSuffix(count int) string {
	if count == 1 {
		return ""
	}
	return "-" + strconv.Itoa(count)
}

// A later reference may claim an id after the heading has already streamed.
// Reserve the base as well: the second "User Content Fn" would get "-1".
func headingSlug(base string) string {
	if base == "footnote-label" || base == "user-content-fn" || base == "user-content-fnref" ||
		strings.HasPrefix(base, "user-content-fn-") || strings.HasPrefix(base, "user-content-fnref-") {
		return "heading-" + base
	}
	return base
}

func output(r renderer.Renderer) {
	if h, ok := r.(renderer.HeadingSlugPolicy); ok {
		h.AddHeadingSlugFilter(headingSlug)
	}
	renderer.RegisterCustom(r, referenceTag, renderReference)
	extension.Container(r, sectionTag,
		"<section data-footnotes=\"\" class=\"footnotes\"><h2 id=\"footnote-label\" class=\"sr-only\">Footnotes</h2>\n<ol>\n",
		"</ol>\n</section>\n")
	renderer.RegisterCustomContainer(r, itemTag, renderItem)
	renderer.RegisterCustomLeaf(r, backrefsTag, renderBackrefs)
}

func renderReference(w renderer.Writer, t token.Inline) {
	id := html.EscapeString(t.Dest)
	w.WriteString(`<sup><a href="#user-content-fn-`)
	w.WriteString(id)
	w.WriteString(`" id="user-content-fnref-`)
	w.WriteString(id)
	w.WriteString(t.Title)
	w.WriteString(`" data-footnote-ref="" aria-describedby="footnote-label">`)
	w.WriteString(t.Text)
	w.WriteString(`</a></sup>`)
}

func renderItem(w renderer.Writer, ev token.BlockEvent) {
	if ev.Type == token.OpenBlock {
		w.WriteString(`<li id="user-content-fn-`)
		w.WriteString(html.EscapeString(ev.Leaf.Info))
		w.WriteString("\">\n")
	} else {
		w.WriteString("</li>\n")
	}
}

func renderBackrefs(w renderer.Writer, leaf token.Leaf, inlines []token.Inline, r renderer.Renderer) {
	w.WriteString("<p>")
	if len(inlines) > 0 {
		r.RenderInlines(w, inlines)
		w.WriteByte(' ')
	}
	i := 0
	for id := range strings.SplitSeq(leaf.Info, " ") {
		i++
		if i > 1 {
			w.WriteByte(' ')
		}
		w.WriteString(`<a href="#user-content-fnref-`)
		w.WriteString(html.EscapeString(id))
		w.WriteString(`" data-footnote-backref="" class="data-footnote-backref" aria-label="Back to content">↩`)
		if i > 1 {
			w.WriteString("<sup>")
			w.WriteString(strconv.Itoa(i))
			w.WriteString("</sup>")
		}
		w.WriteString("</a>")
	}
	w.WriteString("</p>\n")
}
