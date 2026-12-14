package mdflow

import (
	"bytes"
	"context"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/Wenrh2004/mdflow/internal/drive"
	"github.com/Wenrh2004/mdflow/token"
)

// Markdown serialises src back to Markdown. The text is a normalised form of
// the document the parser produced, after middleware, so it can repair model
// output or be written out again once a chain has rewritten events.
//
// For a parser with no middleware, p.HTML(p.Markdown(src)) equals p.HTML(src)
// on CommonMark input. HTML on that same parser parses the result and runs
// the middleware again; compare against a parser that does not repeat the chain.
func (p *Parser) Markdown(src string) string {
	if strings.Contains(src, "]:") {
		return p.markdownWithDefinitions(context.Background(), src)
	}
	return renderMarkdown(buildTree(p.Events(src)), nil)
}

func (p *Parser) markdownWithDefinitions(ctx context.Context, src string) string {
	defs := make(map[int]drive.ListDefinition)
	return renderMarkdown(buildTree(p.eventsContext(ctx, src, defs)), defs)
}

// A sole paragraph immediately follows its item's opening event. Remember
// one matching link before middleware can rewrite the target. The rendered
// link always supplies the final destination and title.
func bindListDefinition(defs map[int]drive.ListDefinition, seq int, inlines []token.Inline) {
	d, ok := defs[seq-1]
	if !ok || d.Label == "" {
		return
	}
	// Dropping an image must not shift the link counter, or vice versa.
	var counts [token.Image + 1]int
	for _, t := range inlines {
		if t.Close || (t.Node != token.Link && t.Node != token.Image) {
			continue
		}
		counts[t.Node]++
		if t.Dest == d.Dest && t.Title == d.Title {
			d.Kind, d.Ordinal = t.Node, counts[t.Node]
			defs[seq-1] = d
			return
		}
	}
}

func renderMarkdown(root *mdNode, defs map[int]drive.ListDefinition) string {
	w := &cmWriter{beginLine: true, beginContent: true, definitions: defs}
	for _, c := range root.children {
		w.render(c)
	}
	w.finish()
	return string(w.buf)
}

type escapeMode uint8

const (
	escapeLiteral escapeMode = iota
	escapeNormal
	escapeURL
	escapeTitle
)

// cmWriter is a direct port of cmark's commonmark renderer (width 0): pending
// breaks, block prefixes, and the begin-of-line escape rules.
type cmWriter struct {
	buf              []byte
	prefix           []byte
	widths           []int
	needCR           int
	beginLine        bool
	beginContent     bool
	inTight          bool
	noBreaks         bool
	setext           int
	definitions      map[int]drive.ListDefinition
	activeDefinition drive.ListDefinition
	definitionLink   *mdNode
}

func (w *cmWriter) render(n *mdNode) {
	if w.enter(n) {
		for _, c := range n.children {
			w.render(c)
		}
	}
	w.leave(n)
}

func (n *mdNode) tightContext() bool {
	item := n.parent
	if item == nil || item.ev.Node != token.ListItem {
		return false
	}
	list := item.parent
	return list != nil && list.ev.Node == token.List && list.ev.Tight
}

func (n *mdNode) followedBy(kind token.Node) bool {
	return n.parent != nil && n.index+1 < len(n.parent.children) && n.parent.children[n.index+1].ev.Node == kind
}

