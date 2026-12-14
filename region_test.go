package mdflow

import (
	"context"
	"github.com/Wenrh2004/mdflow/renderer"
	"strconv"
	"strings"
	"testing"

	"github.com/Wenrh2004/mdflow/parser"
	"github.com/Wenrh2004/mdflow/renderer/html"
	"github.com/Wenrh2004/mdflow/token"
)

// sameAsEvents renders src through the event pipeline, which never takes the
// direct region path, and compares it with Parser.HTML.
func sameAsEvents(t *testing.T, p *Parser, src string) {
	t.Helper()
	want := p.Map(func(e Event) Event { return e }).HTML(src)
	got := p.HTML(src)
	if got != want {
		t.Fatalf("direct HTML differs from the event pipeline\n src: %q\n got: %q\nwant: %q", src, got, want)
	}
}

func TestDirectRegionMatchesEventPipeline(t *testing.T) {
	p := New()
	cases := []string{
		"",
		"\n\n",
		"Hello\n",
		"Hello\n\n",
		"## Chapter 1\n\nPlain prose with no inline markup whatsoever.\n",
		"## Chapter 1\n\nPlain prose.\n\n## Chapter 2\n\nMore prose.\n",
		"hello\nworld\n",
		"hello  \nworld\n",
		"hello\nworld\n\nnext\n",
		"# a > b \"c\"\n\n",
		"Hello\n===\n\nPlain after.\n",
		"Hello\n---\n\nPlain after.\n",
		"Hello\n\n---\n\nPlain after.\n",
		"Before.\n\n- first\n- second\n\nAfter the list.\n",
		"Before.\n\n> a quote\n>\n> still\n\nAfter the quote.\n",
		"Before.\n\n```\ncode\nstill\n```\n\nAfter the fence.\n",
		"Before.\n\n    indented\n    still\n\nAfter the code.\n",
		"Before.\n\n<div>\n\ninside\n\n</div>\n\nAfter the html.\n",
		"See [foo] in text.\n\nA plain paragraph between.\n\n[foo]: /url\n\nAfter the definition.\n",
		"Before the brackets.\n\nSee [foo].\n\n[foo]: /url \"title\"\n\nAfter.\n",
		"No definition, just [brackets] in a paragraph.\n\nPlain after.\n",
		"[text](/url)\n\nPlain after the link.\n",
		"para\n-not a list\nstill the paragraph\n\nNext.\n",
		"> quote\nlazy continuation\n\nPlain after.\n",
		"Hello\r\n\r\nWorld\r\n",
		"   indented heading\n## Hi\n",
		"#tag\n\nplain\n",
	}
	for _, src := range cases {
		sameAsEvents(t, p, src)
	}
	html5 := New(WithHTML5())
	sameAsEvents(t, html5, "hello  \nworld\n\nplain\n")
}

func TestDirectRegionReferenceOrder(t *testing.T) {
	src := "Before the link.\n\nSee [foo] in text.\n\nA plain paragraph between.\n\n[foo]: /url\n\nAfter the definition.\n"
	got := New().HTML(src)
	link := strings.Index(got, `<a href="/url"`)
	between := strings.Index(got, "plain paragraph between")
	after := strings.Index(got, "After the definition")
	before := strings.Index(got, "Before the link")
	if before < 0 || link < 0 || between < 0 || after < 0 {
		t.Fatalf("missing pieces: %q", got)
	}
	if !(before < link && link < between && between < after) {
		t.Fatalf("reference output reordered: %q", got)
	}
}

func TestStreamDoesNotEmitUnfinishedParagraph(t *testing.T) {
	s := New().Stream()
	if got := s.Feed("Hello"); got != "" {
		t.Fatalf("partial line emitted: %q", got)
	}
	if got := s.Feed("\n"); got != "" {
		t.Fatalf("open paragraph emitted before the next line: %q", got)
	}
	if got := s.Feed("===\n"); got != "<h1>Hello</h1>\n" {
		t.Fatalf("setext tail: got %q", got)
	}
	if got := s.Finish(); got != "" {
		t.Fatalf("finish after setext: %q", got)
	}
}

func TestBatchMatchesStreamWhenContinuationIsNotUTF8(t *testing.T) {
	// A bare CR separates lines. The second line is an ill-formed UTF-8
	// continuation, which the block normaliser rewrites, but it does not
	// start a new paragraph.
	src := "A\r\xac0"
	p := New()
	var got strings.Builder
	s := p.Stream()
	got.WriteString(s.Feed(src))
	got.WriteString(s.Finish())
	if want := p.HTML(src); got.String() != want {
		t.Fatalf("stream\n got: %q\nwant: %q", got.String(), want)
	}
}

