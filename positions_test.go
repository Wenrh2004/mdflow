package mdflow_test

import (
	"context"
	"fmt"
	"html"
	"slices"
	"strings"
	"testing"

	"github.com/Wenrh2004/mdflow"
	internalrawhtml "github.com/Wenrh2004/mdflow/internal/rawhtml"
	"github.com/Wenrh2004/mdflow/parser"
	"github.com/Wenrh2004/mdflow/token"
)

func TestCommonMarkSourcePositions(t *testing.T) {
	p := mdflow.New(mdflow.WithExtensions(internalrawhtml.UnsafeHTML))
	examples := loadSpecExamples(t)
	if len(examples) != 652 {
		t.Fatalf("got %d examples, want 652", len(examples))
	}
	for _, example := range examples {
		t.Run(fmt.Sprint(example.Example), func(t *testing.T) {
			src := example.Markdown
			ordinary := slices.Collect(p.Events(src))
			positioned := slices.Collect(p.EventsWithPositions(src))
			checkPositionNesting(t, src, positioned)
			for i, e := range positioned {
				checkPositionText(t, src, e)
				if e.IsBlock() && e.Type == mdflow.EnterEvent {
					checkBlockMarker(t, src, e)
				}
				positioned[i].Source = mdflow.Range{}
			}
			if !slices.Equal(ordinary, positioned) {
				t.Fatalf("positioned events differ from Events for %q\ngot  %+v\nwant %+v", src, positioned, ordinary)
			}
		})
	}
}

func checkPositionNesting(t *testing.T, src string, events []mdflow.Event) {
	t.Helper()
	type frame struct {
		e   mdflow.Event
		end int
	}
	var stack []frame
	for _, e := range events {
		r := e.Source
		if r.Start < 0 || r.End < r.Start || r.End > len(src) {
			t.Fatalf("%s %s has invalid range %+v in %q", e.Type, e.Node, r, src)
		}
		if e.Type == mdflow.LeaveEvent {
			if len(stack) == 0 {
				t.Fatalf("unpaired %s leave", e.Node)
			}
			f := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if f.e.Node != e.Node || f.e.Tag != e.Tag || f.end > r.End ||
				e.IsBlock() && f.e.Source != r || !e.IsBlock() && f.end > r.Start {
				t.Fatalf("%s %+v closes %s %+v with children through %d in %q", e.Node, r, f.e.Node, f.e.Source, f.end, src)
			}
			r.Start = f.e.Source.Start
		}
		if len(stack) != 0 {
			parent := &stack[len(stack)-1]
			start := parent.e.Source.Start
			if !parent.e.IsBlock() {
				start = parent.e.Source.End
			}
			if r.Start < start || parent.e.IsBlock() && r.End > parent.e.Source.End {
				t.Fatalf("%s %+v escapes %s %+v in %q", e.Node, r, parent.e.Node, parent.e.Source, src)
			}
			if r.Start < parent.end {
				t.Fatalf("%s %+v overlaps a preceding sibling ending at %d in %q", e.Node, r, parent.end, src)
			}
			if e.Type != mdflow.EnterEvent || e.IsAtomic() {
				parent.end = r.End
			}
		}
		if e.Type == mdflow.EnterEvent && !e.IsAtomic() {
			end := r.End
			if e.IsBlock() {
				end = r.Start
			}
			stack = append(stack, frame{e, end})
		}
	}
	if len(stack) != 0 {
		t.Fatalf("unclosed %s in %q", stack[len(stack)-1].e.Node, src)
	}
}

