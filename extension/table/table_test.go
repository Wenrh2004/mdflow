package table_test

import (
	"strings"
	"testing"

	"github.com/Wenrh2004/mdflow"
	"github.com/Wenrh2004/mdflow/extension/table"
	"github.com/Wenrh2004/mdflow/parser"
	"github.com/Wenrh2004/mdflow/renderer/html"
)

func newParser() *mdflow.Parser {
	return mdflow.NewWith(parser.New(), html.NewRenderer(), table.Table)
}

func TestTableRenders(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{
			"aligned columns",
			"| a | b |\n| --- | ---: |\n| 1 | 2 |\n",
			"<table>\n<thead>\n<tr>\n<th>a</th>\n<th align=\"right\">b</th>\n</tr>\n</thead>\n" +
				"<tbody>\n<tr>\n<td>1</td>\n<td align=\"right\">2</td>\n</tr>\n</tbody>\n</table>\n",
		},
		{
			"centre alignment",
			"| a |\n| :-: |\n| 1 |\n",
			"<table>\n<thead>\n<tr>\n<th align=\"center\">a</th>\n</tr>\n</thead>\n" +
				"<tbody>\n<tr>\n<td align=\"center\">1</td>\n</tr>\n</tbody>\n</table>\n",
		},
		{
			"inline markup in a cell parses",
			"| a |\n| - |\n| *x* |\n",
			"<table>\n<thead>\n<tr>\n<th>a</th>\n</tr>\n</thead>\n" +
				"<tbody>\n<tr>\n<td><em>x</em></td>\n</tr>\n</tbody>\n</table>\n",
		},
		{
			"header only, no body",
			"| a | b |\n| - | - |\n",
			"<table>\n<thead>\n<tr>\n<th>a</th>\n<th>b</th>\n</tr>\n</thead>\n</table>\n",
		},
		{
			"short row is padded",
			"| a | b |\n| - | - |\n| 1 |\n",
			"<table>\n<thead>\n<tr>\n<th>a</th>\n<th>b</th>\n</tr>\n</thead>\n" +
				"<tbody>\n<tr>\n<td>1</td>\n<td></td>\n</tr>\n</tbody>\n</table>\n",
		},
		{
			"no delimiter row stays a paragraph",
			"| a | b |\nnot a table\n",
			"<p>| a | b |\nnot a table</p>\n",
		},
		{
			"lone pipe is not a header",
			"|\n-:\n",
			"<p>|\n-:</p>\n",
		},
		{
			"two pipes are an empty cell",
			"||\n-:\n",
			"<table>\n<thead>\n<tr>\n<th align=\"right\"></th>\n</tr>\n</thead>\n</table>\n",
		},
	}
	p := newParser()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := p.HTML(tc.in); got != tc.want {
				t.Errorf("HTML(%q)\n got: %q\nwant: %q", tc.in, got, tc.want)
			}
		})
	}
}

// GFM allows a one-cell table whose header and delimiter have no pipe.
// A line of only hyphens stays a setext heading. A lazy line inside a
// blockquote stays paragraph text; it is not pulled out into a table.
func TestPipelessDelimiterRow(t *testing.T) {
	p := newParser()
	cases := []struct{ name, in, want string }{
		{
			"colon delimiter",
			"0\n:-\n",
			"<table>\n<thead>\n<tr>\n<th align=\"left\">0</th>\n</tr>\n</thead>\n</table>\n",
		},
		{
			"header that looks like a link definition stays a cell",
			"prefix\n[x]: /u\n:-\n\n[x]\n",
			"<p>prefix</p>\n<table>\n<thead>\n<tr>\n<th align=\"left\">[x]: /u</th>\n</tr>\n</thead>\n</table>\n<p>[x]</p>\n",
		},
		{
			"delimiter splits the paragraph above the header",
			"00\n0\n-:\n",
			"<p>00</p>\n<table>\n<thead>\n<tr>\n<th align=\"right\">0</th>\n</tr>\n</thead>\n</table>\n",
		},
		{
			"form feed is cell text and delimiter padding",
			"\f\n-\f\n",
			"<table>\n<thead>\n<tr>\n<th>\f</th>\n</tr>\n</thead>\n</table>\n",
		},
		{
			"lazy delimiter stays paragraph text",
			">0\n-- \n",
			"<blockquote>\n<p>0\n--</p>\n</blockquote>\n",
		},
		{
			"indented underline is not a delimiter",
			"Foo\n    ---\n",
			"<p>Foo\n---</p>\n",
		},
		{
			"setext still wins at the top level",
			"0\n-- \n",
			"<h2>0</h2>\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := p.HTML(tc.in); got != tc.want {
				t.Errorf("HTML(%q)\n got: %q\nwant: %q", tc.in, got, tc.want)
			}
		})
	}
}

