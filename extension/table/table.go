// Package table implements GFM tables with column alignment as an mdflow
// extension. It lives in its own module: the core imports none of it, and a
// binary links it only by naming table.Table (or a bundle that includes it).
//
// A table is the one construct that needs a line of look-back — a header row is
// indistinguishable from a paragraph until the delimiter row arrives — so it is
// also the proof that the parser's public seam is enough to write a multi-line,
// multi-event block entirely out of tree. [Syntax] registers a leaf rule that
// promotes the open paragraph, a continuation that claims body rows, and a
// finaliser that expands the buffered rows into container/cell events; none of
// it reaches into unexported parser state.
package table

import (
	"slices"
	"strings"

	"github.com/Wenrh2004/mdflow"
	"github.com/Wenrh2004/mdflow/extension"
	"github.com/Wenrh2004/mdflow/parser"
	"github.com/Wenrh2004/mdflow/renderer"
	"github.com/Wenrh2004/mdflow/token"
)

// The tags this extension allocates. NewTag is idempotent by name, so the rule
// half and the render half agree without a shared constant, across modules.
// TagTable doubles as the accumulating leaf's tag and the outer container's tag:
// finalisers are keyed by the leaf's tag, so closing the leaf runs finaliseTable.
var (
	tableTag     = token.NewTag("github.com/Wenrh2004/mdflow/extension/table.table")
	tableHeadTag = token.NewTag("github.com/Wenrh2004/mdflow/extension/table.table_head")
	tableBodyTag = token.NewTag("github.com/Wenrh2004/mdflow/extension/table.table_body")
	tableRowTag  = token.NewTag("github.com/Wenrh2004/mdflow/extension/table.table_row")
	tableCellTag = token.NewTag("github.com/Wenrh2004/mdflow/extension/table.table_cell")
)

// tableScratch is the fallback per-table state for tables with four or more
// columns: one alignment per column, parsed from the delimiter row. Tables with
// one to three columns encode their alignments into a compact uint8 so boxing
// into any hits Go's staticuint64s table with zero heap allocations. Both
// forms are immutable after open, so [parser.BlockState.Clone]'s shallow copy
// is safe.
type tableScratch struct {
	aligns []token.Align
}

// Table is the GFM table capability: the syntax and the HTML it produces.
var Table = extension.Capability{
	Name:   "table",
	Syntax: Syntax,
	Output: output,
}

// Syntax registers the table rules on p, independent of any renderer. A second
// output format reuses this half and supplies its own [extension.Capability].
func Syntax(p *parser.RuleSet) {
	p.AddLeafRule(tableRule{})
	p.AddContinuation(continueTable)
	p.AddProvisionalPrepare(holdHeader)
	parser.AddFinalise(p, tableTag, finaliseTable)
	parser.AddPreview(p, tableTag, previewTable)
	p.SetPatchKind(tableTag, "table")
	p.SetPatchKind(tableHeadTag, "table_head")
	p.SetPatchKind(tableBodyTag, "table_body")
	p.SetPatchKind(tableRowTag, "table_row")
	p.SetPatchKind(tableCellTag, "table_cell")
}

// IsTable reports whether e enters or leaves any part of a table.
func IsTable(e mdflow.Event) bool {
	switch e.Node {
	case token.CustomContainer:
		return e.Tag == tableTag || e.Tag == tableHeadTag ||
			e.Tag == tableBodyTag || e.Tag == tableRowTag
	case token.CustomLeaf:
		return e.Tag == tableCellTag
	}
	return false
}

// ---- syntax ----

func holdHeader(s *parser.BlockState) {
	// Only a line that already contains a pipe is held out of the provisional
	// view. Any other paragraph still streams; a pipeless one-cell table is
	// recognised when the delimiter arrives, without blanking ordinary prose.
	lines := s.OpenParagraphContent()
	if len(lines) == 1 && strings.IndexByte(lines[0], '|') >= 0 {
		s.DiscardOpenParagraph()
	}
}

// A paragraph's leading link reference definitions do not count towards its
// header. Promotion and provisional hold-back both retain those definitions.
func possibleHeader(s *parser.BlockState) (string, bool) {
	lines := s.OpenParagraphContent()
	// A one-cell header has no pipe. GFM still pairs it with a delimiter row
	// such as `:--` or `-- `. The header is the last line of the paragraph:
	// earlier lines stay a paragraph (`00\n0\n-:`).
	if len(lines) == 0 {
		return "", false
	}
	return lines[len(lines)-1], true
}

// tableRule starts a table when the current line is a delimiter row agreeing
// with a single-line open paragraph above it. It peeks at that paragraph rather
// than buffering the document, which keeps the parser single-pass.
type tableRule struct{}

func (tableRule) Name() string       { return "table" }
func (tableRule) StartBytes() []byte { return tableStartBytes }

