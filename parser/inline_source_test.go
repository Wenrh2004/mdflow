package parser

import (
	"slices"
	"testing"

	"github.com/Wenrh2004/mdflow/internal/drive"
	"github.com/Wenrh2004/mdflow/token"
)

func TestPositionedCursorClone(t *testing.T) {
	live := newBlockState(New())
	var ranges []drive.Range
	_, cursor := live.rules.Inline().startPositioned(nil, "[***x***][r]", 0, &live.references, live.document, &ranges)
	if cursor == nil {
		t.Fatal("missing pause at [r]")
	}
	defer cursor.Release()
	snapshot := live.clone()
	preview := cursor.cloneFor(snapshot)
	defer preview.Release()
	previewRanges := preview.state.positions.output
	snapshot.references.define("r", referenceDefinition{destination: "/preview"})
	want := []drive.Range{
		{End: 1}, {Start: 1, End: 2}, {Start: 2, End: 4}, {Start: 4, End: 5},
		{Start: 5, End: 7}, {Start: 7, End: 8}, {Start: 8, End: 12},
	}
	got, done := preview.Resume()
	if !done || len(got) != len(want) || got[0].Dest != "/preview" ||
		got[1].Node != token.Emph || got[2].Node != token.Strong || !slices.Equal(*previewRanges, want) {
		t.Fatalf("preview tokens=%+v ranges=%+v", got, *previewRanges)
	}
	if _, done := cursor.Resume(); done || len(ranges) != 0 {
		t.Fatalf("preview changed the paused cursor: done=%v ranges=%+v", done, ranges)
	}

	// Pairing the same delimiter runs again must start with their full widths.
	live.references.define("r", referenceDefinition{destination: "/live"})
	got, done = cursor.Resume()
	if !done || len(got) != len(want) || got[0].Dest != "/live" || !slices.Equal(ranges, want) {
		t.Fatalf("live tokens=%+v ranges=%+v", got, ranges)
	}
}

// The whole label is visible, so both link markers are zero-width. The
// recursive parse has a sealed definition view and treats '@' as text.
type positionedMention struct{}

func (positionedMention) Name() string     { return "positioned-mention" }
func (positionedMention) Triggers() []byte { return []byte{'@'} }
func (positionedMention) Match(s *InlineState) bool {
	label := s.Src()[s.Pos():]
	defs := s.Definitions()
	dest, ok := defs.Lookup("mention", label)
	if !ok {
		if defs.Sealed() {
			return false
		}
		s.Suspend("mention", label)
		return true
	}
	s.Emit(token.Inline{Node: token.Link, Dest: dest.(string)})
	s.EmitAll(s.Parse(label))
	s.Emit(token.Inline{Node: token.Link, Close: true})
	s.Advance(len(label))
	return true
}

func TestPositionedNestedExtension(t *testing.T) {
	rules := New()
	rules.AddInlineRule(positionedMention{})
	rules.AddInlineRule(spanRule{'{', '}', token.NewTag("parser.position.hidden"), true})
	block := newBlockState(rules)
	const src = "@a{hide}b*c*"
	var ranges []drive.Range
	_, cursor := rules.Inline().startPositioned(nil, src, 0, &block.references, block.document, &ranges)
	if cursor == nil {
		t.Fatal("missing pause at mention")
	}
	defer cursor.Release()
	block.Define("mention", src, "/user")
	got, done := cursor.Resume()
	want := []drive.Range{
		{}, {End: 2}, {Start: 8, End: 9}, {Start: 9, End: 10},
		{Start: 10, End: 11}, {Start: 11, End: 12}, {Start: 12, End: 12},
	}
	if !done || len(got) != len(want) || got[0].Dest != "/user" || got[1].Text != "@a" ||
		got[2].Text != "b" || !slices.Equal(ranges, want) {
		t.Fatalf("nested mention tokens=%+v ranges=%+v", got, ranges)
	}
}
