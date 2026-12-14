package lark

import (
	"iter"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/Wenrh2004/mdflow"
	"github.com/Wenrh2004/mdflow/extension/strikethrough"
	"github.com/Wenrh2004/mdflow/extension/table"
	"github.com/Wenrh2004/mdflow/extension/tasklist"
	"github.com/Wenrh2004/mdflow/token"
)

const (
	tagTable     = "github.com/Wenrh2004/mdflow/extension/table.table"
	tagHead      = "github.com/Wenrh2004/mdflow/extension/table.table_head"
	tagBody      = "github.com/Wenrh2004/mdflow/extension/table.table_body"
	tagRow       = "github.com/Wenrh2004/mdflow/extension/table.table_row"
	tagCell      = "github.com/Wenrh2004/mdflow/extension/table.table_cell"
	tagHTML      = "github.com/Wenrh2004/mdflow/internal/rawhtml.raw_html"
	tagHTMLBlock = "github.com/Wenrh2004/mdflow/internal/rawhtml.raw_html_block"
)

// Parser is the parser [Convert] uses: CommonMark 0.31.2, GFM tables,
// strikethrough, and task lists. It keeps CommonMark emphasis. The parser is
// immutable and safe to share.
func Parser() *mdflow.Parser { return sharedParser() }

var sharedParser = sync.OnceValue(func() *mdflow.Parser {
	return mdflow.New(mdflow.WithExtensions(table.Table, strikethrough.Strikethrough, tasklist.TaskList))
})

// Convert parses Markdown and returns Feishu/Lark document blocks.
//
// The document covers the block types the convert API lists for Markdown
// (text, headings 1–6, bullet, ordered, code, quote, todo, image, table, and
// table cell), plus divider for a thematic break and a quote container when a
// blockquote holds more than a single paragraph. Headings 7–9 are in the
// schema; CommonMark stops at 6. Link titles are dropped: TextElementStyle.link
// publishes only url. Image alt text is the caption string, so emphasis inside
// an alt is flattened. An image token, width, and height are not invented.
// Raw HTML is kept as text; content_type "html" is a separate API mode and is
// not implemented. Autolink literals are not enabled.
func Convert(src string) Result {
	return ConvertEvents(Parser().Events(src))
}

// ConvertEvents converts an event stream from [Parser] or from a caller-built
// parser. Table, strikethrough, and task-list events are recognised by their
// public tag names; other extension events are kept as plain text.
func ConvertEvents(events iter.Seq[mdflow.Event]) Result {
	c := newConv()
	for e := range events {
		// Middleware may rebuild a text or code event without setting Node.
		// Its Type is authoritative, just as it is in Event.InlineToken.
		if e.Type == mdflow.TextEvent || e.Type == mdflow.CodeEvent {
			e.Node = e.InlineToken().Node
		}
		if e.IsBlock() {
			if e.Type == mdflow.LeaveEvent {
				c.leaveBlock(e)
			} else {
				c.enterBlock(e)
			}
			continue
		}
		c.inline(e)
	}
	return build(c.root)
}

type kind int

const (
	kindText kind = iota
	kindHeading
	kindBullet
	kindOrdered
	kindTodo
	kindCode
	kindQuote
	kindQuoteContainer
	kindDivider
	kindImage
	kindTable
	kindCell
	kindBoard
)

type style struct {
	bold   bool
	italic bool
	strike bool
	code   bool
	link   string
}

type run struct {
	text  string
	style style
}

type piece struct {
	run   *run
	image *node
}

type node struct {
	kind     kind
	level    int
	align    int
	sequence string
	done     bool
	runs     []run
	code     string
	language int
	syntax   int
	dest     string
	alt      string
	rows     int
	cols     int
	rowCells int
	header   bool
	children []*node
}

type frameKind int

const (
	frameRoot frameKind = iota
	frameList
	frameItem
	frameQuote
	frameTable
	frameCell
)

