package parser

import (
	"strings"
	"unicode/utf8"

	"github.com/Wenrh2004/mdflow/internal/drive"
	"github.com/Wenrh2004/mdflow/token"
)

// sourceLine maps normalised bytes back to the original line. Clean lines use
// arithmetic. A materialised part of a tab maps to the whole original tab.
type sourceLine struct {
	start, stop, end int
	bytes            []drive.Range
}

func (l sourceLine) at(i int) drive.Range {
	if l.bytes != nil {
		return l.bytes[i]
	}
	return drive.Range{Start: l.start + i, End: l.start + i + 1}
}

func (l sourceLine) offset(i int) int {
	if l.bytes != nil && i >= len(l.bytes) {
		return l.stop
	}
	return l.at(i).Start
}

// Most blocks retain one contiguous source interval. Only keep a byte
// mapping when offsets change (normalisation, indentation, omitted syntax).
type sourceContent struct {
	start, anchor int
	width         int // length of a contiguous interval when bytes is nil
	bytes         []drive.Range
	ending        drive.Range
}

func (c sourceContent) size() int {
	if c.bytes != nil {
		return len(c.bytes)
	}
	return c.width
}

func (c sourceContent) at(i int) drive.Range {
	if c.bytes != nil {
		return c.bytes[i]
	}
	return drive.Range{Start: c.anchor + i, End: c.anchor + i + 1}
}

func (c sourceContent) slice(start, end int) sourceContent {
	if start < 0 || start > end || end > c.size() {
		panic("mdflow/parser: source slice out of bounds")
	}
	if start < c.size() {
		c.anchor = c.at(start).Start
	} else {
		c.anchor = c.ending.Start
	}
	if c.bytes != nil {
		c.bytes = c.bytes[start:end:end]
	} else {
		c.width = end - start
	}
	return c
}

type blockSource struct {
	line                           sourceLine
	rest                           blockLine
	stack                          []*drive.BlockSource
	leafStart, leafEnd, bodyAnchor int
	promotionEnd                   int
	synthetic                      bool
	blocksOnly                     bool
	lines                          []sourceContent
	bySeq                          map[int]*positionedBlockEvent
	leafSeq                        []int
	inlineHead                     int
	next                           *positionedBlockEvent
	finalising                     *positionedBlockEvent
}

type positionedBlockEvent struct {
	source  *drive.BlockSource
	content sourceContent
}

func (p *blockSource) beginLine(raw, normalised string) {
	p.line.stop = p.line.start + len(raw)
	p.line.bytes = nil
	if raw == normalised {
		return
	}
	p.line.bytes = make([]drive.Range, 0, len(normalised))
	for i := 0; i < len(raw); {
		r, n := utf8.DecodeRuneInString(raw[i:])
		width := n
		if r == 0 || r == utf8.RuneError && n == 1 {
			width = 3
		}
		for j := 0; j < width; j++ {
			span := drive.Range{Start: p.line.start + i, End: p.line.start + i + n}
			if width == n {
				span = drive.Range{Start: p.line.start + i + j, End: p.line.start + i + j + 1}
			}
			p.line.bytes = append(p.line.bytes, span)
		}
		i += n
	}
}

func (p *blockSource) marker(line blockLine) int {
	return p.line.offset(line.consumeIndent(line.leadingIndent()).off)
}

func (p *blockSource) content(line blockLine, offset, size int) sourceContent {
	c := sourceContent{start: p.marker(line), ending: drive.Range{Start: p.line.stop, End: p.line.end}}
	c.anchor = p.line.offset(line.off + max(0, offset-int(line.pad)))
	if p.line.bytes == nil && offset >= int(line.pad) {
		c.width = size
		return c
	}
	c.bytes = make([]drive.Range, size)
	for i := range c.bytes {
		j := offset + i - int(line.pad)
		c.bytes[i] = p.line.at(line.off + max(-1, j))
	}
	if size != 0 {
		c.anchor = c.bytes[0].Start
	}
	return c
}

func (p *blockSource) currentContent(text string, skip int) sourceContent {
	visible := p.rest.Text()
	if skip <= len(visible) {
		if i := strings.Index(visible[skip:], text); i >= 0 {
			return p.content(p.rest, skip+i, len(text))
		}
	}
	// A rule can synthesise content. Its bytes share the triggering line.
	c := p.content(p.rest, 0, 0)
	c.bytes = make([]drive.Range, len(text))
	for i := range c.bytes {
		c.bytes[i] = drive.Range{Start: c.anchor, End: p.line.stop}
	}
	return c
}

func (p *blockSource) extendContainer(end int) {
	if n := len(p.stack); n > 0 {
		p.stack[n-1].End = max(p.stack[n-1].End, end)
	}
}

