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

func mdastJSON(src string, root *mdNode) ([]byte, error) {
	w := mdastWriter{size: len(src), starts: []int{0}}
	drive.EachSourceLine(src, func(line string, start, end int) bool {
		if end > start+len(line) {
			w.starts = append(w.starts, end)
		}
		return true
	})
	node := map[string]any{
		"type":     "root",
		"children": w.flow(root.children),
	}
	w.putPos(node, Range{Start: 0, End: len(src)})
	return json.Marshal(node)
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

func (w *mdastWriter) block(n *mdNode) map[string]any {
	switch n.ev.Node {
	case token.Heading:
		level := n.ev.Level
		if level < 1 {
			level = 1
		}
		if level > 6 {
			level = 6
		}
		m := map[string]any{
			"type":     "heading",
			"depth":    level,
			"children": w.phrasing(n.children),
		}
		w.putPos(m, n.ev.Source)
		return m
	case token.Paragraph:
		m := map[string]any{
			"type":     "paragraph",
			"children": w.phrasing(n.children),
		}
		w.putPos(m, n.ev.Source)
		return m
	case token.CodeBlock:
		lang, meta := splitInfo(n.ev.Info)
		m := map[string]any{
			"type":  "code",
			"lang":  nil,
			"meta":  nil,
			"value": literalBody(n),
		}
		if lang != "" {
			m["lang"] = lang
		}
		if meta != "" {
			m["meta"] = meta
		}
		w.putPos(m, n.ev.Source)
		return m
	case token.ThematicBreak:
		m := map[string]any{"type": "thematicBreak"}
		w.putPos(m, n.ev.Source)
		return m
	case token.Blockquote:
		m := map[string]any{
			"type":     "blockquote",
			"children": w.flow(n.children),
		}
		w.putPos(m, n.ev.Source)
		return m
	case token.List:
		var start any
		if n.ev.Ordered {
			start = n.ev.Start
		}
		m := map[string]any{
			"type":     "list",
			"ordered":  n.ev.Ordered,
			"start":    start,
			"spread":   !n.ev.Tight,
			"children": w.items(n),
		}
		w.putPos(m, n.ev.Source)
		return m
	case token.CustomLeaf:
		if n.ev.Tag == rawBlockTag {
			m := map[string]any{"type": "html", "value": literalBody(n)}
			w.putPos(m, n.ev.Source)
			return m
		}
		m := map[string]any{
			"type":     "paragraph",
			"children": w.phrasing(n.children),
		}
		w.putPos(m, n.ev.Source)
		return m
	case token.CustomContainer:
		if n.ev.Tag == extTableTag {
			return w.table(n)
		}
		return w.transparent(n)
	default:
		return nil
	}
}

func (w *mdastWriter) items(list *mdNode) []any {
	out := make([]any, 0, len(list.children))
	for _, item := range list.children {
		if item.ev.Node != token.ListItem {
			continue
		}
		checked, isTask := taskChecked(item)
		children := item.children
		if isTask {
			children = skipTaskMarker(children)
		}
		m := map[string]any{
			"type":     "listItem",
			"spread":   !list.ev.Tight,
			"children": w.flow(children),
		}
		if isTask {
			m["checked"] = checked
		}
		w.putPos(m, item.ev.Source)
		out = append(out, m)
	}
	return out
}

const taskMarkerName = "github.com/Wenrh2004/mdflow/extension/tasklist.task_list_marker"

func taskChecked(item *mdNode) (checked bool, ok bool) {
	if len(item.children) == 0 || item.children[0].ev.Node != token.Paragraph {
		return false, false
	}
	para := item.children[0]
	if len(para.children) == 0 || !isTaskMarker(para.children[0].ev) {
		return false, false
	}
	text := para.children[0].ev.Text
	return len(text) >= 2 && (text[1] == 'x' || text[1] == 'X'), true
}

func isTaskMarker(e Event) bool {
	return e.Node == token.Custom && e.IsAtomic() && e.Tag != token.NoTag && e.Tag.String() == taskMarkerName
}

func skipTaskMarker(blocks []*mdNode) []*mdNode {
	if len(blocks) == 0 || blocks[0].ev.Node != token.Paragraph {
		return blocks
	}
	para := blocks[0]
	if len(para.children) == 0 || !isTaskMarker(para.children[0].ev) {
		return blocks
	}
	kids := para.children[1:]
	if len(kids) > 0 && kids[0].ev.Type == TextEvent {
		kids[0].ev.Text = strings.TrimPrefix(kids[0].ev.Text, " ")
	}
	clone := *para
	clone.children = kids
	out := make([]*mdNode, len(blocks))
	copy(out, blocks)
	out[0] = &clone
	return out
}

func (w *mdastWriter) table(n *mdNode) map[string]any {
	rows := tableNodeRows(n)
	align := make([]any, 0)
	if len(rows) > 0 {
		for _, cell := range rows[0] {
			align = append(align, alignJSON(cell.ev.Align))
		}
	}
	body := make([]any, 0, len(rows))
	for _, row := range rows {
		cells := make([]any, 0, len(row))
		for _, cell := range row {
			cm := map[string]any{
				"type":     "tableCell",
				"children": w.phrasing(cell.children),
			}
			w.putPos(cm, cell.ev.Source)
			cells = append(cells, cm)
		}
		rm := map[string]any{"type": "tableRow", "children": cells}
		body = append(body, rm)
	}
	m := map[string]any{
		"type":     "table",
		"align":    align,
		"children": body,
	}
	w.putPos(m, n.ev.Source)
	return m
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

func (w *mdastWriter) transparent(n *mdNode) map[string]any {
	// A container the exporter does not name still has to contribute its
	// blocks. Returning the first block would drop the rest, so a synthetic
	// blockquote keeps them in reading order without inventing a node type.
	kids := w.flow(n.children)
	if len(kids) == 1 {
		if m, ok := kids[0].(map[string]any); ok {
			return m
		}
	}
	if len(kids) == 0 && n.ev.Literal {
		m := map[string]any{"type": "paragraph", "children": w.phrasing(n.children)}
		w.putPos(m, n.ev.Source)
		return m
	}
	m := map[string]any{"type": "blockquote", "children": kids}
	w.putPos(m, n.ev.Source)
	return m
}

func (w *mdastWriter) phrasing(nodes []*mdNode) []any {
	out := make([]any, 0, len(nodes))
	// Soft breaks and transparent extensions can split a single mdast text
	// node across many events. Build it once and keep its whole source range.
	var text strings.Builder
	var span Range
	flush := func() {
		if text.Len() != 0 {
			m := map[string]any{"type": "text", "value": text.String()}
			w.putPos(m, span)
			out = append(out, m)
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
				w.putPos(m, n.ev.Source)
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

func (w *mdastWriter) inline(n *mdNode) map[string]any {
	if n.ev.Type == CodeEvent {
		return map[string]any{"type": "inlineCode", "value": n.ev.Text}
	}
	switch n.ev.Node {
	case token.HardBreak:
		return map[string]any{"type": "break"}
	case token.Emph:
		return map[string]any{"type": "emphasis", "children": w.phrasing(n.children)}
	case token.Strong:
		return map[string]any{"type": "strong", "children": w.phrasing(n.children)}
	case token.Link:
		return map[string]any{
			"type":     "link",
			"url":      n.ev.Dest,
			"title":    titleJSON(n.ev.Title),
			"children": w.phrasing(n.children),
		}
	case token.Image:
		return map[string]any{
			"type":  "image",
			"url":   n.ev.Dest,
			"title": titleJSON(n.ev.Title),
			"alt":   plainAlt(n.children),
		}
	case token.Custom:
		switch n.ev.Tag {
		case extStrikeTag:
			return map[string]any{"type": "delete", "children": w.phrasing(n.children)}
		case rawInlineTag:
			return map[string]any{"type": "html", "value": n.ev.Text}
		}
	}
	return nil
}

func titleJSON(title string) any {
	if title == "" {
		return nil
	}
	return title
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

func (w *mdastWriter) putPos(m map[string]any, r Range) {
	if r.Start < 0 || r.End < r.Start || r.End > w.size || r == (Range{}) {
		return
	}
	m["position"] = mdastPosition{Start: w.point(r.Start), End: w.point(r.End)}
}