type frame struct {
	kind    frameKind
	node    *node
	item    *node
	ordered bool
	start   int
	index   int
}

const (
	modeNone = iota
	modeInline
	modeCode
	modeLiteral
)

type conv struct {
	root  *node
	stack []*frame

	mode       int
	leafKind   kind
	level      int
	pieces     []piece
	runText    strings.Builder
	styles     []style
	trimLead   bool
	imageDepth int
	imageAlt   strings.Builder
	imageDst   string
	codeInfo   string
	codeBody   strings.Builder
	literal    strings.Builder
}

func newConv() *conv {
	root := &node{}
	return &conv{root: root, stack: []*frame{{kind: frameRoot, node: root}}}
}

func (c *conv) top() *frame { return c.stack[len(c.stack)-1] }

func (c *conv) pop() {
	if len(c.stack) > 1 {
		c.stack = c.stack[:len(c.stack)-1]
	}
}

func (c *conv) attachTarget() *node {
	f := c.top()
	if f.kind == frameItem {
		return f.item
	}
	return f.node
}

func (c *conv) enterBlock(e mdflow.Event) {
	switch e.Node {
	case token.Heading:
		c.startInline(kindHeading, e.Level)
	case token.Paragraph:
		c.startInline(kindText, 0)
	case token.CodeBlock:
		c.mode = modeCode
		c.codeInfo = e.Info
		c.codeBody.Reset()
	case token.Blockquote:
		c.openQuote()
	case token.List:
		c.openList(e.Ordered, e.Start)
	case token.ListItem:
		c.openItem()
	case token.CustomContainer:
		c.enterCustomContainer(e)
	case token.CustomLeaf:
		c.enterCustomLeaf(e)
	}
}

func (c *conv) leaveBlock(e mdflow.Event) {
	switch e.Node {
	case token.Heading, token.Paragraph:
		c.finishParagraph()
	case token.CodeBlock:
		c.finishCode()
	case token.ThematicBreak:
		c.append(&node{kind: kindDivider})
	case token.Blockquote:
		c.closeQuote()
	case token.List:
		if c.top().kind == frameList {
			c.pop()
		}
	case token.ListItem:
		c.closeItem()
	case token.CustomContainer:
		c.leaveCustomContainer(e)
	case token.CustomLeaf:
		c.leaveCustomLeaf(e)
	}
}

func (c *conv) enterCustomContainer(e mdflow.Event) {
	switch e.Tag.String() {
	case tagTable:
		n := &node{kind: kindTable}
		c.append(n)
		c.stack = append(c.stack, &frame{kind: frameTable, node: n})
	case tagRow:
		if t := c.currentTable(); t != nil {
			t.rows++
			t.rowCells = 0
		}
	}
}

func (c *conv) leaveCustomContainer(e mdflow.Event) {
	if e.Tag.String() == tagTable && c.top().kind == frameTable {
		c.pop()
	}
}

func (c *conv) enterCustomLeaf(e mdflow.Event) {
	switch e.Tag.String() {
	case tagCell:
		c.openCell(e)
	case tagHTMLBlock:
		c.mode = modeLiteral
		c.literal.Reset()
	default:
		if e.Literal {
			c.mode = modeLiteral
			c.literal.Reset()
		} else {
			c.startInline(kindText, 0)
		}
	}
}

func (c *conv) leaveCustomLeaf(e mdflow.Event) {
	switch e.Tag.String() {
	case tagCell:
		c.finishCell()
	default:
		if c.mode == modeLiteral {
			c.finishLiteral()
		} else {
			c.finishParagraph()
		}
	}
}

func (c *conv) currentTable() *node {
	for i := len(c.stack) - 1; i >= 0; i-- {
		if c.stack[i].kind == frameTable {
			return c.stack[i].node
		}
	}
	return nil
}

