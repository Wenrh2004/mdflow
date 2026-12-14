package mdflow

import (
	"iter"
	"strings"
	"unicode/utf8"

	"github.com/Wenrh2004/mdflow/token"
)

// TokenCounter reports how many tokens s costs against a chunk budget.
// [RuneTokens] is the counter used when nil is passed.
type TokenCounter func(s string) int

// RuneTokens counts Unicode scalar values. It is a stand-in for a model
// tokenizer: pass a real counter to [Parser.Chunks] when the budget has to
// match one.
func RuneTokens(s string) int { return utf8.RuneCountInString(s) }

// Chunk is one slice of a document cut for retrieval.
//
// Text is the original source of the slice, Source its half-open byte range.
// Breadcrumb is the heading path in effect at the start of the slice, from
// the outermost heading to the heading that opens the slice when the slice
// starts on one. A later heading that falls inside the same slice stays in
// Text; the next slice carries it on Breadcrumb once the budget moves on.
type Chunk struct {
	Text       string
	Breadcrumb []Heading
	Source     Range
}

// Chunks splits src along the heading hierarchy into pieces that fit budget,
// counted by counter. A nil counter counts Unicode scalar values.
//
// Splits fall on block boundaries. A code block, a table, or any other single
// block is never cut in half; when that block alone costs more than budget
// it is returned as its own chunk. A non-positive budget puts each block in
// its own chunk.
//
// Tables are the blocks produced by the table extension. With that extension
// disabled, a pipe row is an ordinary paragraph and may share a chunk with
// its neighbours.
func (p *Parser) Chunks(src string, budget int, counter TokenCounter) iter.Seq[Chunk] {
	if counter == nil {
		counter = RuneTokens
	}
	if budget < 0 {
		budget = 0
	}
	return func(yield func(Chunk) bool) {
		pk := packer{src: src, budget: budget, counter: counter}
		var b *segBuild
		depth := 0
		for e := range p.EventsWithPositions(src) {
			switch e.Type {
			case EnterEvent:
				if !e.IsBlock() {
					if b != nil && b.inHeading && (e.Node == token.SoftBreak || e.Node == token.HardBreak) {
						b.heading.WriteByte('\n')
					}
					continue
				}
				if depth == 0 {
					b = &segBuild{source: clampRange(e.Source, len(src))}
					if e.Node == token.Heading {
						b.startHeading(e.Level, true)
					}
				} else if b != nil && e.Node == token.Heading {
					b.startHeading(e.Level, false)
				}
				if !IsLeafNode(e.Node) {
					depth++
				}
			case LeaveEvent:
				if !e.IsBlock() {
					continue
				}
				if b != nil && b.inHeading && e.Node == token.Heading {
					b.finishHeading()
				}
				if !IsLeafNode(e.Node) && depth > 0 {
					depth--
				}
				if depth == 0 && b != nil {
					if c, ok := pk.add(b.done()); ok && !yield(c) {
						return
					}
					b = nil
				}
			case TextEvent, CodeEvent:
				if b != nil && b.inHeading {
					b.heading.WriteString(e.Text)
				}
			}
		}
		if b != nil {
			if c, ok := pk.add(b.done()); ok && !yield(c) {
				return
			}
		}
		if c, ok := pk.finish(); ok {
			yield(c)
		}
	}
}

// segBuild collects one top-level block while the walker is inside it.
type segBuild struct {
	source    Range
	heading   strings.Builder
	inHeading bool
	topHead   bool
	level     int
	head      *Heading
	inner     []Heading
}

func (b *segBuild) startHeading(level int, top bool) {
	b.inHeading = true
	b.topHead = top
	b.level = level
	b.heading.Reset()
}

func (b *segBuild) finishHeading() {
	h := Heading{Level: b.level, Text: b.heading.String()}
	if b.topHead {
		b.head = &h
	} else {
		b.inner = append(b.inner, h)
	}
	b.inHeading = false
}

type segment struct {
	source  Range
	heading *Heading
	inner   []Heading
}

func (b *segBuild) done() segment {
	return segment{source: b.source, heading: b.head, inner: b.inner}
}

func clampRange(r Range, n int) Range {
	if r.Start < 0 {
		r.Start = 0
	}
	if r.End > n {
		r.End = n
	}
	if r.End < r.Start {
		r.End = r.Start
	}
	return r
}

type packer struct {
	src     string
	budget  int
	counter TokenCounter
	stack   []Heading
	cur     chunkAcc
}

type chunkAcc struct {
	start, end int
	crumb      []Heading
	n          int
}

func (p *packer) add(seg segment) (Chunk, bool) {
	seg.source = clampRange(seg.source, len(p.src))
	var flushed Chunk
	did := false
	if p.cur.n > 0 && p.counter(p.span(seg.source.End)) > p.budget {
		flushed, did = p.take()
	}
	if p.cur.n == 0 {
		p.cur.start = seg.source.Start
		p.cur.crumb = p.crumbFor(seg)
	}
	if seg.source.End > p.cur.end {
		p.cur.end = seg.source.End
	}
	p.cur.n++
	p.note(seg)
	return flushed, did
}

func (p *packer) finish() (Chunk, bool) { return p.take() }

func (p *packer) take() (Chunk, bool) {
	if p.cur.n == 0 || p.cur.end <= p.cur.start {
		p.cur = chunkAcc{}
		return Chunk{}, false
	}
	c := Chunk{
		Source:     Range{Start: p.cur.start, End: p.cur.end},
		Breadcrumb: p.cur.crumb,
	}
	if p.cur.end <= len(p.src) && p.cur.start >= 0 {
		c.Text = p.src[p.cur.start:p.cur.end]
	}
	p.cur = chunkAcc{}
	return c, true
}

func (p *packer) span(end int) string {
	s, e := p.cur.start, end
	if s < 0 {
		s = 0
	}
	if e > len(p.src) {
		e = len(p.src)
	}
	if e < s {
		return ""
	}
	return p.src[s:e]
}

func (p *packer) crumbFor(seg segment) []Heading {
	if seg.heading != nil {
		base := trimHeadings(p.stack, seg.heading.Level)
		base = append(base, *seg.heading)
		return base
	}
	out := make([]Heading, len(p.stack))
	copy(out, p.stack)
	return out
}

func (p *packer) note(seg segment) {
	if seg.heading != nil {
		p.stack = append(trimHeadings(p.stack, seg.heading.Level), *seg.heading)
		return
	}
	for _, h := range seg.inner {
		p.stack = append(trimHeadings(p.stack, h.Level), h)
	}
}

func trimHeadings(stack []Heading, level int) []Heading {
	i := len(stack)
	for i > 0 && stack[i-1].Level >= level {
		i--
	}
	out := make([]Heading, i, i+1)
	copy(out, stack[:i])
	return out
}
