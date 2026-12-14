package mdflow_test

import (
	"strings"
	"testing"

	"github.com/Wenrh2004/mdflow"
	internalrawhtml "github.com/Wenrh2004/mdflow/internal/rawhtml"
)

func TestMarkdownRoundTripSpec(t *testing.T) {
	examples := loadSpecExamples(t)
	profiles := []struct {
		name string
		p    *mdflow.Parser
	}{
		{"default", mdflow.New()},
		{"unsafe", mdflow.New(mdflow.WithExtensions(internalrawhtml.UnsafeHTML))},
	}
	for _, profile := range profiles {
		t.Run(profile.name, func(t *testing.T) {
			failed := 0
			for _, e := range examples {
				want := profile.p.HTML(e.Markdown)
				got := profile.p.HTML(profile.p.Markdown(e.Markdown))
				if got == want {
					continue
				}
				failed++
				if failed <= 12 {
					t.Errorf("example %d (%s)\nsrc:\n%s\nmd:\n%s\n got: %q\nwant: %q",
						e.Example, e.Section, e.Markdown, profile.p.Markdown(e.Markdown), got, want)
				}
			}
			if failed > 12 {
				t.Errorf("%d more examples failed", failed-12)
			}
		})
	}
}

func TestMarkdownRepairsShiftedHeadings(t *testing.T) {
	p := mdflow.New().Transform(mdflow.ShiftHeadings(1))
	src := "# Title\n\nbody\n"
	if got, want := mdflow.HTML(p.Markdown(src)), p.HTML(src); got != want {
		t.Fatalf("shifted round trip\nmd: %q\n got: %q\nwant: %q", p.Markdown(src), got, want)
	}
	if !strings.Contains(p.Markdown(src), "## Title") {
		t.Fatalf("Markdown = %q, want a shifted heading", p.Markdown(src))
	}
}

func TestMarkdownRoundTripContainers(t *testing.T) {
	p := mdflow.New()
	for _, src := range []string{
		"> ~~~\n> a\n>\n> b\n> ~~~\n",
		"> > ~~~\n> >\n> > b\n> >\n> > ~~~\n",
		"- > ~~~\n  > a\n  >\n  > b\n  > ~~~\n- next\n",
		"> - ~~~\n>   a\n>\n>   b\n>   ~~~\n",
		"- ~~~\n  a\n\n  b\n  ~~~\n",
		"- > first\n  >\n  > second\n- next\n",
		"> <div>\n> text\n>\n> new\n> </div>\n",
		"- ~~~\n  \n  a\n  \t \n  ~~~\n",
		"> - ~~~\n>   \n>   a\n>   ~~~\n",
		"- > a\n  >\n  b\n- next\n",
		"- >     code\n\n  > next\n- another\n",
		"- > ~~~go\n  > code\n\n  > next\n- another\n",
		"- > ~~~go\n\n  > next\n- another\n",
		"- -\n  \n    foo\n",
		"- [a]: /y\n\n  ---\n",
		"-\n  ---\n\n  b\n",
		"- a\n+ b\n- ***\n",
		"- -\n\n  - b\n- next\n",
		"- 1.\n\n  2. b\n",
	} {
		md := p.Markdown(src)
		if got, want := p.HTML(md), p.HTML(src); got != want {
			t.Errorf("Markdown(%q) = %q\ngot  %q\nwant %q", src, md, got, want)
		}
	}
}

func TestMarkdownRoundTripLiteralMarkers(t *testing.T) {
	p := mdflow.New()
	for _, src := range []string{
		"\\~~~",
		"\\~~~go\ntext\n\\~~~\n",
		"- \\- next\n",
		"> \\+ next\n",
		"> - 1\\. plain\n",
		"- > 2\\) plain\n",
		"&#32;leading space",
		"~~~go&amp;amp;\ntext\n~~~\n",
		"~~~go&#10;meta\ntext\n~~~\n",
		"[me](mailto:me)",
		"[http://a b](<http://a b>)",
		"999999999. first\n1. second\n",
	} {
		md := p.Markdown(src)
		if got, want := p.HTML(md), p.HTML(src); got != want {
			t.Errorf("Markdown(%q) = %q\ngot  %q\nwant %q", src, md, got, want)
		}
	}
}

