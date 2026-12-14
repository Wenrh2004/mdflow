package mdflow_test

import (
	"context"
	"iter"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/Wenrh2004/mdflow"
	"github.com/Wenrh2004/mdflow/extension"
	"github.com/Wenrh2004/mdflow/renderer"
	"github.com/Wenrh2004/mdflow/renderer/html"
	"github.com/Wenrh2004/mdflow/renderer/text"
	"github.com/Wenrh2004/mdflow/token"
)

func TestDefaultHeadingOutputHasNoAnchor(t *testing.T) {
	got := mdflow.New().HTML("# Intro\n\n# Intro\n")
	want := "<h1>Intro</h1>\n<h1>Intro</h1>\n"
	if got != want {
		t.Fatalf("default HTML changed\n got: %q\nwant: %q", got, want)
	}
}

func TestHeadingIDsMatchOutlineAndTOC(t *testing.T) {
	src := "# Say `hi`\n\n# Intro\n\n# Intro\n\n# ???\n\n# Section\n"
	p := mdflow.New(mdflow.WithHeadingIDs())
	html := p.HTML(src)
	heads := p.Headings(src)
	toc := mdflow.TOC(heads)

	wantIDs := []string{"say-hi", "intro", "intro-1", "section", "section-1"}
	if len(heads) != len(wantIDs) {
		t.Fatalf("headings: %+v", heads)
	}
	for i, id := range wantIDs {
		if heads[i].ID != id {
			t.Errorf("heading %d id = %q, want %q", i, heads[i].ID, id)
		}
		needle := `id="` + id + `"`
		if !strings.Contains(html, needle) {
			t.Errorf("HTML missing %s\n%s", needle, html)
		}
		if !strings.Contains(toc, `href="#`+id+`"`) {
			t.Errorf("TOC missing href #%s\n%s", id, toc)
		}
	}
	if !strings.Contains(html, "<code>hi</code>") {
		t.Fatalf("code span inside heading was lost: %s", html)
	}
	if strings.Contains(mdflow.New().HTML(src), `id="`) {
		t.Fatal("heading ids leaked into the default profile")
	}
}

func TestSluggerSkipsTakenSuffix(t *testing.T) {
	var g mdflow.Slugger
	got := []string{g.ID("foo"), g.ID("foo-2"), g.ID("foo"), g.ID("foo")}
	want := []string{"foo", "foo-2", "foo-1", "foo-3"}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("ID sequence = %q, want %q", got, want)
		}
	}
	if g.ID("中文") != "中文" || g.ID("中文") != "中文-1" {
		t.Fatal("non-ASCII duplicates were not de-duplicated")
	}
}

func TestTOCNestsSkippedLevelsAndEscapes(t *testing.T) {
	got := mdflow.TOC([]mdflow.Heading{
		{Level: 1, Text: "A < B"},
		{Level: 3, Text: "C & D"},
	})
	want := "<ul>\n<li><a href=\"#a-b\">A &lt; B</a>\n<ul>\n<li>\n<ul>\n<li><a href=\"#c-d\">C &amp; D</a></li>\n</ul>\n</li>\n</ul>\n</li>\n</ul>\n"
	if got != want {
		t.Fatalf("TOC:\n got: %q\nwant: %q", got, want)
	}
	if mdflow.TOC(nil) != "" {
		t.Fatal("empty outline should fold to an empty string")
	}
}

func TestHeadingIDsAgreeAcrossRenderPaths(t *testing.T) {
	src := "# Intro\n\n# Intro\n\n```go\nfmt.Println(1)\n```\n\n## Setup\n"
	p := mdflow.New(mdflow.WithHeadingIDs())
	want := p.HTML(src)

	slow := p.Transform(func(seq iter.Seq[mdflow.Event]) iter.Seq[mdflow.Event] { return seq })
	if got := slow.HTML(src); got != want {
		t.Fatalf("middleware path\n got: %q\nwant: %q", got, want)
	}
	shifted := p.Transform(mdflow.ShiftHeadings(1))
	if got, shiftWant := shifted.HTML("# Intro\n"), `<h2 id="intro">Intro</h2>`+"\n"; got != shiftWant {
		t.Fatalf("shifted heading: got %q want %q", got, shiftWant)
	}

	ctxHTML, err := p.HTMLContext(context.Background(), src)
	if err != nil || ctxHTML != want {
		t.Fatalf("HTMLContext = %q, %v", ctxHTML, err)
	}

	for _, chunk := range []int{1, 3, 8, len(src)} {
		var got strings.Builder
		s := p.Stream()
		for i := 0; i < len(src); i += chunk {
			got.WriteString(s.Feed(src[i:min(i+chunk, len(src))]))
		}
		got.WriteString(s.Finish())
		if got.String() != want {
			t.Fatalf("chunk %d\n got: %q\nwant: %q", chunk, got.String(), want)
		}
	}

	open := p.Stream()
	if fed := open.Feed("# Intro"); fed != "" {
		t.Fatalf("open heading committed early: %q", fed)
	}
	if prov := open.Provisional(); !strings.Contains(prov, `id="intro"`) {
		t.Fatalf("provisional heading lost its anchor: %q", prov)
	}
	if got := open.Feed("duction\n") + open.Finish(); got != "<h1 id=\"introduction\">Introduction</h1>\n" {
		t.Fatalf("finished open heading: %q", got)
	}

	ps := p.PatchStream()
	if ops := ps.Feed("# Intro"); len(ops) != 0 {
		t.Fatalf("open heading produced durable ops: %+v", ops)
	}
	if got, prov := mdflow.ApplyPatches(ps.Provisional()), ps.Stream().Provisional(); got != prov || !strings.Contains(got, `id="intro"`) {
		t.Fatalf("provisional patch\n got: %q\nwant: %q", got, prov)
	}
	var ops []mdflow.Patch
	fresh := p.PatchStream()
	for i := 0; i < len(src); i += 5 {
		ops = append(ops, fresh.Feed(src[i:min(i+5, len(src))])...)
	}
	ops = append(ops, fresh.Finish()...)
	if got := mdflow.ApplyPatches(ops); got != want {
		t.Fatalf("patches\n got: %q\nwant: %q", got, want)
	}
}

