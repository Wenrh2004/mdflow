package math_test

import (
	"strings"
	"testing"

	"github.com/Wenrh2004/mdflow"
	"github.com/Wenrh2004/mdflow/extension/math"
	"github.com/Wenrh2004/mdflow/parser"
	"github.com/Wenrh2004/mdflow/renderer/html"
	"github.com/Wenrh2004/mdflow/token"
)

func newParser() *mdflow.Parser {
	return mdflow.NewWith(parser.New(), html.NewRenderer(), math.Math)
}

func TestMathRenders(t *testing.T) {
	cases := map[string]string{
		"$E=mc^2$ here\n":        `<p><code class="language-math">E=mc^2</code> here</p>` + "\n",
		"$5$":                    `<p><code class="language-math">5</code></p>` + "\n",
		"$a$ and $b$\n":          `<p><code class="language-math">a</code> and <code class="language-math">b</code></p>` + "\n",
		"$a $b$":                 `<p><code class="language-math">a $b</code></p>` + "\n",
		"$a$2b$":                 `<p><code class="language-math">a$2b</code></p>` + "\n",
		"$a\u2003$b$":            "<p><code class=\"language-math\">a\u2003$b</code></p>\n",
		`$a \$ b$`:               `<p><code class="language-math">a \$ b</code></p>` + "\n",
		`$a\\$`:                  `<p><code class="language-math">a\\</code></p>` + "\n",
		"$$\n\\frac ab\n$$\n":    "<pre><code class=\"language-math\">\\frac ab\n</code></pre>\n",
		"$$x$$":                  `<p><code class="language-math">x</code></p>` + "\n",
		"foo $$x$$ bar":          `<p>foo <code class="language-math">x</code> bar</p>` + "\n",
		"$$ x $$":                `<p><code class="language-math"> x </code></p>` + "\n",
		"$$a\nb$$":               "<p><code class=\"language-math\">a\nb</code></p>\n",
		`$$a \$$ b$$`:            `<p><code class="language-math">a \$$ b</code></p>` + "\n",
		`\(a^2\)`:                `<p><code class="language-math">a^2</code></p>` + "\n",
		`\(a\\)b\)`:              `<p><code class="language-math">a\\)b</code></p>` + "\n",
		`\(a\\\)`:                `<p><code class="language-math">a\\</code></p>` + "\n",
		`\(a &amp; *b*\)`:        `<p><code class="language-math">a &amp;amp; *b*</code></p>` + "\n",
		`\[ a^2 \]`:              `<p><code class="language-math"> a^2 </code></p>` + "\n",
		"\\[\na + b\nc + d\n\\]": "<p><code class=\"language-math\">\na + b\nc + d\n</code></p>\n",
	}
	p := newParser()
	for in, want := range cases {
		if got := p.HTML(in); got != want {
			t.Errorf("HTML(%q)\n got: %q\nwant: %q", in, got, want)
		}
	}
}

func TestMathFallsThroughToProse(t *testing.T) {
	cases := map[string]string{
		"cost $5 and $10":     "<p>cost $5 and $10</p>\n",
		"$20,000 and $30,000": "<p>$20,000 and $30,000</p>\n",
		"costs $5 today":      "<p>costs $5 today</p>\n",
		"$ 5$":                "<p>$ 5$</p>\n",
		"$5 $":                "<p>$5 $</p>\n",
		"$ $":                 "<p>$ $</p>\n",
		"$\u00a05$":           "<p>$\u00a05$</p>\n",
		"$5\u2003$":           "<p>$5\u2003$</p>\n",
		"$\t5$":               "<p>$\t5$</p>\n",
		"$5\f$":               "<p>$5\f$</p>\n",
		"$a\nb$":              "<p>$a\nb$</p>\n",
		"$$a\n\nb$$":          "<p>$$a</p>\n<p>b$$</p>\n",
		"$$x$":                "<p>$$x$</p>\n",
		`$a\$`:                "<p>$a$</p>\n",
		`\$5 and \$10`:        "<p>$5 and $10</p>\n",
		`cost \$5`:            "<p>cost $5</p>\n",
		`\(a`:                 "<p>(a</p>\n",
		`\(a\\)`:              `<p>(a\)</p>` + "\n",
		"\\(a\nb\\)":          "<p>(a\nb)</p>\n",
		"\\[a\n\nb\\]":        "<p>[a</p>\n<p>b]</p>\n",
	}
	p := newParser()
	for in, want := range cases {
		if got := p.HTML(in); got != want {
			t.Errorf("HTML(%q)\n got: %q\nwant: %q", in, got, want)
		}
	}
}

func TestMathIsOptIn(t *testing.T) {
	const src = `$x$ $$y$$ \(a\) \[b\]`
	const want = "<p>$x$ $$y$$ (a) [b]</p>\n"
	if got := mdflow.New().HTML(src); got != want {
		t.Errorf("default HTML(%q) = %q, want %q", src, got, want)
	}
}

// The math content is verbatim: an HTML-special byte in a formula is escaped,
// not interpreted.
func TestMathContentIsEscaped(t *testing.T) {
	if got, want := newParser().HTML("$a < b$\n"), `<p><code class="language-math">a &lt; b</code></p>`+"\n"; got != want {
		t.Errorf("got %q want %q", got, want)
	}
}

