package all_test

import (
	"strings"
	"testing"

	"github.com/Wenrh2004/mdflow"
	"github.com/Wenrh2004/mdflow/all"
	"github.com/Wenrh2004/mdflow/extension"
	"github.com/Wenrh2004/mdflow/extension/alert"
	"github.com/Wenrh2004/mdflow/extension/footnote"
	"github.com/Wenrh2004/mdflow/extension/gfm"
	"github.com/Wenrh2004/mdflow/extension/hashtag"
	"github.com/Wenrh2004/mdflow/extension/math"
	"github.com/Wenrh2004/mdflow/extension/memos"
	"github.com/Wenrh2004/mdflow/extension/rawhtml"
	"github.com/Wenrh2004/mdflow/extension/resource"
	"github.com/Wenrh2004/mdflow/extension/strikethrough"
	"github.com/Wenrh2004/mdflow/extension/table"
	"github.com/Wenrh2004/mdflow/extension/typography"
	"github.com/Wenrh2004/mdflow/parser"
	"github.com/Wenrh2004/mdflow/renderer/html"
)

// Every bundled capability and bundle satisfies both halves of the interface.
var (
	_ extension.Extension = alert.Alert
	_ extension.Extension = footnote.Footnote
	_ extension.Extension = table.Table
	_ extension.Extension = strikethrough.Strikethrough
	_ extension.Extension = math.Math
	_ extension.Extension = hashtag.Hashtag
	_ extension.Extension = typography.Typography
	_ extension.Extension = resource.Resource
	_ extension.Extension = rawhtml.RawHTML
	_ extension.Extension = gfm.GFM
	_ extension.Extension = memos.Memos
	_ extension.Extension = all.All
)

const footnoteSource = "text[^1]\n\n[^1]: note\n"

const footnoteHTML = `<p>text<sup><a href="#user-content-fn-1" id="user-content-fnref-1" data-footnote-ref="" aria-describedby="footnote-label">1</a></sup></p>
<section data-footnotes="" class="footnotes"><h2 id="footnote-label" class="sr-only">Footnotes</h2>
<ol>
<li id="user-content-fn-1">
<p>note <a href="#user-content-fnref-1" data-footnote-backref="" class="data-footnote-backref" aria-label="Back to content">↩</a></p>
</li>
</ol>
</section>
`

// A capability is a rule *and* its rendering. Enabling one on an otherwise bare
// CommonMark parser must produce that capability's markup — which fails if
// either half is missing, and is the guarantee that replaced keeping rules and
// rendering in two packages that had to be kept in agreement by hand.
func TestEveryCapabilityShipsBothHalves(t *testing.T) {
	cases := []struct {
		name string
		ext  extension.Extension
		in   string
		want string
	}{
		{"Strikethrough", strikethrough.Strikethrough, "~~gone~~\n", "<p><del>gone</del></p>\n"},
		{"Hashtag", hashtag.Hashtag, "#note\n", "<p><span class=\"tag\">#note</span></p>\n"},
		{
			"Table", table.Table,
			"| a |\n| - |\n| 1 |\n",
			"<table>\n<thead>\n<tr>\n<th>a</th>\n</tr>\n</thead>\n" +
				"<tbody>\n<tr>\n<td>1</td>\n</tr>\n</tbody>\n</table>\n",
		},
		{
			"Math inline", math.Math, "$x$\n",
			"<p><code class=\"language-math\">x</code></p>\n",
		},
		{
			"Math block", math.Math, "$$\nx\n$$\n",
			"<pre><code class=\"language-math\">x\n</code></pre>\n",
		},
		{"Typography highlight", typography.Typography, "==hi==\n", "<p><mark>hi</mark></p>\n"},
		{"Typography superscript", typography.Typography, "^up^\n", "<p><sup>up</sup></p>\n"},
		{
			"Resource reference", resource.Resource, "[[doc]]\n",
			"<p><span class=\"reference\" data-resource=\"doc\">doc</span></p>\n",
		},
		{
			"Alert", alert.Alert, "> [!NOTE]\n> body\n",
			"<div class=\"markdown-alert markdown-alert-note\">\n" +
				"<p class=\"markdown-alert-title\">Note</p>\n<p>body</p>\n</div>\n",
		},
		{"Footnote", footnote.Footnote, footnoteSource, footnoteHTML},
		{"RawHTML escapes", rawhtml.RawHTML, "<b>x</b>\n", "<p>&lt;b&gt;x&lt;/b&gt;</p>\n"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := mdflow.NewWith(parser.New(), html.NewRenderer(), tc.ext)
			if got := p.HTML(tc.in); got != tc.want {
				t.Errorf("capability did not deliver both halves\n got: %q\nwant: %q", got, tc.want)
			}
		})
	}
}