// tableStartBytes are the bytes that can begin a delimiter row after at most
// three spaces. The header line itself looks like a paragraph; MightRewriteParagraph
// is the one-line lookahead that keeps it from being emitted early.
var tableStartBytes = []byte{'|', ':', '-'}

// MightRewriteParagraph reports a delimiter row, which promotes the open
// paragraph into a table header.
func (tableRule) MightRewriteParagraph(line parser.Line) bool {
	if !isDelimiterRowCandidate(line.Text) {
		return false
	}
	var alignBuf [8]token.Align
	_, ok := parseDelimiterCells(alignBuf[:0], line.Text)
	return ok
}

func (tableRule) Open(s *parser.BlockState, in parser.Line) bool {
	if s.AccumulatorTag() == tableTag {
		return false // an open table's rows are claimed by continueTable
	}
	return openTable(s, in.Text)
}

// continueTable folds one more body row into the open table. It returns false
// at the line that ends the table, having closed the leaf first so the rule
// loop then sees a clean slate. A non-blank line is still a row unless it
// starts another block; a missing pipe is not enough to end the table.
func continueTable(s *parser.BlockState, in parser.Line) bool {
	line := in.Text
	if s.AccumulatorTag() != tableTag {
		return false
	}
	if parser.IsBlank(line) {
		return false // blankRule closes it
	}
	if s.StartsBlock(in) {
		s.CloseLeaf()
		return false
	}
	s.AppendLine(line)
	return true
}

// finaliseTable expands the buffered rows into the container/leaf event stream
// when the table closes. lines[0] is the header; the rest are body rows.
func finaliseTable(s *parser.BlockState, lines []string, scratch any) {
	if len(lines) == 0 {
		return
	}
	if s.TracksSource() {
		var alignBuf [3]token.Align
		aligns := unpackTableScratch(alignBuf[:0], scratch)
		body, rest := partitionRows(lines[1:], len(aligns))
		finalisePositionedTable(s, lines[0], body, rest, aligns)
		return
	}
	previewTable(lines, scratch, tablePreview{}, true, s.Emit)
}

type tablePreview struct {
	header, body, exhausted bool
	budget                  int
}

func previewTable(lines []string, scratch any, state tablePreview, final bool, yield func(token.BlockEvent)) (int, tablePreview) {
	emit := func(op token.BlockOp, tag token.Tag) {
		yield(token.BlockEvent{Type: op, Container: token.CustomContainer, Tag: tag})
	}
	var alignBuf [3]token.Align
	aligns := unpackTableScratch(alignBuf[:0], scratch)
	var cellBuf [8]string
	i := 0
	if !state.header && len(lines) > 0 {
		emit(token.OpenBlock, tableTag)
		emit(token.OpenBlock, tableHeadTag)
		cells := splitRow(cellBuf[:0], lines[0])
		emitRowCells(yield, cells, aligns, true)
		emit(token.CloseBlock, tableHeadTag)
		state.header, state.budget = true, maxAutocompletedCells
		i++
	}
	for !state.exhausted && i < len(lines) {
		cells := splitRow(cellBuf[:0], lines[i])
		state.budget -= max(0, len(aligns)-len(cells))
		if state.budget < 0 {
			state.exhausted = true
			break
		}
		if !state.body {
			emit(token.OpenBlock, tableBodyTag)
			state.body = true
		}
		emitRowCells(yield, cells, aligns, false)
		i++
	}
	if final && state.header {
		if state.body {
			emit(token.CloseBlock, tableBodyTag)
		}
		emit(token.CloseBlock, tableTag)
		if i < len(lines) {
			yield(remainder(lines[i:]))
		}
	}
	return i, state
}

func partitionRows(rows []string, width int) (body, rest []string) {
	budget := maxAutocompletedCells
	for i, row := range rows {
		// A short row is padded to the header's width, so a wide header over
		// many one-cell rows turns n bytes of input into n² cells of output.
		// Bound the padding per table, as cmark-gfm does: the row that would
		// exceed it ends the table and the remaining lines stay paragraph text.
		if missing := width - countCells(row); missing > 0 {
			if budget -= missing; budget < 0 {
				return rows[:i], rows[i:]
			}
		}
	}
	return rows, nil
}

func emitRemainder(s *parser.BlockState, rest []string, first int) {
	if len(rest) == 0 {
		return
	}
	trimmed := trimRemainder(rest)
	s.SetAccumulatorParagraph(first, trimmed)
	s.Emit(remainderEvent(trimmed))
}

func trimRemainder(lines []string) []string {
	trimmed := make([]string, len(lines))
	for i, line := range lines {
		trimmed[i] = strings.TrimLeft(line, " \t")
	}
	return trimmed
}

func remainder(lines []string) token.BlockEvent { return remainderEvent(trimRemainder(lines)) }

