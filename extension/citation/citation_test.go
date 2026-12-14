package citation_test

import (
	"strings"
	"testing"

	"github.com/Wenrh2004/mdflow"
	"github.com/Wenrh2004/mdflow/extension/citation"
	"github.com/Wenrh2004/mdflow/extension/footnote"
	"github.com/Wenrh2004/mdflow/parser"
)

func TestBracketCitationRendersAndDoesNotPause(t *testing.T) {
	p := mdflow.New(mdflow.WithExtensions(citation.Citation, footnote.Footnote))
	s := p.Stream()
	// The footnote definition contains "]:", which is what keeps a strict
	// stream from treating every undefined shortcut as already sealed.
	got := s.Feed("See [1] and [1, 2].\n\n[^n]: note\n\n")
	if _, blocked := s.Blocked(); blocked {
		t.Fatal("citation marker paused the stream")
	}
	const want = "<p>See <sup class=\"citation\" data-index=\"1\">1</sup> and <sup class=\"citation\" data-index=\"1, 2\">1, 2</sup>.</p>\n"
	if got != want {
		t.Fatalf("Feed\n got: %q\nwant: %q", got, want)
	}
}

func TestStrictStreamPausesWithoutTheCapability(t *testing.T) {
	s := mdflow.New().Stream()
	got := s.Feed("See [1].\n\n[^n]: note\n\n")
	if got != "" {
		t.Fatalf("strict stream committed early: %q", got)
	}
	if label, ok := s.Blocked(); !ok || label != "1" {
		t.Fatalf("blocked on (%q, %v)", label, ok)
	}
}

func TestFullwidthCitation(t *testing.T) {
	p := mdflow.New(mdflow.WithExtensions(citation.Citation))
	cases := map[string]string{
		"见【1†论文】。\n":         `<p>见<sup class="citation" data-index="1" data-source="论文">1</sup>。</p>` + "\n",
		"【4:0†report.pdf】\n": `<p><sup class="citation" data-index="4:0" data-source="report.pdf">4:0</sup></p>` + "\n",
		"【１†源】\n":            `<p><sup class="citation" data-index="1" data-source="源">1</sup></p>` + "\n",
		"【1†a\"b】\n":         `<p><sup class="citation" data-index="1" data-source="a&#34;b">1</sup></p>` + "\n",
	}
	for in, want := range cases {
		if got := p.HTML(in); got != want {
			t.Errorf("HTML(%q)\n got: %q\nwant: %q", in, got, want)
		}
		if strings.Contains(p.HTML(in), "【") || strings.Contains(p.HTML(in), "†") {
			t.Errorf("marker leaked for %q: %s", in, p.HTML(in))
		}
	}
}

func TestLinksAndFootnotesAreLeftAlone(t *testing.T) {
	p := mdflow.New(mdflow.WithExtensions(citation.Citation, footnote.Footnote))
	cases := map[string]string{
		"See [1](https://example.com).\n":           `<p>See <a href="https://example.com">1</a>.</p>` + "\n",
		"[1]: https://example.com\n\nSee [1][1].\n": `<p>See <a href="https://example.com">1</a>.</p>` + "\n",
		"![1](pic.png)\n":                           `<p><img src="pic.png" alt="1" /></p>` + "\n",
		"text[^1]\n\n[^1]: note\n": `<p>text<sup><a href="#user-content-fn-1" id="user-content-fnref-1" data-footnote-ref="" aria-describedby="footnote-label">1</a></sup></p>` + "\n" +
			`<section data-footnotes="" class="footnotes"><h2 id="footnote-label" class="sr-only">Footnotes</h2>` + "\n" +
			"<ol>\n<li id=\"user-content-fn-1\">\n" +
			`<p>note <a href="#user-content-fnref-1" data-footnote-backref="" class="data-footnote-backref" aria-label="Back to content">↩</a></p>` + "\n" +
			"</li>\n</ol>\n</section>\n",
	}
	for in, want := range cases {
		if got := p.HTML(in); got != want {
			t.Errorf("HTML(%q)\n got: %q\nwant: %q", in, got, want)
		}
	}
}

func TestDefinedNumericShortcutIsStillACitation(t *testing.T) {
	p := mdflow.New(mdflow.WithExtensions(citation.Citation))
	got := p.HTML("[1]: https://example.com\n\nSee [1].\n")
	if strings.Contains(got, "href=") || !strings.Contains(got, `data-index="1"`) {
		t.Fatalf("defined shortcut was not a citation: %q", got)
	}
}

func TestEventsCarryIndexAndSource(t *testing.T) {
	p := mdflow.New(mdflow.WithExtensions(citation.Citation))
	var saw bool
	for e := range p.Events("【12†Census】\n") {
		if !citation.IsCitation(e) {
			continue
		}
		saw = true
		if e.Text != "12" || e.Dest != "Census" {
			t.Fatalf("event text %q dest %q", e.Text, e.Dest)
		}
	}
	if !saw {
		t.Fatal("no citation event")
	}
}

func TestManyUnclosedFullwidthMarkers(t *testing.T) {
	p := mdflow.New(mdflow.WithExtensions(citation.Citation))
	src := strings.Repeat("【1†", 4000) + "尾\n"
	got := p.HTML(src)
	if !strings.Contains(got, "尾") || !strings.Contains(got, "【") {
		t.Fatalf("unclosed run changed shape: %s", got[:min(80, len(got))])
	}
}

func TestFullwidthSourceByteLimitAfterTrimming(t *testing.T) {
	p := mdflow.New(mdflow.WithExtensions(citation.Citation))
	limit := strings.Repeat("字", 341) + "a" // 1024 UTF-8 bytes
	pad := strings.Repeat(" \t\u3000", 256)
	src := "【1†" + pad + limit + pad + "】【2†" + limit + "b】【3†" + pad + "】【4†ok】"
	want := `<p><sup class="citation" data-index="1" data-source="` + limit + `">1</sup>` +
		"【2†" + limit + "b】【3†" + pad + "】" +
		`<sup class="citation" data-index="4" data-source="ok">4</sup></p>` + "\n"
	if got := p.HTML(src); got != want {
		t.Fatalf("source length or whitespace handling changed: %q", got)
	}
}

func TestFullwidthScanStaysLinear(t *testing.T) {
	rules := parser.New()
	citation.Syntax(rules)
	inline := rules.Inline()
	source := strings.Repeat("x", 1024)
	for _, n := range []int{512, 1024, 2048, 4096} {
		// All openers share a closer and a long run of trailing spaces.
		// Only the last source fits, so earlier openers must stay literal.
		prefix := strings.Repeat("【1†", n)
		src := prefix + "【2†" + source + strings.Repeat("\u3000", n) + "】"
		got, work := inline.ParseWork(src)
		if len(got) != 2 || got[0].Text != prefix || got[1].Tag != citation.Tag ||
			got[1].Text != "2" || got[1].Dest != source {
			t.Fatalf("n=%d: expected literal prefix followed by the final citation", n)
		}
		if work <= 0 || work > 4*len(src) {
			t.Fatalf("n=%d: got %d work units for %d bytes", n, work, len(src))
		}
	}
}
