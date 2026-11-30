package parser_test

import (
	"strings"
	"testing"

	"github.com/Wenrh2004/mdflow"
	"github.com/Wenrh2004/mdflow/parser"
	"github.com/Wenrh2004/mdflow/renderer/html"
	"github.com/Wenrh2004/mdflow/token"
)

const deferredKind = "parser-test"

var deferredTag = token.NewTag("github.com/Wenrh2004/mdflow/parser.test.deferred")

type deferredInline struct{}

func (deferredInline) Name() string     { return "test_deferred_inline" }
func (deferredInline) Triggers() []byte { return []byte{'@'} }

func (deferredInline) Match(s *parser.InlineState) bool {
	defs := s.Definitions()
	if value, ok := defs.Lookup(deferredKind, "value"); ok {
		s.AddText(value.(string))
		memo := s.DocumentMemo(deferredTag, newDeferredMemo).(*deferredMemo)
		memo.uses = append(memo.uses, value.(string))
	} else if !defs.Sealed() {
		s.Suspend(deferredKind, "value")
		return true
	} else {
		s.AddByte('@')
	}
	s.Advance(1)
	return true
}

type deferredLeaf struct{}

func (deferredLeaf) Name() string { return "test_deferred_leaf" }
func (deferredLeaf) Open(s *parser.BlockState, line parser.Line) bool {
	value, ok := strings.CutPrefix(line.Text, "= ")
	if !ok {
		return false
	}
	s.CloseLeaf()
	s.Define(deferredKind, "value", value)
	return true
}

type deferredMemo struct{ uses []string }

func newDeferredMemo() parser.DocumentMemo { return &deferredMemo{} }
func (m *deferredMemo) CloneDocumentMemo() parser.DocumentMemo {
	return &deferredMemo{uses: append([]string(nil), m.uses...)}
}

func TestDeferredDocumentState(t *testing.T) {
	rules := parser.New()
	rules.PrependInlineRule(deferredInline{})
	rules.PrependLeafRule(deferredLeaf{})
	rules.AddDocumentCloser(func(s *parser.BlockState) {
		if value, ok := s.Lookup(deferredKind, "value"); ok {
			if s.Define(deferredKind, "late", "invalid") {
				t.Error("closer registered a definition after sealing")
			}
			memo := s.Memo(deferredTag, nil).(*deferredMemo)
			s.EmitLeaf(token.Leaf{Node: token.Paragraph, Content: value.(string) + ": " + strings.Join(memo.uses, ", ")})
		}
	})
	rules.AddDocumentCloser(func(s *parser.BlockState) {
		s.EmitLeaf(token.Leaf{Node: token.Paragraph, Content: "end"})
	})
	p := mdflow.NewWith(rules, html.NewRenderer())
	s := p.Stream()
	if got := s.Feed("see @\n\n"); got != "" {
		t.Fatalf("Feed committed an unresolved inline: %q", got)
	}
	if key, ok := s.Blocked(); !ok || key != "value" {
		t.Fatalf("Blocked() = (%q, %t), want (value, true)", key, ok)
	}
	for range 2 {
		if got, want := s.Provisional(), "<p>see @</p>\n<p>end</p>\n"; got != want {
			t.Fatalf("Provisional() = %q, want %q", got, want)
		}
	}
	if got, want := s.Feed("= first\n= duplicate\n"), "<p>see first</p>\n"; got != want {
		t.Fatalf("Feed after definition = %q, want %q", got, want)
	}
	if got, want := s.Finish(), "<p>first: first</p>\n<p>end</p>\n"; got != want {
		t.Fatalf("Finish() = %q, want %q", got, want)
	}
	if got, want := p.HTML("see @\n\n= first\n= duplicate\n"), "<p>see first</p>\n<p>first: first</p>\n<p>end</p>\n"; got != want {
		t.Fatalf("HTML() = %q, want %q", got, want)
	}
}

func TestDocumentDefinitionsAndMemoInInlineFragments(t *testing.T) {
	rules := parser.New()
	rules.PrependInlineRule(deferredInline{})
	rules.AddInlineRule(fragmentMemoProbe{t})
	for _, parse := range []func(string) []token.Inline{
		rules.Inline().Parse,
		func(src string) []token.Inline {
			out, _ := rules.Inline().ParseWork(src)
			return out
		},
	} {
		out := parse("? ? @")
		if len(out) != 1 || out[0].Text != "? ? @" {
			t.Fatalf("fragment tokens = %#v", out)
		}
	}
}

type fragmentMemoProbe struct{ t *testing.T }

func (fragmentMemoProbe) Name() string     { return "test_fragment_memo" }
func (fragmentMemoProbe) Triggers() []byte { return []byte{'?'} }
func (r fragmentMemoProbe) Match(s *parser.InlineState) bool {
	if _, ok := s.Definitions().Lookup(deferredKind, "value"); ok || !s.Definitions().Sealed() {
		r.t.Error("fragment should have an empty, sealed definition view")
	}
	if s.DocumentMemo(deferredTag, nil) != nil {
		r.t.Error("fragment retained a throwaway memo")
	}
	a := s.DocumentMemo(deferredTag, newDeferredMemo)
	b := s.DocumentMemo(deferredTag, newDeferredMemo)
	if a == nil || b == nil || a == b {
		r.t.Error("fragment initializer should create a fresh throwaway memo")
	}
	out := s.Parse("@")
	if len(out) != 1 || out[0].Text != "@" {
		r.t.Errorf("recursive fragment tokens = %#v", out)
	}
	return false
}
