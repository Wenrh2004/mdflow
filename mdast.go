package mdflow

import (
	"encoding/json"
	"sort"
	"strings"

	"github.com/Wenrh2004/mdflow/internal/drive"
	"github.com/Wenrh2004/mdflow/token"
)

// Mdast serialises src as mdast-compatible JSON: the syntax tree remark and
// the other unified front ends consume. Block and phrasing nodes carry a
// unist position when the parser recorded a source range. Offsets and columns
// are byte indexes into src, the same indexes as [Range], not JavaScript
// UTF-16 code units.
//
// GFM tables become table, tableRow and tableCell nodes. Strikethrough
// becomes delete. A task-list marker becomes listItem.checked and is left out
// of the item text. Other extension nodes are flattened to their children, or
// to a text node when they carry literal text, so the words are not dropped.
func (p *Parser) Mdast(src string) ([]byte, error) {
	return mdastJSON(src, buildTree(p.EventsWithPositions(src)))
}

// Position queries visit parents and children in different orders. Index the
// start of each line once per export instead of rescanning the source for
// every offset. EachSourceLine keeps CR, LF and CRLF in sync with LineCol.
type mdastWriter struct {
	size   int
	starts []int
}

// Keep fields in the order encoding/json used for sorted map keys. Separate
// shapes make nullable fields explicit without reserving them on every node.
// For children, omitzero preserves [] on empty parents and omits nil on leaves.
type mdastNode struct {
	Children []any         `json:"children,omitzero"`
	Depth    int           `json:"depth,omitempty"`
	Position mdastPosition `json:"position,omitzero"`
	Type     string        `json:"type"`
}

type mdastLiteral struct {
	Position mdastPosition `json:"position,omitzero"`
	Type     string        `json:"type"`
	Value    string        `json:"value"`
}

type mdastCode struct {
	Lang *string `json:"lang"`
	Meta *string `json:"meta"`
	mdastLiteral
}

type mdastLink struct {
	Alt      *string       `json:"alt,omitempty"`
	Children []any         `json:"children,omitzero"`
	Position mdastPosition `json:"position,omitzero"`
	Title    *string       `json:"title"`
	Type     string        `json:"type"`
	URL      string        `json:"url"`
}

type mdastList struct {
	Children []mdastListItem `json:"children"`
	Ordered  bool            `json:"ordered"`
	Position mdastPosition   `json:"position,omitzero"`
	Spread   bool            `json:"spread"`
	Start    *int            `json:"start"`
	Type     string          `json:"type"`
}

type mdastListItem struct {
	Checked  *bool         `json:"checked,omitempty"`
	Children []any         `json:"children"`
	Position mdastPosition `json:"position,omitzero"`
	Spread   bool          `json:"spread"`
	Type     string        `json:"type"`
}

type mdastTable struct {
	Align    []any           `json:"align"`
	Children []mdastTableRow `json:"children"`
	Position mdastPosition   `json:"position,omitzero"`
	Type     string          `json:"type"`
}

type mdastTableRow struct {
	Children []mdastNode `json:"children"`
	Type     string      `json:"type"`
}

func mdastJSON(src string, root *mdNode) ([]byte, error) {
	w := mdastWriter{size: len(src), starts: []int{0}}
	drive.EachSourceLine(src, func(line string, start, end int) bool {
		if end > start+len(line) {
			w.starts = append(w.starts, end)
		}
		return true
	})
	return json.Marshal(mdastNode{
		Type:     "root",
		Children: w.flow(root.children),
		Position: w.position(Range{End: len(src)}),
	})
}

func (w *mdastWriter) flow(nodes []*mdNode) []any {
	out := make([]any, 0, len(nodes))
	for _, n := range nodes {
		if m := w.block(n); m != nil {
			out = append(out, m)
		}
	}
	return out
}