func (c *conv) openCell(e mdflow.Event) {
	table := c.currentTable()
	if table == nil {
		c.mode = modeLiteral
		c.literal.Reset()
		return
	}
	cell := &node{kind: kindCell, align: alignValue(e.Align)}
	if e.Header {
		table.header = true
	}
	table.children = append(table.children, cell)
	table.rowCells++
	if table.rowCells > table.cols {
		table.cols = table.rowCells
	}
	c.stack = append(c.stack, &frame{kind: frameCell, node: cell})
	c.startInline(kindText, 0)
}

func (c *conv) finishCell() {
	if c.top().kind != frameCell {
		c.clearInline()
		return
	}
	cell := c.top().node
	blocks := c.blocksFromPieces()
	c.clearInline()
	c.pop()
	for _, b := range blocks {
		if b.align == 0 && (b.kind == kindText || b.kind == kindHeading) {
			b.align = cell.align
		}
		cell.children = append(cell.children, b)
	}
}

func alignValue(a token.Align) int {
	switch a {
	case token.AlignCenter:
		return AlignCenter
	case token.AlignRight:
		return AlignRight
	default:
		return AlignLeft
	}
}

func (c *conv) openQuote() {
	n := &node{kind: kindQuoteContainer}
	c.append(n)
	c.stack = append(c.stack, &frame{kind: frameQuote, node: n})
}

func (c *conv) closeQuote() {
	if c.top().kind != frameQuote {
		return
	}
	n := c.top().node
	c.pop()
	if len(n.children) == 1 && n.children[0].kind == kindText {
		child := n.children[0]
		n.kind = kindQuote
		n.runs = child.runs
		n.align = child.align
		n.children = nil
	}
}

func (c *conv) openList(ordered bool, start int) {
	c.stack = append(c.stack, &frame{
		kind:    frameList,
		node:    c.attachTarget(),
		ordered: ordered,
		start:   start,
	})
}

func (c *conv) openItem() {
	var list *frame
	for i := len(c.stack) - 1; i >= 0; i-- {
		if c.stack[i].kind == frameList {
			list = c.stack[i]
			break
		}
	}
	item := &node{kind: kindBullet}
	if list != nil && list.ordered {
		item.kind = kindOrdered
		if list.index == 0 {
			start := list.start
			if start < 0 {
				start = 1
			}
			item.sequence = strconv.Itoa(start)
		} else {
			item.sequence = "auto"
		}
	}
	if list != nil {
		list.index++
		list.node.children = append(list.node.children, item)
	} else {
		c.attachTarget().children = append(c.attachTarget().children, item)
	}
	c.stack = append(c.stack, &frame{kind: frameItem, item: item})
}

func (c *conv) closeItem() {
	if c.top().kind != frameItem {
		return
	}
	item := c.top().item
	c.pop()
	if len(item.runs) == 0 {
		item.runs = []run{{}}
	}
}

func (c *conv) append(n *node) {
	// An item's own text renders before all its children. Only the very
	// first block may supply it, otherwise later text would jump ahead.
	if item := c.top().item; item != nil && n.kind == kindText && len(item.runs) == 0 && len(item.children) == 0 {
		item.runs = n.runs
		return
	}
	parent := c.attachTarget()
	parent.children = append(parent.children, n)
}

func (c *conv) startInline(k kind, level int) {
	c.mode = modeInline
	c.leafKind = k
	c.level = level
	c.pieces = c.pieces[:0]
	c.styles = c.styles[:0]
	c.trimLead = false
	c.imageDepth = 0
	c.imageAlt.Reset()
}

func (c *conv) clearInline() {
	c.mode = modeNone
	c.pieces = nil
	c.styles = nil
	c.trimLead = false
	c.imageDepth = 0
}

func (c *conv) finishParagraph() {
	if c.mode != modeInline {
		return
	}
	blocks := c.blocksFromPieces()
	c.clearInline()
	for _, b := range blocks {
		c.append(b)
	}
}