func (p *blockSource) push(fallback string) {
	pos := &drive.BlockSource{Range: drive.Range{Start: p.marker(p.rest), End: p.line.stop}}
	p.next = &positionedBlockEvent{source: pos}
	if fallback != "" {
		p.next.content = p.currentContent(fallback, 0)
	}
	p.stack = append(p.stack, pos)
}

func (p *blockSource) pop() {
	i := len(p.stack) - 1
	pos := p.stack[i]
	p.stack = p.stack[:i]
	p.extendContainer(pos.End)
	p.next = &positionedBlockEvent{source: pos}
}

func (p *blockSource) beginLeaf() {
	p.leafStart = p.marker(p.rest)
	p.leafEnd = p.line.stop
	p.bodyAnchor = p.line.end
	p.promotionEnd = 0
	clear(p.lines)
	p.lines = p.lines[:0]
}

func (p *blockSource) startIndented(line blockLine) {
	p.leafStart = p.line.offset(line.off)
	if line.pad > 0 {
		p.leafStart = p.line.offset(line.off - 1)
	}
}

func (p *blockSource) appendLine(c sourceContent) {
	p.lines = append(p.lines, c)
	p.leafEnd = p.line.stop
}

// detachLastLine removes the last buffered content line so the prefix can be
// closed on its own. The returned line owns its byte ranges.
func (p *blockSource) detachLastLine() (sourceContent, bool) {
	if len(p.lines) == 0 {
		return sourceContent{}, false
	}
	last := p.lines[len(p.lines)-1]
	last.bytes = append([]drive.Range(nil), last.bytes...)
	p.lines = p.lines[:len(p.lines)-1]
	if n := len(p.lines); n > 0 {
		p.leafEnd = p.lines[n-1].ending.Start
	}
	return last, true
}

// reopenLine starts a leaf whose only content is a line detached from the
// previous paragraph. beginLeaf has already pointed the leaf at the current
// (delimiter) line; this puts it back on the detached line.
func (p *blockSource) reopenLine(line sourceContent) {
	p.lines = append(p.lines[:0], line)
	p.leafStart = line.start
	p.leafEnd = line.ending.Start
	p.bodyAnchor = line.ending.End
	p.promotionEnd = 0
}

func joinSourceContent(lines []sourceContent, literal bool, anchor int) sourceContent {
	if len(lines) == 0 {
		return sourceContent{anchor: anchor}
	}
	if len(lines) == 1 && !literal {
		return lines[0]
	}
	out := sourceContent{start: lines[0].start, anchor: lines[0].anchor, ending: lines[len(lines)-1].ending}
	size, contiguous := 0, true
	for i, line := range lines {
		contiguous = contiguous && line.bytes == nil && line.anchor == out.anchor+size
		size += line.size()
		if i+1 < len(lines) || literal {
			// A retained newline can represent CRLF or a synthetic EOF.
			contiguous = contiguous && line.ending.Start == out.anchor+size && line.ending.End == line.ending.Start+1
			size++
		}
	}
	if contiguous {
		out.width = size
		return out
	}
	out.bytes = make([]drive.Range, 0, size)
	for i, line := range lines {
		for j := range line.size() {
			out.bytes = append(out.bytes, line.at(j))
		}
		if i+1 < len(lines) || literal {
			out.bytes = append(out.bytes, line.ending)
		}
	}
	return out
}

func (p *blockSource) closedLeaf(leaf token.Leaf, removed, pending int) *positionedBlockEvent {
	lines := p.lines[:len(p.lines)-pending]
	end := p.leafEnd
	if pending > 0 && len(lines) > 0 {
		end = lines[len(lines)-1].ending.Start
	}
	content := joinSourceContent(lines, leaf.Literal, min(p.bodyAnchor, end))
	start := p.leafStart
	if removed > 0 && len(leaf.Content) > 0 {
		content = content.slice(removed, content.size())
		start = content.anchor
	}
	if leaf.Literal && content.size() != 0 {
		end = max(end, content.at(content.size()-1).End)
	}
	p.extendContainer(end)
	return newPositionedBlockEvent(start, end, content)
}

func newPositionedBlockEvent(start, end int, content sourceContent) *positionedBlockEvent {
	return &positionedBlockEvent{source: &drive.BlockSource{Range: drive.Range{Start: start, End: end}}, content: content}
}

func (p *blockSource) terminal(leaf token.Leaf) {
	skip := 0
	if leaf.Node == token.Heading {
		line := p.rest.Text()
		skip = len(line) - len(strings.TrimLeft(line, " \t"))
		skip += runLength(line, skip, '#')
	}
	if p.synthetic {
		p.next = nil
		return
	}
	p.next = newPositionedBlockEvent(p.marker(p.rest), p.line.stop, p.currentContent(leaf.Content, skip))
	p.extendContainer(p.line.stop)
}