func TestHeadingIDProvisionalStaysWithTheOpenHeading(t *testing.T) {
	p := mdflow.New(mdflow.WithHeadingIDs())
	s := p.Stream()
	committed := s.Feed("# One\n\n# Tw")
	first := s.Provisional()
	if second := s.Provisional(); first != second {
		t.Fatalf("provisional changed\n first: %q\nsecond: %q", first, second)
	}
	if !strings.Contains(committed, `id="one"`) || !strings.Contains(first, `id="tw"`) {
		t.Fatalf("committed %q provisional %q", committed, first)
	}
	got := committed + s.Feed("o\n") + s.Finish()
	want := "<h1 id=\"one\">One</h1>\n<h1 id=\"two\">Two</h1>\n"
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestHeadingIDsAreConcurrencySafe(t *testing.T) {
	p := mdflow.New(mdflow.WithHeadingIDs())
	src := "# Intro\n\n# Intro\n"
	want := p.HTML(src)
	var wg sync.WaitGroup
	for range 32 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if got := p.HTML(src); got != want {
				t.Errorf("concurrent mismatch: %q", got)
			}
		}()
	}
	wg.Wait()
}

func TestHeadingIDsDoNotLeakIntoReceiver(t *testing.T) {
	base := mdflow.New()
	derived := base.With(mdflow.WithHeadingIDs())
	if got, want := base.HTML("# A\n"), "<h1>A</h1>\n"; got != want {
		t.Fatalf("receiver gained an anchor: %q", got)
	}
	if got, want := derived.HTML("# A\n"), "<h1 id=\"a\">A</h1>\n"; got != want {
		t.Fatalf("derived: got %q want %q", got, want)
	}
	if got, want := base.Headings("# A\n")[0].ID, "a"; got != want {
		t.Fatalf("outline id = %q, want %q", got, want)
	}
}

func TestLeafOverrideWrapsCodeAndLeavesDefaultAlone(t *testing.T) {
	highlight := extension.Capability{
		Name: "code-highlight",
		Output: func(r renderer.Renderer) {
			renderer.OverrideLeaf(r, token.CodeBlock, func(w renderer.Writer, leaf token.Leaf, _ []token.Inline, _ renderer.Renderer) {
				w.WriteString("BEGIN" + leaf.Info + ":" + leaf.Content + "END")
			})
		},
	}
	base := mdflow.New()
	derived := base.WithExtensions(highlight)
	const src = "```go\n<\n```\n\n# T\n"
	if got, want := derived.HTML(src), "BEGINgo:<\nEND<h1>T</h1>\n"; got != want {
		t.Fatalf("hook: got %q want %q", got, want)
	}
	if got, want := base.HTML(src), "<pre><code class=\"language-go\">&lt;\n</code></pre>\n<h1>T</h1>\n"; got != want {
		t.Fatalf("receiver changed: got %q want %q", got, want)
	}
}

func TestHeadingOverrideReadsDocumentID(t *testing.T) {
	p := mdflow.New(mdflow.WithHeadingIDs()).WithExtensions(extension.Capability{
		Name: "heading-anchor",
		Output: func(r renderer.Renderer) {
			renderer.OverrideLeaf(r, token.Heading, func(w renderer.Writer, leaf token.Leaf, inlines []token.Inline, rr renderer.Renderer) {
				id := w.(renderer.HeadingID).HeadingID()
				level := strconv.Itoa(leaf.Level)
				w.WriteString(`<h` + level + ` id="` + id + `"><a href="#` + id + `">`)
				rr.RenderInlines(w, inlines)
				w.WriteString("</a></h" + level + ">\n")
			})
		},
	})
	got := p.HTML("# Intro\n\n# Intro\n")
	want := "<h1 id=\"intro\"><a href=\"#intro\">Intro</a></h1>\n<h1 id=\"intro-1\"><a href=\"#intro-1\">Intro</a></h1>\n"
	if got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
}