func TestSyntaxOnlyKeepsText(t *testing.T) {
	rules := parser.New()
	math.Syntax(rules)
	// Inline math is atomic and carries its own text.
	if got, want := mdflow.NewWith(rules, html.NewRenderer()).HTML("$x$\n"), "<p>x</p>\n"; got != want {
		t.Errorf("syntax-only inline: got %q want %q", got, want)
	}
	// A math block is a literal leaf; its body survives as text.
	if got, want := mdflow.NewWith(rules, html.NewRenderer()).HTML("$$\nx\n$$\n"), "x\n"; got != want {
		t.Errorf("syntax-only block: got %q want %q", got, want)
	}
}

func TestIsMath(t *testing.T) {
	p := newParser()
	var spans []token.Tag
	blocks := 0
	for e := range p.Events(`$x$ \(x\) $$y$$ \[y\]` + "\n\n$$\nz\n$$\n") {
		if math.IsMath(e) && e.Type == mdflow.EnterEvent {
			if mdflow.IsLeafNode(e.Node) {
				blocks++
			} else {
				spans = append(spans, e.Tag)
			}
		}
	}
	if len(spans) != 4 || blocks != 1 {
		t.Fatalf("IsMath: %d spans and %d blocks, want 4 and 1", len(spans), blocks)
	}
	if spans[0] != spans[1] || spans[2] != spans[3] || spans[0] == spans[2] {
		t.Errorf("IsMath tags: got %v, want one tag for inline and another for display", spans)
	}
}

func TestMathSpanPositions(t *testing.T) {
	p := newParser()
	for _, span := range []string{`$x$`, `\(x\)`, "$$a\nb$$", "\\[a\r\nb\\]"} {
		const prefix = "before "
		want := mdflow.Range{Start: len(prefix), End: len(prefix) + len(span)}
		spans := 0
		for e := range p.EventsWithPositions(prefix + span + " after") {
			if math.IsMath(e) {
				spans++
				if e.Source != want {
					t.Errorf("source range for %q = %+v, want %+v", span, e.Source, want)
				}
			}
		}
		if spans != 1 {
			t.Errorf("got %d math events for %q, want 1", spans, span)
		}
	}
}

func TestMathSurvivesStreaming(t *testing.T) {
	const src = "$E=mc^2$ and cost $5 and $10\n\n" +
		"$$\na + b\nc + d\n$$\n\n" +
		"foo $$x$$ and $$a\nb$$ bar\n\n" +
		"\\(a^2\\) and \\[\na + b\nc + d\n\\] done\n"
	p := newParser()
	want := p.HTML(src)
	for _, chunk := range []int{1, 2, 5} {
		var got strings.Builder
		s := p.Stream()
		for i := 0; i < len(src); i += chunk {
			got.WriteString(s.Feed(src[i:min(i+chunk, len(src))]))
		}
		got.WriteString(s.Finish())
		if got.String() != want {
			t.Errorf("chunk=%d\n got: %q\nwant: %q", chunk, got.String(), want)
		}
	}
}

// Exercise the scanner directly since the block parser splits on blank lines
// before the inline rules see the source.
func TestDisplayMathStopsAtBlankLine(t *testing.T) {
	rules := parser.New()
	math.Syntax(rules)
	inline := rules.Inline()
	for _, src := range []string{
		"$$a\n\nb$$\n\n$$c$$", "$$a\r\n \t\r\nb$$\r\n\r\n$$c$$",
		"\\[a\n\nb\\] and \\[c\\]", "\\[a\r\n \t\r\nb\\] and \\[c\\]",
	} {
		var spans []string
		for _, item := range inline.Parse(src) {
			if item.Node == token.Custom {
				spans = append(spans, item.Text)
			}
		}
		if len(spans) != 1 || spans[0] != "c" {
			t.Errorf("Parse(%q) gave math spans %q, want [c]", src, spans)
		}
	}
}

func TestMathScanStaysLinear(t *testing.T) {
	rules := parser.New()
	math.Syntax(rules)
	inline := rules.Inline()
	// Unescaped pairs of double dollars can close one another, so put each
	// display-dollar opener in a separate region delimited by blank lines.
	for _, repeat := range []string{"$5 ", "$$ x \\$$\n\n", `\(x `, `\[x `} {
		t.Run(repeat, func(t *testing.T) {
			var base int
			for _, scale := range []int{1, 2, 4} {
				src := strings.Repeat(repeat, 8192*scale)
				tokens, work := inline.ParseWork(src)
				for _, item := range tokens {
					if item.Node == token.Custom {
						t.Fatalf("scale %d: unmatched delimiters produced math", scale)
					}
				}
				if work <= 0 || work > 16*len(src) {
					t.Fatalf("scale %d: got %d work units for %d bytes", scale, work, len(src))
				}
				if scale == 1 {
					base = work
				} else if work > base*scale+128 {
					t.Fatalf("scale %d: work grew from %d to %d", scale, base, work)
				}
			}
		})
	}
}

func TestMathBlockInterruptsLazyBlockquoteContinuation(t *testing.T) {
	const src = "> para\n$$\nx\n$$\n"
	const want = "<blockquote>\n<p>para</p>\n</blockquote>\n" +
		"<pre><code class=\"language-math\">x\n</code></pre>\n"
	if got := newParser().HTML(src); got != want {
		t.Fatalf("math block was swallowed as lazy paragraph text\n got: %q\nwant: %q", got, want)
	}
}
