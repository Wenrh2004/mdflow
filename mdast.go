package mdflow

import (
	"encoding/json"
	"strings"

	"github.com/Wenrh2004/mdflow/token"
)

// Mdast serialises src as mdast-compatible JSON. See [Parser.Mdast].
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

func mdastJSON(src string, root *mdNode) ([]byte, error) {
	node := map[string]any{
		"type":     "root",
		"children": mdastFlow(src, root.children),
	}
	putPos(node, src, Range{Start: 0, End: len(src)})
	return json.Marshal(node)
}

func mdastFlow(src string, nodes []*mdNode) []any {
	out := make([]any, 0, len(nodes))
	for _, n := range nodes {
		if m := mdastBlock(src, n); m != nil {
			out = append(out, m)
		}
	}
	return out
}

func mdastBlock(src string, n *mdNode) map[string]any {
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
			"children": mdastPhrasing(src, n.children),
		}
		putPos(m, src, n.ev.Source)
		return m
	case token.Paragraph:
		m := map[string]any{
			"type":     "paragraph",
			"children": mdastPhrasing(src, n.children),
		}
		putPos(m, src, n.ev.Source)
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
		putPos(m, src, n.ev.Source)
		return m
	case token.ThematicBreak:
		m := map[string]any{"type": "thematicBreak"}
		putPos(m, src, n.ev.Source)
		return m
	case token.Blockquote:
		m := map[string]any{
			"type":     "blockquote",
			"children": mdastFlow(src, n.children),
		}
		putPos(m, src, n.ev.Source)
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
			"children": mdastItems(src, n),
		}
		putPos(m, src, n.ev.Source)
		return m
	case token.CustomLeaf:
		if n.ev.Literal {
			m := map[string]any{"type": "html", "value": literalBody(n)}
			putPos(m, src, n.ev.Source)
			return m
		}
		m := map[string]any{
			"type":     "paragraph",
			"children": mdastPhrasing(src, n.children),
		}
		putPos(m, src, n.ev.Source)
		return m
	case token.CustomContainer:
		if n.ev.Tag == extTableTag {
			return mdastTable(src, n)
		}
		return mdastTransparent(src, n)
	default:
		return nil
	}
}

func mdastItems(src string, list *mdNode) []any {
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
			"children": mdastFlow(src, children),
		}
		if isTask {
			m["checked"] = checked
		}
		putPos(m, src, item.ev.Source)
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
		kids[0].text = strings.TrimPrefix(kids[0].text, " ")
	}
	clone := *para
	clone.children = kids
	out := make([]*mdNode, len(blocks))
	copy(out, blocks)
	out[0] = &clone
	return out
}

func mdastTable(src string, n *mdNode) map[string]any {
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
				"children": mdastPhrasing(src, cell.children),
			}
			putPos(cm, src, cell.ev.Source)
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
	putPos(m, src, n.ev.Source)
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

func mdastTransparent(src string, n *mdNode) map[string]any {
	// A container the exporter does not name still has to contribute its
	// blocks. Returning the first block would drop the rest, so a synthetic
	// blockquote keeps them in reading order without inventing a node type.
	kids := mdastFlow(src, n.children)
	if len(kids) == 1 {
		if m, ok := kids[0].(map[string]any); ok {
			return m
		}
	}
	if len(kids) == 0 && n.ev.Literal {
		m := map[string]any{"type": "html", "value": literalBody(n)}
		putPos(m, src, n.ev.Source)
		return m
	}
	m := map[string]any{"type": "blockquote", "children": kids}
	putPos(m, src, n.ev.Source)
	return m
}

func mdastPhrasing(src string, nodes []*mdNode) []any {
	out := make([]any, 0, len(nodes))
	for _, n := range nodes {
		out = appendPhrasing(out, src, n)
	}
	return out
}