func (w *cmWriter) enter(n *mdNode) bool {
	switch n.ev.Type {
	case TextEvent:
		// A run of * or _ that the parser left as literal text beside an
		// emphasis marker has to join that marker. Escaping it would split
		// the delimiter run and parse as different emphasis.
		if n.rawDelimiterRun() {
			w.lit(n.ev.Text)
		} else {
			w.out(n.ev.Text, escapeNormal)
		}
		return false
	case CodeEvent:
		w.writeCodeSpan(n.ev.Text)
		return false
	}
	switch n.ev.Node {
	case token.Heading:
		return w.enterHeading(n)
	case token.CodeBlock:
		w.writeCode(n)
		return false
	case token.ThematicBreak:
		if !n.firstChild() {
			w.blankline()
		}
		// Underscores cannot merge with a list marker or form a setext heading.
		w.lit("___")
		w.blankline()
		return false
	case token.Blockquote:
		w.lit("> ")
		w.pushPrefix("> ")
		w.beginContent = true
		// A tight list suppresses blanks between its own children only.
		// Paragraphs inside a quoted child still need their separator.
		w.inTight = false
		return true
	case token.List:
		return true
	case token.ListItem:
		w.enterItem(n)
		return true
	case token.Paragraph:
		return true
	case token.SoftBreak:
		if w.noBreaks {
			w.lit(" ")
		} else {
			w.cr()
		}
		return false
	case token.HardBreak:
		if w.noBreaks {
			w.lit(" ")
		} else {
			w.lit("\\")
			w.cr()
		}
		return false
	case token.Emph:
		w.lit(emphMarker(n))
		return true
	case token.Strong:
		w.lit("**")
		return true
	case token.Link, token.Image:
		if d := &w.activeDefinition; d.Kind == n.ev.Node && d.Ordinal > 0 {
			d.Ordinal--
			if d.Ordinal == 0 {
				w.definitionLink = n
			}
		}
		// A matching label alone cannot guarantee valid autolink syntax.
		if n.ev.Node == token.Image {
			w.lit("!")
		}
		w.lit("[")
		return true
	case token.Custom:
		if n.ev.Tag == extStrikeTag {
			w.lit("~~")
			return true
		}
		if n.ev.IsAtomic() {
			w.lit(n.ev.Text)
			return false
		}
		return true
	case token.CustomLeaf:
		if n.ev.Tag == rawBlockTag || n.ev.Literal {
			if !n.firstChild() {
				w.blankline()
			}
			w.writeLiteralBody(literalBody(n))
			w.blankline()
			return false
		}
		return true
	case token.CustomContainer:
		if n.ev.Tag == extTableTag {
			w.writeTable(n)
			return false
		}
		return true
	default:
		return len(n.children) > 0
	}
}

func (w *cmWriter) leave(n *mdNode) {
	switch n.ev.Type {
	case TextEvent, CodeEvent:
		return
	}
	switch n.ev.Node {
	case token.Heading:
		w.leaveHeading()
	case token.Paragraph:
		w.blankline()
	case token.Blockquote:
		tight := n.tightContext()
		// A following paragraph could lazily continue the quoted one.
		// Keep the blank inside the quote to preserve list tightness.
		if tight && n.followedBy(token.Paragraph) {
			w.blankline()
			w.flushBreaks()
		}
		w.popPrefix(2)
		w.blankline()
		// Adjacent quotes need their separator outside the first quote.
		if tight && n.followedBy(token.Blockquote) {
			w.flushBreaks()
		}
		w.inTight = tight
	case token.List:
		w.inTight = n.tightContext()
		if !w.inTight {
			w.blankline()
		}
	case token.ListItem:
		w.leaveItem(n)
	case token.Emph:
		w.lit(emphMarker(n))
	case token.Strong:
		w.lit("**")
	case token.Link, token.Image:
		w.finishLink(n)
	case token.Custom:
		if n.ev.Tag == extStrikeTag {
			w.lit("~~")
		}
	}
}

func (w *cmWriter) enterHeading(n *mdNode) bool {
	if n.ev.Level <= 2 && nodeHasBreak(n) {
		w.setext = n.ev.Level
		if w.setext < 1 {
			w.setext = 1
		}
		return true
	}
	level := n.ev.Level
	if level < 1 {
		level = 1
	}
	if level > 6 {
		level = 6
	}
	w.lit(strings.Repeat("#", level))
	w.lit(" ")
	w.beginContent = true
	w.noBreaks = true
	return true
}

func (w *cmWriter) leaveHeading() {
	if w.setext != 0 {
		w.cr()
		if w.setext == 1 {
			w.lit("===")
		} else {
			w.lit("---")
		}
		w.setext = 0
	}
	w.noBreaks = false
	w.blankline()
}

func nodeHasBreak(n *mdNode) bool {
	if n.ev.Node == token.SoftBreak || n.ev.Node == token.HardBreak {
		return true
	}
	for _, c := range n.children {
		if nodeHasBreak(c) {
			return true
		}
	}
	return false
}

