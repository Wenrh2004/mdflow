package strikethrough_test

import (
	"testing"

	"github.com/Wenrh2004/mdflow"
	"github.com/Wenrh2004/mdflow/extension/strikethrough"
	"github.com/Wenrh2004/mdflow/parser"
	"github.com/Wenrh2004/mdflow/renderer/html"
)

func newParser() *mdflow.Parser {
	return mdflow.NewWith(parser.New(), html.NewRenderer(), strikethrough.Strikethrough)
}

func TestStrikethroughRenders(t *testing.T) {
	cases := map[string]string{
		"~~gone~~\n":                     "<p><del>gone</del></p>\n",
		"~gone~\n":                       "<p><del>gone</del></p>\n",
		"~~Hi~~ Hello, ~there~ world!\n": "<p><del>Hi</del> Hello, <del>there</del> world!</p>\n",
		"~~*a* b~~\n":                    "<p><del><em>a</em> b</del></p>\n", // emphasis inside a strike
		"a ~~b~~ c ~~d~~\n":              "<p>a <del>b</del> c <del>d</del></p>\n",
		"~~ open only\n":                 "<p>~~ open only</p>\n", // no close: literal
		"This will ~~~not~~~ strike.\n":  "<p>This will ~~~not~~~ strike.</p>\n",
		"~~ foo ~~\n":                    "<p>~~ foo ~~</p>\n", // spaces kill flanking
		"*a ~b* c~\n":                    "<p><em>a ~b</em> c~</p>\n",
		"~a *b~ c*\n":                    "<p><del>a *b</del> c*</p>\n",
		"~a `b` c~\n":                    "<p><del>a <code>b</code> c</del></p>\n",
		"~~foo ~~bar~~ baz~~\n":          "<p><del>foo <del>bar</del> baz</del></p>\n",
		"~foo~~\n":                       "<p><del>foo</del>~</p>\n",
	}
	p := newParser()
	for in, want := range cases {
		if got := p.HTML(in); got != want {
			t.Errorf("HTML(%q)\n got: %q\nwant: %q", in, got, want)
		}
	}
}

// Syntax without Output surfaces the node but renders no markup: the content
// survives as text, proving the two halves are genuinely independent.
func TestSyntaxOnlyKeepsText(t *testing.T) {
	rules := parser.New()
	strikethrough.Syntax(rules)
	if got, want := mdflow.NewWith(rules, html.NewRenderer()).HTML("~~gone~~\n"), "<p>gone</p>\n"; got != want {
		t.Errorf("syntax-only: got %q want %q", got, want)
	}
}

func TestEmphasisFlankingHookDoesNotSeeTilde(t *testing.T) {
	rules := parser.New()
	strikethrough.Syntax(rules)
	rules.SetEmphasisFlanking(func(_ string, _, _ int, delimiter byte) (bool, bool) {
		if delimiter != '*' && delimiter != '_' {
			t.Errorf("EmphasisFlanking saw %q; the callback is only for * and _", delimiter)
		}
		return false, false
	})
	got := mdflow.NewWith(rules, html.NewRenderer(), strikethrough.Strikethrough).HTML("~a~ *b* _c_\n")
	want := "<p><del>a</del> *b* _c_</p>\n"
	if got != want {
		t.Fatalf("HTML = %q, want %q", got, want)
	}
}

func TestIsStrikethrough(t *testing.T) {
	p := newParser()
	n := 0
	for e := range p.Events("~~a~~ plain ~~b~~\n") {
		if strikethrough.IsStrikethrough(e) {
			n++
		}
	}
	if n != 4 { // two runs, enter + leave each
		t.Errorf("IsStrikethrough matched %d events, want 4", n)
	}
}
