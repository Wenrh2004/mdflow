package parser

import (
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
	s.positions = &inlineSource{items: make(map[int]drive.Range), output: ranges}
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
	items                map[int]drive.Range
	text                 []drive.Range
	output               *[]drive.Range
	step                 int
	breakStart           int
	partial              int
	partialStart         int
	inner                []drive.Range
	innerStart, innerEnd int
}

func runPositionedInline(s *InlineState) bool {
	p := s.positions
	if s.waiting {
		from, item, text := s.pos, len(s.items), len(s.text)
		if !s.resumePending() {
			return false
		}
		p.settle(s, from, item, text)
	}
	for s.pos < len(s.src) {
		from := s.pos
		if !s.parser.triggers[s.src[from]] {
			for s.pos < len(s.src) && !s.parser.triggers[s.src[s.pos]] {
				p.text = append(p.text, drive.Range{Start: s.pos, End: s.pos + 1})
				s.pos++
			}
			s.addSource(from, s.pos)
			continue
		}
		item, text := len(s.items), len(s.text)
		p.step = from
		p.inner = nil
		p.partial = -1
		p.breakStart = from
		if s.src[from] == '\n' {
			i := len(s.text)
			for i > 0 && s.text[i-1] == ' ' {
				i--
			}
			if i < len(p.text) {
				p.breakStart = p.text[i].Start
			}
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
		p.settle(s, from, item, text)
	}
	return true
}

func (p *inlineSource) settle(s *InlineState, from, item, text int) {
	span := drive.Range{Start: from, End: s.pos}
	if p.partial >= item {
		p.items[p.partial] = drive.Range{Start: p.partialStart, End: s.pos}
	}
	var emitted []int
	for i := item; i < len(s.items); i++ {
		if s.items[i].tok.Node == textBoundary {
			continue
		}
		if _, ok := p.items[i]; !ok {
			emitted = append(emitted, i)
		}
	}
	if len(emitted) != 0 {
		p.placeTokens(s, span, emitted)
		text = len(p.text)
	}
	if len(s.text) <= text {
		p.text = p.text[:min(len(p.text), len(s.text))]
		return
	}
	added := s.text[text:]
	verbatim := len(added) == s.pos-from && string(added) == s.src[from:s.pos]
	for i := range added {
		part := span
		if verbatim {
			part = drive.Range{Start: from + i, End: from + i + 1}
		}
		p.text = append(p.text, part)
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

func (p *inlineSource) flush(s *InlineState, item int) {
	if n := len(s.text); n > 0 {
		if n <= len(p.text) {
			p.items[item] = drive.Range{Start: p.text[0].Start, End: p.text[n-1].End}
		} else {
			// An extension can add and flush text in one rule invocation.
			// The end of that rule's span is only known after it advances.
			p.partial, p.partialStart = item, p.step
			if len(p.text) != 0 {
				p.partialStart = p.text[0].Start
			}
		}
	}
	p.text = p.text[:0]
}

func (p *inlineSource) pair(opener, closer, open, close, n int) {
	a, b := p.items[opener], p.items[closer]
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
		r := p.items[i]
		if previousText && text {
			out[len(out)-1].End = r.End
		} else {
			out = append(out, r)
		}
		previousText = text
	}
	*p.output = out
}
