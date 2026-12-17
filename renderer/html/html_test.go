package html_test

import (
	"bytes"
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

func TestRendererLazyOverridesAndClone(t *testing.T) {
	if got := testing.AllocsPerRun(100, func() {
		r := mdhtml.NewRenderer()
		_ = r.AllowsDirectPlainBlocks()
	}); got > 1 {
		t.Fatalf("NewRenderer() allocated %v times, want <= 1 (no empty override maps)", got)
	}

	base := mdhtml.NewRenderer()
	if got := testing.AllocsPerRun(100, func() {
		c := base.Clone().(*mdhtml.Renderer)
		_ = c.AllowsIncrementalBlocks()
	}); got > 1 {
		t.Fatalf("Clone() without overrides allocated %v times, want <= 1 (no empty override maps)", got)
	}

	toks := []token.Inline{{Node: token.Text, Text: "plain text"}}
	var buf bytes.Buffer
	buf.Grow(64)
	if got := testing.AllocsPerRun(100, func() {
		buf.Reset()
		base.RenderInlines(&buf, toks)
	}); got != 0 {
		t.Fatalf("RenderInlines(plain) allocated %v times, want 0", got)
	}

	derived := base.Clone().(*mdhtml.Renderer)
	derived.OverrideNode(token.Text, func(w renderer.Writer, tok token.Inline) {
		w.WriteString("[" + tok.Text + "]")
	})

	buf.Reset()
	base.RenderInlines(&buf, toks)
	if got := buf.String(); got != "plain text" {
		t.Fatalf("base mutated by derived override: got %q", got)
	}

	buf.Reset()
	derived.RenderInlines(&buf, toks)
	if got := buf.String(); got != "[plain text]" {
		t.Fatalf("derived override: got %q, want %q", got, "[plain text]")
	}

	derived2 := derived.Clone().(*mdhtml.Renderer)
	derived2.OverrideNode(token.Emph, func(w renderer.Writer, tok token.Inline) {
		if tok.Close {
			w.WriteString("</i>")
		} else {
			w.WriteString("<i>")
		}
	})
	emphToks := []token.Inline{
		{Node: token.Emph},
		{Node: token.Text, Text: "x"},
		{Node: token.Emph, Close: true},
	}
	buf.Reset()
	derived.RenderInlines(&buf, emphToks)
	if got := buf.String(); got != "<em>[x]</em>" {
		t.Fatalf("derived affected by derived2: got %q", got)
	}
	buf.Reset()
	derived2.RenderInlines(&buf, emphToks)
	if got := buf.String(); got != "<i>[x]</i>" {
		t.Fatalf("derived2: got %q", got)
	}
}

func referenceEscapeHTML(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '&':
			b.WriteString("&amp;")
		case '<':
			b.WriteString("&lt;")
		case '>':
			b.WriteString("&gt;")
		case '"':
			b.WriteString("&quot;")
		default:
			b.WriteByte(s[i])
		}
	}
	return b.String()
}

func TestWriteEscapedLengthsAndOffsets(t *testing.T) {
	var buf strings.Builder
	buf.Grow(128)
	base := "abcdefghijklmnopqrstuvwxyz012345"

	for n := 0; n <= 24; n++ {
		s := base[:n]
		buf.Reset()
		mdhtml.WriteEscaped(&buf, s)
		if got := buf.String(); got != s {
			t.Fatalf("len=%d unescaped: got %q, want %q", n, got, s)
		}
		for _, special := range []byte{'&', '<', '>', '"'} {
			for pos := 0; pos < n; pos++ {
				in := s[:pos] + string(special) + s[pos+1:]
				buf.Reset()
				mdhtml.WriteEscaped(&buf, in)
				want := referenceEscapeHTML(in)
				if got := buf.String(); got != want {
					t.Fatalf("len=%d pos=%d special=%q: got %q, want %q", n, pos, special, got, want)
				}
			}
		}
	}

	for _, in := range []string{
		`&<>"`,
		`&&<<>>""`,
		`a&b<c>d"e'f`,
		`0123&4567<89ab>cdef"ghij`,
		`UTF-8 日本語 & <tag attr="val">'ok'`,
	} {
		buf.Reset()
		mdhtml.WriteEscaped(&buf, in)
		if want := referenceEscapeHTML(in); buf.String() != want {
			t.Fatalf("input %q: got %q, want %q", in, buf.String(), want)
		}
	}

	const allocSample = `0123456789abcdef&<>"0123456789`
	var allocBuf bytes.Buffer
	allocBuf.Grow(128)
	if got := testing.AllocsPerRun(100, func() {
		allocBuf.Reset()
		mdhtml.WriteEscaped(&allocBuf, allocSample)
	}); got != 0 {
		t.Fatalf("WriteEscaped allocated %v times, want 0", got)
	}
}
