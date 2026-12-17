package parser

import (
	"strings"
	"testing"

	"github.com/Wenrh2004/mdflow/token"
)

func TestBlockStateDropsConsumedDocumentReferences(t *testing.T) {
	state := newBlockState(New())
	line := strings.Repeat("retained", 128)

	state.feedLine("- " + line)
	state.closeAll()
	assertBlockEventsCleared(t, "released list buffer", state.held[:cap(state.held)])
	for i, retained := range state.leafStore.lines[:cap(state.leafStore.lines)] {
		if retained != "" {
			t.Fatalf("closed-leaf slot %d retained consumed input", i)
		}
	}
	state.releaseEvents()
	assertBlockEventsCleared(t, "released line event buffer", state.events[:cap(state.events)])

	state.reset(state.rules)
	assertBlockEventsCleared(t, "line event buffer", state.events[:cap(state.events)])
	for i, retained := range state.leafStore.lines[:cap(state.leafStore.lines)] {
		if retained != "" {
			t.Fatalf("open-leaf slot %d retained consumed input", i)
		}
	}

	tag := token.NewTag("block_retention_accumulator")
	rules := New()
	rules.AddLeafRule(retentionAccumulatorRule{tag: tag})
	AddFinalise(rules, tag, func(s *BlockState, _ []string, scratch string) {
		s.EmitLeaf(token.Leaf{Node: token.CustomLeaf, Tag: tag, Content: scratch, Literal: true})
	})
	accumulator := newBlockState(rules)
	accumulator.feedLine(":::" + line)
	if accumulator.leafStore.scratch != nil || accumulator.leafStore.info != "" {
		t.Fatalf("closed accumulator retained scratch: %+v", accumulator.leafStore)
	}
	for i, retained := range accumulator.leafStore.lines[:cap(accumulator.leafStore.lines)] {
		if retained != "" {
			t.Fatalf("closed accumulator line slot %d retained input", i)
		}
	}
}

func TestSetextHeadingDropsConsumedParagraphReferences(t *testing.T) {
	state := newBlockState(New())
	line := strings.Repeat("retained", 128)

	state.feedLine(line)
	state.feedLine("===")
	assertLeafLinesCleared(t, "setext heading", state.leafStore.lines[:cap(state.leafStore.lines)])

	state.feedLine("[label]: /" + line)
	state.feedLine("---")
	assertLeafLinesCleared(t, "definition-only setext candidate", state.leafStore.lines[:cap(state.leafStore.lines)])
}

type retentionAccumulatorRule struct{ tag token.Tag }

func (r retentionAccumulatorRule) Name() string { return "retention_accumulator" }
func (r retentionAccumulatorRule) Open(s *BlockState, in Line) bool {
	line := in.Text
	if !strings.HasPrefix(line, ":::") {
		return false
	}
	StartAccumulator(s, r.tag, line)
	s.AppendLine(line)
	s.CloseLeaf()
	return true
}

func assertBlockEventsCleared(t *testing.T, name string, events []token.BlockEvent) {
	t.Helper()
	for i, event := range events {
		if event != (token.BlockEvent{}) {
			t.Fatalf("%s slot %d retained event %+v", name, i, event)
		}
	}
}

func assertLeafLinesCleared(t *testing.T, name string, lines []string) {
	t.Helper()
	for i, line := range lines {
		if line != "" {
			t.Fatalf("%s slot %d retained consumed input", name, i)
		}
	}
}

func TestPromoteParagraphReusesAndDropsSkippedReferences(t *testing.T) {
	tag := token.NewTag("block_retention_promote")
	def := "[a]: /" + strings.Repeat("retained", 64)
	header := "| h1 | h2 |"

	// Inside a list item so the open paragraph carries InlineContextListItemHead,
	// verifying resetKeepLines clears context alongside shifting lines.
	state := newBlockState(New())
	pos := (*blockDriver)(state).WithSourcePositions()
	feed := func(line string, start, end int) {
		pos.SetLine(start, end)
		state.feedLine(line)
	}
	line1 := "- " + def
	line2 := "  " + header
	line3 := "  | - | - |"
	o1 := 0
	o2 := len(line1) + 1
	o3 := o2 + len(line2) + 1
	feed(line1, o1, o1+len(line1))
	feed(line2, o2, o2+len(line2))
	pos.SetLine(o3, o3+len(line3))
	state.positions.beginLine(line3, line3)
	state.positions.rest = newBlockLine(line3)

	if state.leaf == nil || state.leaf.context == 0 {
		t.Fatalf("expected open paragraph with list-item-head context, got %+v", state.leaf)
	}
	origCap := cap(state.leafStore.lines)
	origPosCap := cap(state.positions.lines)

	PromoteParagraph(state, tag, "scratch")

	if state.leaf != &state.leafStore {
		t.Fatal("promoted leaf does not point to leafStore")
	}
	if state.leaf.node != token.CustomLeaf || state.leaf.tag != tag || state.leaf.context != 0 {
		t.Fatalf("unexpected promoted leaf metadata: %+v", state.leaf)
	}
	if state.leaf.scratch != "scratch" {
		t.Fatalf("unexpected promoted scratch: %v", state.leaf.scratch)
	}
	if cap(state.leafStore.lines) != origCap {
		t.Fatalf("leafStore.lines reallocated: cap %d -> %d", origCap, cap(state.leafStore.lines))
	}
	if len(state.leaf.lines) != 1 || state.leaf.lines[0] != header {
		t.Fatalf("promoted lines = %q, want [%q]", state.leaf.lines, header)
	}
	assertLeafLinesCleared(t, "promoted tail", state.leafStore.lines[len(state.leaf.lines):cap(state.leafStore.lines)])
	if _, ok := state.references.lookup("a"); !ok {
		t.Fatal("leading reference definition was not registered")
	}

	if cap(state.positions.lines) != origPosCap {
		t.Fatalf("positions.lines reallocated: cap %d -> %d", origPosCap, cap(state.positions.lines))
	}
	if len(state.positions.lines) != 1 {
		t.Fatalf("positions.lines len = %d, want 1", len(state.positions.lines))
	}
	for i, sc := range state.positions.lines[1:cap(state.positions.lines)] {
		if sc.bytes != nil || sc.width != 0 || sc.start != 0 || sc.anchor != 0 || sc.ending != (driveRangeZero) {
			t.Fatalf("positions.lines tail slot %d retained data: %+v", i+1, sc)
		}
	}
	if state.positions.promotionEnd != o3+len(line3) {
		t.Fatalf("promotionEnd = %d, want %d", state.positions.promotionEnd, o3+len(line3))
	}

	// Fallback when no paragraph is open (e.g. closed or non-paragraph leaf).
	state.leaf = nil
	PromoteParagraph(state, tag, "fallback")
	if state.leaf != &state.leafStore || state.leaf.node != token.CustomLeaf || state.leaf.scratch != "fallback" {
		t.Fatalf("fallback PromoteParagraph failed: %+v", state.leaf)
	}
	assertLeafLinesCleared(t, "fallback leaf", state.leafStore.lines[:cap(state.leafStore.lines)])
}

