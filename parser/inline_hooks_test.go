package parser_test

import (
	"slices"
	"testing"

	"github.com/Wenrh2004/mdflow/parser"
	"github.com/Wenrh2004/mdflow/token"
)

func TestInlineHooks(t *testing.T) {
	const src = "**注意：**这是重点\n下行"
	standard := parser.New()
	custom := standard.Clone()
	custom.SetEmphasisFlanking(func(src string, start, length int, delimiter byte) (bool, bool) {
		if length != 2 || delimiter != '*' || src[start:start+length] != "**" {
			t.Errorf("unexpected emphasis run at %d of length %d in %q", start, length, src)
		}
		return start == 0, start != 0
	})
	custom.SetSoftBreakPolicy(func(src string, start, end int) bool {
		if src[start:end] != "\n" || src[:start] != "**注意：**这是重点" || src[end:] != "下行" {
			t.Errorf("unexpected soft break at [%d:%d] in %q", start, end, src)
		}
		return false
	})
	clone := custom.Clone()
	clone.SetEmphasisFlanking(nil)
	clone.SetSoftBreakPolicy(nil)
	defaultNodes := []token.Node{token.Text, token.SoftBreak, token.Text}
	customNodes := []token.Node{token.Strong, token.Text, token.Strong, token.Text, token.Text}
	for _, tt := range []struct {
		name  string
		rules *parser.RuleSet
		want  []token.Node
	}{
		{"default", standard, defaultNodes},
		{"custom", custom, customNodes},
		{"copied", custom.Clone(), customNodes},
		{"reset", clone, defaultNodes},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var nodes []token.Node
			for _, tok := range tt.rules.Inline().Parse(src) {
				nodes = append(nodes, tok.Node)
			}
			if !slices.Equal(nodes, tt.want) {
				t.Fatalf("got nodes %v, want %v", nodes, tt.want)
			}
		})
	}
}

func TestEmphasisPolicy(t *testing.T) {
	standard := parser.New()
	custom := standard.Clone()
	custom.SetEmphasisPolicy(parser.EmphasisPolicyGFM029)
	reset := custom.Clone()
	reset.SetEmphasisPolicy(parser.EmphasisPolicyCommonMark0312)

	open := token.Inline{Node: token.Strong}
	closeStrong := token.Inline{Node: token.Strong, Close: true}
	text := token.Inline{Node: token.Text, Text: "foo"}
	nested := []token.Inline{open, open, text, closeStrong, closeStrong}
	flat := []token.Inline{open, text, closeStrong}
	for _, tc := range []struct {
		name  string
		rules *parser.RuleSet
		want  []token.Inline
	}{
		{"default", standard, nested},
		{"custom", custom, flat},
		{"copied", custom.Clone(), flat},
		{"reset", reset, nested},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.rules.Inline().Parse("****foo****"); !slices.Equal(got, tc.want) {
				t.Errorf("got tokens %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestEmphasisFlankingHookOverridesGFMPolicy(t *testing.T) {
	const src = "*£*bravo."
	rules := parser.New()
	rules.SetEmphasisFlanking(func(string, int, int, byte) (bool, bool) {
		return false, false
	})
	rules.SetEmphasisPolicy(parser.EmphasisPolicyGFM029)
	want := []token.Inline{{Node: token.Text, Text: src}}
	if got := rules.Inline().Parse(src); !slices.Equal(got, want) {
		t.Errorf("Parse(%q) = %+v, want %+v", src, got, want)
	}

	rules.SetEmphasisFlanking(nil)
	want = []token.Inline{
		{Node: token.Emph}, {Node: token.Text, Text: "£"},
		{Node: token.Emph, Close: true}, {Node: token.Text, Text: "bravo."},
	}
	if got := rules.Inline().Parse(src); !slices.Equal(got, want) {
		t.Errorf("Parse(%q) with hook reset = %+v, want %+v", src, got, want)
	}
}

func TestSoftBreakPolicySkipsHardBreak(t *testing.T) {
	rules := parser.New()
	rules.SetSoftBreakPolicy(func(string, int, int) bool {
		t.Fatal("soft-break policy called for a hard break")
		return false
	})
	for _, src := range []string{"中  \n文", "中\\\n文"} {
		if !slices.ContainsFunc(rules.Inline().Parse(src), func(tok token.Inline) bool {
			return tok.Node == token.HardBreak
		}) {
			t.Errorf("Parse(%q) lacks a HardBreak", src)
		}
	}
}