func (w *cmWriter) enterItem(n *mdNode) {
	marker, width := "- ", 2
	if n.parent != nil && n.parent.ev.Ordered {
		marker, width = orderedMarker(n.parent.ev.Start+n.index, orderedDelim(n.parent))
	} else if n.parent != nil {
		marker, width = bulletMarker(n.parent), 2
	}
	// Flush the previous boundary in its own context, then let this
	// item's list govern its children and separator, even for empty items.
	w.lit(marker)
	w.inTight = n.parent != nil && n.parent.ev.Tight
	w.beginContent = true
	if len(n.children) == 0 {
		// The marker alone is an empty item. A blank line after it would
		// separate the surrounding items and turn a tight list loose.
		return
	}
	w.pushPrefix(strings.Repeat(" ", width))
	w.widths = append(w.widths, width)
	// A single loose item with just one visible paragraph needs a second
	// block to keep its paragraph wrappers. Only restore a definition that
	// belonged to this item, and only if the layout still needs it.
	if n.soleChild() && !n.parent.ev.Tight && len(n.children) == 1 && n.children[0].ev.Node == token.Paragraph {
		if def, ok := w.definitions[n.ev.Seq]; ok {
			delete(w.definitions, n.ev.Seq)
			w.activeDefinition = def
		}
	}
}

// A removed reference may not bring its destination back into the output.
// A definition originally unreferenced can itself be the layout boundary.
func (w *cmWriter) writeListDefinition(d drive.ListDefinition, link *mdNode) {
	if d.Ordinal != 0 {
		return
	}
	w.blankline()
	if link == nil || (link.ev.Dest == d.Dest && link.ev.Title == d.Title) {
		w.lit(d.Source)
		return
	}
	w.lit("[")
	w.lit(d.Label)
	w.lit("]: <")
	w.out(link.ev.Dest, escapeURL)
	w.lit(">")
	w.writeLinkTitle(link.ev.Title)
}

func (w *cmWriter) leaveItem(n *mdNode) {
	if w.activeDefinition.Source != "" {
		w.writeListDefinition(w.activeDefinition, w.definitionLink)
		w.activeDefinition = drive.ListDefinition{}
		w.definitionLink = nil
	}
	if len(n.children) > 0 && len(w.widths) > 0 {
		w.popPrefix(w.widths[len(w.widths)-1])
		w.widths = w.widths[:len(w.widths)-1]
	}
	// A loose list is loose because a blank line separates its items or its
	// blocks. An empty item has no paragraph to emit that blank line, so the
	// item boundary has to.
	if n.parent != nil && n.parent.ev.Node == token.List && !n.parent.ev.Tight {
		w.blankline()
		return
	}
	w.cr()
}

func orderedMarker(n int, delim string) (string, int) {
	// CommonMark allows at most nine digits. Only the first marker
	// determines the start number of a list.
	if n > 999999999 {
		n = 1
	}
	s := strconv.Itoa(n) + delim
	if n < 10 {
		s += "  "
	} else {
		s += " "
	}
	return s, len(s)
}

// bulletMarker and orderedDelim pick a marker the previous sibling list did
// not use. CommonMark keeps two lists apart when their markers differ, and
// joins them when a blank line is the only thing between matching markers.
func bulletMarker(list *mdNode) string {
	markers := []string{"- ", "+ ", "* "}
	return markers[list.listRun%len(markers)]
}

func orderedDelim(list *mdNode) string {
	if list.listRun%2 == 1 {
		return ")"
	}
	return "."
}

