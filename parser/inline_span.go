package parser

import (
	"maps"
	"slices"

	"github.com/Wenrh2004/mdflow/token"
)

// An opener stays literal until the scanner reaches its closer. Other rules
// can therefore own code spans, escapes and link titles containing markers.
type inlineSpan struct {
	item, delimiterBottom, bracketTop int
	tag                               token.Tag
}

type inlineSpans struct {
	open                  []inlineSpan
	skips                 map[int]int         // suppressed opener position -> end of closing marker
	unpaired              map[token.Tag][]int // closer ends outside opaque labels, in source order
	scanned, checkedLabel int
	lookahead             *spanLookahead
}

func (m *inlineSpans) CloneInlineMemo() InlineMemo {
	// A preview can rebuild lexical caches. Only the pairing decisions
	// and the range they cover belong to the suspended cursor.
	return &inlineSpans{
		open: slices.Clone(m.open), skips: maps.Clone(m.skips),
		unpaired: maps.Clone(m.unpaired), scanned: m.scanned, checkedLabel: m.checkedLabel,
	}
}

// MarkSpan handles a width-byte marker for a paired custom inline. All
// registered rules share the nesting stack. An unmatched opener remains
// text and an unmatched closer is declined. Return this method's result
// from InlineRule.Match.
//
// Suppress a span to skip its entire body without resolving its references.
// In that case tag identifies the matching marker but produces no token.
func (s *InlineState) MarkSpan(width int, tag token.Tag, closing, suppress bool) bool {
	if scan := s.spanScan; scan != nil {
		if suppress {
			scan.mark(s, width, tag, closing)
		}
		s.Advance(width)
		return true
	}
	m := s.memo(token.NoTag, func() InlineMemo { return &inlineSpans{} }).(*inlineSpans)
	if suppress {
		return !closing && m.skip(s)
	}
	if !closing {
		s.Emit(token.Inline{Node: token.Text, Text: s.src[s.pos : s.pos+width]})
		m.open = append(m.open, inlineSpan{item: s.tail, delimiterBottom: s.delimiterTail, bracketTop: s.bracketTop, tag: tag})
		s.Advance(width)
		return true
	}
	i := len(m.open) - 1
	if i < 0 || m.open[i].tag != tag {
		return false
	}
	opener := m.open[i]
	m.open = m.open[:i]
	// Unmatched brackets in the body stay literal. Never restore a bracket
	// already closed inside the span, which would cross a link boundary.
	if opener.bracketTop != noInlineIndex && s.brackets[opener.bracketTop].closed {
		return false
	}
	s.bracketTop = opener.bracketTop
	// As for link labels, delimiters inside a span must not reach outside.
	s.flush()
	s.work += processEmphasis(s, opener.delimiterBottom)
	s.work += s.clearDelimiters(opener.delimiterBottom)
	s.items[opener.item].tok = token.Inline{Node: token.Custom, Tag: tag}
	s.appendItem(inlineItem{tok: token.Inline{Node: token.Custom, Tag: tag, Close: true}})
	s.Advance(width)
	return true
}

// Search only as far as the matching closer. A bracket, backtick or
// reference in the hidden body must not decide the syntax that follows it.
// An unmatched opener reaches EOF once and indexes all nested pairs.
func (m *inlineSpans) skip(s *InlineState) bool {
	if s.pos >= m.scanned {
		if m.skips == nil {
			m.skips = make(map[int]int)
		}
		if m.lookahead == nil {
			m.lookahead = &spanLookahead{nextTrigger: s.nextTrigger}
		}
		m.scanned = m.index(s, s.src, s.pos, 0, m.lookahead)
		if after, ok := m.skips[s.pos]; ok {
			// No nested decision is reachable after we consume the body.
			m.skips, m.unpaired = nil, nil
			s.Suppress(after - s.pos)
			return true
		}
		return false
	}
	if s.bracketTop != noInlineIndex {
		// An unmatched outer span left explicit labels opaque. If the
		// live parser falls back to a label's text, inspect that label
		// once. A valid label cannot contain another unescaped bracket.
		start := s.brackets[s.bracketTop].sourceStart
		if start > m.checkedLabel && start >= 2 && s.src[start-2] == ']' {
			m.checkedLabel = start
			if _, end, ok := scanReferenceDefinitionLabel(s.src, start-1); ok && s.pos < end {
				m.index(s, s.src[s.pos:end-1], 0, s.pos, nil)
			}
		}
	}
	after, ok := m.skips[s.pos]
	if ok {
		s.Suppress(after - s.pos)
	}
	return ok
}