var driveRangeZero = sourceContent{}.ending

func TestJoinLinesNewlineParity(t *testing.T) {
	cases := [][]string{
		nil,
		{},
		{""},
		{"alpha"},
		{"alpha", "beta"},
		{"alpha", ""},
		{"", "beta", ""},
		{"line1", "line2", "line3"},
	}
	for _, lines := range cases {
		got := joinLinesNewline(lines)
		want := ""
		if len(lines) > 0 {
			want = joinLines(lines) + "\n"
		}
		if got != want {
			t.Fatalf("joinLinesNewline(%q) = %q, want %q", lines, got, want)
		}
	}
}

func TestBlockLineConsumeLeadingUpTo3AndLeadRest(t *testing.T) {
	// Tab at column 0 reaches 4 columns and must fail without splitting the tab.
	rest, indent, ok := newBlockLine("\tfoo").consumeLeadingUpTo3()
	if ok || indent != 4 || rest.pad != 0 {
		t.Fatalf("tab at col 0: rest=%+v indent=%d ok=%v", rest, indent, ok)
	}

	// Space + tab at column 0 reaches 4 columns and must fail without splitting.
	rest, indent, ok = newBlockLine(" \tfoo").consumeLeadingUpTo3()
	if ok || indent != 4 || rest.pad != 0 {
		t.Fatalf("space+tab at col 0: rest=%+v indent=%d ok=%v", rest, indent, ok)
	}

	// Tab at column 1 advances 3 columns (to tab stop 4) and succeeds.
	rest, indent, ok = (blockLine{raw: "\tfoo", column: 1}).consumeLeadingUpTo3()
	if !ok || indent != 3 || rest.column != 4 || rest.pad != 0 || rest.Text() != "foo" {
		t.Fatalf("tab at col 1: rest=%+v indent=%d ok=%v", rest, indent, ok)
	}

	// Partial tab padding <= 3 is consumed cleanly.
	rest, indent, ok = (blockLine{raw: "\tfoo", off: 1, column: 2, pad: 2}).consumeLeadingUpTo3()
	if !ok || indent != 2 || rest.column != 4 || rest.pad != 0 || rest.Text() != "foo" {
		t.Fatalf("split pad: rest=%+v indent=%d ok=%v", rest, indent, ok)
	}

	// leadRest parity with lead and blank.
	for _, raw := range []string{"", "   \t ", "  \vfoo", "\fbar", "\u00a0baz", "  > q", "\tcode"} {
		bl := newBlockLine(raw)
		wantInd, wantFirst := bl.lead()
		gotRest, gotInd, gotFirst := bl.leadRest()
		if gotInd != wantInd || gotFirst != wantFirst {
			t.Fatalf("leadRest(%q) = (%d, %d), want (%d, %d)", raw, gotInd, gotFirst, wantInd, wantFirst)
		}
		if (gotRest.off >= len(gotRest.raw)) != bl.blank() {
			t.Fatalf("leadRest(%q) blank mismatch: off=%d len=%d blank=%v", raw, gotRest.off, len(gotRest.raw), bl.blank())
		}
	}

	// Container then thematic break (`> ---`) must not reuse stale `>` lead state.
	_, events := collectReferenceBlockEvents(t, "> ---\n")
	foundTB := false
	for _, ev := range events {
		if ev.Type == token.LeafBlock && ev.Leaf.Node == token.ThematicBreak {
			foundTB = true
		}
	}
	if !foundTB {
		t.Fatalf("expected ThematicBreak in events for `> ---`, got %+v", events)
	}
}