func checkPositionText(t *testing.T, src string, e mdflow.Event) {
	t.Helper()
	if e.Type != mdflow.TextEvent && e.Type != mdflow.CodeEvent {
		return
	}
	written := src[e.Source.Start:e.Source.End]
	if e.Text == written {
		return
	}
	if written == "" {
		t.Fatalf("non-empty %s has empty source in %q", e.Type, src)
	}
	if e.Type == mdflow.CodeEvent {
		n := len(written) - len(strings.TrimLeft(written, "`"))
		if n == 0 || len(written) < n*2 || written[len(written)-n:] != written[:n] {
			t.Fatalf("code span source %q is missing backticks in %q", written, src)
		}
		// The intervening line endings become spaces. Continuation lines may
		// also carry container prefixes, covered by the exact multiline tests.
		if strings.ContainsAny(written, "\r\n") {
			return
		}
		body := written[n : len(written)-n]
		if strings.HasPrefix(body, " ") && strings.HasSuffix(body, " ") && strings.Trim(body, " ") != "" {
			body = body[1 : len(body)-1]
		}
		if body != e.Text {
			t.Fatalf("code span source %q gives %q, want %q", written, body, e.Text)
		}
		return
	}
	// A contiguous range over literal block content may include structural
	// indentation and quote markers on later lines. Tabs may also be split.
	if strings.ContainsAny(written, "\r\n\t") || e.Text == written+"\n" {
		return
	}
	var decoded strings.Builder
	const punct = "!\"#$%&'()*+,-./:;<=>?@[\\]^_`{|}~"
	for i := 0; i < len(written); i++ {
		if written[i] == '\\' && i+1 < len(written) && strings.ContainsRune(punct, rune(written[i+1])) {
			i++
			decoded.WriteByte(written[i])
			continue
		}
		if written[i] == '&' {
			if end := strings.IndexByte(written[i:], ';'); end > 1 && !strings.ContainsAny(written[i+1:i+end], " \t&\\") {
				decoded.WriteString(html.UnescapeString(written[i : i+end+1]))
				i += end
				continue
			}
		}
		decoded.WriteByte(written[i])
	}
	if decoded.String() != e.Text {
		t.Fatalf("text source %q gives %q, want %q in %q", written, decoded.String(), e.Text, src)
	}
}

func checkBlockMarker(t *testing.T, src string, e mdflow.Event) {
	t.Helper()
	written := src[e.Source.Start:e.Source.End]
	if written == "" {
		t.Fatalf("empty %s in %q", e.Node, src)
	}
	check := func(ok bool) {
		t.Helper()
		if !ok {
			t.Fatalf("%s source %q is missing its marker in %q", e.Node, written, src)
		}
	}
	switch e.Node {
	case token.Blockquote:
		check(written[0] == '>')
	case token.List, token.ListItem:
		check(strings.ContainsRune("-+*0123456789", rune(written[0])))
	case token.ThematicBreak:
		check(strings.ContainsRune("-*_", rune(written[0])))
	case token.Heading:
		last := strings.TrimSpace(written[strings.LastIndexAny(written, "\r\n")+1:])
		check(strings.HasPrefix(written, strings.Repeat("#", e.Level)) || last != "" && strings.Trim(last, "=-") == "")
	case token.CodeBlock:
		check(strings.HasPrefix(written, "```") || strings.HasPrefix(written, "~~~") || written[0] == ' ' || written[0] == '\t')
	}
}

func TestSourcePositionSlices(t *testing.T) {
	tests := []struct {
		name, src string
		want      []string
	}{
		{"ATX", "  ## ## x ##\n\n", []string{"## ## x ##", "## x", "## ## x ##"}},
		{"setext and definition", "[ref]: /url\r\n> title\r> =====\n", []string{"> title\r> =====", "title\r> =====", "title", "title\r> =====", "> title\r> ====="}},
		{"list and quote", "> 1. alpha\r\n> 2. beta\r\n>\r\n\r\nafter", []string{"> 1. alpha\r\n> 2. beta\r\n>", "1. alpha\r\n> 2. beta", "1. alpha", "alpha", "alpha", "alpha", "1. alpha", "2. beta", "beta", "beta", "beta", "2. beta", "1. alpha\r\n> 2. beta", "> 1. alpha\r\n> 2. beta\r\n>", "after", "after", "after"}},
		{"code blocks", "```go\r\nx\r```\n\n    y\r\n\n---\n", []string{"```go\r\nx\r```", "x\r", "```go\r\nx\r```", "    y\r\n", "y\r\n", "    y\r\n", "---", "---"}},
		{"inline markers", "***a*** [a](url \"t\") ![b][r] ` c `\n\n[r]: /x\n", []string{"***a*** [a](url \"t\") ![b][r] ` c `", "*", "**", "a", "**", "*", " ", "[", "a", "](url \"t\")", " ", "![", "b", "][r]", " ", "` c `", "***a*** [a](url \"t\") ![b][r] ` c `"}},
		{"breaks and decoding", "> a\\*  \r\n> b&amp;\r> c\\\n> d", []string{"> a\\*  \r\n> b&amp;\r> c\\\n> d", "a\\*  \r\n> b&amp;\r> c\\\n> d", "a\\*", "  \r\n", "b&amp;", "\r", "c", "\\\n", "d", "a\\*  \r\n> b&amp;\r> c\\\n> d", "> a\\*  \r\n> b&amp;\r> c\\\n> d"}},
		{"dirty bytes", "# \x00*\xff* #\r\n", []string{"# \x00*\xff* #", "\x00", "*", "\xff", "*", "# \x00*\xff* #"}},
		{"multiline code span", "> ` a\r\n> b `\r", []string{"> ` a\r\n> b `", "` a\r\n> b `", "` a\r\n> b `", "` a\r\n> b `", "> ` a\r\n> b `"}},
		{"split tab and empty fence", ">\t\tcode\r\n\r\n```\r\n```", []string{">\t\tcode\r\n", "\t\tcode\r\n", "\tcode\r\n", "\t\tcode\r\n", ">\t\tcode\r\n", "```\r\n```", "", "```\r\n```"}},
		{"reference prefix in setext", "[x]: /url\r\nTitle\r\n-----\n", []string{"Title\r\n-----", "Title", "Title\r\n-----"}},
		{"reference prefix in paragraph", "[x]: /url\r\nhello [x]\n", []string{"hello [x]", "hello ", "[", "x", "]", "hello [x]"}},
	}
	p := mdflow.New()
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			events := slices.Collect(p.EventsWithPositions(tc.src))
			checkPositionNesting(t, tc.src, events)
			var got []string
			for _, e := range events {
				got = append(got, tc.src[e.Source.Start:e.Source.End])
			}
			if !slices.Equal(got, tc.want) {
				t.Fatalf("got  %q\nwant %q", got, tc.want)
			}
		})
	}
}

