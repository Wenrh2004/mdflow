package parser

import (
	"slices"
	"strings"
	"testing"

	"github.com/Wenrh2004/mdflow/token"
)

type spanRule struct {
	open, close byte
	tag         token.Tag
	suppress    bool
}

func (r spanRule) Name() string     { return r.tag.String() }
func (r spanRule) Triggers() []byte { return []byte{r.open, r.close} }
func (r spanRule) Match(s *InlineState) bool {
	return s.MarkSpan(1, r.tag, s.Src()[s.Pos()] == r.close, r.suppress)
}

func TestSpanRulesShareNesting(t *testing.T) {
	r := New()
	outer := token.NewTag("parser.span_test.outer")
	inner := token.NewTag("parser.span_test.inner")
	r.AddInlineRule(spanRule{'{', '}', outer, false})
	r.AddInlineRule(spanRule{'(', ')', inner, false})
	got := r.Inline().Parse("{(x})")
	want := []token.Inline{{Node: token.Text, Text: "{"}, {Node: token.Custom, Tag: inner}, {Node: token.Text, Text: "x}"}, {Node: token.Custom, Tag: inner, Close: true}}
	if !slices.Equal(got, want) {
		t.Fatalf("crossed spans: got %+v, want %+v", got, want)
	}
}

func TestMixedSuppressedSpansLinear(t *testing.T) {
	r := New()
	r.AddInlineRule(spanRule{'{', '}', token.NewTag("parser.span_test.a"), true})
	r.AddInlineRule(spanRule{'(', ')', token.NewTag("parser.span_test.b"), true})
	for _, n := range []int{16, 64, 256} {
		src := strings.Repeat("{x}(y)", n) + "answer"
		got, work := r.Inline().ParseWork(src)
		if len(got) != 1 || got[0].Text != "answer" {
			t.Fatalf("got %+v", got)
		}
		if work > 2*len(src) {
			t.Fatalf("work %d for %d bytes: suppressed spans rescanned the suffix", work, len(src))
		}
	}
}

func TestSuppressedReferenceFallbackLinear(t *testing.T) {
	r := New()
	r.AddInlineRule(spanRule{'{', '}', token.NewTag("parser.span_test.a"), true})
	for _, n := range []int{16, 64, 256} {
		src := strings.Repeat("{hidden}[x][{secret}] ", n)
		got, work := r.Inline().ParseWork(src)
		var text strings.Builder
		for _, tok := range got {
			text.WriteString(tok.Text)
		}
		if text.String() != strings.TrimSpace(strings.Repeat("[x][] ", n)) {
			t.Fatalf("hidden label leaked: %q", text.String())
		}
		if work > 2*len(src) {
			t.Fatalf("work %d for %d bytes: fallback rescanned the suffix", work, len(src))
		}
	}
}

func TestSuppressedSpanLookaheadLinear(t *testing.T) {
	r := New()
	r.AddInlineRule(spanRule{'{', '}', token.NewTag("parser.span_test.a"), true})
	for _, n := range []int{16, 64, 256} {
		for _, src := range []string{strings.Repeat("{[x](url)}", n), strings.Repeat("{", n) + strings.Repeat("{[x](url)}", n)} {
			_, work := r.Inline().ParseWork(src)
			if work > 8*len(src) {
				t.Fatalf("work %d for %d bytes: nested links rescanned the suffix", work, len(src))
			}
		}
	}
}

func TestSuppressedSpanAcrossFallbackLabelsLinear(t *testing.T) {
	r := New()
	r.AddInlineRule(spanRule{'{', '}', token.NewTag("parser.span_test.a"), true})
	r.AddInlineRule(spanRule{'(', ')', token.NewTag("parser.span_test.b"), true})
	for _, n := range []int{16, 64, 256} {
		src := "{unclosed " + strings.Repeat("[x][(hidden] tail) ", n)
		got, work := r.Inline().ParseWork(src)
		var text strings.Builder
		for _, tok := range got {
			text.WriteString(tok.Text)
		}
		if text.String() != "{unclosed "+strings.TrimSpace(strings.Repeat("[x][ ", n)) {
			t.Fatalf("unexpected visible text: %q", text.String())
		}
		if work > 8*len(src) {
			t.Fatalf("work %d for %d bytes: fallback rescanned the suffix", work, len(src))
		}
	}
}

func TestSparseSearchSharedWithSpanLookahead(t *testing.T) {
	r := New()
	probe := new(sparseProbe)
	r.AddInlineRule(probe)
	r.AddInlineRule(spanRule{'{', '}', token.NewTag("parser.span_test.sparse"), true})
	for _, tc := range []struct{ src, want string }{
		{"{x}aaa@", "aaA"},
		{"{xaaa@", "{xaaA"},
	} {
		probe.searches = 0
		got := r.Inline().Parse(tc.src)
		if len(got) != 1 || got[0].Text != tc.want || probe.searches != 1 {
			t.Errorf("%q produced %+v with %d searches, want %q with one search", tc.src, got, probe.searches, tc.want)
		}
	}
}

func TestSparseTriggerAcrossSuppressedSpans(t *testing.T) {
	r := New()
	r.AddInlineRule(new(sparseProbe))
	r.AddInlineRule(spanRule{'{', '}', token.NewTag("parser.span_test.sparse"), true})
	for _, n := range []int{16, 64, 256} {
		src := strings.Repeat("{aaa}", n) + "a@"
		got, work := r.Inline().ParseWork(src)
		if len(got) != 1 || got[0].Text != "A" || work > 8*len(src) {
			t.Fatalf("n=%d: tokens=%+v work=%d bytes=%d", n, got, work, len(src))
		}
	}
}