// The syntax half alone must not render the capability's markup. This is the
// negative control for the test above: without it, a capability whose rendering
// silently came from somewhere else would still pass.
func TestSyntaxWithoutOutputRendersNoMarkup(t *testing.T) {
	rules := parser.New()
	strikethrough.Strikethrough.Rules(rules) // syntax only — Render deliberately not called

	got := mdflow.NewWith(rules, html.NewRenderer()).HTML("~~gone~~\n")
	if got == "<p><del>gone</del></p>\n" {
		t.Error("markup appeared without the capability's Render half ever being applied")
	}
	if want := "<p>gone</p>\n"; got != want {
		t.Errorf("got %q want %q", got, want)
	}
}

// all.New enables the full bundle in the load-bearing order. A document that
// touches every flavour must render each construct, proving the bundle wires
// the whole set and its ordering holds (strikethrough before subscript on `~`,
// raw HTML after autolink on `<`).
func TestAllRendersEveryFlavour(t *testing.T) {
	src := "# T\n\n~~strike~~ and $x$ and #tag and ==mark== and ~sub~ and ^sup^ and ||spoiler||\n\n" +
		"[[ref]] and <https://go.dev>\n\n| a | b |\n| - | - |\n| 1 | 2 |\n\n- [x] task\n\n" +
		"> [!TIP]\n> Use the bundle.\n"
	got := all.New().HTML(src)
	for _, want := range []string{
		"<del>strike</del>",
		`<code class="language-math">x</code>`,
		`<span class="tag">#tag</span>`,
		"<mark>mark</mark>",
		"<sub>sub</sub>",
		"<sup>sup</sup>",
		"<details><summary>spoiler</summary></details>",
		`<span class="reference" data-resource="ref">ref</span>`,
		`<a href="https://go.dev">https://go.dev</a>`,
		"<table>",
		`<input type="checkbox" checked disabled />`,
		"<div class=\"markdown-alert markdown-alert-tip\">\n" +
			"<p class=\"markdown-alert-title\">Tip</p>\n<p>Use the bundle.</p>\n</div>\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("all.New() output missing %q\n got: %q", want, got)
		}
	}
}

func TestAlertContainerBoundaries(t *testing.T) {
	const alertBody = "<div class=\"markdown-alert markdown-alert-note\">\n" +
		"<p class=\"markdown-alert-title\">Note</p>\n<p>body</p>\n</div>\n"
	cases := []struct {
		name string
		src  string
		want string
	}{
		{"indented marker", ">     [!NOTE]\n> body\n", "<blockquote>\n<pre><code>[!NOTE]\n</code></pre>\n<p>body</p>\n</blockquote>\n"},
		{"blank before outside", "> [!NOTE]\n>\noutside\n", "<blockquote>\n<p>[!NOTE]</p>\n</blockquote>\n<p>outside</p>\n"},
		{"valid alert", "> [!NOTE]\n> body\n", alertBody},
		{"outside after alert", "> [!NOTE]\n> body\n>\noutside\n", alertBody + "<p>outside</p>\n"},
	}
	p := all.New()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := p.HTML(tc.src); got != tc.want {
				t.Errorf("HTML(%q) = %q, want %q", tc.src, got, tc.want)
			}
		})
	}
}

// The builder path must agree with all.New call for call over the full syntax.
func TestBuilderMatchesAllNew(t *testing.T) {
	src := "# t\n\n~~x~~ and $y$ and #tag\n\n| a |\n| - |\n| 1 |\n"
	viaBuilder := mdflow.NewBuilder().Only(all.All).Build()
	if got, want := viaBuilder.HTML(src), all.New().HTML(src); got != want {
		t.Errorf("NewBuilder().Only(all.All) differs from all.New()\n got: %q\nwant: %q", got, want)
	}
}

func TestFootnoteProfile(t *testing.T) {
	if got := all.New().HTML(footnoteSource); got != footnoteHTML {
		t.Errorf("all.New().HTML() = %q, want %q", got, footnoteHTML)
	}
	p := mdflow.New(mdflow.WithOnly(gfm.GFM))
	if got, want := p.HTML(footnoteSource), "<p>text<a href=\"note\">^1</a></p>\n"; got != want {
		t.Errorf("GFM HTML = %q, want %q", got, want)
	}
}