type splitLiteralRule struct{}

func (splitLiteralRule) Name() string     { return "split-literal" }
func (splitLiteralRule) Triggers() []byte { return []byte{'x'} }
func (splitLiteralRule) Match(s *parser.InlineState) bool {
	if !strings.HasPrefix(s.Src()[s.Pos():], "xy") {
		return false
	}
	s.EmitAll([]token.Inline{{Node: token.Text, Text: "x"}, {Node: token.Text, Text: "y"}})
	s.Advance(2)
	return true
}

func TestEmitAllCoalescesLiteralText(t *testing.T) {
	const src = "xy"
	rules := parser.New()
	rules.AddInlineRule(splitLiteralRule{})
	p := mdflow.New(mdflow.WithRules(rules))
	plain := mdflow.New()
	if got, want := slices.Collect(p.EventsWithPositions(src)), slices.Collect(plain.EventsWithPositions(src)); !slices.Equal(got, want) {
		t.Errorf("EventsWithPositions(%q) = %+v, want %+v", src, got, want)
	}
	if got, want := slices.Collect(p.Events(src)), slices.Collect(plain.Events(src)); !slices.Equal(got, want) {
		t.Errorf("Events(%q) = %+v, want %+v", src, got, want)
	}
}

func TestSourcePositionAPIs(t *testing.T) {
	p := mdflow.New().Map(func(e mdflow.Event) mdflow.Event {
		if e.Type == mdflow.TextEvent {
			e.Text = strings.ToUpper(e.Text)
		}
		return e
	})
	chunks := []string{"> he", "llo\r", "\n> wor", "ld\r\n"}
	src := strings.Join(chunks, "")
	want := slices.Collect(p.EventsWithPositions(src))
	if !slices.Equal(want, slices.Collect(p.EventsWithPositionsBytes([]byte(src)))) ||
		!slices.Equal(want, slices.Collect(p.EventsWithPositionsContext(context.Background(), src))) {
		t.Fatal("positioned byte and context twins differ")
	}
	if want[2].Text != "HELLO" || want[2].Source != (mdflow.Range{Start: 2, End: 7}) {
		t.Fatalf("middleware lost text or position: %+v", want[2])
	}
	if want[3].Source != (mdflow.Range{Start: 7, End: 9}) {
		t.Fatalf("CRLF split across chunks: %+v", want[3])
	}
	for e := range p.Events(src) {
		if e.Source != (mdflow.Range{}) {
			t.Fatalf("Events set Source: %+v", e)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	n := 0
	for range p.EventsWithPositionsContext(ctx, src) {
		n++
		cancel()
	}
	if n != 1 {
		t.Fatalf("cancelled sequence yielded %d events", n)
	}
}

func TestLineCol(t *testing.T) {
	src := "é\r\nx\ry\n"
	want := [][2]int{{1, 1}, {1, 2}, {1, 3}, {1, 4}, {2, 1}, {2, 2}, {3, 1}, {3, 2}, {4, 1}}
	for at, pos := range want {
		line, col := mdflow.LineCol(src, at)
		if [2]int{line, col} != pos {
			t.Errorf("offset %d: got %d/%d, want %v", at, line, col, pos)
		}
	}
}
