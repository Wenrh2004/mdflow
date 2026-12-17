package parser

import (
	"slices"
	"strings"
	"testing"

	"github.com/Wenrh2004/mdflow/internal/drive"
	"github.com/Wenrh2004/mdflow/token"
)

// TestAcquireInlineStateDropsPooledResidue is the check for 4632470.
// acquire used to assign fields one by one and left parsedTextStarts in place,
// so a pooled state could hand the next leaf token addresses from the previous
// one. Pool.New returns the dirty state directly, which is the checkout that
// skips releaseInlineState.
func TestAcquireInlineStateDropsPooledResidue(t *testing.T) {
	p := &InlineRules{}
	marker := token.Inline{Node: token.Text, Text: "stale"}
	dirty := &InlineState{
		inlineScalars: inlineScalars{
			pos:             4,
			waiting:         true,
			sealLocal:       true,
			hasTextBoundary: true,
			speculative:     true,
			strongOpens:     2,
			work:            9,
			imageDepth:      2,
			textFrom:        4,
			textEnd:         7,
			head:            1,
			tail:            1,
			delimiterHead:   1,
			delimiterTail:   1,
			bracketTop:      1,
			inactiveLinks:   1,
			imageBangAt:     1,
		},
		src:              "old",
		parsedTextStarts: map[*token.Inline]bool{&marker: true},
		positions:        &inlineSource{},
		pending:          pendingReference{key: "old"},
		items:            make([]inlineItem, 3, 8),
		delimiters:       make([]delimiter, 2, 6),
		brackets:         make([]bracket, 2, 5),
		text:             make([]byte, 4, 32),
		memos:            make([]inlineMemoSlot, 1, 4),
	}
	dirty.bareLinkEnds = make([]int, 2, 9)
	dirty.autolink.close = 3
	dirty.autolink.noClose = true
	dirty.backticks.frontier = 4
	dirty.backticks.byLength = map[int]backtickRunPositions{1: {}}
	p.statePool.New = func() any { return dirty }

	got := p.acquireInlineState("new", 0, nil, nil)
	if got != dirty {
		t.Fatal("acquireInlineState did not reset the pooled state")
	}
	if got.parsedTextStarts != nil {
		t.Fatal("parsedTextStarts leaked from a pooled InlineState (stale token keys, 4632470); zero the state on acquire instead of clearing fields one by one")
	}
	if got.positions != nil || got.waiting || got.sealLocal || got.hasTextBoundary || got.speculative {
		t.Fatalf("pooled flags leaked: positions=%v waiting=%v sealLocal=%v boundary=%v speculative=%v", got.positions, got.waiting, got.sealLocal, got.hasTextBoundary, got.speculative)
	}
	if got.pending != (pendingReference{}) || got.work != 0 || got.imageDepth != 0 || got.pos != 0 || got.textEnd != 0 || got.strongOpens != 0 {
		t.Fatalf("pooled counters leaked: pending=%+v work=%d imageDepth=%d pos=%d textEnd=%d strongOpens=%d", got.pending, got.work, got.imageDepth, got.pos, got.textEnd, got.strongOpens)
	}
	if got.src != "new" || got.textFrom != -1 || got.parser != p || got.refs != nil || got.document != nil {
		t.Fatalf("acquire arguments not applied: src=%q textFrom=%d parser=%v refs=%v document=%v", got.src, got.textFrom, got.parser, got.refs, got.document)
	}
	for _, idx := range []int{got.head, got.tail, got.delimiterHead, got.delimiterTail, got.bracketTop, got.inactiveLinks, got.imageBangAt} {
		if idx != noInlineIndex {
			t.Fatalf("index sentinel = %d, want %d", idx, noInlineIndex)
		}
	}
	if got.autolink.close != noInlineIndex || got.autolink.noClose {
		t.Fatalf("autolink cache = %+v", got.autolink)
	}
	if cap(got.items) != 8 || len(got.items) != 0 || cap(got.text) != 32 || len(got.text) != 0 || cap(got.memos) != 4 || len(got.memos) != 0 {
		t.Fatalf("scratch buffers not reused: items %d/%d text %d/%d memos %d/%d", len(got.items), cap(got.items), len(got.text), cap(got.text), len(got.memos), cap(got.memos))
	}
	if cap(got.delimiters) != 6 || cap(got.brackets) != 5 {
		t.Fatalf("delimiter/bracket cap = %d/%d", cap(got.delimiters), cap(got.brackets))
	}
	if len(got.bareLinkEnds) != 0 || cap(got.bareLinkEnds) != 9 {
		t.Fatalf("bare link cache len=%d cap=%d", len(got.bareLinkEnds), cap(got.bareLinkEnds))
	}
	if got.backticks.frontier != 0 || got.backticks.byLength == nil || len(got.backticks.byLength) != 0 {
		t.Fatalf("backtick cache = %+v", got.backticks)
	}
}