func (w *mdastWriter) block(n *mdNode) any {
	pos := w.position(n.ev.Source)
	switch n.ev.Node {
	case token.Heading:
		return mdastNode{
			Type:     "heading",
			Depth:    min(6, max(1, n.ev.Level)),
			Children: w.phrasing(n.children),
			Position: pos,
		}
	case token.Paragraph, token.CustomLeaf:
		if n.ev.Node == token.CustomLeaf && n.ev.Tag == rawBlockTag {
			return mdastLiteral{Type: "html", Value: literalBody(n), Position: pos}
		}
		return mdastNode{Type: "paragraph", Children: w.phrasing(n.children), Position: pos}
	case token.CodeBlock:
		lang, meta := splitInfo(n.ev.Info)
		return mdastCode{
			Lang:         nullableString(lang),
			Meta:         nullableString(meta),
			mdastLiteral: mdastLiteral{Type: "code", Value: literalBody(n), Position: pos},
		}
	case token.ThematicBreak:
		return mdastNode{Type: "thematicBreak", Position: pos}
	case token.Blockquote:
		return mdastNode{Type: "blockquote", Children: w.flow(n.children), Position: pos}
	case token.List:
		var start *int
		if n.ev.Ordered {
			start = new(n.ev.Start)
		}
		return mdastList{
			Type:     "list",
			Ordered:  n.ev.Ordered,
			Start:    start,
			Spread:   !n.ev.Tight,
			Children: w.items(n),
			Position: pos,
		}
	case token.CustomContainer:
		if n.ev.Tag == extTableTag {
			return w.table(n, pos)
		}
		return w.transparent(n, pos)
	default:
		return nil
	}
}

func (w *mdastWriter) items(list *mdNode) []mdastListItem {
	out := make([]mdastListItem, 0, len(list.children))
	for _, item := range list.children {
		if item.ev.Node != token.ListItem {
			continue
		}
		checked, children := splitTaskMarker(item.children)
		out = append(out, mdastListItem{
			Type:     "listItem",
			Checked:  checked,
			Spread:   !list.ev.Tight,
			Children: w.flow(children),
			Position: w.position(item.ev.Source),
		})
	}
	return out
}

const taskMarkerName = "github.com/Wenrh2004/mdflow/extension/tasklist.task_list_marker"

func isTaskMarker(e Event) bool {
	return e.Node == token.Custom && e.IsAtomic() && e.Tag != token.NoTag && e.Tag.String() == taskMarkerName
}

func splitTaskMarker(blocks []*mdNode) (*bool, []*mdNode) {
	if len(blocks) == 0 || blocks[0].ev.Node != token.Paragraph {
		return nil, blocks
	}
	para := blocks[0]
	if len(para.children) == 0 || !isTaskMarker(para.children[0].ev) {
		return nil, blocks
	}
	text := para.children[0].ev.Text
	checked := len(text) >= 2 && (text[1] == 'x' || text[1] == 'X')
	kids := para.children[1:]
	if len(kids) > 0 && kids[0].ev.Type == TextEvent {
		kids[0].ev.Text = strings.TrimPrefix(kids[0].ev.Text, " ")
	}
	clone := *para
	clone.children = kids
	out := make([]*mdNode, len(blocks))
	copy(out, blocks)
	out[0] = &clone
	return &checked, out
}

func (w *mdastWriter) table(n *mdNode, pos mdastPosition) mdastTable {
	rows := tableNodeRows(n)
	var header []*mdNode
	if len(rows) > 0 {
		header = rows[0]
	}
	table := mdastTable{
		Type:     "table",
		Align:    make([]any, len(header)),
		Children: make([]mdastTableRow, len(rows)),
		Position: pos,
	}
	for i, cell := range header {
		table.Align[i] = alignJSON(cell.ev.Align)
	}
	for i, row := range rows {
		cells := make([]mdastNode, len(row))
		for j, cell := range row {
			cells[j] = mdastNode{
				Type:     "tableCell",
				Children: w.phrasing(cell.children),
				Position: w.position(cell.ev.Source),
			}
		}
		table.Children[i] = mdastTableRow{Type: "tableRow", Children: cells}
	}
	return table
}

func alignJSON(a token.Align) any {
	switch a {
	case token.AlignLeft:
		return "left"
	case token.AlignRight:
		return "right"
	case token.AlignCenter:
		return "center"
	default:
		return nil
	}
}

func (w *mdastWriter) transparent(n *mdNode, pos mdastPosition) any {
	// A container the exporter does not name still has to contribute its
	// blocks. Returning the first block would drop the rest, so a synthetic
	// blockquote keeps them in reading order without inventing a node type.
	kids := w.flow(n.children)
	if len(kids) == 1 {
		return kids[0]
	}
	if len(kids) == 0 && n.ev.Literal {
		return mdastNode{Type: "paragraph", Children: w.phrasing(n.children), Position: pos}
	}
	return mdastNode{Type: "blockquote", Children: kids, Position: pos}
}