func TestStreamChunkedRegionMatchesHTML(t *testing.T) {
	src := "Plain before.\n\n- item\n\nSee [foo].\n\n[foo]: /url\n\nPlain after.\n"
	var got strings.Builder
	s := New().Stream()
	for i := 0; i < len(src); i += 7 {
		got.WriteString(s.Feed(src[i:min(i+7, len(src))]))
	}
	got.WriteString(s.Finish())
	if want := New().HTML(src); got.String() != want {
		t.Fatalf("stream\n got: %q\nwant: %q", got.String(), want)
	}
}

type countingRule struct {
	hits  *int
	start byte
}

func (r countingRule) Name() string { return "counting" }
func (r countingRule) StartBytes() []byte {
	if r.start == 0 {
		return nil
	}
	return []byte{r.start}
}
func (r countingRule) Open(s *parser.BlockState, line parser.Line) bool {
	text := strings.TrimLeft(line.Text, " \t")
	if text == "" || text[0] != r.start {
		return false
	}
	*r.hits++
	s.EmitLeaf(token.Leaf{Node: token.ThematicBreak})
	return true
}

type undeclaredOpenRule struct{ hits *int }

func (r undeclaredOpenRule) Name() string { return "undeclared-open" }
func (r undeclaredOpenRule) Open(s *parser.BlockState, line parser.Line) bool {
	if strings.HasPrefix(strings.TrimLeft(line.Text, " \t"), "Plain") {
		*r.hits++
		s.EmitLeaf(token.Leaf{Node: token.Paragraph, Content: "CAUGHT"})
		return true
	}
	return false
}

func TestUndeclaredBlockRuleIsNotSkipped(t *testing.T) {
	rules := parser.New()
	hits := 0
	rules.AddLeafRule(undeclaredOpenRule{hits: &hits})
	p := NewWith(rules, html.NewRenderer())
	got := p.HTML("Plain prose\n")
	if hits == 0 || !strings.Contains(got, "CAUGHT") {
		t.Fatalf("undeclared rule skipped: hits=%d html=%q", hits, got)
	}
}

func TestDeclaredStartByteDoesNotSeeOtherLines(t *testing.T) {
	rules := parser.New()
	hits := 0
	rules.AddLeafRule(countingRule{hits: &hits, start: 'Z'})
	p := NewWith(rules, html.NewRenderer())
	if got := p.HTML("Plain prose\n\n"); strings.Contains(got, "<hr") || hits != 0 {
		t.Fatalf("Z rule ran on prose: hits=%d html=%q", hits, got)
	}
	hits = 0
	if got := p.HTML("Zed\n"); hits != 1 || !strings.Contains(got, "<hr") {
		t.Fatalf("Z rule missed its line: hits=%d html=%q", hits, got)
	}
}

func TestRegionBreakOverrides(t *testing.T) {
	for _, tc := range []struct {
		node token.Node
		src  string
	}{{token.SoftBreak, "a\nb"}, {token.HardBreak, "a  \nb"}} {
		h := html.NewRenderer()
		h.OverrideNode(tc.node, func(w renderer.Writer, _ token.Inline) { w.WriteString("BR") })
		p := New(WithRenderer(h))
		if got := p.HTML(tc.src); got != "<p>aBRb</p>\n" {
			t.Errorf("HTML(%q)=%q", tc.src, got)
		}
		sameAsEvents(t, p, tc.src)
	}
}

func TestRegionChecksCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for _, src := range []string{"", "text", "## title\r\n", "a\rb\rc\r"} {
		if got, err := New().HTMLContext(ctx, src); got != "" || err != context.Canceled {
			t.Errorf("%q: got %q, %v", src, got, err)
		}
	}
}

func BenchmarkRegionLineEndings(b *testing.B) {
	p := New()
	for _, tc := range []struct{ name, ending string }{{"LF", "\n"}, {"CRLF", "\r\n"}, {"CR", "\r"}, {"mixed", "\rabc\r\n"}} {
		for _, n := range []int{10000, 20000, 40000, 80000} {
			b.Run(tc.name+"/"+strconv.Itoa(n), func(b *testing.B) {
				src := strings.Repeat("abc"+tc.ending, n)
				b.SetBytes(int64(len(src)))
				for b.Loop() {
					p.HTML(src)
				}
			})
		}
	}
}

func TestDeclaredStarterInsideParagraph(t *testing.T) {
	rules := parser.New()
	hits := 0
	rules.AddLeafRule(countingRule{hits: &hits, start: 'Z'})
	p := NewWith(rules, html.NewRenderer())
	// ParagraphInterruptor is optional. Open still sees this line at the
	// document level, even without that lazy-continuation capability.
	const src = "Plain\nZed\n"
	const want = "<p>Plain</p>\n<hr />\n"
	if got := p.HTML(src); got != want || hits != 1 {
		t.Errorf("got %q hits %d want %q", got, hits, want)
	}
}
