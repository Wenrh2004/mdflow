package mdflow

import (
	"html"
	"strconv"
	"strings"

	htmlrenderer "github.com/Wenrh2004/mdflow/renderer/html"
	"github.com/Wenrh2004/mdflow/token"
)

// ApplyPatches applies operations in order and returns the represented HTML.
// Pass the durable history followed by at most one current provisional batch.
func ApplyPatches(ops []Patch) string {
	var roots, stack []*patchNode
	nodes := make(map[int]*patchNode)
	var tail string
	hasTail := false
	for _, op := range ops {
		switch op.Op {
		case PatchOpOpen:
			n := &patchNode{spec: op}
			nodes[op.ID] = n
			if len(stack) == 0 {
				roots = append(roots, n)
			} else {
				parent := stack[len(stack)-1]
				parent.children = append(parent.children, n)
			}
			stack = append(stack, n)
		case PatchOpAppend:
			if n := nodes[op.ID]; n != nil && !n.closed {
				n.body.WriteString(op.HTML)
			}
		case PatchOpPatch:
			if n := nodes[op.ID]; n != nil {
				n.update(op)
			}
		case PatchOpClose:
			if len(stack) > 0 && stack[len(stack)-1].spec.ID == op.ID {
				n := stack[len(stack)-1]
				n.update(op)
				n.closed = true
				stack = stack[:len(stack)-1]
			}
		case PatchOpReplaceTail:
			tail, hasTail = op.HTML, true
		}
	}
	var out strings.Builder
	for _, n := range roots {
		n.write(&out, false, hasTail)
	}
	out.WriteString(tail)
	return out.String()
}

type patchNode struct {
	spec     Patch
	body     strings.Builder
	children []*patchNode
	closed   bool
}

func (n *patchNode) update(op Patch) {
	if !n.closed && op.Kind != "" && op.Kind != n.spec.Kind {
		n.spec.Kind, n.spec.Attrs = op.Kind, Attrs{}
	}
	a, b := &n.spec.Attrs, op.Attrs
	if b.Tight != nil {
		a.Tight = b.Tight
	}
	a.Newline = a.Newline || b.Newline
	a.BreakAfter = a.BreakAfter || b.BreakAfter
	if n.closed {
		return
	}
	a.Ordered = a.Ordered || b.Ordered
	a.Header = a.Header || b.Header
	a.Container = a.Container || b.Container
	a.XHTML = a.XHTML || b.XHTML
	a.Suppressed = a.Suppressed || b.Suppressed
	if b.Start != 0 {
		a.Start = b.Start
	}
	if b.Level != 0 {
		a.Level = b.Level
	}
	if b.Info != "" {
		a.Info = b.Info
	}
	if b.ID != "" {
		a.ID = b.ID
	}
	if b.Language != "" {
		a.Language = b.Language
	}
	if b.Align != "" {
		a.Align = b.Align
	}
	if b.Tag != "" {
		a.Tag = b.Tag
	}
	if b.Prefix != "" {
		a.Prefix = b.Prefix
	}
	if b.Suffix != "" {
		a.Suffix = b.Suffix
	}
}

func (n *patchNode) write(out *strings.Builder, tight, hasTail bool) {
	if n.spec.Attrs.Suppressed {
		return
	}
	open, close := patchWrappers(n.spec, tight)
	out.WriteString(open)
	if !patchContainer(n.spec) {
		out.WriteString(n.body.String())
	}
	var layout patchFrame
	for _, child := range n.children {
		if child.spec.Attrs.Suppressed {
			continue
		}
		if n.spec.Kind == "list_item" {
			if !n.spec.Attrs.Newline || layout.children > 0 {
				writeItemBoundary(out, &layout, tight, child.spec.Kind)
			}
			layout.child(child.spec.Kind)
		}
		child.write(out, n.spec.Kind == "list" && patchTight(n.spec) || n.spec.Kind == "list_item" && tight, hasTail)
	}
	if n.closed || !hasTail {
		out.WriteString(close)
	}
}

func writeItemBoundary(out *strings.Builder, item *patchFrame, tight bool, kind string) {
	if item.children == 0 && (!tight || kind != "paragraph") || item.children > 0 && tight && item.lastKind == "paragraph" {
		out.WriteByte('\n')
	}
}

func patchTight(p Patch) bool { return p.Attrs.Tight == nil || *p.Attrs.Tight }

func patchContainer(p Patch) bool {
	switch p.Kind {
	case "blockquote", "list", "list_item", "table", "table_head", "table_body", "table_row":
		return true
	default:
		return p.Attrs.Container
	}
}

