package mdflow

import (
	"context"
	"iter"
	"slices"
	"strings"
	"unicode/utf8"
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
// Splits fall on block boundaries. When the next block would exceed the
// budget, the most recent top-level heading starts the next chunk if its
// section so far fits there with that block. No block, including a table or
// code block, is cut in half. Oversized blocks are returned on their own.
// A non-positive budget puts each block in its own chunk.
//
// Tables are the blocks produced by the table extension. With that extension
// disabled, a pipe row is an ordinary paragraph and may share a chunk with
// its neighbours.
func (p *Parser) Chunks(src string, budget int, counter TokenCounter) iter.Seq[Chunk] {
	return p.ChunksContext(context.Background(), src, budget, counter)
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

func (b *segBuild) finishHeading(p *Parser, ids *Slugger) {
	h := Heading{Level: b.level, Text: b.heading.String()}
	h.ID = p.headingID(ids, h.Text)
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
	split   sectionBreak
}

type chunkAcc struct {
	Range
	crumb []Heading
	runes int
}

// Retain one alternative split, without buffering the section's blocks.
// The prefix ends before the heading and the suffix begins at the heading.
type sectionBreak struct {
	prefixEnd int
	start     int
	crumb     []Heading
}

func (p *packer) add(seg segment) (Chunk, bool) {
	r := seg.source
	if r.End <= r.Start {
		return Chunk{}, false // synthetic events have no source to slice
	}
	if seg.heading != nil {
		p.stack = pushHeading(p.stack, *seg.heading)
	}
	var out Chunk
	if p.cur.End == 0 {
		p.cur = p.start(r, p.stack)
	} else if extended := p.extend(r.End); p.fits(extended) {
		if seg.heading != nil {
			p.split = sectionBreak{prefixEnd: p.cur.End, start: r.Start, crumb: p.stack}
		}
		p.cur = extended
	} else {
		next := p.start(r, p.stack)
		if seg.heading == nil && p.split.prefixEnd != 0 && p.split.start < r.End {
			section := p.start(Range{Start: p.split.start, End: r.End}, p.split.crumb)
			if p.fits(section) {
				p.cur.End = p.split.prefixEnd
				next = section
			}
		}
		out = p.chunk()
		p.cur = next
		p.split = sectionBreak{}
	}
	for _, h := range seg.inner {
		p.stack = pushHeading(p.stack, h)
	}
	return out, out.Source.End != 0
}

func (p *packer) start(r Range, crumb []Heading) chunkAcc {
	cur := chunkAcc{Range: r, crumb: crumb}
	if p.counter == nil && p.budget > 0 {
		cur.runes = RuneTokens(p.src[r.Start:r.End])
	}
	return cur
}

// Only rune counts are additive at block boundaries. A model tokenizer
// may combine tokens across a boundary, so give it the entire candidate.
func (p *packer) extend(end int) chunkAcc {
	next := p.cur
	if p.counter == nil && p.budget > 0 && end > next.End {
		next.runes += RuneTokens(p.src[next.End:end])
	}
	next.End = max(next.End, end)
	return next
}

func (p *packer) fits(c chunkAcc) bool {
	if p.budget <= 0 {
		return false
	}
	if p.counter != nil {
		return p.counter(p.src[c.Start:c.End]) <= p.budget
	}
	return c.runes <= p.budget
}

func (p *packer) chunk() Chunk {
	return Chunk{
		Source:     p.cur.Range,
		Text:       p.src[p.cur.Start:p.cur.End],
		Breadcrumb: slices.Clone(p.cur.crumb),
	}
}

func pushHeading(stack []Heading, h Heading) []Heading {
	i := len(stack)
	for i > 0 && stack[i-1].Level >= h.Level {
		i--
	}
	// Earlier breadcrumbs can still be held by the pending chunk or split.
	return append(stack[:i:i], h)
}