func TestOverrideLeafReportsCapability(t *testing.T) {
	fn := func(renderer.Writer, token.Leaf, []token.Inline, renderer.Renderer) {}
	if renderer.OverrideLeaf(&coreRenderer{}, token.CodeBlock, fn) {
		t.Fatal("core-only renderer reported that it accepted a leaf override")
	}
	if renderer.OverrideLeaf(text.NewRenderer(), token.Heading, fn) {
		t.Fatal("text renderer reported that it accepted a leaf override")
	}
	plain := mdflow.New(mdflow.WithRenderer(text.NewRenderer()), mdflow.WithHeadingIDs())
	if got, want := plain.HTML("# Hi\n"), "Hi\n\n"; got != want {
		t.Fatalf("text renderer with the option: got %q want %q", got, want)
	}
}

func TestTOCKeepsSuppliedFragments(t *testing.T) {
	heads := mdflow.New().Headings("# Intro\n# Intro\n")
	if got := mdflow.TOC(heads[1:]); !strings.Contains(got, `href="#intro-1"`) {
		t.Fatalf("filtered TOC relinked the second heading: %s", got)
	}
	got := mdflow.TOC([]mdflow.Heading{
		{Level: 1, Text: "Intro"},
		{Level: 1, Text: "Other", ID: "intro"},
		{Level: 1, Text: "Intro", ID: "intro-1"},
		{Level: 1, Text: "Final", ID: `a&"b`},
	})
	for _, id := range []string{"intro-2", "intro", "intro-1", "a&amp;&quot;b"} {
		if strings.Count(got, `href="#`+id+`"`) != 1 {
			t.Errorf("missing or duplicate %q in %s", id, got)
		}
	}
}

func TestHeadingPreviewDoesNotConsumeSuffixes(t *testing.T) {
	p := mdflow.New(mdflow.WithHeadingIDs())
	checkPatches(t, p, "# A\n# A-1\n# A\n- # A\n- # A\n\n# A\n", 1)
}

func TestPatchUsesLeafOverrides(t *testing.T) {
	p := mdflow.New(mdflow.WithHeadingIDs()).WithExtensions(extension.Capability{
		Name: "replace-leaves",
		Output: func(r renderer.Renderer) {
			for _, node := range []token.Node{token.CodeBlock, token.Heading, token.Paragraph, token.ThematicBreak} {
				renderer.OverrideLeaf(r, node, func(w renderer.Writer, l token.Leaf, inlines []token.Inline, rr renderer.Renderer) {
					w.WriteString("[" + l.Node.String())
					if id, ok := w.(renderer.HeadingID); ok {
						w.WriteString(":" + id.HeadingID())
					}
					w.WriteString("]")
					rr.RenderInlines(w, inlines)
				})
			}
		},
	})
	for _, src := range []string{
		"Title here\n---\n\n# Title here\n", "~~~go\nraw\ntext\n~~~\n",
		"- a b\n  - second\n\n  other\n- x\n", "> ### A\n>\n> ---\n",
	} {
		for _, size := range []int{1, 4, len(src)} {
			checkPatches(t, p, src, size)
		}
	}
}

func BenchmarkHeadingPreview(b *testing.B) {
	p := mdflow.New(mdflow.WithHeadingIDs())
	s := p.Stream()
	for i := range 5000 {
		s.Feed("# H" + strconv.Itoa(i) + "\n")
	}
	s.Feed("# H0")
	b.ReportAllocs()
	for b.Loop() {
		_ = s.Provisional()
	}
	s.Finish()
}

type wrappedHTML struct{ *html.Renderer }

func (h *wrappedHTML) Clone() renderer.Renderer {
	return &wrappedHTML{h.Renderer.Clone().(*html.Renderer)}
}

func TestPatchUsesRendererOutputForTextOverrides(t *testing.T) {
	h := html.NewRenderer()
	h.OverrideNode(token.Text, func(w renderer.Writer, _ token.Inline) { w.WriteString("!") })
	p := mdflow.New(mdflow.WithRenderer(h))
	checkPatches(t, p, "abc def\n\n", 4)
	checkPatches(t, p, "\n- abc def\n- xyz\n", 1)
	wrapped := &wrappedHTML{html.NewRenderer()}
	wrapped.OverrideLeaf(token.Paragraph, func(w renderer.Writer, _ token.Leaf, _ []token.Inline, _ renderer.Renderer) { w.WriteString("boxed") })
	checkPatches(t, mdflow.New(mdflow.WithRenderer(wrapped)), "x\n\n", 1)
}
