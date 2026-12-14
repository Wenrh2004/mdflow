package mdflow

import (
	"iter"

	"github.com/Wenrh2004/mdflow/token"
)

// mdNode is the temporary tree Markdown and mdast build from the flat event
// stream. The parser still does not allocate one; this exists only for the
// exporters, which need parent and sibling relationships the stream does not
// carry (emphasis markers, list tightness, item numbering).
type mdNode struct {
	ev       Event
	parent   *mdNode
	index    int // index in parent.children
	listRun  int // immediately preceding sibling lists of the same kind
	children []*mdNode
}

func buildTree(seq iter.Seq[Event]) *mdNode {
	root := &mdNode{}
	stack := []*mdNode{root}
	for e := range seq {
		parent := stack[len(stack)-1]
		if e.Type == LeaveEvent {
			if len(stack) > 1 {
				// Paired inlines carry separate opening and closing ranges.
				// An exported node spans both, including the destination of a link.
				parent.ev.Source.End = max(parent.ev.Source.End, e.Source.End)
				stack = stack[:len(stack)-1]
			}
			continue
		}
		n := &mdNode{ev: e, parent: parent, index: len(parent.children)}
		if e.Node == token.List && n.index > 0 {
			prev := parent.children[n.index-1]
			if prev.ev.Node == token.List && prev.ev.Ordered == e.Ordered {
				n.listRun = prev.listRun + 1
			}
		}
		parent.children = append(parent.children, n)
		if e.Type == EnterEvent && !e.IsAtomic() {
			stack = append(stack, n)
		}
	}
	return root
}

func (n *mdNode) soleChild() bool {
	return n.parent != nil && len(n.parent.children) == 1
}

func (n *mdNode) firstChild() bool {
	return n.parent != nil && n.index == 0
}

func literalBody(n *mdNode) string {
	var b []byte
	for _, c := range n.children {
		if c.ev.Type == TextEvent || c.ev.Type == CodeEvent {
			b = append(b, c.ev.Text...)
		}
	}
	return string(b)
}

// splitInfo splits a code-fence info string into the language word and the
// remainder mdast calls meta. Both are empty when info is empty.
func splitInfo(info string) (lang, meta string) {
	i := 0
	for i < len(info) && info[i] != ' ' && info[i] != '\t' {
		i++
	}
	if i == 0 {
		return "", ""
	}
	lang = info[:i]
	for i < len(info) && (info[i] == ' ' || info[i] == '\t') {
		i++
	}
	return lang, info[i:]
}
