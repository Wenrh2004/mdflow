package parser

import (
	"strings"

	"github.com/Wenrh2004/mdflow/internal/drive"
	"github.com/Wenrh2004/mdflow/token"
)

// ---- events and stack ----

// Emit appends a block event to the current batch, stamping it with the next
// document ordinal. It is how a [Finalise] turns a closed accumulating leaf into
// output: a table finaliser emits its container-open, row, cell and
// container-close events in order, and the core neither knows nor cares what
// tree they describe.
func (s *BlockState) Emit(ev token.BlockEvent) { s.emit(ev) }

func (s *BlockState) emit(ev token.BlockEvent) {
	if p := s.positions; p != nil {
		p.record(s.seq+len(s.held), ev)
	}
	if s.holdingLists || s.holdingQuote {
		s.held = append(s.held, ev)
		return
	}
	ev.Seq = s.seq
	s.seq++
	s.events = append(s.events, ev)
}

func (s *BlockState) top() *container {
	if len(s.stack) == 0 {
		return nil
	}
	return &s.stack[len(s.stack)-1]
}

func (s *BlockState) pushContainer(c container) {
	s.noteDirectChild()
	if c.quoted {
		s.holdingQuote = true
		c.openEvent = len(s.held)
	}
	if c.node == token.List {
		s.holdingLists = true
		c.openEvent = len(s.held)
		s.listDepth++
	}
	if c.node == token.ListItem {
		c.openEvent = len(s.held)
		c.parentList = len(s.stack) - 1
		if c.parentList >= 0 {
			parent := &s.stack[c.parentList]
			if parent.node == token.List && parent.separated {
				parent.loose = true
				parent.separated = false
			}
		}
	}
	if p := s.positions; p != nil {
		p.push(c.fallback)
	}
	s.emit(token.BlockEvent{Type: token.OpenBlock, Container: c.node, Tag: c.tag, Ordered: c.ordered, Start: c.start})
	s.stack = append(s.stack, c)
}

func (s *BlockState) closeContainersFrom(idx int) {
	for len(s.stack) > idx {
		c := s.stack[len(s.stack)-1]
		if c.node == token.ListItem && (c.pending || c.descendant) && c.parentList >= 0 && c.parentList < len(s.stack)-1 {
			s.stack[c.parentList].separated = true
		}
		if c.delimited() {
			last := len(s.delimitedEnds) - 1
			if len(s.stack) > 1 && s.stack[len(s.stack)-2].delimited() {
				s.delimitedEnds[last]--
			} else {
				s.delimitedEnds = s.delimitedEnds[:last]
			}
		}
		s.stack[len(s.stack)-1] = container{}
		s.stack = s.stack[:len(s.stack)-1]
		ev := token.BlockEvent{Type: token.CloseBlock, Container: c.node, Tag: c.tag, Ordered: c.ordered, Start: c.start}
		if p := s.positions; p != nil {
			p.pop()
		}
		if c.quoted && !c.hasChild {
			s.held[c.openEvent] = token.BlockEvent{Type: token.OpenBlock, Container: token.Blockquote}
			if p := s.positions; p != nil {
				p.finalising = p.next
				content := p.bySeq[s.seq+c.openEvent].content
				p.next = newPositionedBlockEvent(content.anchor, p.finalising.source.End, content)
			}
			s.emit(token.BlockEvent{Type: token.LeafBlock, Leaf: token.Leaf{Node: token.Paragraph, Content: c.fallback}})
			if p := s.positions; p != nil {
				p.next = p.finalising
				p.finalising = nil
			}
			s.emit(token.BlockEvent{Type: token.CloseBlock, Container: token.Blockquote})
			s.holdingQuote = false
			s.releaseHeld()
			continue
		}
		if c.node == token.List {
			if c.separated && len(s.stack) > 0 && s.stack[len(s.stack)-1].node == token.ListItem {
				s.stack[len(s.stack)-1].descendant = true
			}
			ev.Tight = !c.loose
			if c.openEvent >= 0 && c.openEvent < len(s.held) {
				s.held[c.openEvent].Tight = ev.Tight
			}
			s.emit(ev)
			s.listDepth--
			if s.listDepth == 0 {
				s.finaliseListLayout()
				s.holdingLists = false
				s.releaseHeld()
			}
			continue
		}
		s.emit(ev)
	}
}