// TracksSource reports whether this parse was started with source positions.
// Finalisers can use it to provide positions for decomposed accumulator output.
func (s *BlockState) TracksSource() bool { return s.positions != nil }

// SetAccumulatorRange assigns the next emitted block event the full range of
// buffered lines [first, end). Line indices are those passed to the finaliser.
// A promoted accumulator also includes its delimiter after its first line.
func (s *BlockState) SetAccumulatorRange(first, end int) {
	if p := s.positions; p != nil {
		lines := p.lines[first:end]
		spanEnd := lines[len(lines)-1].ending.Start
		if first == 0 {
			spanEnd = max(spanEnd, p.promotionEnd)
		}
		p.next = newPositionedBlockEvent(lines[0].start, spanEnd, sourceContent{})
	}
}

// SetAccumulatorSlice assigns the next emitted leaf a byte slice of one
// buffered line. Passing omitted byte offsets relative to that slice maps
// content made by dropping syntax bytes (for example an escaped table pipe).
// Omitted bytes belong to the next retained byte in the slice.
func (s *BlockState) SetAccumulatorSlice(line, start, end int, omitted []int) {
	if p := s.positions; p != nil {
		content := p.lines[line].slice(start, end)
		span := content.source(drive.Range{End: content.size()})
		if len(omitted) != 0 {
			content.bytes = withoutSourceBytes(content, omitted)
		}
		p.next = newPositionedBlockEvent(span.Start, span.End, content)
	}
}

// SetAccumulatorParagraph assigns the next emitted paragraph the range of the
// remaining buffered lines, with each line's leading spaces and tabs removed.
func (s *BlockState) SetAccumulatorParagraph(first int, trimmed []string) {
	if p := s.positions; p != nil {
		lines := make([]sourceContent, len(trimmed))
		for i, text := range trimmed {
			line := p.lines[first+i]
			end := line.size()
			lines[i] = line.slice(end-len(text), end)
		}
		content := joinSourceContent(lines, false, p.leafEnd)
		p.next = newPositionedBlockEvent(content.anchor, p.leafEnd, content)
	}
}

func withoutSourceBytes(c sourceContent, omitted []int) []drive.Range {
	out := make([]drive.Range, 0, c.size()-len(omitted))
	start := -1
	for i := range c.size() {
		r := c.at(i)
		if len(omitted) > 0 && i == omitted[0] {
			if start < 0 {
				start = r.Start
			}
			omitted = omitted[1:]
			continue
		}
		if start >= 0 {
			r.Start = start
			start = -1
		}
		out = append(out, r)
	}
	return out
}

func (p *blockSource) beginFinalise() {
	p.finalising = p.closedLeaf(token.Leaf{}, 0, 0)
}

func (p *blockSource) endFinalise() { p.finalising = nil }

func (p *blockSource) setext(content string, removed int) {
	p.leafEnd = p.line.stop
	p.next = p.closedLeaf(token.Leaf{Content: content}, removed, 0)
}

func (p *blockSource) record(seq int, event token.BlockEvent) {
	if !p.blocksOnly && event.Type == token.LeafBlock {
		p.leafSeq = append(p.leafSeq, seq)
	}
	info := p.next
	p.next = nil
	if info == nil && p.finalising != nil {
		info = p.finalising
		if event.Type == token.LeafBlock {
			content := info.content
			if event.Leaf.Literal && len(event.Leaf.Content) == content.size()+1 {
				content = joinSourceContent([]sourceContent{content}, true, content.anchor)
			}
			start, end := info.source.Start, info.source.End
			if content.size() > 0 {
				start = min(start, content.at(0).Start)
				end = max(end, content.at(content.size()-1).End)
			}
			p.extendContainer(end)
			info = newPositionedBlockEvent(start, end, content)
		}
	}
	if info == nil {
		info = newPositionedBlockEvent(p.line.end, p.line.end, sourceContent{anchor: p.line.end})
	}
	p.bySeq[seq] = info
}

func (c sourceContent) source(r drive.Range) drive.Range {
	// Synthetic rule output can have no corresponding content bytes.
	if r.End > c.size() {
		return drive.Range{Start: c.anchor, End: c.anchor}
	}
	if r.Start == r.End {
		at := c.anchor
		if r.Start < c.size() {
			at = c.at(r.Start).Start
		} else if c.size() != 0 {
			at = c.at(c.size() - 1).End
		}
		return drive.Range{Start: at, End: at}
	}
	return drive.Range{Start: c.at(r.Start).Start, End: c.at(r.End - 1).End}
}