func remainderEvent(lines []string) token.BlockEvent {
	return token.BlockEvent{Type: token.LeafBlock, Leaf: token.Leaf{
		Node: token.Paragraph, Content: strings.Join(lines, "\n"),
	}}
}

// maxAutocompletedCells bounds the empty cells one table may synthesise for
// short rows. It matches cmark-gfm's limit and is far above any real table.
const maxAutocompletedCells = 0x80000

func emitRowCells(yield func(token.BlockEvent), cells []string, aligns []token.Align, header bool) {
	yield(token.BlockEvent{Type: token.OpenBlock, Container: token.CustomContainer, Tag: tableRowTag})
	for i, align := range aligns {
		// Ignore surplus cells and pad short rows to the header width.
		var cell string
		if i < len(cells) {
			cell = unescapePipes(cells[i])
		}
		yield(token.BlockEvent{Type: token.LeafBlock, Leaf: token.Leaf{
			Node: token.CustomLeaf, Tag: tableCellTag, Content: cell, Align: align, Header: header,
		}})
	}
	yield(token.BlockEvent{Type: token.CloseBlock, Container: token.CustomContainer, Tag: tableRowTag})
}

// splitRow splits a table row on unescaped pipes, dropping the optional leading
// and trailing pipe. Cells are subslices of row.
func splitRow(dst []string, row string) []string {
	row = trimSpaceTab(row)
	row = strings.TrimPrefix(row, "|")
	if strings.HasSuffix(row, "|") && !strings.HasSuffix(row, "\\|") {
		row = row[:len(row)-1]
	}
	start := 0
	for i := 0; i < len(row); i++ {
		if row[i] == '\\' {
			i++
			continue
		}
		if row[i] == '|' {
			dst = append(dst, trimSpaceTab(row[start:i]))
			start = i + 1
		}
	}
	return append(dst, trimSpaceTab(row[start:]))
}

// trimSpaceTab drops leading and trailing spaces and tabs. cmark-gfm's cell
// trim is that set, not Unicode spaces: a form feed is cell text.
func trimSpaceTab(s string) string {
	start := 0
	for start < len(s) && (s[start] == ' ' || s[start] == '\t') {
		start++
	}
	end := len(s)
	for end > start && (s[end-1] == ' ' || s[end-1] == '\t') {
		end--
	}
	return s[start:end]
}