func (s *BlockState) releaseHeld() {
	if s.holdingLists || s.holdingQuote {
		return
	}
	for i := range s.held {
		ev := s.held[i]
		ev.Seq = s.seq
		s.seq++
		s.events = append(s.events, ev)
	}
	clear(s.held)
	s.held = s.held[:0]
}

type listLayoutFrame struct {
	node          token.Node
	tight         bool
	openEvent     int
	hasChild      bool
	lastTightLeaf int
}

// finaliseListLayout is one linear pass over the outer list suffix. Every
// nested list has already written its final Tight bit onto its open event, so
// the pass can annotate direct paragraphs and the two exact-HTML line-break
// hints without a renderer-side stack or repeated nested scans.
func (s *BlockState) finaliseListLayout() {
	stack := make([]listLayoutFrame, 0, 8)
	startItemChild := func(eventIndex int, tightParagraph bool) {
		if len(stack) == 0 || stack[len(stack)-1].node != token.ListItem {
			return
		}
		item := &stack[len(stack)-1]
		if !item.hasChild {
			s.held[item.openEvent].Newline = !tightParagraph
			item.hasChild = true
		}
		if item.lastTightLeaf >= 0 {
			s.held[item.lastTightLeaf].Leaf.BreakAfter = true
		}
		item.lastTightLeaf = -1
		if tightParagraph {
			item.lastTightLeaf = eventIndex
		}
	}

	for i := range s.held {
		ev := &s.held[i]
		switch ev.Type {
		case token.LeafBlock:
			tightParagraph := false
			if len(stack) > 0 && stack[len(stack)-1].node == token.ListItem {
				item := &stack[len(stack)-1]
				tightParagraph = ev.Leaf.Node == token.Paragraph && item.tight
				if tightParagraph {
					ev.Leaf.Tight = true
				}
			}
			startItemChild(i, tightParagraph)
		case token.OpenBlock:
			startItemChild(i, false)
			frame := listLayoutFrame{node: ev.Container, openEvent: i, lastTightLeaf: -1}
			switch ev.Container {
			case token.List:
				frame.tight = ev.Tight
			case token.ListItem:
				if len(stack) > 0 && stack[len(stack)-1].node == token.List {
					frame.tight = stack[len(stack)-1].tight
				}
			}
			stack = append(stack, frame)
		case token.CloseBlock:
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		}
	}
}

func (s *BlockState) closeLeaf() {
	if s.leaf == nil {
		return
	}
	// Capture the leaf, then clear the slot BEFORE handing off. A finaliser
	// emits events, and a re-entrant closeLeaf from inside one must be a no-op:
	// clearing first makes both safe, so a finaliser that closes the leaf again
	// neither double-emits nor recurses.
	lf := s.leaf
	s.leaf = nil
	if lf.kind == leafDiscarded {
		s.releaseLeafSlot()
		return
	}
	if fn := s.rules.finalisers[lf.tag]; fn != nil {
		lines := lf.lines
		if tail := s.previewTail; tail != nil {
			s.previewTail = nil
			s.seq += tail.events
			s.rules.previews[lf.tag](lines, lf.scratch, tail.cursor, true, s.emit)
			s.releaseLeafSlot()
			return
		}
		if p := s.positions; p != nil {
			p.beginFinalise()
		}
		fn(s, lines, lf.scratch)
		if p := s.positions; p != nil {
			p.endFinalise()
		}
		if s.leaf == nil {
			s.releaseLeafSlot()
		}
		return
	}
	leaf := s.buildLeaf(lf)
	length := len(leaf.Content)
	if leaf.Node == token.Paragraph {
		leaf.Content = s.stripReferenceDefinitions(leaf.Content)
		if leaf.Content == "" {
			if p := s.positions; p != nil {
				p.extendContainer(p.leafEnd)
			}
			s.releaseLeafSlot()
			return
		}
	}
	if p := s.positions; p != nil {
		p.next = p.closedLeaf(leaf, length-len(leaf.Content), lf.pendingBlank)
	}
	s.releaseLeafSlot()
	s.emit(token.BlockEvent{Type: token.LeafBlock, Leaf: leaf})
}

func (s *BlockState) releaseLeafSlot() {
	s.leafStore.reset(0, token.NoTag)
}

