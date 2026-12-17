package parser

import (
	"strings"

	"github.com/Wenrh2004/mdflow/token"
)

// ---- operations exposed to rules ----

// EmitLeaf emits a terminal leaf block, closing any open leaf first.
func (s *BlockState) EmitLeaf(leaf token.Leaf) {
	s.closeLeaf()
	s.noteDirectChild()
	if p := s.positions; p != nil {
		p.terminal(leaf)
	}
	s.emit(token.BlockEvent{Type: token.LeafBlock, Leaf: leaf})
}

// AtDocumentLevel reports whether there are no open containers.
func (s *BlockState) AtDocumentLevel() bool { return len(s.stack) == 0 }

// PushQuotedContainer closes the current leaf and opens a tagged custom
// container that continues with blockquote prefixes. Its open event is held
// until a direct child starts. If it closes first, it emits a blockquote with
// fallback as its only paragraph. While this is the first unmatched container
// and has no child or intervening quoted blank, a nonblank line that cannot
// interrupt a paragraph can start its body without a blockquote prefix.
func (s *BlockState) PushQuotedContainer(tag token.Tag, fallback string) {
	s.closeLeaf()
	s.pushContainer(container{node: token.CustomContainer, tag: tag, quoted: true, fallback: fallback})
}

func (c *container) delimited() bool {
	return c != nil && c.node == token.CustomContainer && !c.quoted
}

// PushDelimitedContainer opens a block with explicit opening and closing
// markers and no per-line prefix. Its children use the regular block grammar.
// Suppressed children are parsed in isolation, so they cannot register
// references or publish events. Nested suppression uses the same isolation.
func (s *BlockState) PushDelimitedContainer(tag token.Tag, suppress bool) {
	s.closeLeaf()
	if suppress && !s.discarding {
		child := newBlockState(s.rules)
		child.discarding = true
		child.PushDelimitedContainer(tag, false)
		s.noteDirectChild()
		lf := s.beginLeaf(token.CustomLeaf)
		lf.kind, lf.scratch = leafDiscarded, child
		return
	}
	if s.top().delimited() {
		s.delimitedEnds[len(s.delimitedEnds)-1]++
	} else {
		s.delimitedEnds = append(s.delimitedEnds, len(s.stack)+1)
	}
	s.pushContainer(container{node: token.CustomContainer, tag: tag})
}

// EndsDelimitedContainer is a pure probe for continuations which end on
// the enclosing marker as well as a blank line. A leaf rule that recognises
// such markers supplies ClosingTag. Fences keep their own terminators.
func (s *BlockState) EndsDelimitedContainer(line Line) bool {
	top := s.top()
	if !top.delimited() {
		return false
	}
	for _, rule := range s.rules.leafRules {
		if r, ok := rule.(interface{ ClosingTag(Line) token.Tag }); ok && r.ClosingTag(line) == top.tag {
			return true
		}
	}
	return false
}

// CloseDelimitedContainer consumes a matching closing line. A marker cannot
// close through another container. Ordinary prefix loss and EOF close these
// frames through the same stack as lists and quotes.
func (s *BlockState) CloseDelimitedContainer(tag token.Tag) bool {
	top := s.top()
	if !top.delimited() || top.tag != tag {
		return false
	}
	s.closeLeaf()
	if p := s.positions; p != nil {
		p.extendContainer(p.line.stop)
	}
	s.closeContainersFrom(len(s.stack) - 1)
	return true
}

// InListItem reports whether the current block's immediate parent is a list
// item. Final tight/loose layout is intentionally unavailable while the item is
// open: a later blank line can still change it until the surrounding list
// closes.
func (s *BlockState) InListItem() bool {
	t := s.top()
	return t != nil && t.node == token.ListItem
}

func (s *BlockState) noteBlankLine(blankFrom, matched int) {
	if blankFrom < 0 || s.listDepth == 0 {
		return
	}
	if matched > len(s.stack) {
		matched = len(s.stack)
	}
	// A blank has one owner. If it fails to continue a list item, that item
	// owns it (`*\n\n* c`, and `- -\n\n  - inner` where the blank loosens only
	// the inner list). Marking an ancestor as well loosens the outer item.
	// A blank that stops at a blockquote is not inside the quoted item
	// (`0) >* \n\n   0`); the item outside the quote owns it.
	if matched < len(s.stack) && s.stack[matched].node == token.ListItem {
		s.stack[matched].pending = true
		return
	}
	for i := matched - 1; i >= blankFrom; i-- {
		if s.stack[i].delimited() {
			return // a blank inside a delimited block belongs to its body
		}
		if s.stack[i].node == token.ListItem {
			s.stack[i].pending = true
			return
		}
	}
}