// unescapePipes drops the backslash from each escaped pipe so a cell can
// contain "|" even inside a code span. GFM treats this as table syntax, not
// as a CommonMark character escape, which would leave the backslash in code.
func unescapePipes(s string) string {
	if !strings.Contains(s, `\|`) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) && s[i+1] == '|' {
			b.WriteByte('|')
			i++
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// countCells counts the cells a row would split into, without allocating.
func countCells(row string) int {
	row = trimSpaceTab(row)
	row = strings.TrimPrefix(row, "|")
	if strings.HasSuffix(row, "|") && !strings.HasSuffix(row, "\\|") {
		row = row[:len(row)-1]
	}
	n := 1
	for i := 0; i < len(row); i++ {
		if row[i] == '\\' {
			i++
			continue
		}
		if row[i] == '|' {
			n++
		}
	}
	return n
}

// openTable promotes the last line of the open paragraph when line is its
// delimiter row. Lines above that header stay a paragraph.
func openTable(s *parser.BlockState, line string) bool {
	header, ok := possibleHeader(s)
	if !ok {
		return false
	}
	// A line that is only one pipe is not a header row. cmark-gfm leaves
	// `|\n-:` as a paragraph, while `||\n-:` is an empty cell and is a table.
	if trimSpaceTab(header) == "|" {
		return false
	}
	var alignBuf [8]token.Align
	aligns, ok := parseDelimiterRow(alignBuf[:0], line)
	if !ok {
		return false
	}
	if countCells(header) != len(aligns) {
		return false
	}
	if len(s.OpenParagraphContent()) > 1 && !s.DetachParagraphPrefix() {
		return false
	}
	// Absorb the header line, then accumulate body rows onto it.
	parser.PromoteParagraph(s, tableTag, packTableScratch(aligns))
	return true
}

// packTableScratch encodes 1–3 column alignments into a compact uint8
// (0..3 for 1 col, 4..19 for 2 cols, 20..83 for 3 cols) so boxing into any
// uses Go's staticuint64s table with zero heap allocations. Tables with 4 or
// more columns fall back to tableScratch.
func packTableScratch(aligns []token.Align) any {
	switch len(aligns) {
	case 1:
		return uint8(aligns[0])
	case 2:
		return uint8(4 + uint8(aligns[0]) + uint8(aligns[1])<<2)
	case 3:
		return uint8(20 + uint8(aligns[0]) + uint8(aligns[1])<<2 + uint8(aligns[2])<<4)
	default:
		return tableScratch{aligns: slices.Clone(aligns)}
	}
}

func unpackTableScratch(dst []token.Align, scratch any) []token.Align {
	switch v := scratch.(type) {
	case uint8:
		switch {
		case v < 4:
			return append(dst, token.Align(v))
		case v < 20:
			c := v - 4
			return append(dst, token.Align(c&3), token.Align((c>>2)&3))
		case v < 84:
			c := v - 20
			return append(dst, token.Align(c&3), token.Align((c>>2)&3), token.Align((c>>4)&3))
		default:
			return dst
		}
	case tableScratch:
		return v.aligns
	default:
		return nil
	}
}

// parseDelimiterRow recognises `| --- | :-: | ---: |` and a one-cell row with
// no pipe (`:--`, `-- `). A line of only hyphens is a setext underline or a
// thematic break, not a delimiter. It appends column alignments into dst.
func parseDelimiterRow(dst []token.Align, line string) ([]token.Align, bool) {
	if !isDelimiterRowCandidate(line) {
		return dst, false
	}
	return parseDelimiterCells(dst, line)
}

func isDelimiterRowCandidate(line string) bool {
	if delimiterIndent(line) > 3 || strings.IndexByte(line, '-') < 0 || onlyHyphens(line) {
		return false
	}
	// Anything outside the delimiter alphabet is ordinary paragraph text.
	// Rejecting it here avoids splitting "- item" into cells.
	for i := 0; i < len(line); i++ {
		switch line[i] {
		case ' ', '\t', '\v', '\f', '|', ':', '-':
		default:
			return false
		}
	}
	return true
}

func parseDelimiterCells(dst []token.Align, line string) ([]token.Align, bool) {
	var cellBuf [8]string
	cells := splitRow(cellBuf[:0], line)
	startLen := len(dst)
	for _, c := range cells {
		a, ok := parseDelimiterCell(c)
		if !ok {
			return dst, false
		}
		dst = append(dst, a)
	}
	if len(dst) == startLen {
		return dst, false
	}
	return dst, true
}

// delimiterIndent is the leading space/tab width. Four or more columns is
// indented code, which cannot interrupt a paragraph, so it is not a delimiter.
func delimiterIndent(line string) int {
	col := 0
	for i := 0; i < len(line); i++ {
		switch line[i] {
		case ' ':
			col++
		case '\t':
			col += 4 - col%4
		default:
			return col
		}
		if col > 3 {
			return col
		}
	}
	return col
}

// onlyHyphens reports whether line is nothing but `-`. Spaces, colons, and
// pipes make it a possible delimiter instead of a setext/thematic line.
func onlyHyphens(line string) bool {
	if line == "" {
		return false
	}
	for i := 0; i < len(line); i++ {
		if line[i] != '-' {
			return false
		}
	}
	return true
}

func parseDelimiterCell(c string) (token.Align, bool) {
	// The delimiter scanner treats space, tab, VT and form feed as padding.
	// Cell text does not; that trim already happened in splitRow.
	c = strings.Trim(c, " \t\v\f")
	if c == "" {
		return token.AlignDefault, false
	}
	left := c[0] == ':'
	right := c[len(c)-1] == ':'
	body := c
	if left {
		body = body[1:]
	}
	if right && len(body) > 0 {
		body = body[:len(body)-1]
	}
	if body == "" {
		return token.AlignDefault, false
	}
	for i := 0; i < len(body); i++ {
		if body[i] != '-' {
			return token.AlignDefault, false
		}
	}
	switch {
	case left && right:
		return token.AlignCenter, true
	case left:
		return token.AlignLeft, true
	case right:
		return token.AlignRight, true
	default:
		return token.AlignDefault, true
	}
}

// ---- output (HTML) ----

var alignAttr = [4]string{"", ` align="left"`, ` align="center"`, ` align="right"`}

func output(r renderer.Renderer) {
	extension.Container(r, tableTag, "<table>\n", "</table>\n")
	extension.Container(r, tableHeadTag, "<thead>\n", "</thead>\n")
	extension.Container(r, tableBodyTag, "<tbody>\n", "</tbody>\n")
	extension.Container(r, tableRowTag, "<tr>\n", "</tr>\n")

	renderer.RegisterCustomLeaf(r, tableCellTag,
		func(w renderer.Writer, leaf token.Leaf, inlines []token.Inline, rd renderer.Renderer) {
			tag := "td"
			if leaf.Header {
				tag = "th"
			}
			w.WriteByte('<')
			w.WriteString(tag)
			if a := alignAttr[leaf.Align]; a != "" {
				w.WriteString(a)
			}
			w.WriteByte('>')
			rd.RenderInlines(w, inlines)
			w.WriteString("</")
			w.WriteString(tag)
			w.WriteString(">\n")
		})
}
