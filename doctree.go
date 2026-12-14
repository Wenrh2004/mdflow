package mdflow

import "iter"

// mdNode is the temporary tree Markdown and mdast build from the flat event
// stream. The parser still does not allocate one; this exists only for the
// exporters, which need parent and sibling relationships the stream does not
// carry (emphasis markers, list tightness, autolinks).
type mdNode struct {
	ev       Event
	text     string
	parent   *mdNode
	children []*mdNode
}

func buildTree(seq iter.Seq[Event]) *mdNode {
	root := &mdNode{}
	stack := []*mdNode{root}
	for e := range seq {
		parent := stack[len(stack)-1]
		switch e.Type {
		case EnterEvent:
			n := &mdNode{ev: e, parent: parent}
			parent.children = append(parent.children, n)
			if !e.IsAtomic() {
				stack = append(stack, n)
			}
		case LeaveEvent:
			if len(stack) > 1 {
				stack = stack[:len(stack)-1]
			}
		default:
			parent.children = append(parent.children, &mdNode{ev: e, text: e.Text, parent: parent})
		}
	}
	return root
}

func (n *mdNode) soleChild() bool {
	return n.parent != nil && len(n.parent.children) == 1
}

func (n *mdNode) firstChild() bool {
	return n.parent != nil && len(n.parent.children) > 0 && n.parent.children[0] == n
}

func literalBody(n *mdNode) string {
	var b []byte
	for _, c := range n.children {
		if c.ev.Type == TextEvent || c.ev.Type == CodeEvent {
			b = append(b, c.text...)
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
