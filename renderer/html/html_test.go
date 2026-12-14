package html_test

import (
	"strings"
	"testing"

	"github.com/Wenrh2004/mdflow/renderer"
	mdhtml "github.com/Wenrh2004/mdflow/renderer/html"
	"github.com/Wenrh2004/mdflow/token"
)

// idWriter is a strings.Builder that also carries a heading fragment.
type idWriter struct {
	strings.Builder
	id string
}

func (w *idWriter) HeadingID() string { return w.id }

func TestHeadingAnchorReadsFragmentFromWriter(t *testing.T) {
	leaf := token.Leaf{Node: token.Heading, Level: 2}
	inlines := []token.Inline{{Node: token.Text, Text: "Intro"}}

	plain := mdhtml.NewRenderer()
	var off idWriter
	off.id = "intro"
	plain.RenderLeaf(&off, leaf, inlines)
	if got, want := off.String(), "<h2>Intro</h2>\n"; got != want {
		t.Fatalf("anchors off: got %q want %q", got, want)
	}

	anchored := mdhtml.NewRenderer()
	anchored.HeadingAnchors = true
	var on idWriter
	on.id = "intro"
	anchored.RenderLeaf(&on, leaf, inlines)
	if got, want := on.String(), `<h2 id="intro">Intro</h2>`+"\n"; got != want {
		t.Fatalf("anchors on: got %q want %q", got, want)
	}

	var bare strings.Builder
	anchored.RenderLeaf(&bare, leaf, inlines)
	if got, want := bare.String(), "<h2>Intro</h2>\n"; got != want {
		t.Fatalf("anchors on, no fragment: got %q want %q", got, want)
	}
}

func TestLeafOverrideReplacesBuiltinBlock(t *testing.T) {
	h := mdhtml.NewRenderer()
	if !renderer.OverrideLeaf(h, token.CodeBlock, func(w renderer.Writer, leaf token.Leaf, _ []token.Inline, _ renderer.Renderer) {
		w.WriteString("CODE:" + leaf.Content)
	}) {
		t.Fatal("html renderer declined OverrideLeaf")
	}
	var got strings.Builder
	h.RenderLeaf(&got, token.Leaf{Node: token.CodeBlock, Content: "x\n"}, nil)
	if got.String() != "CODE:x\n" {
		t.Fatalf("override: got %q", got.String())
	}
	got.Reset()
	h.RenderLeaf(&got, token.Leaf{Node: token.ThematicBreak}, nil)
	if got.String() != "<hr />\n" {
		t.Fatalf("unrelated leaf changed: %q", got.String())
	}
}

func TestCommonMarkEscapesDoubleQuoteAndPreservesApostrophe(t *testing.T) {
	tokens := []token.Inline{
		{Node: token.Text, Text: `say "go" and 'stay' `},
		{Node: token.Link, Dest: `a"b`, Title: `c"d`},
		{Node: token.Text, Text: "link"},
		{Node: token.Link, Close: true},
	}

	var got strings.Builder
	mdhtml.NewRenderer().RenderInlines(&got, tokens)
	const want = `say &quot;go&quot; and 'stay' <a href="a%22b" title="c&quot;d">link</a>`
	if got.String() != want {
		t.Fatalf("RenderInlines() = %q, want %q", got.String(), want)
	}
}

func TestCommonMarkURLEscaping(t *testing.T) {
	cases := []struct {
		name string
		dest string
		want string
	}{
		{
			name: "pulldown ASCII allowlist",
			dest: "!#$%()*+,-./0123456789:;=?@AZ^_az~",
			want: "!#$%()*+,-./0123456789:;=?@AZ^_az~",
		},
		{
			name: "all percent spellings stay verbatim",
			dest: "%20%2f%GZ%",
			want: "%20%2f%GZ%",
		},
		{
			name: "HTML entities in href",
			dest: "&'",
			want: "&amp;&#x27;",
		},
		{
			name: "unsafe ASCII uses uppercase percent escapes",
			dest: " \"<>[]\\`{}|\x7f",
			want: "%20%22%3C%3E%5B%5D%5C%60%7B%7D%7C%7F",
		},
		{
			name: "UTF-8 is encoded by byte",
			dest: "föö",
			want: "f%C3%B6%C3%B6",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tokens := []token.Inline{
				{Node: token.Link, Dest: tc.dest},
				{Node: token.Text, Text: "x"},
				{Node: token.Link, Close: true},
			}
			var got strings.Builder
			mdhtml.NewRenderer().RenderInlines(&got, tokens)
			want := `<a href="` + tc.want + `">x</a>`
			if got.String() != want {
				t.Fatalf("RenderInlines(Dest: %q) = %q, want %q", tc.dest, got.String(), want)
			}
		})
	}
}