// Wrapping the corpus changes tightness, lazy continuation and which
// whitespace belongs to the block. The bare examples alone cannot test that.
func TestMarkdownRoundTripNestedSpec(t *testing.T) {
	p := mdflow.New()
	for _, e := range loadSpecExamples(t) {
		body := strings.TrimSuffix(e.Markdown, "\n")
		quote := "> " + strings.ReplaceAll(body, "\n", "\n> ") + "\n"
		for _, src := range []string{
			quote,
			"- " + strings.ReplaceAll(body, "\n", "\n  ") + "\n",
			quote + ">\n> next\n",
			"- > " + strings.ReplaceAll(body, "\n", "\n  > ") + "\n  >\n  > next\n- more\n",
		} {
			md := p.Markdown(src)
			if got, want := p.HTML(md), p.HTML(src); got != want {
				t.Errorf("example %d (%s) Markdown(%q) = %q\ngot  %q\nwant %q", e.Example, e.Section, src, md, got, want)
			}
		}
	}
}

func TestMarkdownListDefinitions(t *testing.T) {
	p := mdflow.New()
	for _, src := range []string{
		"- [label][a]\n\n  [a]: /url\n",
		"> 3. [a]:\n>    <my url>\n>    \"title\"\n>\n>    [a]\n",
		"- [a]: /url\n  [A]: /other\n\n  ![a]\n",
		"- [a]: /url\n\n  [a]: /other\n\n  plain\n",
		"- [a]: /url\n\n  [a]\n\noutside\n\n- [b]: /two\n\n  [b]\n",
		"- plain\r\n\r\n  [a]: /url\r\n",
	} {
		md := p.Markdown(src)
		if got, want := p.HTML(md), p.HTML(src); got != want {
			t.Errorf("Markdown(%q) = %q\ngot  %q\nwant %q", src, md, got, want)
		}
		if strings.Count(md, "[a]:") != 1 || strings.Contains(md, "/other") {
			t.Errorf("want a single source definition in Markdown(%q) = %q", src, md)
		}
		if got, err := p.MarkdownContext(t.Context(), src); err != nil || got != md {
			t.Errorf("MarkdownContext(%q) = %q, %v, want %q", src, got, err, md)
		}
	}
}

func TestMarkdownListDefinitionMiddleware(t *testing.T) {
	p := mdflow.New().Transform(mdflow.MapText(strings.ToUpper), mdflow.RewriteLinks(func(dest string) string {
		if dest == "/url" {
			return "/new"
		}
		return dest
	}))
	for _, src := range []string{
		"- [old][a]\n\n  [a]: /url\n",
		"- [other](/other) ![old][a]\n\n  [a]: /url \"title\"\n",
		"- [![old](/image)][a]\n\n  [a]: /url\n",
	} {
		md := p.Markdown(src)
		if got, want := mdflow.HTML(md), p.HTML(src); got != want || !strings.Contains(md, "OLD") || !strings.Contains(md, "/new") || strings.Contains(md, "/url") {
			t.Errorf("Markdown(%q) = %q\ngot  %q\nwant %q", src, md, got, want)
		}
	}
}

func TestMarkdownDroppedReference(t *testing.T) {
	const src = "- ![decoration](/image)[old][a]\n\n  [a]: /url\n"
	p := mdflow.New().Transform(mdflow.Drop(mdflow.IsImage), mdflow.RewriteLinks(func(string) string { return "/new" }))
	md := p.Markdown(src)
	if got, want := mdflow.HTML(md), p.HTML(src); got != want || strings.Contains(md, "/image") || strings.Contains(md, "/url") {
		t.Errorf("Markdown(%q) = %q\ngot  %q\nwant %q", src, md, got, want)
	}
	if md := mdflow.New().Transform(mdflow.Drop(mdflow.IsLink)).Markdown("- [old][a]\n\n  [a]: /url\n"); strings.Contains(md, "/url") {
		t.Errorf("dropped link leaked into Markdown: %q", md)
	}
}
