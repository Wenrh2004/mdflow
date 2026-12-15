package parser

import (
	"slices"
	"strings"
	"testing"

	"github.com/Wenrh2004/mdflow/token"
)

type linkLabelProbe struct {
	seen []bool
}

func (*linkLabelProbe) Name() string     { return "link_label_probe" }
func (*linkLabelProbe) Triggers() []byte { return []byte{'@'} }
func (r *linkLabelProbe) Match(s *InlineState) bool {
	r.seen = append(r.seen, s.IsInLinkLabel())
	return false
}

func TestIsInLinkLabel(t *testing.T) {
	rules := New()
	probe := new(linkLabelProbe)
	rules.AddInlineRule(probe)

	const src = "@ [@] @ ![@] @ [[inner](url) @] @"
	rules.Inline().Parse(src)
	if want := []bool{false, true, false, true, false, true, false}; !slices.Equal(probe.seen, want) {
		t.Errorf("IsInLinkLabel at each @ in %q: got %v, want %v", src, probe.seen, want)
	}
}

func TestPointyLinkDestinationRejectsLineEndingAndEscapedClose(t *testing.T) {
	rules := New().Inline()
	for _, src := range []string{
		"[link](<foo\nbar>)",
		"[link](<foo\\>)",
	} {
		for _, inline := range rules.Parse(src) {
			if inline.Node == token.Link {
				t.Fatalf("Parse(%q) unexpectedly produced link token %#v", src, inline)
			}
		}
	}
}

func TestDisjointLinksDoNotCopyPreviousDestinations(t *testing.T) {
	p := New().Inline()
	dirty := &InlineState{bareLinkEnds: make([]int, 4097)}
	p.statePool.New = func() any { return dirty }
	refs := referenceResolver{}
	_, cursor, _ := p.startContext(nil, `[x](/u) [n](a(b)c) [ref] [y](a\(b\)c)`, 0, &refs, nil, false)
	if cursor == nil {
		t.Fatal("missing pause at [ref]")
	}
	defer cursor.Release()
	if len(cursor.state.bareLinkEnds) != 0 {
		t.Fatal("disjoint links prepared a full index")
	}
	preview := cursor.cloneFor(&BlockState{})
	defer preview.Release()
	if len(preview.state.bareLinkEnds) != 0 {
		t.Fatal("preview copied a previous leaf's index")
	}
	out, done := cursor.ForceLiteral()
	var links []string
	for _, tok := range out {
		if tok.Node == token.Link && !tok.Close {
			links = append(links, tok.Dest)
		}
	}
	if !done || !slices.Equal(links, []string{"/u", "a(b)c", "a(b)c"}) {
		t.Fatalf("links after resume: %v", links)
	}
}

func TestOverlappingLinkDestinations(t *testing.T) {
	p := New().Inline()
	for _, tc := range []struct {
		tail, dest      string
		speculative, ok bool
	}{
		{`(foo(bar\)baz)tail)`, "foo(bar)baz)tail", false, true},
		{"(foo(bar baz))", "", false, false},
		{"([y](a(b)c)z)", "[y](a(b)c)z", false, true},
		{`([y](a\(b\))z)`, "[y](a(b))z", false, true},
		{"([y](a b))", "", true, false},
		{"([y](unfinished", "", false, false},
		{"([y](unfinished", "[y](unfinished", true, true},
	} {
		s := p.acquireInlineState("[x]"+tc.tail, 0, nil, nil)
		s.speculative = tc.speculative
		dest, _, end, ok := scanInlineLinkTail(s, 3)
		releaseInlineState(s)
		if ok != tc.ok || dest != tc.dest || (ok && end != 3+len(tc.tail)) {
			t.Errorf("%q speculative=%v: dest=%q end=%d ok=%v", tc.tail, tc.speculative, dest, end, ok)
		}
	}
}

func TestOverlappingLinkWorkStaysLinear(t *testing.T) {
	p := New().Inline()
	for _, n := range []int{16, 64, 256, 1024} {
		src := strings.Repeat("[x](", n) + "end)"
		tokens, work := p.ParseWork(src)
		var links []string
		for _, tok := range tokens {
			if tok.Node == token.Link && !tok.Close {
				links = append(links, tok.Dest)
			}
		}
		if !slices.Equal(links, []string{"end"}) || work > 8*len(src) {
			t.Fatalf("n=%d: links=%q work=%d bytes=%d", n, links, work, len(src))
		}
	}
}

func TestPreviewCanRebuildOverlappingLinkIndex(t *testing.T) {
	p := New().Inline()
	const src = "[a]([b](/u)) [ref] [c]([d](/v))"
	_, cursor, _ := p.startContext(nil, src, 0, &referenceResolver{}, nil, false)
	if cursor == nil {
		t.Fatal("missing pause at [ref]")
	}
	defer cursor.Release()
	preview := cursor.cloneFor(&BlockState{})
	defer preview.Release()
	if cap(preview.state.bareLinkEnds) != 0 {
		t.Fatal("preview retained the live index")
	}
	want := p.Parse(src)
	for _, c := range []*inlineCursor{preview, cursor} {
		got, done := c.ForceLiteral()
		if !done || !slices.Equal(got, want) {
			t.Fatalf("resumed links %+v, want %+v", got, want)
		}
	}
}
