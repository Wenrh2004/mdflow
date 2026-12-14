package mdflow_test

import (
	"fmt"
	"html"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/Wenrh2004/mdflow"
	"github.com/Wenrh2004/mdflow/extension"
	"github.com/Wenrh2004/mdflow/iterx"
	"github.com/Wenrh2004/mdflow/renderer"
	"github.com/Wenrh2004/mdflow/token"
)

func ExampleHTML() {
	fmt.Print(mdflow.HTML("# Title\n\nSome *markdown*.\n"))
	// Output:
	// <h1>Title</h1>
	// <p>Some <em>markdown</em>.</p>
}

func ExampleParser_Transform() {
	// Each call returns a new Parser; `mdflow.New()` is untouched.
	p := mdflow.New().
		Transform(mdflow.ShiftHeadings(1)).
		Transform(mdflow.Unwrap(mdflow.IsLink))

	fmt.Print(p.HTML("# Docs\n\nSee [the guide](https://example.com).\n"))
	// Output:
	// <h2>Docs</h2>
	// <p>See the guide.</p>
}

func ExampleParser_Render() {
	// Render streams into any io.Writer without building the whole string.
	_ = mdflow.New().Render(os.Stdout, "- a\n- b\n")
	// Output:
	// <ul>
	// <li>a</li>
	// <li>b</li>
	// </ul>
}

func ExampleParser_Stream() {
	// An LLM-style producer: chunks arrive at arbitrary boundaries.
	s := mdflow.New().Stream()
	var out strings.Builder
	for _, chunk := range []string{"# Str", "eaming\n\nfir", "st para\n\nsecond"} {
		out.WriteString(s.Feed(chunk))
	}
	out.WriteString(s.Finish())

	fmt.Print(out.String())
	// Output:
	// <h1>Streaming</h1>
	// <p>first para</p>
	// <p>second</p>
}

func ExampleParser_Stream_provisional() {
	s := mdflow.New().Stream()
	s.Feed("> a quote still being ty")
	// Nothing has closed yet, but the tail is already displayable.
	fmt.Print(s.Provisional())
	// Output:
	// <blockquote>
	// <p>a quote still being ty</p>
	// </blockquote>
}

// ExampleParser_CodeBlocks prints the language, the info-string remainder and
// the body of each code block. An unclosed final fence is included.
func ExampleParser_CodeBlocks() {
	src := "```go title\nfmt.Println(1)\n```\n"
	for block := range mdflow.CodeBlocks(src) {
		fmt.Printf("%s [%s] %q\n", block.Language, block.Meta, block.Body)
	}
	// Output:
	// go [title] "fmt.Println(1)\n"
}

// ExampleParser_Markdown serialises a document back to Markdown. With no
// middleware, rendering that result to HTML matches rendering the original.
func ExampleParser_Markdown() {
	fmt.Print(mdflow.Markdown("## Title\n\n*hi*\n"))
	// Output:
	// ## Title
	//
	// *hi*
}

func ExampleParser_Headings() {
	src := "# Intro\n\ntext\n\n## Setup\n\n### Requirements\n"
	for _, h := range mdflow.New().Headings(src) {
		fmt.Printf("%d %s (#%s)\n", h.Level, h.Text, mdflow.Slugify(h.Text))
	}
	// Output:
	// 1 Intro (#intro)
	// 2 Setup (#setup)
	// 3 Requirements (#requirements)
}

func ExampleParser_Text() {
	src := "# Title\n\nSome **bold** words.\n\n```go\nnotIndexed := 1\n```\n"
	fmt.Printf("%q\n", mdflow.New().Text(src))
	// Output:
	// "Title\n\nSome bold words."
}

func ExampleReduce() {
	src := "# Title\n\nfive plain words right here\n"

	words := iterx.Reduce(mdflow.Events(src), 0, func(n int, e mdflow.Event) int {
		if e.Type == mdflow.TextEvent {
			return n + len(strings.Fields(e.Text))
		}
		return n
	})
	fmt.Println(words)
	// Output: 6
}

func ExampleFilterMap() {
	src := "See [go](https://go.dev) and [rust](https://rust-lang.org).\n"

	links := slices.Collect(iterx.FilterMap(mdflow.Events(src),
		func(e mdflow.Event) (string, bool) {
			if e.Type == mdflow.EnterEvent && e.Node == token.Link {
				return e.Dest, true
			}
			return "", false
		}))
	fmt.Println(links)
	// Output: [https://go.dev https://rust-lang.org]
}

// A capability pairs syntax with the output it produces. This one changes only
// output, so it gives no Syntax half — it restyles a node the core already
// parses.
func Example_capability() {
	highlight := extension.Capability{
		Name: "highlighted-code",
		Output: func(r renderer.Renderer) {
			renderer.OverrideNode(r, token.CodeSpan, func(w renderer.Writer, n token.Inline) {
				w.WriteString(`<code class="hl">` + n.Text + "</code>")
			})
		},
	}

	fmt.Print(mdflow.New().WithExtensions(highlight).HTML("call `run()` now\n"))
	// Output:
	// <p>call <code class="hl">run()</code> now</p>
}

// A Writer streams Markdown into any io.Writer the way gzip.Writer streams
// compressed bytes: write chunks as they arrive, Close at the end.
func ExampleParser_NewWriter() {
	w := mdflow.New().NewWriter(os.Stdout)
	for _, chunk := range []string{"# Str", "eamed\n\nHello, *wor", "ld*.\n"} {
		if _, err := io.WriteString(w, chunk); err != nil {
			panic(err)
		}
	}
	if err := w.Close(); err != nil {
		panic(err)
	}
	// Output:
	// <h1>Streamed</h1>
	// <p>Hello, <em>world</em>.</p>
}

// A leaf override replaces a built-in block the way OverrideNode replaces an
// inline. The hook owns the whole block, including its wrapper.
func Example_leafOverride() {
	highlight := extension.Capability{
		Name: "code-highlight",
		Output: func(r renderer.Renderer) {
			renderer.OverrideLeaf(r, token.CodeBlock, func(w renderer.Writer, leaf token.Leaf, _ []token.Inline, _ renderer.Renderer) {
				w.WriteString(`<div class="highlight"><pre><code>`)
				w.WriteString(html.EscapeString(leaf.Content))
				w.WriteString("</code></pre></div>\n")
			})
		},
	}

	fmt.Print(mdflow.New().WithExtensions(highlight).HTML("```\nfmt.Println(1)\n```\n"))
	// Output:
	// <div class="highlight"><pre><code>fmt.Println(1)
	// </code></pre></div>
}

// Heading anchors are opt-in. The id is the de-duplicated slug, and TOC links
// to those same fragments.
func ExampleWithHeadingIDs() {
	src := "# Intro\n\n## Intro\n"
	p := mdflow.New(mdflow.WithHeadingIDs())
	fmt.Print(p.HTML(src))
	fmt.Print(mdflow.TOC(p.Headings(src)))
	// Output:
	// <h1 id="intro">Intro</h1>
	// <h2 id="intro-1">Intro</h2>
	// <ul>
	// <li><a href="#intro">Intro</a>
	// <ul>
	// <li><a href="#intro-1">Intro</a></li>
	// </ul>
	// </li>
	// </ul>
}

// With joins construction options to a chain.
func ExampleParser_With() {
	md := mdflow.New().
		With(mdflow.WithSafeLinks()).
		Transform(mdflow.ShiftHeadings(1))
	fmt.Print(md.HTML("# Title\n\n[x](javascript:alert(1))\n"))
	// Output:
	// <h2>Title</h2>
	// <p><a href="">x</a></p>
}