func (w *cmWriter) writeCode(n *mdNode) {
	if !n.firstChild() {
		w.blankline()
	}
	info := n.ev.Info
	fence := byte('`')
	if strings.ContainsRune(info, '`') {
		fence = '~'
	}
	body := literalBody(n)
	ntick := longestRun(body, fence) + 1
	if ntick < 3 {
		ntick = 3
	}
	bar := strings.Repeat(string(fence), ntick)
	w.lit(bar)
	w.lit(" ")
	// The parser has already decoded escapes and entities. Protect
	// them (and encoded line endings) from a second round of decoding.
	w.out(info, escapeTitle)
	w.cr()
	w.writeLiteralBody(body)
	// The end of a blockquote can close a fence implicitly. Between two
	// quotes in a tight item the blank must close both at once, otherwise
	// the parser counts it as a blank between list blocks.
	if q := n.parent; q.ev.Node == token.Blockquote && n.index+1 == len(q.children) &&
		q.tightContext() && q.followedBy(token.Blockquote) {
		return
	}
	w.cr()
	w.lit(bar)
	w.blankline()
}

// Blank lines continue a list without consuming its indentation. In
// literal content the spaces on such a line belong to the body itself.
func (w *cmWriter) writeLiteralBody(s string) {
	w.flushBreaks()
	for line := range strings.Lines(s) {
		if w.beginLine {
			prefix := w.prefix
			if len(prefix) != 0 && strings.Trim(line, " \t\n") == "" {
				prefix = bytes.TrimRight(prefix, " ")
				if len(prefix) != 0 && line != "\n" {
					// The final quote marker consumes one space before the body.
					prefix = w.prefix[:len(prefix)+1]
				}
			}
			w.buf = append(w.buf, prefix...)
		}
		w.buf = append(w.buf, line...)
		w.beginLine = strings.HasSuffix(line, "\n")
		w.beginContent = w.beginLine
	}
}

func (w *cmWriter) writeCodeSpan(text string) {
	n := shortestBackticks(text)
	extra := codeSpanPadding(text)
	tick := strings.Repeat("`", n)
	w.lit(tick)
	if extra {
		w.lit(" ")
	}
	w.lit(text)
	if extra {
		w.lit(" ")
	}
	w.lit(tick)
}

func codeSpanPadding(text string) bool {
	if text == "" || strings.HasPrefix(text, "`") || strings.HasSuffix(text, "`") {
		return true
	}
	return len(text) >= 2 && text[0] == ' ' && text[len(text)-1] == ' ' && strings.Trim(text, " ") != ""
}

func shortestBackticks(s string) int {
	used := map[int]bool{}
	run := 0
	for i := 0; i <= len(s); i++ {
		if i < len(s) && s[i] == '`' {
			run++
			continue
		}
		if run > 0 {
			used[run] = true
		}
		run = 0
	}
	n := 1
	for used[n] {
		n++
	}
	return n
}

func longestRun(s string, c byte) int {
	best, cur := 0, 0
	for i := 0; i < len(s); i++ {
		if s[i] == c {
			cur++
			if cur > best {
				best = cur
			}
			continue
		}
		cur = 0
	}
	return best
}

func (n *mdNode) rawDelimiterRun() bool {
	if n.ev.Text == "" {
		return false
	}
	c := n.ev.Text[0]
	if c != '*' && c != '_' {
		return false
	}
	for i := 1; i < len(n.ev.Text); i++ {
		if n.ev.Text[i] != c {
			return false
		}
	}
	if n.parent == nil {
		return false
	}
	idx := n.index
	if idx > 0 && usesDelim(n.parent.children[idx-1], c) {
		return true
	}
	return idx+1 < len(n.parent.children) && usesDelim(n.parent.children[idx+1], c)
}

func usesDelim(n *mdNode, c byte) bool {
	switch n.ev.Node {
	case token.Emph:
		return emphMarker(n) != "" && emphMarker(n)[0] == c
	case token.Strong:
		return c == '*'
	default:
		return false
	}
}