func TestFootnoteProfileRegressions(t *testing.T) {
	p := all.New()
	for _, tc := range []struct{ name, src, want string }{
		{"suffix collision", "A[^x] B[^x] C[^x-2]\n\n[^x]: first\n[^x-2]: second\n", `<p>A<sup><a href="#user-content-fn-x" id="user-content-fnref-x" data-footnote-ref="" aria-describedby="footnote-label">1</a></sup> B<sup><a href="#user-content-fn-x" id="user-content-fnref-x-2" data-footnote-ref="" aria-describedby="footnote-label">1</a></sup> C<sup><a href="#user-content-fn-x-2-2" id="user-content-fnref-x-2-2" data-footnote-ref="" aria-describedby="footnote-label">2</a></sup></p>
<section data-footnotes="" class="footnotes"><h2 id="footnote-label" class="sr-only">Footnotes</h2>
<ol>
<li id="user-content-fn-x">
<p>first <a href="#user-content-fnref-x" data-footnote-backref="" class="data-footnote-backref" aria-label="Back to content">↩</a> <a href="#user-content-fnref-x-2" data-footnote-backref="" class="data-footnote-backref" aria-label="Back to content">↩<sup>2</sup></a></p>
</li>
<li id="user-content-fn-x-2-2">
<p>second <a href="#user-content-fnref-x-2-2" data-footnote-backref="" class="data-footnote-backref" aria-label="Back to content">↩</a></p>
</li>
</ol>
</section>
`},
		{"percent collision", "[^é] [^%C3%A9]\n\n[^é]: first\n[^%C3%A9]: second\n", `<p><sup><a href="#user-content-fn-%C3%A9" id="user-content-fnref-%C3%A9" data-footnote-ref="" aria-describedby="footnote-label">1</a></sup> <sup><a href="#user-content-fn-%C3%A9-2" id="user-content-fnref-%C3%A9-2" data-footnote-ref="" aria-describedby="footnote-label">2</a></sup></p>
<section data-footnotes="" class="footnotes"><h2 id="footnote-label" class="sr-only">Footnotes</h2>
<ol>
<li id="user-content-fn-%C3%A9">
<p>first <a href="#user-content-fnref-%C3%A9" data-footnote-backref="" class="data-footnote-backref" aria-label="Back to content">↩</a></p>
</li>
<li id="user-content-fn-%C3%A9-2">
<p>second <a href="#user-content-fnref-%C3%A9-2" data-footnote-backref="" class="data-footnote-backref" aria-label="Back to content">↩</a></p>
</li>
</ol>
</section>
`},
		{"link label", "[read [^n]](/page)\n\n[^n]: note\n", "<p><a href=\"/page\">read [^n]</a></p>\n"},
		{"image alt", "![alt [^n]](/img.png)\n\n[^n]: note\n", "<p><img src=\"/img.png\" alt=\"alt [^n]\" /></p>\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := p.HTML(tc.src); got != tc.want {
				t.Errorf("all.New().HTML() = %q\nwant %q", got, tc.want)
			}
			if got := stream(p, tc.src, 1); got != tc.want {
				t.Errorf("all.New() stream = %q\nwant %q", got, tc.want)
			}
		})
	}
}

// GFM enables its own capabilities. GitHub alerts, footnotes and Memos syntax are
// available through all.New.
func TestGFMBundleIsSubset(t *testing.T) {
	p := mdflow.New(mdflow.WithOnly(gfm.GFM))
	if got, want := p.HTML("~~gone~~\n"), "<p><del>gone</del></p>\n"; got != want {
		t.Errorf("GFM should be on: got %q want %q", got, want)
	}
	// A hashtag is Memos syntax, not GFM, so it stays literal text. (No space
	// after the '#', so CommonMark does not read it as a heading either.)
	if got, want := p.HTML("#tag\n"), "<p>#tag</p>\n"; got != want {
		t.Errorf("non-GFM syntax should be off: got %q want %q", got, want)
	}
	if got, want := p.HTML("> [!NOTE]\n> body\n"), "<blockquote>\n<p>[!NOTE]\nbody</p>\n</blockquote>\n"; got != want {
		t.Errorf("expected ordinary blockquote in GFM: got %q want %q", got, want)
	}
}

// stream is a copy of the helper in fuzz_test.go (package all). The
// ClusterFuzzLite native builder requires that fuzzer to stay in-package, so
// these external tests cannot call it.
func stream(p *mdflow.Parser, src string, chunk int, opts ...mdflow.StreamOption) string {
	var b strings.Builder
	s := p.Stream(opts...)
	for len(src) > 0 {
		n := min(chunk, len(src))
		b.WriteString(s.Feed(src[:n]))
		_ = s.Provisional()
		src = src[n:]
	}
	b.WriteString(s.Finish())
	return b.String()
}