// A fresh bracket and delimiter stack isolates each body. The lookahead
// indexes still describe the same source and advance monotonically across
// bodies, including extension probes for missing closers.
type spanLookahead struct {
	nextTrigger  int
	bareLinkEnds []int
	backticks    backtickScanCache
	autolink     autolinkScanCache
	memos        []inlineMemoSlot
}

func (a *spanLookahead) swap(s *InlineState) {
	a.nextTrigger, s.nextTrigger = s.nextTrigger, a.nextTrigger
	a.bareLinkEnds, s.bareLinkEnds = s.bareLinkEnds, a.bareLinkEnds
	a.backticks, s.backticks = s.backticks, a.backticks
	a.autolink, s.autolink = s.autolink, a.autolink
	a.memos, s.memos = s.memos, a.memos
}

type hiddenOpener struct {
	tag                            token.Tag
	pos, bracketTop, inactiveLinks int
}

type spanScan struct {
	start, offset int
	pending       []hiddenOpener
	counts        map[token.Tag]int
	pairs         *inlineSpans
}

func (m *inlineSpans) index(s *InlineState, src string, from, offset int, cache *spanLookahead) int {
	refs := referenceResolver{sealed: true}
	scan := s.parser.acquireInlineState(src, s.context, &refs, nil)
	scan.pos = from
	scan.spanScan = &spanScan{start: from, offset: offset, counts: make(map[token.Tag]int), pairs: m}
	if cache != nil {
		cache.swap(scan)
	}
	runInlineState(scan)
	if cache != nil {
		cache.swap(scan)
	}
	end := scan.pos
	if offset != 0 && len(m.unpaired) != 0 {
		m.completeLabel(scan.spanScan.pending, offset, offset+end)
	}
	s.AddWork(scan.work + end - from)
	scan.spanScan = nil
	releaseInlineState(scan)
	return end
}

// A reference label is opaque to a hidden body. If the body was
// unmatched and the live parser reads the label as text, a marker inside
// it can still end beyond the label. Consume only closers already seen by
// the isolated scan. Re-scanning the suffix for each label is quadratic.
func (m *inlineSpans) completeLabel(pending []hiddenOpener, offset, end int) {
	for i := len(pending) - 1; i >= 0; i-- {
		opener := pending[i]
		ends := m.unpaired[opener.tag]
		for len(ends) > 0 && ends[0] <= end {
			ends = ends[1:]
		}
		if len(ends) > 0 {
			m.skips[offset+opener.pos] = ends[0]
			ends = ends[1:]
		}
		m.unpaired[opener.tag] = ends
	}
}

func (m *spanScan) mark(s *InlineState, width int, tag token.Tag, closing bool) {
	if !closing {
		// Links cannot start inside a suppressed body and consume a
		// parent's closer, or invalidate a link around the body.
		m.pending = append(m.pending, hiddenOpener{tag, s.pos, s.bracketTop, s.inactiveLinks})
		m.counts[tag]++
		s.bracketTop, s.inactiveLinks = noInlineIndex, noInlineIndex
		return
	}
	if m.counts[tag] == 0 {
		if m.offset == 0 {
			if m.pairs.unpaired == nil {
				m.pairs.unpaired = make(map[token.Tag][]int)
			}
			m.pairs.unpaired[tag] = append(m.pairs.unpaired[tag], s.pos+width)
		}
		return
	}
	// Discard unpaired markers of other kinds inside this pair. Each
	// opener is popped once, even with many mismatched closing tags.
	for {
		i := len(m.pending) - 1
		opener := m.pending[i]
		m.pending = m.pending[:i]
		m.counts[opener.tag]--
		if opener.tag != tag {
			continue
		}
		s.bracketTop, s.inactiveLinks = opener.bracketTop, opener.inactiveLinks
		m.pairs.skips[m.offset+opener.pos] = m.offset + s.pos + width
		if m.offset == 0 && opener.pos == m.start {
			// The live source is unchanged. Stop only this isolated scan.
			s.src = s.src[:s.pos+width]
		}
		return
	}
}