// stripReferenceDefinitions removes the maximal leading definition prefix of
// a paragraph while registering each definition in document scope. It never
// examines non-paragraph leaves, so code and raw HTML remain literal.
func (s *BlockState) stripReferenceDefinitions(content string) string {
	if s.listDefinitions == nil || !s.InListItem() || !mayStartReferenceDefinition(content) {
		return content[scanReferenceDefinitionPrefix(content, &s.references):]
	}
	// Definitions can make a list loose even though a definition-only
	// paragraph does not produce an event. Capture one actual definition
	// before container prefixes and item ownership are lost.
	var first drive.ListDefinition
	consumed := readReferenceDefinitions(content, &s.references, &first)
	if consumed == len(content) && first.Source != "" {
		seq := s.seq + s.top().openEvent
		if _, exists := s.listDefinitions[seq]; !exists {
			s.listDefinitions[seq] = first
		}
	}
	return content[consumed:]
}

// buildLeaf projects an open leaf into its closed form. A finaliser-backed leaf
// never reaches here; this covers paragraphs, headings and the literal blocks
// (code and math fences), which are one leaf apiece.
func (s *BlockState) buildLeaf(lf *openLeaf) token.Leaf {
	leaf := token.Leaf{
		Node: lf.node, Tag: lf.tag, Level: lf.fenceLen, Info: lf.info,
		Context: lf.context,
	}
	switch {
	case lf.literal:
		leaf.Level = 0
		leaf.Literal = true
		lines := lf.lines
		if lf.kind == leafIndentedCode && lf.pendingBlank > 0 {
			lines = lines[:len(lines)-lf.pendingBlank]
		}
		if len(lines) > 0 {
			leaf.Content = joinLinesNewline(lines)
		}
	case lf.node == token.Paragraph, lf.node == token.Heading:
		leaf.Content = joinLines(lf.lines)
	}
	return leaf
}

// joinLinesNewline joins lines with trailing newlines in a single allocation,
// matching joinLines(lines) + "\n" for non-empty slices.
func joinLinesNewline(lines []string) string {
	switch len(lines) {
	case 0:
		return ""
	case 1:
		return lines[0] + "\n"
	default:
		n := len(lines)
		for _, line := range lines {
			n += len(line)
		}
		var b strings.Builder
		b.Grow(n)
		for _, line := range lines {
			b.WriteString(line)
			b.WriteByte('\n')
		}
		return b.String()
	}
}

// joinLines avoids strings.Join's extra work for the overwhelmingly common
// single-line case.
func joinLines(lines []string) string {
	switch len(lines) {
	case 0:
		return ""
	case 1:
		return lines[0]
	default:
		return strings.Join(lines, "\n")
	}
}

// Clone snapshots the state machine so a caller can speculatively feed it a
// partial line without disturbing the real parse. Used for the provisional view
// of a streaming tail.
func (s *BlockState) clone() *BlockState { return s.cloneTail(0, 0) }

func (s *BlockState) cloneTail(held, lines int) *BlockState {
	out := &BlockState{
		rules: s.rules, seq: s.seq + held,
		holdingQuote: s.holdingQuote, holdingLists: s.holdingLists, listDepth: s.listDepth,
	}
	s.references.cloneInto(&out.references)
	if s.document != nil {
		document := s.document.clone()
		out.document = &document
	}
	out.stack = append([]container(nil), s.stack...)
	out.delimitedEnds = append([]int(nil), s.delimitedEnds...)
	out.discarding = s.discarding
	if held > 0 {
		for i := range out.stack {
			c := &out.stack[i]
			c.openEvent = max(-1, c.openEvent-held)
		}
	}
	out.held = append([]token.BlockEvent(nil), s.held[held:]...)
	if s.leaf != nil {
		out.leafStore = *s.leaf // extension scratch is immutable after StartAccumulator
		if s.leaf.kind == leafDiscarded {
			out.leafStore.scratch = s.leaf.scratch.(*BlockState).clone()
		}
		out.leafStore.lines = append([]string(nil), s.leaf.lines[lines:]...)
		out.leaf = &out.leafStore
	}
	return out
}

// isClosingFence recognises the closing fence of the open code block.
func (s *BlockState) isClosingFence(line blockLine) bool {
	rest, _, ok := line.consumeLeadingUpTo3()
	if !ok {
		return false
	}
	r := rest.trimRightSpaceTab()
	if len(r) < s.leaf.fenceLen {
		return false
	}
	for i := 0; i < len(r); i++ {
		if r[i] != s.leaf.fenceChar {
			return false
		}
	}
	return true
}