func (c *conv) blocksFromPieces() []*node {
	var out []*node
	var runs []run
	headingLeft := c.leafKind == kindHeading
	level := c.level
	flush := func() {
		if len(runs) == 0 {
			return
		}
		k := kindText
		lv := 0
		if headingLeft {
			k = kindHeading
			lv = level
			headingLeft = false
		}
		out = append(out, &node{kind: k, level: lv, runs: runs})
		runs = nil
	}
	for _, p := range c.pieces {
		if p.image != nil {
			flush()
			out = append(out, p.image)
			continue
		}
		runs = append(runs, *p.run)
	}
	flush()
	// Preserve empty leaves. A heading made entirely of images also
	// needs its level, before the sibling image blocks.
	if len(out) == 0 || headingLeft {
		out = slices.Insert(out, 0, &node{kind: c.leafKind, level: level, runs: []run{{}}})
	}
	return out
}

func (c *conv) finishCode() {
	if c.mode != modeCode {
		return
	}
	body := strings.TrimSuffix(c.codeBody.String(), "\n")
	info := c.codeInfo
	c.mode = modeNone
	if syntax, ok := boardSyntax(info); ok {
		c.append(&node{kind: kindBoard, code: body, syntax: syntax})
		return
	}
	c.append(&node{kind: kindCode, code: body, language: codeLanguage(info)})
}

func (c *conv) finishLiteral() {
	body := strings.TrimSuffix(c.literal.String(), "\n")
	c.mode = modeNone
	c.append(&node{kind: kindText, runs: []run{{text: body}}})
}

func (c *conv) inline(e mdflow.Event) {
	switch c.mode {
	case modeCode:
		if e.Type == mdflow.TextEvent {
			c.codeBody.WriteString(e.Text)
		}
		return
	case modeLiteral:
		if e.Type == mdflow.TextEvent {
			c.literal.WriteString(e.Text)
		}
		return
	case modeNone:
		return
	}
	if c.imageDepth > 0 {
		c.inlineImage(e)
		return
	}
	switch e.Node {
	case token.Text:
		if e.Type != mdflow.TextEvent {
			return
		}
		text := e.Text
		if c.trimLead {
			c.trimLead = false
			text = trimMarkerSpace(text)
			if text == "" {
				return
			}
		}
		c.addRun(text, c.cur())
	case token.CodeSpan:
		if e.Type != mdflow.CodeEvent {
			return
		}
		s := c.cur()
		s.code = true
		c.addRun(e.Text, s)
	case token.SoftBreak, token.HardBreak:
		c.addRun("\n", c.cur())
	case token.Emph:
		c.toggle(e, func(s *style) { s.italic = true })
	case token.Strong:
		c.toggle(e, func(s *style) { s.bold = true })
	case token.Link:
		if e.Type == mdflow.LeaveEvent {
			c.popStyle()
			return
		}
		c.push(func(s *style) { s.link = encodeURL(e.Dest) })
	case token.Image:
		if e.Type == mdflow.LeaveEvent {
			return
		}
		c.imageDepth = 1
		c.imageDst = e.Dest
		c.imageAlt.Reset()
	case token.Custom:
		switch {
		case tasklist.IsTaskListMarker(e):
			// A task belongs to the item even when it has no text runs.
			if item := c.top().item; item != nil && item.kind != kindTodo && len(c.pieces) == 0 {
				item.kind = kindTodo
				item.done = tasklist.Checked(e)
				item.sequence = ""
				c.trimLead = true
				return
			}
			c.addRun(e.Text, c.cur())
		case strikethrough.IsStrikethrough(e):
			c.toggle(e, func(s *style) { s.strike = true })
		case e.Tag.String() == tagHTML:
			c.addRun(e.Text, c.cur())
		default:
			if e.Text != "" && e.Type != mdflow.LeaveEvent {
				c.addRun(e.Text, c.cur())
			}
		}
	}
}