// noteDirectChild records a direct child and reports whether it is the first
// block in a list item. A pending list-item blank affects tightness only when
// followed by another block.
func (s *BlockState) noteDirectChild() bool {
	parent := s.top()
	if parent == nil {
		return false
	}
	if parent.quoted && !parent.hasChild {
		parent.hasChild = true
		parent.fallback = ""
		s.holdingQuote = false
		s.releaseHeld()
	}
	if parent.node != token.ListItem {
		return false
	}
	itemIndex := len(s.stack) - 1
	item := parent
	first := !item.hasChild
	if (item.pending || item.descendant) && item.hasChild && item.parentList >= 0 && item.parentList < itemIndex {
		s.stack[item.parentList].loose = true
	}
	item.hasChild = true
	item.pending = false
	item.descendant = false
	return first
}

// OpenParagraphLines returns the lines of the currently open paragraph, or nil.
// Rules that need one line of look-back (setext headings, GFM tables) use it.
func (s *BlockState) OpenParagraphLines() []string {
	if s.leaf == nil || s.leaf.node != token.Paragraph {
		return nil
	}
	return s.leaf.lines
}

// OpenParagraphContent returns the open paragraph's lines after any leading
// link reference definitions — the lines that would become its content — or
// nil. A rule that promotes the paragraph (a GFM table taking it as its header
// row) reads this to decide, because [PromoteParagraph] strips and registers
// those definitions first. It registers nothing itself.
func (s *BlockState) OpenParagraphContent() []string {
	lines := s.OpenParagraphLines()
	return lines[leadingDefinitionLines(lines, nil):]
}

// DetachParagraphPrefix emits the open paragraph except its last content
// line, and leaves that line open as a one-line paragraph. A GFM delimiter
// can then promote just the header row, which is what cmark-gfm does when
// the delimiter is not the paragraph's second line (`00\n0\n-:`). Link
// reference definitions stay on the emitted prefix. It reports false when
// there is no prefix to detach.
func (s *BlockState) DetachParagraphPrefix() bool {
	if s.leaf == nil || s.leaf.node != token.Paragraph || len(s.leaf.lines) < 2 {
		return false
	}
	lines := s.leaf.lines
	skip := leadingDefinitionLines(lines, nil)
	if len(lines)-skip < 2 {
		return false
	}
	last := lines[len(lines)-1]
	var kept sourceContent
	var havePos bool
	if p := s.positions; p != nil {
		kept, havePos = p.detachLastLine()
	}
	s.leaf.lines = lines[:len(lines)-1]
	s.closeLeaf()
	lf := s.beginLeaf(token.Paragraph)
	lf.lines = append(lf.lines, last)
	if havePos {
		s.positions.reopenLine(kept)
	}
	return true
}

// DiscardOpenParagraph drops the open paragraph without emitting it, while
// retaining any leading link reference definitions. It is a no-op when there
// is no open paragraph.
func (s *BlockState) DiscardOpenParagraph() {
	if s.leaf == nil || s.leaf.node != token.Paragraph {
		return
	}
	leadingDefinitionLines(s.leaf.lines, &s.references)
	s.leaf = nil
}

// leadingDefinitionLines reports how many of lines the maximal leading run of
// reference definitions occupies, registering each definition with resolver
// when it is non-nil. A definition always ends at a line ending, so the run
// covers whole lines.
func leadingDefinitionLines(lines []string, resolver *referenceResolver) int {
	if len(lines) == 0 || !mayStartReferenceDefinition(lines[0]) {
		return 0
	}
	joined := joinLines(lines)
	consumed := scanReferenceDefinitionPrefix(joined, resolver)
	if consumed == 0 {
		return 0
	}
	if consumed >= len(joined) {
		return len(lines)
	}
	return strings.Count(joined[:consumed], "\n")
}

// mayStartReferenceDefinition is the cheap first-byte filter: a definition
// opens with '[' after at most three spaces.
func mayStartReferenceDefinition(line string) bool {
	for i := 0; i < len(line) && i < 4; i++ {
		switch line[i] {
		case ' ':
			continue
		case '[':
			return true
		}
		return false
	}
	return false
}

// beginLeaf reuses the single openLeaf slot, so no leaf block ever allocates its
// own struct or lines slice.
func (s *BlockState) beginLeaf(node token.Node) *openLeaf {
	return s.beginLeafTag(node, token.NoTag)
}