func appendPhrasing(dst []any, src string, n *mdNode) []any {
	switch n.ev.Type {
	case TextEvent:
		return appendText(dst, n.text, mdastPos(src, n.ev.Source))
	case CodeEvent:
		m := map[string]any{"type": "inlineCode", "value": n.text}
		putPos(m, src, n.ev.Source)
		return append(dst, m)
	}
	switch n.ev.Node {
	case token.SoftBreak:
		return appendText(dst, "\n", nil)
	case token.HardBreak:
		m := map[string]any{"type": "break"}
		putPos(m, src, n.ev.Source)
		return append(dst, m)
	case token.Emph:
		m := map[string]any{"type": "emphasis", "children": mdastPhrasing(src, n.children)}
		putPos(m, src, n.ev.Source)
		return append(dst, m)
	case token.Strong:
		m := map[string]any{"type": "strong", "children": mdastPhrasing(src, n.children)}
		putPos(m, src, n.ev.Source)
		return append(dst, m)
	case token.Link:
		m := map[string]any{
			"type":     "link",
			"url":      n.ev.Dest,
			"title":    titleJSON(n.ev.Title),
			"children": mdastPhrasing(src, n.children),
		}
		putPos(m, src, n.ev.Source)
		return append(dst, m)
	case token.Image:
		m := map[string]any{
			"type":  "image",
			"url":   n.ev.Dest,
			"title": titleJSON(n.ev.Title),
			"alt":   plainAlt(n.children),
		}
		putPos(m, src, n.ev.Source)
		return append(dst, m)
	case token.Custom:
		if n.ev.Tag == extStrikeTag {
			m := map[string]any{"type": "delete", "children": mdastPhrasing(src, n.children)}
			putPos(m, src, n.ev.Source)
			return append(dst, m)
		}
		if n.ev.Tag == rawInlineTag || (n.ev.IsAtomic() && looksLikeHTML(n.ev.Text)) {
			m := map[string]any{"type": "html", "value": n.ev.Text}
			putPos(m, src, n.ev.Source)
			return append(dst, m)
		}
		if n.ev.IsAtomic() {
			return appendText(dst, n.ev.Text, mdastPos(src, n.ev.Source))
		}
		for _, c := range n.children {
			dst = appendPhrasing(dst, src, c)
		}
		return dst
	default:
		for _, c := range n.children {
			dst = appendPhrasing(dst, src, c)
		}
		return dst
	}
}

func looksLikeHTML(s string) bool {
	return strings.HasPrefix(s, "<") && strings.HasSuffix(s, ">")
}

func titleJSON(title string) any {
	if title == "" {
		return nil
	}
	return title
}

func appendText(dst []any, value string, pos map[string]any) []any {
	if value == "" {
		return dst
	}
	if len(dst) > 0 {
		if m, ok := dst[len(dst)-1].(map[string]any); ok && m["type"] == "text" {
			m["value"] = m["value"].(string) + value
			delete(m, "position")
			return dst
		}
	}
	m := map[string]any{"type": "text", "value": value}
	if pos != nil {
		m["position"] = pos
	}
	return append(dst, m)
}

func plainAlt(nodes []*mdNode) string {
	var b strings.Builder
	var walk func([]*mdNode)
	walk = func(ns []*mdNode) {
		for _, n := range ns {
			switch {
			case n.ev.Type == TextEvent || n.ev.Type == CodeEvent:
				b.WriteString(n.text)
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

func putPos(m map[string]any, src string, r Range) {
	if p := mdastPos(src, r); p != nil {
		m["position"] = p
	}
}

func mdastPos(src string, r Range) map[string]any {
	if r.Start < 0 || r.End < r.Start || r.End > len(src) {
		return nil
	}
	if r.Start == 0 && r.End == 0 {
		return nil
	}
	sl, sc := LineCol(src, r.Start)
	el, ec := LineCol(src, r.End)
	return map[string]any{
		"start": map[string]any{"line": sl, "column": sc, "offset": r.Start},
		"end":   map[string]any{"line": el, "column": ec, "offset": r.End},
	}
}