func (c *conv) inlineImage(e mdflow.Event) {
	// Nested images contribute their alt text to the outer caption.
	if e.Node == token.Image {
		if e.Type == mdflow.EnterEvent {
			c.imageDepth++
			return
		}
		c.imageDepth--
		if c.imageDepth > 0 {
			return
		}
		c.pieces = append(c.pieces, piece{image: &node{
			kind: kindImage,
			dest: c.imageDst,
			alt:  c.imageAlt.String(),
		}})
		return
	}
	switch {
	case e.Type == mdflow.TextEvent || e.Type == mdflow.CodeEvent:
		c.imageAlt.WriteString(e.Text)
	case e.Node == token.SoftBreak || e.Node == token.HardBreak:
		c.imageAlt.WriteByte('\n')
	}
}

func (c *conv) toggle(e mdflow.Event, set func(*style)) {
	if e.Type == mdflow.LeaveEvent {
		c.popStyle()
		return
	}
	c.push(set)
}

func (c *conv) cur() style {
	if n := len(c.styles); n > 0 {
		return c.styles[n-1]
	}
	return style{}
}

func (c *conv) push(fn func(*style)) {
	s := c.cur()
	fn(&s)
	c.styles = append(c.styles, s)
}

func (c *conv) popStyle() {
	if len(c.styles) > 0 {
		c.styles = c.styles[:len(c.styles)-1]
	}
}

func (c *conv) addRun(text string, s style) {
	if text == "" {
		return
	}
	if n := len(c.pieces); n > 0 {
		if last := c.pieces[n-1].run; last != nil && last.style == s {
			// Keep a single event's string as-is. Only contiguous parts of
			// the same run share the builder, starting on the second part.
			if c.runText.Len() == 0 {
				c.runText.WriteString(last.text)
			}
			c.runText.WriteString(text)
			last.text = c.runText.String()
			return
		}
	}
	c.runText.Reset()
	c.pieces = append(c.pieces, piece{run: &run{text: text, style: s}})
}

func trimMarkerSpace(s string) string {
	if s == "" {
		return s
	}
	if s[0] == ' ' || s[0] == '\t' {
		return s[1:]
	}
	return s
}

func encodeURL(raw string) string {
	if raw == "" {
		return ""
	}
	return strings.ReplaceAll(url.QueryEscape(raw), "+", "%20")
}

type builder struct {
	doc    Document
	boards []WhiteboardSyntax
	n      int
}

func build(root *node) Result {
	b := &builder{doc: Document{
		FirstLevelBlockIDs: []string{},
		Blocks:             []Block{},
	}}
	for _, ch := range root.children {
		b.emit(ch, "")
	}
	return Result{Document: b.doc, Whiteboards: b.boards}
}

func (b *builder) nextID() string {
	b.n++
	return "b" + strconv.Itoa(b.n)
}