func (w *mdastWriter) phrasing(nodes []*mdNode) []any {
	out := make([]any, 0, len(nodes))
	// Soft breaks and transparent extensions can split a single mdast text
	// node across many events. Build it once and keep its whole source range.
	var text strings.Builder
	var span Range
	flush := func() {
		if text.Len() != 0 {
			out = append(out, mdastLiteral{Type: "text", Value: text.String(), Position: w.position(span)})
			text.Reset()
		}
	}
	var emit func(*mdNode)
	emit = func(n *mdNode) {
		var value string
		switch {
		case n.ev.Type == TextEvent:
			value = n.ev.Text
		case n.ev.Node == token.SoftBreak:
			value = "\n"
		case n.ev.Node == token.Custom && n.ev.IsAtomic() && n.ev.Tag != rawInlineTag:
			value = n.ev.Text
		default:
			if m := w.inline(n); m != nil {
				flush()
				out = append(out, m)
			} else {
				for _, child := range n.children {
					emit(child)
				}
			}
			return
		}
		if value != "" {
			if text.Len() == 0 {
				span.Start = n.ev.Source.Start
			}
			span.End = n.ev.Source.End
			text.WriteString(value)
		}
	}
	for _, n := range nodes {
		emit(n)
	}
	flush()
	return out
}

func (w *mdastWriter) inline(n *mdNode) any {
	pos := w.position(n.ev.Source)
	if n.ev.Type == CodeEvent {
		return mdastLiteral{Type: "inlineCode", Value: n.ev.Text, Position: pos}
	}
	switch n.ev.Node {
	case token.HardBreak:
		return mdastNode{Type: "break", Position: pos}
	case token.Emph:
		return mdastNode{Type: "emphasis", Children: w.phrasing(n.children), Position: pos}
	case token.Strong:
		return mdastNode{Type: "strong", Children: w.phrasing(n.children), Position: pos}
	case token.Link, token.Image:
		link := mdastLink{URL: n.ev.Dest, Title: nullableString(n.ev.Title), Position: pos}
		if n.ev.Node == token.Image {
			link.Type = "image"
			link.Alt = new(plainAlt(n.children))
		} else {
			link.Type = "link"
			link.Children = w.phrasing(n.children)
		}
		return link
	case token.Custom:
		switch n.ev.Tag {
		case extStrikeTag:
			return mdastNode{Type: "delete", Children: w.phrasing(n.children), Position: pos}
		case rawInlineTag:
			return mdastLiteral{Type: "html", Value: n.ev.Text, Position: pos}
		}
	}
	return nil
}

func nullableString(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func plainAlt(nodes []*mdNode) string {
	var b strings.Builder
	var walk func([]*mdNode)
	walk = func(ns []*mdNode) {
		for _, n := range ns {
			switch {
			case n.ev.Type == TextEvent || n.ev.Type == CodeEvent:
				b.WriteString(n.ev.Text)
			case n.ev.Node == token.SoftBreak || n.ev.Node == token.HardBreak:
				b.WriteByte('\n')
			default:
				if n.ev.IsAtomic() && n.ev.Text != "" && n.ev.Tag != rawInlineTag {
					b.WriteString(n.ev.Text)
				}
				walk(n.children)
			}
		}
	}
	walk(nodes)
	return b.String()
}

type mdastPoint struct {
	Column int `json:"column"`
	Line   int `json:"line"`
	Offset int `json:"offset"`
}

type mdastPosition struct {
	End   mdastPoint `json:"end"`
	Start mdastPoint `json:"start"`
}

func (w *mdastWriter) point(offset int) mdastPoint {
	line := sort.Search(len(w.starts), func(i int) bool { return w.starts[i] > offset })
	return mdastPoint{Line: line, Column: offset - w.starts[line-1] + 1, Offset: offset}
}

func (w *mdastWriter) position(r Range) mdastPosition {
	if r.Start < 0 || r.End < r.Start || r.End > w.size || r == (Range{}) {
		return mdastPosition{}
	}
	return mdastPosition{Start: w.point(r.Start), End: w.point(r.End)}
}