// A rule outside this package accumulates a multi-line leaf through the public
// seam: [StartAccumulator] or [StartLiteral] opens one on the shared slot,
// [BlockState.AppendLine] folds in each continuation line, and either a
// registered finaliser ([RuleSet.AddFinalise] via [AddFinalise]) or the literal
// path turns the buffer into events when it closes. A leaf whose whole content
// is on its opening line needs none of this and uses [BlockState.EmitLeaf].
func (s *BlockState) beginLeafTag(node token.Node, tag token.Tag) *openLeaf {
	s.leafStore.reset(node, tag)
	s.leaf = &s.leafStore
	if p := s.positions; p != nil {
		p.beginLeaf()
	}
	return s.leaf
}

// appendParagraphLine folds one line into the open paragraph, starting one if
// needed.
//
// Leading block indentation is not inline content, so it is removed here.
// Trailing whitespace is preserved until the inline scan: only that layer knows
// whether it belongs to code/raw HTML or spells a hard/soft line break.
func (s *BlockState) appendParagraphLine(line string) {
	if s.leaf == nil {
		first := s.noteDirectChild()
		leaf := s.beginLeaf(token.Paragraph)
		if first {
			leaf.context |= token.InlineContextListItemHead
		}
	}
	text := strings.TrimLeft(line, " \t")
	s.leaf.lines = append(s.leaf.lines, text)
	if p := s.positions; p != nil {
		p.appendLine(p.currentContent(text, 0))
	}
}

// startCodeBlock opens a fenced code leaf.
func (s *BlockState) startCodeBlock(info string, ch byte, length, indent int) {
	s.closeLeaf()
	s.noteDirectChild()
	lf := s.beginLeaf(token.CodeBlock)
	lf.info, lf.fenceChar, lf.fenceLen, lf.fenceIndent = info, ch, length, indent
	lf.kind = leafFencedCode
	lf.literal = true
}

func (s *BlockState) startIndentedCode(line blockLine) {
	s.closeLeaf()
	s.noteDirectChild()
	lf := s.beginLeaf(token.CodeBlock)
	lf.kind = leafIndentedCode
	lf.literal = true
	if p := s.positions; p != nil {
		p.startIndented(line)
	}
	s.appendIndentedLine(line)
}

func (s *BlockState) appendIndentedLine(line blockLine) {
	rest := line.consumeIndent(4)
	text := rest.Text()
	s.leaf.lines = append(s.leaf.lines, text)
	if p := s.positions; p != nil {
		p.appendLine(p.content(rest, 0, len(text)))
	}
	s.leaf.pendingBlank = 0
	s.leaf.blankFrom = -1
}

func (s *BlockState) appendIndentedBlank(line blockLine, blankFrom int) {
	rest := line.consumeIndent(4)
	text := rest.Text()
	s.leaf.lines = append(s.leaf.lines, text)
	if p := s.positions; p != nil {
		p.appendLine(p.content(rest, 0, len(text)))
	}
	s.leaf.pendingBlank++
	if s.leaf.blankFrom < 0 || blankFrom >= 0 && blankFrom < s.leaf.blankFrom {
		s.leaf.blankFrom = blankFrom
	}
}

func (s *BlockState) commitIndentedBlank() {
	if s.leaf != nil && s.leaf.pendingBlank > 0 {
		s.noteBlankLine(s.leaf.blankFrom, len(s.stack))
	}
}

// ---- accumulating leaves (the multi-line seam) ----

// AppendLine folds one more raw line into the open accumulating leaf. A
// continuation handler calls it for each line the leaf claims; the finaliser
// registered for the leaf's tag receives the collected lines when it closes.
//
// It is a no-op when no leaf is open, so a continuation need not guard.
func (s *BlockState) AppendLine(line string) {
	if s.leaf != nil {
		s.leaf.lines = append(s.leaf.lines, line)
		if p := s.positions; p != nil {
			p.appendLine(p.currentContent(line, 0))
		}
	}
}

// LastAccumulatorLine returns the last line buffered by the active leaf with
// this tag, or an empty string when no such line exists.
func (s *BlockState) LastAccumulatorLine(tag token.Tag) string {
	if s.leaf == nil || s.leaf.tag != tag || len(s.leaf.lines) == 0 {
		return ""
	}
	return s.leaf.lines[len(s.leaf.lines)-1]
}

// AccumulatorTag reports the tag of the open accumulating leaf, or [token.NoTag]
// when the open leaf is not one (a paragraph, say) or nothing is open. A
// continuation uses it to recognise its own leaf without reaching into state.
func (s *BlockState) AccumulatorTag() token.Tag {
	if s.leaf == nil {
		return token.NoTag
	}
	return s.leaf.tag
}

