package mdflow

import (
	"strconv"
	"strings"
	"unicode/utf8"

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
	return renderMarkdown(buildTree(p.Events(src)))
}

type escapeMode uint8

const (
	escapeLiteral escapeMode = iota
	escapeNormal
	escapeURL
	escapeTitle
)

// cmWriter is a direct port of cmark's commonmark renderer (width 0): pending
// breaks, block prefixes, and the begin-of-line escape rules. Thematic breaks
// use "***" rather than a run of hyphens so a tight list does not turn the
// break into a setext heading.
type cmWriter struct {
	buf          []byte
	prefix       []byte
	widths       []int
	needCR       int
	beginLine    bool
	beginContent bool
	inTight      bool
	noBreaks     bool
	setext       int
}

func renderMarkdown(root *mdNode) string {
	w := &cmWriter{beginLine: true, beginContent: true}
	for _, c := range root.children {
		w.render(c)
	}
	w.finish()
	return string(w.buf)
}

func (w *cmWriter) render(n *mdNode) {
	// inTight follows cmark: it is set when entering a child of a list item,
	// and restored when leaving a nested list. Item markers themselves must
	// not clear it, or the break pending from the previous item is flushed
	// as a blank line and a tight list becomes loose.
	if n.parent != nil && n.parent.ev.Node == token.ListItem {
		w.inTight = n.tightContext()
	}
	if w.enter(n) {
		for _, c := range n.children {
			w.render(c)
		}
	}
	if n.parent != nil && n.parent.ev.Node == token.ListItem {
		w.inTight = n.tightContext()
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

func (n *mdNode) firstInItem() bool {
	return n.firstChild() && n.parent != nil && n.parent.ev.Node == token.ListItem
}

func (w *cmWriter) enter(n *mdNode) bool {
	switch n.ev.Type {
	case TextEvent:
		// A run of * or _ that the parser left as literal text beside an
		// emphasis marker has to join that marker. Escaping it would split
		// the delimiter run and parse as different emphasis.
		if n.rawDelimiterRun() {
			w.lit(n.text)
		} else {
			w.out(n.text, escapeNormal)
		}
		return false
	case CodeEvent:
		w.writeCodeSpan(n.text)
		return false
	}
	switch n.ev.Node {
	case token.Heading:
		return w.enterHeading(n)
	case token.CodeBlock:
		w.writeCode(n)
		return false
	case token.ThematicBreak:
		w.blankline()
		w.lit("***")
		w.blankline()
		return false
	case token.Blockquote:
		w.lit("> ")
		w.pushPrefix("> ")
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
	case token.Link:
		if isAutolink(n) {
			w.writeAutolink(n)
			return false
		}
		w.lit("[")
		return true
	case token.Image:
		w.lit("![")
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
			w.blankline()
			w.lit(literalBody(n))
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
		w.popPrefix(2)
		w.blankline()
	case token.List:
		w.inTight = n.tightContext()
	case token.ListItem:
		w.leaveItem(n)
	case token.Emph:
		w.lit(emphMarker(n))
	case token.Strong:
		w.lit("**")
	case token.Link:
		if !isAutolink(n) {
			w.finishLink(n)
		}
	case token.Image:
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
		marker, width = orderedMarker(itemNumber(n), orderedDelim(n.parent))
	} else if n.parent != nil {
		marker, width = bulletMarker(n.parent), 2
	}
	w.lit(marker)
	if len(n.children) == 0 {
		// The marker alone is an empty item. A blank line after it would
		// separate the surrounding items and turn a tight list loose.
		return
	}
	w.pushPrefix(strings.Repeat(" ", width))
	w.widths = append(w.widths, width)
}

func (w *cmWriter) leaveItem(n *mdNode) {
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

func itemNumber(n *mdNode) int {
	list := n.parent
	if list == nil {
		return 1
	}
	num := list.ev.Start
	for _, c := range list.children {
		if c == n {
			return num
		}
		if c.ev.Node == token.ListItem {
			num++
		}
	}
	return num
}

func orderedMarker(n int, delim string) (string, int) {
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
	return markers[sameKindRun(list)%len(markers)]
}

func orderedDelim(list *mdNode) string {
	if sameKindRun(list)%2 == 1 {
		return ")"
	}
	return "."
}

func sameKindRun(list *mdNode) int {
	if list == nil || list.parent == nil {
		return 0
	}
	idx := -1
	for i, c := range list.parent.children {
		if c == list {
			idx = i
			break
		}
	}
	n := 0
	for i := idx - 1; i >= 0; i-- {
		c := list.parent.children[i]
		if c.ev.Node != token.List || c.ev.Ordered != list.ev.Ordered {
			break
		}
		n++
	}
	return n
}

func (w *cmWriter) writeCode(n *mdNode) {
	if !n.firstInItem() {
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
	w.lit(info)
	w.cr()
	w.lit(body)
	w.cr()
	w.lit(bar)
	w.blankline()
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
	if n.text == "" {
		return false
	}
	c := n.text[0]
	if c != '*' && c != '_' {
		return false
	}
	for i := 1; i < len(n.text); i++ {
		if n.text[i] != c {
			return false
		}
	}
	if n.parent == nil {
		return false
	}
	idx := -1
	for i, s := range n.parent.children {
		if s == n {
			idx = i
			break
		}
	}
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

func isAutolink(n *mdNode) bool {
	if n.ev.Node != token.Link || n.ev.Title != "" || len(n.children) != 1 {
		return false
	}
	child := n.children[0]
	if child.ev.Type != TextEvent {
		return false
	}
	url, text := n.ev.Dest, child.text
	if strings.ContainsAny(text, "<>\n\r") {
		return false
	}
	if strings.HasPrefix(url, "mailto:") {
		return url[len("mailto:"):] == text
	}
	return url == text && hasScheme(url)
}

func hasScheme(s string) bool {
	colon := strings.IndexByte(s, ':')
	if colon < 2 || colon > 32 || !isAlpha(s[0]) {
		return false
	}
	for i := 1; i < colon; i++ {
		c := s[i]
		if !isAlnum(c) && c != '+' && c != '.' && c != '-' {
			return false
		}
	}
	return true
}

func isAlpha(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }
func isAlnum(c byte) bool { return isAlpha(c) || isDigit(c) }
func isDigit(c byte) bool { return c >= '0' && c <= '9' }

func (w *cmWriter) writeAutolink(n *mdNode) {
	url := strings.TrimPrefix(n.ev.Dest, "mailto:")
	w.lit("<")
	w.lit(url)
	w.lit(">")
}

func (w *cmWriter) finishLink(n *mdNode) {
	w.lit("](")
	w.out(n.ev.Dest, escapeURL)
	if n.ev.Title != "" {
		w.lit(" \"")
		w.out(n.ev.Title, escapeTitle)
		w.lit("\"")
	}
	w.lit(")")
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
			w.buf = append(w.buf, '\n')
			if w.needCR > 1 {
				w.buf = append(w.buf, w.prefix...)
			}
		}
		w.beginLine = true
		w.beginContent = true
		w.needCR--
	}
}

func (w *cmWriter) writeLitByte(c byte) {
	// A newline that is already at the start of a line is an empty line in
	// literal content (a blank line inside a code or HTML block). Writing the
	// list prefix there would become part of the literal, because a fence
	// does not strip that indent the way a paragraph does.
	if c == '\n' {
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
	if c < 0x20 || c == 0x7f {
		w.buf = appendEntity(w.buf, rune(c))
		return
	}
	w.buf = append(w.buf, '\\', c)
}

func (w *cmWriter) needsEscape(c, next byte) bool {
	switch c {
	case '*', '_', '[', ']', '#', '<', '>', '\\', '`', '&':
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
	if (c == '-' || c == '+' || c == '=') && !follows {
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