func (b *builder) emit(n *node, parent string) string {
	id := b.nextID()
	block := Block{BlockID: id, ParentID: parent, BlockType: blockTypeOf(n)}
	switch n.kind {
	case kindText:
		block.Text = renderText(n, false)
	case kindHeading:
		setHeading(&block, n)
	case kindBullet:
		block.Bullet = renderText(n, false)
	case kindOrdered:
		block.Ordered = renderText(n, false)
	case kindTodo:
		block.Todo = renderText(n, false)
	case kindCode:
		block.Code = renderText(n, true)
	case kindQuote:
		block.Quote = renderText(n, false)
	case kindQuoteContainer:
		block.QuoteContainer = &QuoteContainer{}
	case kindDivider:
		block.Divider = &Divider{}
	case kindImage:
		block.Image = &Image{}
		if n.alt != "" {
			block.Image.Caption = &Caption{Content: n.alt}
		}
		if n.dest != "" {
			b.doc.BlockIDToImageURLs = append(b.doc.BlockIDToImageURLs, BlockImageURL{
				BlockID: id, ImageURL: n.dest,
			})
		}
	case kindTable:
		block.Table = &Table{
			Cells: []string{},
			Property: &TableProperty{
				RowSize:      n.rows,
				ColumnSize:   n.cols,
				HeaderRow:    n.header,
				HeaderColumn: false,
			},
		}
	case kindCell:
		block.TableCell = &TableCell{}
	case kindBoard:
		block.Board = &Board{}
		b.boards = append(b.boards, WhiteboardSyntax{
			BlockID:      id,
			PlantUMLCode: n.code,
			StyleType:    BoardStyleNodes,
			SyntaxType:   n.syntax,
			DiagramType:  DiagramAuto,
		})
	}
	idx := len(b.doc.Blocks)
	b.doc.Blocks = append(b.doc.Blocks, block)
	if parent == "" {
		b.doc.FirstLevelBlockIDs = append(b.doc.FirstLevelBlockIDs, id)
	}
	for _, ch := range n.children {
		cid := b.emit(ch, id)
		b.doc.Blocks[idx].Children = append(b.doc.Blocks[idx].Children, cid)
		if n.kind == kindTable {
			b.doc.Blocks[idx].Table.Cells = append(b.doc.Blocks[idx].Table.Cells, cid)
		}
	}
	return id
}

func blockTypeOf(n *node) int {
	switch n.kind {
	case kindHeading:
		if n.level >= 1 && n.level <= 6 {
			return BlockHeading1 + n.level - 1
		}
		return BlockText
	case kindBullet:
		return BlockBullet
	case kindOrdered:
		return BlockOrdered
	case kindTodo:
		return BlockTodo
	case kindCode:
		return BlockCode
	case kindQuote:
		return BlockQuote
	case kindQuoteContainer:
		return BlockQuoteContainer
	case kindDivider:
		return BlockDivider
	case kindImage:
		return BlockImage
	case kindTable:
		return BlockTable
	case kindCell:
		return BlockTableCell
	case kindBoard:
		return BlockBoard
	default:
		return BlockText
	}
}

func setHeading(block *Block, n *node) {
	text := renderText(n, false)
	switch n.level {
	case 1:
		block.Heading1 = text
	case 2:
		block.Heading2 = text
	case 3:
		block.Heading3 = text
	case 4:
		block.Heading4 = text
	case 5:
		block.Heading5 = text
	case 6:
		block.Heading6 = text
	default:
		block.Text = text
		block.BlockType = BlockText
	}
}

func renderText(n *node, code bool) *Text {
	text := &Text{Elements: renderRuns(n)}
	if code {
		wrap := false
		style := &TextStyle{Wrap: &wrap}
		if n.language > 0 {
			style.Language = n.language
		}
		text.Style = style
		return text
	}
	align := n.align
	if align == 0 {
		align = AlignLeft
	}
	folded := false
	style := &TextStyle{Align: align, Folded: &folded}
	if n.kind == kindOrdered && n.sequence != "" {
		style.Sequence = n.sequence
	}
	if n.kind == kindTodo {
		done := n.done
		style.Done = &done
	}
	text.Style = style
	return text
}

func renderRuns(n *node) []TextElement {
	runs := n.runs
	if n.kind == kindCode {
		runs = []run{{text: n.code}}
	}
	if len(runs) == 0 {
		runs = []run{{}}
	}
	out := make([]TextElement, len(runs))
	for i, r := range runs {
		out[i] = TextElement{TextRun: &TextRun{
			Content: r.text,
			TextElementStyle: &TextElementStyle{
				Bold:          r.style.bold,
				Italic:        r.style.italic,
				Strikethrough: r.style.strike,
				Underline:     false,
				InlineCode:    r.style.code,
				Link:          linkOf(r.style.link),
			},
		}}
	}
	return out
}

func linkOf(enc string) *Link {
	if enc == "" {
		return nil
	}
	return &Link{URL: enc}
}