// A following non-blank line with no pipe is still a table row, padded to the
// header width. A later blank line ends the table, and the next line is a
// paragraph (official GFM 0.29 example 202, start_line 3425).
func TestTableContinuesOnPipelessRow(t *testing.T) {
	got := newParser().HTML("| abc | def |\n| --- | --- |\n| bar | baz |\nbar\n\nbar\n")
	want := "<table>\n<thead>\n<tr>\n<th>abc</th>\n<th>def</th>\n</tr>\n</thead>\n" +
		"<tbody>\n<tr>\n<td>bar</td>\n<td>baz</td>\n</tr>\n" +
		"<tr>\n<td>bar</td>\n<td></td>\n</tr>\n</tbody>\n</table>\n" +
		"<p>bar</p>\n"
	if got != want {
		t.Errorf("HTML()\n got: %q\nwant: %q", got, want)
	}
}

// A following line that starts another block ends the table, so the
// continuation still closes the leaf for the rule loop (official GFM 0.29
// example 201, start_line 3400).
func TestTableEndsWhenNextLineStartsBlock(t *testing.T) {
	got := newParser().HTML("| abc | def |\n| --- | --- |\n| bar | baz |\n> bar\n")
	want := "<table>\n<thead>\n<tr>\n<th>abc</th>\n<th>def</th>\n</tr>\n</thead>\n" +
		"<tbody>\n<tr>\n<td>bar</td>\n<td>baz</td>\n</tr>\n</tbody>\n</table>\n" +
		"<blockquote>\n<p>bar</p>\n</blockquote>\n"
	if got != want {
		t.Errorf("HTML()\n got: %q\nwant: %q", got, want)
	}
}

// An escaped pipe is a table-level escape: it becomes a literal "|" even
// inside a code span (official GFM 0.29 example 200, start_line 3374).
func TestTableUnescapesPipeInsideInlineSpans(t *testing.T) {
	got := newParser().HTML("| f\\|oo  |\n| ------ |\n| b `\\|` az |\n| b **\\|** im |\n")
	want := "<table>\n<thead>\n<tr>\n<th>f|oo</th>\n</tr>\n</thead>\n" +
		"<tbody>\n<tr>\n<td>b <code>|</code> az</td>\n</tr>\n" +
		"<tr>\n<td>b <strong>|</strong> im</td>\n</tr>\n</tbody>\n</table>\n"
	if got != want {
		t.Errorf("HTML()\n got: %q\nwant: %q", got, want)
	}
}

// Syntax without Output surfaces the structure but registers no markup: cells
// still emit their text, never nothing.
func TestSyntaxOnlyKeepsText(t *testing.T) {
	rules := parser.New()
	table.Syntax(rules)
	got := mdflow.NewWith(rules, html.NewRenderer()).HTML("| a |\n| - |\n| 1 |\n")
	if want := "a1"; got != want {
		t.Errorf("syntax-only table: got %q want %q", got, want)
	}
}

func TestIsTable(t *testing.T) {
	p := newParser()
	n := 0
	for e := range p.Events("| a |\n| - |\n| 1 |\n") {
		if table.IsTable(e) {
			n++
		}
	}
	// table+thead+row (open/close ×3) = 6, its one cell (open/close) = 2,
	// tbody+row (open/close ×2) = 4, its one cell (open/close) = 2 → 14 events
	// touch the table.
	if n != 14 {
		t.Errorf("IsTable matched %d events, want 14", n)
	}
}

// Streaming a table byte by byte must match a single-shot parse: the leaf
// accumulates across chunk boundaries.
func TestTableSurvivesStreaming(t *testing.T) {
	src := "| a | b |\n| - | -: |\n| 1 | 2 |\n| 3 | 4 |\n"
	p := newParser()
	want := p.HTML(src)
	for _, chunk := range []int{1, 3, 7, 64} {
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

// A wide header over many one-cell rows is padded to the header's width. That
// padding is bounded per table, as in cmark-gfm, so output stays linear.
func TestAutocompletedCellsAreBounded(t *testing.T) {
	const n = 3_000
	src := strings.Repeat("|a", n) + "|\n" + strings.Repeat("|-", n) + "|\n" + strings.Repeat("|x\n", n)
	out := newParser().HTML(src)
	if limit := 20*len(src) + 12*0x80000; len(out) > limit {
		t.Fatalf("output %d bytes from %d bytes of input; want <= %d", len(out), len(src), limit)
	}
	if !strings.Contains(out, "</table>\n<p>|x\n|x") {
		t.Fatal("rows past the padding budget must end the table and stay paragraph text")
	}
}

// A reference definition leading the paragraph that becomes a table header is
// registered with the document rather than swallowed into the table, and the
// line below it is still recognised as the header (cmark-gfm and goldmark agree).
func TestPromotedHeaderRegistersLeadingDefinitions(t *testing.T) {
	src := "[a]: /u\n| x | y |\n|---|---|\n| 1 | 2 |\n\n[a]\n"
	want := "<table>\n<thead>\n<tr>\n<th>x</th>\n<th>y</th>\n</tr>\n</thead>\n" +
		"<tbody>\n<tr>\n<td>1</td>\n<td>2</td>\n</tr>\n</tbody>\n</table>\n" +
		"<p><a href=\"/u\">a</a></p>\n"
	if got := newParser().HTML(src); got != want {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
	// Streaming must agree at every split point.
	for i := 0; i <= len(src); i++ {
		s := newParser().Stream()
		if got := s.Feed(src[:i]) + s.Feed(src[i:]) + s.Finish(); got != want {
			t.Fatalf("split at %d: got %q", i, got)
		}
	}
}
