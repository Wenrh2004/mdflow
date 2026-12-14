package container_test

import (
	"slices"
	"testing"

	"github.com/Wenrh2004/mdflow"
	"github.com/Wenrh2004/mdflow/extension/container"
)

func TestStripReferenceLabelsAreOpaque(t *testing.T) {
	p := parserWith(container.Spec{Name: "think", Policy: container.Strip})
	const body = "a <think>secret [x][</think>] private</think> b\n\n"
	const def = "[</think>]: /x\n\n"
	const want = "<p>a  b</p>\n"
	for _, src := range []string{def + body, body + def, body} {
		if got := p.HTML(src); got != want {
			t.Errorf("HTML(%q) = %q, want %q", src, got, want)
		}
	}
	s := p.Stream()
	if got := s.Feed(body); got != want {
		t.Errorf("hidden reference delayed output or leaked: %q", got)
	}
	if got := s.Feed("[visible][</think>]\n\n"); got != "" {
		t.Fatalf("visible reference committed early: %q", got)
	}
	if label, blocked := s.Blocked(); !blocked || label != "</think>" {
		t.Fatalf("blocked on %q, %t", label, blocked)
	}
	if got := s.Feed(def) + s.Finish(); got != "<p><a href=\"/x\">visible</a></p>\n" {
		t.Errorf("visible reference: %q", got)
	}
}

func TestStripReferenceFallbackAfterHiddenSpan(t *testing.T) {
	p := parserWith(container.Spec{Name: "think", Policy: container.Strip}, container.Spec{Name: "hide", Policy: container.Strip})
	const link = "[x][<think>secret</think>]"
	const def = "[<think>secret</think>]: /ok\n"
	for _, prefix := range []string{"<think>drop</think>", "<hide>drop</hide>", "<think><hide>drop</hide></think>"} {
		start := "A " + prefix + " "
		for _, tc := range []struct{ body, want string }{
			{link, "[x][]"},
			{"[x][<think>secret] rest</think>", "[x]["},
			{"[x][hide<think>secret</think>]", "[x][hide]"},
			{"<think>[x][</think>] private</think>", ""},
		} {
			src := start + tc.body + " B"
			if got, want := p.HTML(src), "<p>A  "+tc.want+" B</p>\n"; got != want {
				t.Errorf("HTML(%q) = %q, want %q", src, got, want)
			}
		}
		s := p.Stream()
		if got := s.Feed(start + link + " B\n\n"); got != "" {
			t.Errorf("visible label committed before resolution: %q", got)
		}
		if got := s.Provisional(); got != "<p>A  [x][] B</p>\n" {
			t.Errorf("preview = %q", got)
		}
		if got := s.Feed(def) + s.Finish(); got != "<p>A  <a href=\"/ok\">x</a> B</p>\n" {
			t.Errorf("defined link = %q", got)
		}
	}
}

func TestStripKeepsTextRangesSeparate(t *testing.T) {
	p := parserWith(container.Spec{Name: "think", Policy: container.Strip})
	for _, hidden := range []string{"<think>secret</think>", "<think/>", "<think/><think>secret</think>"} {
		src := "left" + hidden + "right"
		var texts, ranges []string
		for e := range p.EventsWithPositions(src) {
			if e.Type == mdflow.TextEvent {
				texts = append(texts, e.Text)
				ranges = append(ranges, src[e.Source.Start:e.Source.End])
			}
		}
		want := []string{"left", "right"}
		if !slices.Equal(texts, want) || !slices.Equal(ranges, want) {
			t.Errorf("input %q, texts %q, ranges %q", src, texts, ranges)
		}
		if got := p.HTML(src); got != "<p>leftright</p>\n" {
			t.Errorf("HTML(%q) = %q", src, got)
		}
	}
}