func emphMarker(n *mdNode) string {
	if n.parent == nil || !n.soleChild() {
		return "*"
	}
	switch n.parent.ev.Node {
	case token.Strong:
		return "_"
	case token.Emph:
		if emphMarker(n.parent) == "*" {
			return "_"
		}
		return "*"
	default:
		return "*"
	}
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

func (w *cmWriter) finishLink(n *mdNode) {
	if w.definitionLink == n {
		w.lit("][")
		w.lit(w.activeDefinition.Label)
		w.lit("]")
		return
	}
	w.lit("](")
	w.out(n.ev.Dest, escapeURL)
	w.writeLinkTitle(n.ev.Title)
	w.lit(")")
}

func (w *cmWriter) writeLinkTitle(title string) {
	if title != "" {
		w.lit(" \"")
		w.out(title, escapeTitle)
		w.lit("\"")
	}
}

func (w *cmWriter) writeTable(n *mdNode) {
	rows := tableNodeRows(n)
	if len(rows) == 0 {
		return
	}
	w.blankline()
	for i, row := range rows {
		w.writeTableRow(row, false)
		if i == 0 {
			w.writeTableRow(row, true)
		}
	}
	w.blankline()
}

func (w *cmWriter) writeTableRow(cells []*mdNode, delim bool) {
	w.lit("|")
	for _, cell := range cells {
		w.lit(" ")
		if delim {
			w.lit(alignMarker(cell.ev.Align))
		} else {
			w.lit(oneLine(renderPhrasing(cell.children)))
		}
		w.lit(" |")
	}
	w.cr()
}

func alignMarker(a token.Align) string {
	switch a {
	case token.AlignLeft:
		return ":---"
	case token.AlignRight:
		return "---:"
	case token.AlignCenter:
		return ":---:"
	default:
		return "---"
	}
}

func tableNodeRows(n *mdNode) [][]*mdNode {
	var rows [][]*mdNode
	var walk func(*mdNode)
	walk = func(n *mdNode) {
		if n.ev.Node == token.CustomContainer && n.ev.Tag == extTableRowTag {
			var cells []*mdNode
			for _, c := range n.children {
				if c.ev.Node == token.CustomLeaf && c.ev.Tag == extTableCellTag {
					cells = append(cells, c)
				}
			}
			rows = append(rows, cells)
			return
		}
		for _, c := range n.children {
			walk(c)
		}
	}
	walk(n)
	return rows
}

func renderPhrasing(nodes []*mdNode) string {
	w := &cmWriter{beginLine: true, beginContent: true}
	for _, n := range nodes {
		w.render(n)
	}
	if w.needCR > 0 && (len(w.buf) == 0 || w.buf[len(w.buf)-1] != '\n') {
		w.buf = append(w.buf, '\n')
	}
	return string(w.buf)
}

func oneLine(s string) string {
	s = strings.ReplaceAll(s, "\r\n", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	return strings.ReplaceAll(s, "|", "\\|")
}

func (w *cmWriter) lit(s string) { w.out(s, escapeLiteral) }

func (w *cmWriter) cr() {
	if w.needCR < 1 {
		w.needCR = 1
	}
}

func (w *cmWriter) blankline() {
	if w.needCR < 2 {
		w.needCR = 2
	}
}

func (w *cmWriter) pushPrefix(s string) { w.prefix = append(w.prefix, s...) }

func (w *cmWriter) popPrefix(n int) {
	if n > len(w.prefix) {
		n = len(w.prefix)
	}
	w.prefix = w.prefix[:len(w.prefix)-n]
}

func (w *cmWriter) finish() {
	if len(w.buf) == 0 {
		return
	}
	if w.buf[len(w.buf)-1] != '\n' {
		w.buf = append(w.buf, '\n')
	}
}

func (w *cmWriter) out(s string, mode escapeMode) {
	if mode == escapeURL {
		w.outURL(s)
		return
	}
	if mode == escapeTitle {
		w.outTitle(s)
		return
	}
	w.flushBreaks()
	if mode == escapeLiteral {
		for i := 0; i < len(s); i++ {
			w.writeLitByte(s[i])
		}
		return
	}
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		if size < 1 {
			size = 1
			r = rune(s[i])
		}
		var next byte
		if i+size < len(s) {
			next = s[i+size]
		}
		w.writeNormal(r, next)
		i += size
	}
}

func (w *cmWriter) flushBreaks() {
	if w.inTight && w.needCR > 1 {
		w.needCR = 1
	}
	k := len(w.buf) - 1
	for w.needCR > 0 {
		if k < 0 || w.buf[k] == '\n' {
			k--
		} else {
			w.writeLitByte('\n')
		}
		w.needCR--
	}
}

func (w *cmWriter) writeLitByte(c byte) {
	if c == '\n' {
		// Empty lines must carry every enclosing quote marker, even
		// inside a fence. Trailing list indentation would become code.
		if w.beginLine {
			w.buf = append(w.buf, bytes.TrimRight(w.prefix, " ")...)
		}
		w.buf = append(w.buf, '\n')
		w.beginLine = true
		w.beginContent = true
		return
	}
	if w.beginLine {
		w.buf = append(w.buf, w.prefix...)
	}
	w.buf = append(w.buf, c)
	w.beginLine = false
	w.beginContent = w.beginContent && isDigit(c)
}

func (w *cmWriter) writeNormal(r rune, next byte) {
	if w.beginLine {
		w.buf = append(w.buf, w.prefix...)
	}
	if r < 0x80 {
		w.escapeByte(byte(r), next)
	} else if r == utf8.RuneError {
		w.buf = append(w.buf, string(r)...)
	} else {
		var tmp [utf8.UTFMax]byte
		n := utf8.EncodeRune(tmp[:], r)
		w.buf = append(w.buf, tmp[:n]...)
	}
	w.beginLine = false
	w.beginContent = w.beginContent && r >= '0' && r <= '9'
}

func (w *cmWriter) escapeByte(c, next byte) {
	if !w.needsEscape(c, next) {
		w.buf = append(w.buf, c)
		return
	}
	if c <= 0x20 || c == 0x7f {
		w.buf = appendEntity(w.buf, rune(c))
		return
	}
	w.buf = append(w.buf, '\\', c)
}

func (w *cmWriter) needsEscape(c, next byte) bool {
	switch c {
	case '*', '_', '~', '[', ']', '#', '<', '>', '\\', '`', '&':
		return true
	case '!':
		return next == 0 || next == '['
	case '\n', '\r', '\t':
		// These change block structure if written raw. Other C0 controls stay
		// raw: a character reference between emphasis markers breaks flanking
		// (`*&#16;*0` is not emphasis).
		return true
	}
	if !w.beginContent {
		return false
	}
	follows := len(w.buf) > 0 && isDigit(w.buf[len(w.buf)-1])
	if (c == '-' || c == '+' || c == '=' || c == ' ') && !follows {
		return true
	}
	if (c == '.' || c == ')') && follows && (next == 0 || next == ' ' || next == '\t' || next == '\n') {
		return true
	}
	return false
}

func (w *cmWriter) outURL(s string) {
	w.flushBreaks()
	if w.beginLine {
		w.buf = append(w.buf, w.prefix...)
		w.beginLine = false
		w.beginContent = false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c <= ' ' || c == 0x7f:
			w.buf = appendPercent(w.buf, c)
		case c == '`' || c == '<' || c == '>' || c == '\\' || c == '(' || c == ')' || c == '&':
			w.buf = append(w.buf, '\\', c)
		default:
			w.buf = append(w.buf, c)
		}
	}
}

func (w *cmWriter) outTitle(s string) {
	w.flushBreaks()
	if w.beginLine {
		w.buf = append(w.buf, w.prefix...)
		w.beginLine = false
		w.beginContent = false
	}
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		if size < 1 {
			size = 1
			r = rune(s[i])
		}
		switch {
		case r < 0x20 || r == 0x7f:
			w.buf = appendEntity(w.buf, r)
		case r < 0x80 && (r == '`' || r == '<' || r == '>' || r == '"' || r == '\\' || r == '&'):
			w.buf = append(w.buf, '\\', byte(r))
		default:
			var tmp [utf8.UTFMax]byte
			n := utf8.EncodeRune(tmp[:], r)
			w.buf = append(w.buf, tmp[:n]...)
		}
		i += size
	}
}

func appendEntity(buf []byte, r rune) []byte {
	buf = append(buf, '&', '#')
	buf = strconv.AppendInt(buf, int64(r), 10)
	return append(buf, ';')
}

func appendPercent(buf []byte, c byte) []byte {
	const hexdigits = "0123456789ABCDEF"
	return append(buf, '%', hexdigits[c>>4], hexdigits[c&0x0f])
}