// StartAccumulator opens a multi-line custom leaf tagged tag, replacing any open
// leaf, and stows scratch for the finaliser to read back when the leaf closes.
// The type parameter is the scratch's own type, so a rule writes and a finaliser
// reads it without an interface conversion at either end:
//
//	parser.StartAccumulator(s, myTag, cols)      // in the leaf rule
//	cols := scratch                              // in the finaliser, already typed
//
// Scratch is written once here and never mutated afterwards, which is what makes
// [BlockState.Clone] — and hence the provisional view — a safe shallow copy.
func StartAccumulator[S any](s *BlockState, tag token.Tag, scratch S) {
	s.closeLeaf()
	s.noteDirectChild()
	lf := s.beginLeafTag(token.CustomLeaf, tag)
	lf.scratch = scratch
}

// PromoteParagraph is [StartAccumulator] for a leaf that grows out of the open
// paragraph rather than a fresh line — a GFM table, whose header is the
// paragraph line above the delimiter row. It absorbs that paragraph's lines
// instead of emitting them, so the header is the accumulator's first line.
// Link reference definitions leading the paragraph are registered with the
// document and left out, so the absorbed lines are [BlockState.OpenParagraphContent].
func PromoteParagraph[S any](s *BlockState, tag token.Tag, scratch S) {
	if s.leaf == nil || s.leaf.node != token.Paragraph {
		lf := s.beginLeafTag(token.CustomLeaf, tag)
		lf.scratch = scratch
		return
	}
	// Leading link reference definitions belong to the document, not to
	// the promoted block. The last line is the header the table rule
	// already chose. It stays in the table even when it looks like a
	// definition (`prefix\n[x]: /u\n:-`); registering that line would
	// publish the label and turn a later `[x]` into a link.
	lines := s.leaf.lines
	skip := leadingDefinitionLines(lines, nil)
	if skip >= len(lines) && len(lines) > 0 {
		skip = len(lines) - 1
	}
	if skip > 0 {
		leadingDefinitionLines(lines[:skip], &s.references)
		n := copy(lines, lines[skip:])
		clear(lines[n:])
		s.leaf.lines = lines[:n]
	}
	s.leafStore.resetKeepLines(token.CustomLeaf, tag)
	s.leafStore.scratch = scratch
	if p := s.positions; p != nil {
		if skip > 0 {
			if skip < len(p.lines) {
				n := copy(p.lines, p.lines[skip:])
				clear(p.lines[n:])
				p.lines = p.lines[:n]
			} else {
				clear(p.lines)
				p.lines = p.lines[:0]
			}
		}
		p.leafEnd = p.line.stop
		p.bodyAnchor = p.line.end
		if len(p.lines) > 0 {
			p.leafStart = p.lines[0].start
			p.promotionEnd = p.line.stop
		} else {
			p.leafStart = p.marker(p.rest)
			p.promotionEnd = 0
		}
	}
}

// StartLiteral opens a multi-line leaf whose body is verbatim — a `$$` math
// block, or any fenced construct that is not inline-parsed. It needs no
// finaliser: on close it emits one [token.Leaf] with Literal set, exactly as a
// code fence does, so the renderer receives the raw joined lines.
func (s *BlockState) StartLiteral(tag token.Tag) {
	s.closeLeaf()
	s.noteDirectChild()
	lf := s.beginLeafTag(token.CustomLeaf, tag)
	lf.literal = true
}

// StartsBlock reports whether line would open a new block rather than continue
// the open leaf. A continuation calls it to decide whether a line still belongs
// to a multi-line leaf — a table row with no pipe — or should close that leaf so
// the rule loop can start the new block.
//
// The probe is pure: it consults [ParagraphInterruptor] (and the built-in
// equivalent) and never calls Open.
func (s *BlockState) StartsBlock(line Line) bool {
	return s.lineInterruptsParagraph(lineFrom(line))
}

// CloseLeaf closes the open leaf now, running its finaliser or projecting it
// exactly as reaching the end of its block would. A continuation calls it to end
// a multi-line leaf early — when a table meets a line that starts another block —
// so the rule loop then classifies that line with no leaf still open. It is a
// no-op when nothing is open.
func (s *BlockState) CloseLeaf() { s.closeLeaf() }

// CloseLeafIncludingLine closes a leaf whose terminator is the current line.
// The terminator contributes to the source range and is outside the body.
func (s *BlockState) CloseLeafIncludingLine() {
	if p := s.positions; p != nil {
		p.leafEnd = p.line.stop
	}
	s.closeLeaf()
}