func TestPositionedCursorRelease(t *testing.T) {
	for _, tc := range []struct{ capacity, retained int }{
		{maxPooledInlineRanges, maxPooledInlineRanges},
		{maxPooledInlineRanges + 1, 0},
	} {
		p := New().Inline()
		pos := &inlineSource{items: make([]drive.Range, 0, tc.capacity)}
		state := &InlineState{spareSource: pos}
		p.statePool.New = func() any { return state }
		var ranges []drive.Range
		_, cursor := p.startPositioned(nil, "*a* [pending]", 0, &referenceResolver{}, nil, &ranges)
		if cursor == nil || cursor.state.positions != pos || len(pos.items) == 0 {
			t.Fatal("paused cursor did not reuse the range buffer")
		}
		cursor.Release()
		cursor.Release()
		if state.positions != nil || state.spareSource != pos || pos.output != nil || len(pos.items) != 0 || len(ranges) != 0 {
			t.Fatal("abandoned cursor retained or published source positions")
		}
		if cap(pos.items) != tc.retained {
			t.Fatalf("range capacity after release = %d, started with %d, want %d", cap(pos.items), tc.capacity, tc.retained)
		}
	}
}

func TestUnpositionedCursorKeepsScratchPrivate(t *testing.T) {
	p := New().Inline()
	spare := &inlineSource{items: make([]drive.Range, 0, 8)}
	p.statePool.New = func() any { return &InlineState{spareSource: spare} }
	_, cursor, _ := p.startContext(nil, "[ref]", 0, &referenceResolver{}, nil, false)
	if cursor == nil {
		t.Fatal("missing pause at [ref]")
	}
	defer cursor.Release()
	preview := cursor.cloneFor(nil)
	defer preview.Release()
	if cursor.state.positions != nil || cursor.state.spareSource != spare ||
		preview.state.positions != nil || preview.state.spareSource != nil {
		t.Fatal("ordinary scan activated or shared spare range storage")
	}
}

// A rejected trigger amid verbatim text shouldn't force the positioned
// scanner to buffer the paragraph or record a range for each byte.
func TestVerbatimTextUsesSourceRange(t *testing.T) {
	src := strings.Repeat("word! ", 8192) + "x  \nend"
	p := New().Inline()
	var ranges []drive.Range
	s := p.acquireInlineState(src, 0, &referenceResolver{sealed: true}, nil)
	s.positions = &inlineSource{output: &ranges}
	if !runPositionedInline(s) {
		t.Fatal("unexpected reference")
	}
	scratch := cap(s.text)
	out, _ := finishInlineState(s, nil)
	end := len(src) - len("  \nend")
	want := []drive.Range{{End: end}, {Start: end, End: end + 3}, {Start: end + 3, End: len(src)}}
	if len(out) != 3 || out[0].Text != src[:end] || out[1].Node != token.HardBreak || out[2].Text != "end" || !slices.Equal(ranges, want) {
		t.Fatalf("tokens=%d, ranges=%+v", len(out), ranges)
	}
	if scratch != 0 {
		t.Fatalf("verbatim text allocated %d bytes of scratch space", scratch)
	}
}