func TestInlineSpanKeepsOuterBracket(t *testing.T) {
	p := parserWith(container.Spec{Name: "think", Policy: container.Details})
	for _, tc := range []struct{ src, want string }{
		{"[a <think>literal [</think> b](u)", "<p><a href=\"u\">a <details><summary>think</summary>literal [</details> b</a></p>\n"},
		{"[a <think>b](u) [c </think> d](v)", "<p><a href=\"u\">a &lt;think&gt;b</a> <a href=\"v\">c &lt;/think&gt; d</a></p>\n"},
	} {
		if got := p.HTML(tc.src); got != tc.want {
			t.Errorf("HTML(%q) = %q, want %q", tc.src, got, tc.want)
		}
	}
}

func TestStripLeavesFollowingSyntaxToLiveParser(t *testing.T) {
	p := parserWith(container.Spec{Name: "think", Policy: container.Strip}, container.Spec{Name: "hide", Policy: container.Strip})
	for _, tc := range []struct{ before, after, want string }{
		{"<think>[</think>", "](a<think>secret</think>) done", "](a) done"},
		{"<think>[</think>", "](/url \"<think>secret</think>\") end", "](/url &quot;&quot;) end"},
		{"<think>drop</think>", "[x][\x60id] <think>secret \x60</think> answer\n\n[\x60id]: /go", "<a href=\"/go\">x</a>  answer"},
		{"<think>broken ", "[x][<think>secret</think>] B", "&lt;think&gt;broken [x][] B"},
		{"<hide>broken ", "[x][<think>secret] rest</think> B", "&lt;hide&gt;broken [x][ B"},
		{"<hide>broken ", "[x][<think>secret] `</think>` more</think> B", "&lt;hide&gt;broken [x][ B"},
		{"<hide>broken ", "[x][<think>secret] <think>nested</think> more</think> B", "&lt;hide&gt;broken [x][ B"},
		{"<hide>broken ", "[x][<think>a] b</think> [y][<think>c] d</think> B", "&lt;hide&gt;broken [x][ [y][ B"},
	} {
		src := "A " + tc.before + tc.after
		want := "<p>A " + tc.want + "</p>\n"
		if got := p.HTML(src); got != want {
			t.Errorf("HTML(%q) = %q, want %q", src, got, want)
		}
		s := p.Stream()
		var got string
		for i := range len(src) {
			got += s.Feed(src[i : i+1])
			_ = s.Provisional()
		}
		if got += s.Finish(); got != want {
			t.Errorf("stream(%q) = %q, want %q", src, got, want)
		}
	}
}

func TestStripScopesNestedLinkBrackets(t *testing.T) {
	p := parserWith(container.Spec{Name: "think", Policy: container.Strip}, container.Spec{Name: "hide", Policy: container.Strip})
	for _, tc := range []struct{ body, suffix string }{
		{"secret <think>[</think>](a", ")"},
		{"secret <hide>![</hide>](a", ")"},
		{"secret <hide>unclosed", ""},
		{"secret [<think>text</think>](/u \"</think>\") more", ""},
		{"secret [<hide>[x](/inner)</hide>](/u \"</think>\") more", ""},
		{"secret [<hide>](x</hide>](/u \"</think>\") more", ""},
	} {
		src := "A <think>" + tc.body + "</think>" + tc.suffix + " done"
		want := "<p>A " + tc.suffix + " done</p>\n"
		if got := p.HTML(src); got != want {
			t.Errorf("HTML(%q) = %q, want %q", src, got, want)
		}
		ps := p.PatchStream()
		var ops []mdflow.Patch
		for i := range len(src) {
			ops = append(ops, ps.Feed(src[i:i+1])...)
			if got := mdflow.ApplyPatches(append(ops, ps.Provisional()...)); got != p.HTML(src[:i+1]) {
				t.Fatalf("preview(%q) = %q", src[:i+1], got)
			}
		}
		if got := mdflow.ApplyPatches(append(ops, ps.Finish()...)); got != want {
			t.Errorf("patch(%q) = %q, want %q", src, got, want)
		}
	}
}