func patchWrappers(p Patch, tight bool) (open, close string) {
	a := p.Attrs
	switch p.Kind {
	case "paragraph":
		if tight || a.Tight != nil && *a.Tight {
			if a.BreakAfter {
				return "", "\n"
			}
			return "", ""
		}
		return "<p>", "</p>\n"
	case "heading":
		level := strconv.Itoa(min(max(a.Level, 1), 6))
		if a.ID != "" {
			return "<h" + level + ` id="` + patchEscape.Replace(a.ID) + `">`, "</h" + level + ">\n"
		}
		return "<h" + level + ">", "</h" + level + ">\n"
	case "code_block":
		if a.Language == "" {
			return "<pre><code>", "</code></pre>\n"
		}
		return `<pre><code class="language-` + patchEscape.Replace(a.Language) + `">`, "</code></pre>\n"
	case "thematic_break":
		if a.XHTML {
			return "<hr />\n", ""
		}
		return "<hr>\n", ""
	case "blockquote":
		return "<blockquote>\n", "</blockquote>\n"
	case "list":
		if !a.Ordered {
			return "<ul>\n", "</ul>\n"
		}
		if a.Start == 1 {
			return "<ol>\n", "</ol>\n"
		}
		return `<ol start="` + strconv.Itoa(a.Start) + "\">\n", "</ol>\n"
	case "list_item":
		if a.Newline {
			return "<li>\n", "</li>\n"
		}
		return "<li>", "</li>\n"
	case "table":
		return "<table>\n", "</table>\n"
	case "table_head":
		return "<thead>\n", "</thead>\n"
	case "table_body":
		return "<tbody>\n", "</tbody>\n"
	case "table_row":
		return "<tr>\n", "</tr>\n"
	case "table_cell":
		tag := "td"
		if a.Header {
			tag = "th"
		}
		if a.Align != "" {
			return "<" + tag + ` align="` + a.Align + `">`, "</" + tag + ">\n"
		}
		return "<" + tag + ">", "</" + tag + ">\n"
	default:
		return a.Prefix, a.Suffix
	}
}

var patchEscape = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;")

func isPatchMath(leaf token.Leaf) bool {
	return leaf.Literal && leaf.Tag.String() == "github.com/Wenrh2004/mdflow/extension/math.math_block"
}

func patchEscapeLiteral(leaf token.Leaf, text string) string {
	if isPatchMath(leaf) {
		return html.EscapeString(text)
	}
	return patchEscape.Replace(text)
}

func (p *Parser) patchNode(ev token.BlockEvent) Patch {
	node, tag := ev.Container, ev.Tag
	if ev.Type == token.LeafBlock {
		node, tag = ev.Leaf.Node, ev.Leaf.Tag
	}
	out := Patch{Op: PatchOpOpen, ID: ev.Seq, Kind: node.String()}
	a := &out.Attrs
	switch node {
	case token.List:
		a.Ordered, a.Start = ev.Ordered, ev.Start
	case token.Heading:
		a.Level = ev.Leaf.Level
	case token.ThematicBreak:
		h, ok := p.cfg.Renderer.(*htmlrenderer.Renderer)
		a.XHTML = ok && h.XHTML
	case token.CodeBlock:
		a.Info = ev.Leaf.Info
		end := strings.IndexAny(a.Info, " \t")
		if end < 0 {
			end = len(a.Info)
		}
		a.Language = a.Info[:end]
	case token.CustomContainer, token.CustomLeaf:
		out.Kind = p.cfg.Rules.PatchKind(tag)
		switch out.Kind {
		case "":
			out.Kind, a.Tag = "custom", tag.String()
			if node == token.CustomContainer {
				a.Container = true
				a.Prefix = p.patchRender(ev, nil)
				ev.Type = token.CloseBlock
				a.Suffix = p.patchRender(ev, nil)
			} else if isPatchMath(ev.Leaf) {
				a.Prefix, a.Suffix = `<pre><code class="language-math">`, "</code></pre>\n"
			}
		case "table_cell":
			a.Header = ev.Leaf.Header
			a.Align = [...]string{"", "left", "center", "right"}[ev.Leaf.Align]
		}
	}
	return out
}

func (p *Parser) patchRender(ev token.BlockEvent, inlines []token.Inline) string {
	var out strings.Builder
	p.writeDocumentEvent(&out, ev, inlines)
	return out.String()
}

func (p *Parser) patchBody(node Patch, ev token.BlockEvent, inlines []token.Inline) string {
	switch node.Kind {
	case "paragraph", "heading", "table_cell":
		var out strings.Builder
		p.cfg.Renderer.RenderInlines(&out, inlines)
		return out.String()
	case "code_block":
		return patchEscapeLiteral(ev.Leaf, ev.Leaf.Content)
	case "custom":
		if isPatchMath(ev.Leaf) {
			return patchEscapeLiteral(ev.Leaf, ev.Leaf.Content)
		}
		return p.patchRender(ev, inlines)
	default:
		return ""
	}
}