func TestTransformedTextKeepsSourceRanges(t *testing.T) {
	p := New().Inline()
	left, right := strings.Repeat("abc!", 1024), strings.Repeat("文", 1024)
	for _, tc := range []struct{ encoded, decoded string }{
		{"&amp;", "&"},
		{"\\*", "*"},
		{"&NotEqualTilde;", "≂̸"},
	} {
		text := left + tc.encoded + right
		src := text + "&#32; \nx"
		var ranges []drive.Range
		out, cursor := p.startPositioned(nil, src, 0, &referenceResolver{sealed: true}, nil, &ranges)
		if cursor != nil {
			cursor.Release()
			t.Fatal("unexpected reference")
		}
		want := []drive.Range{{End: len(text)}, {Start: len(text), End: len(src) - 1}, {Start: len(src) - 1, End: len(src)}}
		if len(out) != 3 || out[0].Text != left+tc.decoded+right || out[1].Node != token.HardBreak || out[2].Text != "x" || !slices.Equal(ranges, want) {
			t.Fatalf("%s: got %d tokens and ranges %+v", tc.encoded, len(out), ranges)
		}
	}
}

func TestImageAfterTransformedText(t *testing.T) {
	const src = "a&amp; ![b](url)"
	p := New().Inline()
	var ranges []drive.Range
	out, cursor := p.startPositioned(nil, src, 0, &referenceResolver{sealed: true}, nil, &ranges)
	if cursor != nil {
		cursor.Release()
		t.Fatal("unexpected reference")
	}
	want := []drive.Range{{End: 7}, {Start: 7, End: 9}, {Start: 9, End: 10}, {Start: 10, End: len(src)}}
	if len(out) != 4 || out[0].Text != "a& " || out[1].Node != token.Image || !slices.Equal(ranges, want) {
		t.Fatalf("tokens=%+v, ranges=%v", out, ranges)
	}
}

// Exercise multiple edits in one Match and a match that advances the
// cursor without appending or flushing text.
type positionEdits struct{}

func (positionEdits) Name() string     { return "position-edits" }
func (positionEdits) Triggers() []byte { return []byte{'~', '\n'} }
func (positionEdits) Match(s *InlineState) bool {
	rest := s.Src()[s.Pos():]
	switch {
	case strings.HasPrefix(rest, "~  "):
		s.MarkDelimiter(1, token.NewTag("parser.position-edits"), false)
		s.AddText("  ")
		s.Advance(2)
	case strings.HasPrefix(rest, "\n%"):
		s.Advance(2)
	default:
		return false
	}
	return true
}

func TestPositionedRuleEdits(t *testing.T) {
	rules := New()
	rules.PrependInlineRule(positionEdits{})
	for _, tc := range []struct {
		src, text string
		ranges    []drive.Range
	}{
		{"~  \nx", "~", []drive.Range{{End: 1}, {Start: 1, End: 4}, {Start: 4, End: 5}}},
		{"a &amp; ~  \nx", "a & ~", []drive.Range{{End: 9}, {Start: 9, End: 12}, {Start: 12, End: 13}}},
		{"a\t\n%\n%z", "a\tz", []drive.Range{{End: 7}}},
		{"a  \n%\n%x  \ny", "a  x", []drive.Range{{End: 8}, {Start: 8, End: 11}, {Start: 11, End: 12}}},
	} {
		var ranges []drive.Range
		out, cursor := rules.Inline().startPositioned(nil, tc.src, 0, &referenceResolver{sealed: true}, nil, &ranges)
		if cursor != nil {
			cursor.Release()
			t.Fatal("unexpected reference")
		}
		if len(out) != len(tc.ranges) || out[0].Text != tc.text || !slices.Equal(ranges, tc.ranges) {
			t.Errorf("%q: got %+v at %+v, want %q at %+v", tc.src, out, ranges, tc.text, tc.ranges)
		}
	}
}
