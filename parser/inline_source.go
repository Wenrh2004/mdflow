package parser

import (
	"slices"
	"strings"

	"github.com/Wenrh2004/mdflow/internal/drive"
	"github.com/Wenrh2004/mdflow/token"
)

func (p *InlineRules) startPositioned(dst []token.Inline, src string, context token.InlineContext, refs *referenceResolver, document *documentState, ranges *[]drive.Range) ([]token.Inline, *inlineCursor) {
	if !p.hasTrigger(src) {
		text := strings.TrimRight(src, " \t")
		if text == "" {
			return nil, nil
		}
		*ranges = append(*ranges, drive.Range{End: len(text)})
		return append(dst[:0], token.Inline{Node: token.Text, Text: text}), nil
	}
	s := p.acquireInlineState(src, context, refs, document)
	s.positions, s.spareSource = s.spareSource, nil
	if s.positions == nil {
		s.positions = new(inlineSource)
	}
	s.positions.output = ranges
	if !runPositionedInline(s) {
		return nil, &inlineCursor{state: s}
	}
	tokens, _ := finishInlineState(s, dst)
	return tokens, nil
}

func (s *InlineState) parsePositionedSub(sub string) []token.Inline {
	p := s.positions
	p.inner = make([]drive.Range, 0)
	start := strings.Index(s.src[p.step:], sub)
	// Built-in extension rules pass a source substring. For synthesised
	// fragments, let the enclosing rule's span provide the fallback range.
	if start < 0 {
		p.inner = nil
		return s.parser.Parse(sub)
	}
	p.innerStart = p.step + start
	p.innerEnd = p.innerStart + len(sub)
	refs := referenceResolver{sealed: true}
	tokens, cursor := s.parser.startPositioned(nil, sub, 0, &refs, nil, &p.inner)
	if cursor != nil {
		tokens, _ = cursor.Resume()
	}
	return tokens
}

// inlineSource follows stable arena indices through delimiter pairing, then
// flattens ranges in the same presentation order as the tokens.
type inlineSource struct {
	items                []drive.Range
	text                 textExtent
	output               *[]drive.Range
	step                 int
	breakStart           int
	partial              int
	partialStart         int
	inner                []drive.Range
	innerStart, innerEnd int
}

// Retain at most 64 KiB of range entries per pooled state on 64-bit systems.
const maxPooledInlineRanges = 4096

func (p *inlineSource) reset() {
	items := p.items[:0]
	if cap(items) > maxPooledInlineRanges {
		items = nil
	}
	*p = inlineSource{items: items}
}

func (p *inlineSource) clone() *inlineSource {
	cloned := *p
	cloned.items = slices.Clone(p.items)
	cloned.inner = slices.Clone(p.inner)
	output := slices.Clone(*p.output)
	cloned.output = &output
	return &cloned
}

func runPositionedInline(s *InlineState) bool {
	p := s.positions
	if s.waiting {
		from, item := s.pos, len(s.items)
		if !s.resumePending() {
			return false
		}
		p.settle(s, from, item)
	}
	for s.pos < len(s.src) {
		from := s.pos
		if end := s.literalEnd(); end > from {
			s.addSource(from, end)
			p.text.track(s, drive.Range{Start: from, End: end})
			s.pos = end
			continue
		}
		item := len(s.items)
		p.step = from
		p.inner = nil
		p.partial = -1
		p.breakStart = from
		if s.src[from] == '\n' && p.text.length > 0 && p.text.spacesStart >= 0 {
			p.breakStart = p.text.spacesStart
		}
		matched := false
		for _, rule := range s.parser.rules[s.src[from]] {
			if rule.Match(s) {
				matched = true
				break
			}
		}
		if s.waiting {
			return false
		}
		if !matched {
			s.addSource(from, from+1)
			s.pos++
		}
		p.settle(s, from, item)
	}
	return true
}

// textExtent tracks the source boundaries of the pending text token.
// A flush can trim trailing spaces and tabs, or retract the last '!' for
// an image. Keeping these boundaries avoids a range per output byte.
type textExtent struct {
	length                  int
	start, end              int
	trimmedEnd, spacesStart int
	previousEnd             int // before the most recent append
}

// Account for the whole step after Match returns. A rule can mix a
// literal delimiter with generated text before advancing the cursor.
func (t *textExtent) track(s *InlineState, span drive.Range) {
	if s.textFrom >= 0 {
		trackPendingText(t, s.src[s.textFrom:s.textEnd], s.src, span)
	} else {
		trackPendingText(t, s.text, s.src, span)
	}
}

func trackPendingText[T string | []byte](t *textExtent, text T, src string, span drive.Range) {
	if len(text) == t.length {
		return
	}
	added := text[t.length:]
	verbatim := len(added) == span.End-span.Start && string(added) == src[span.Start:span.End]
	if t.length == 0 {
		t.start = span.Start
	}
	// Literal offsets advance with the source. Every byte produced by a
	// single escape or entity maps to the complete spelling.
	keep, spaces := trimInlineSpace(added)
	if keep != 0 {
		t.trimmedEnd = span.End
		if verbatim {
			t.trimmedEnd = span.Start + keep
		}
	}
	if spaces == 0 {
		t.spacesStart = -1
	} else if spaces < len(added) || t.length == 0 || t.spacesStart < 0 {
		t.spacesStart = span.Start
		if verbatim {
			t.spacesStart += len(added) - spaces
		}
	}
	t.length = len(text)
	t.previousEnd, t.end = t.end, span.End
}

