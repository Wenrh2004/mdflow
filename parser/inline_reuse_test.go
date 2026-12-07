package parser

import (
	"testing"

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
		pos:              4,
		src:              "old",
		parsedTextStarts: map[*token.Inline]bool{&marker: true},
		waiting:          true,
		sealLocal:        true,
		hasTextBoundary:  true,
		speculative:      true,
		work:             9,
		imageDepth:       2,
		positions:        &inlineSource{},
		pending:          pendingReference{key: "old"},
		textFrom:         4,
		textEnd:          7,
		head:             1,
		tail:             1,
		delimiterHead:    1,
		delimiterTail:    1,
		bracketTop:       1,
		inactiveLinks:    1,
		imageBangAt:      1,
		items:            make([]inlineItem, 3, 8),
		delimiters:       make([]delimiter, 2, 6),
		brackets:         make([]bracket, 2, 5),
		text:             make([]byte, 4, 32),
		memos:            make([]inlineMemoSlot, 1, 4),
	}
	dirty.bareLinkDest.ready = true
	dirty.bareLinkDest.parenClose = make([]int, 2, 9)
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
	if got.pending != (pendingReference{}) || got.work != 0 || got.imageDepth != 0 || got.pos != 0 || got.textEnd != 0 {
		t.Fatalf("pooled counters leaked: pending=%+v work=%d imageDepth=%d pos=%d textEnd=%d", got.pending, got.work, got.imageDepth, got.pos, got.textEnd)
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
	if got.bareLinkDest.ready || cap(got.bareLinkDest.parenClose) != 9 {
		t.Fatalf("bare link cache ready=%v cap=%d", got.bareLinkDest.ready, cap(got.bareLinkDest.parenClose))
	}
	if got.backticks.frontier != 0 || got.backticks.byLength == nil || len(got.backticks.byLength) != 0 {
		t.Fatalf("backtick cache = %+v", got.backticks)
	}
}