// A rule can flush text or pair delimiters before its other items are
// positioned. Mark the gaps explicitly: [0, 0) is a valid opening marker.
func (p *inlineSource) extend(n int) {
	for len(p.items) < n {
		p.items = append(p.items, drive.Range{Start: -1})
	}
}

func (p *inlineSource) itemRange(i int) drive.Range {
	r := p.items[i]
	if r.Start < 0 {
		return drive.Range{}
	}
	return r
}

func (p *inlineSource) settle(s *InlineState, from, item int) {
	span := drive.Range{Start: from, End: s.pos}
	// Escapes and entities often only append to the pending text.
	p.text.track(s, span)
	if len(s.items) == item {
		return
	}
	p.extend(len(s.items))
	if p.partial >= item {
		p.items[p.partial] = drive.Range{Start: p.partialStart, End: s.pos}
	}
	var emitted []int
	for i := item; i < len(s.items); i++ {
		if s.items[i].tok.Node == textBoundary {
			continue
		}
		if p.items[i].Start < 0 {
			emitted = append(emitted, i)
		}
	}
	if len(emitted) != 0 {
		p.placeTokens(s, span, emitted)
	}
}

func (p *inlineSource) placeTokens(s *InlineState, span drive.Range, items []int) {
	first := &s.items[items[0]]
	switch {
	case first.tok.Node == token.HardBreak && s.src[span.Start] == '\n':
		span.Start = p.breakStart
		p.items[items[0]] = span
	case first.tok.Node == token.Text && first.tok.Text == "![" && len(items) == 1 && span.Start > 0 && s.src[span.Start-1:span.End] == "![":
		p.items[items[0]] = drive.Range{Start: span.Start - 1, End: span.End}
	case len(items) == 1:
		p.items[items[0]] = span
	case p.inner != nil && len(items) == len(p.inner)+2:
		p.items[items[0]] = drive.Range{Start: span.Start, End: p.innerStart}
		for i, part := range p.inner {
			p.items[items[i+1]] = drive.Range{Start: p.innerStart + part.Start, End: p.innerStart + part.End}
		}
		p.items[items[len(items)-1]] = drive.Range{Start: p.innerEnd, End: span.End}
	case len(items) == 3 && first.tok.Node == token.Link && s.items[items[1]].tok.Node == token.Text:
		body := s.items[items[1]].tok.Text
		start := span.Start
		if i := strings.Index(s.src[span.Start:span.End], body); i >= 0 {
			start += i
		}
		end := min(span.End, start+len(body))
		p.items[items[0]] = drive.Range{Start: span.Start, End: start}
		p.items[items[1]] = drive.Range{Start: start, End: end}
		p.items[items[2]] = drive.Range{Start: end, End: span.End}
	default:
		for _, i := range items {
			r := span
			if s.items[i].tok.Close {
				r.Start = span.End
			} else if s.items[i].tok.Node != token.Text && s.items[i].tok.Node != token.CodeSpan && !s.items[i].tok.Tag.IsAtomic() {
				r.End = span.Start
			}
			p.items[i] = r
		}
	}
}

func (p *inlineSource) flush(s *InlineState, item, n int) {
	t := p.text
	p.text = textExtent{}
	if n == 0 {
		return
	}
	if n > t.length {
		// A rule may add and flush text before advancing its cursor.
		p.partial, p.partialStart = item, p.step
		if t.length != 0 {
			p.partialStart = t.start
		}
		return
	}
	end := t.end
	if n < t.length {
		end = t.trimmedEnd
		if s.imageBangAt == s.pos {
			end = t.previousEnd
		}
	}
	p.extend(item + 1)
	p.items[item] = drive.Range{Start: t.start, End: end}
}

func (p *inlineSource) pair(opener, closer, open, close, n int) {
	p.extend(max(open, close) + 1)
	a, b := p.itemRange(opener), p.itemRange(closer)
	p.items[open] = drive.Range{Start: a.End - n, End: a.End}
	p.items[close] = drive.Range{Start: b.Start, End: b.Start + n}
	a.End -= n
	b.Start += n
	p.items[opener], p.items[closer] = a, b
}

func (p *inlineSource) flatten(s *InlineState) {
	out := *p.output
	previousText := false
	for i := s.head; i != noInlineIndex; i = s.items[i].next {
		item := &s.items[i]
		if item.removed || item.delimiterChar != 0 && item.delimiterLen == 0 {
			continue
		}
		if item.tok.Node == textBoundary {
			previousText = false
			continue
		}
		text := item.delimiterChar != 0 || item.tok.Node == token.Text
		r := p.itemRange(i)
		if previousText && text {
			out[len(out)-1].End = r.End
		} else {
			out = append(out, r)
		}
		previousText = text
	}
	*p.output = out
}
