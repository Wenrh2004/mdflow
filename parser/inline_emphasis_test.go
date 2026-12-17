package parser

import (
	"reflect"
	"strings"
	"testing"
	"unicode"

	"github.com/Wenrh2004/mdflow/token"
)

var opaqueEmphasisTag = token.NewAtomicTag("parser_test_opaque_emphasis")

type opaqueEmphasisRule struct{}

func (opaqueEmphasisRule) Name() string     { return "opaque_emphasis_test" }
func (opaqueEmphasisRule) Triggers() []byte { return []byte{'~'} }
func (opaqueEmphasisRule) Match(s *InlineState) bool {
	s.Emit(token.Inline{Node: token.Custom, Tag: opaqueEmphasisTag, Text: "opaque"})
	s.Advance(1)
	return true
}

func TestEmphasisWrapsOpaqueExtensionToken(t *testing.T) {
	rules := New()
	rules.AddInlineRule(opaqueEmphasisRule{})
	got := rules.Inline().Parse("*~*")
	want := []token.Inline{
		{Node: token.Emph},
		{Node: token.Custom, Tag: opaqueEmphasisTag, Text: "opaque"},
		{Node: token.Emph, Close: true},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Parse(*~*) = %#v, want %#v", got, want)
	}
}

func TestCommonMarkUnicodeWhitespaceClass(t *testing.T) {
	for _, r := range []rune{'\t', '\n', '\f', '\r', ' ', '\u00a0'} {
		if !isUnicodeWhitespace(r) {
			t.Errorf("%U must be CommonMark Unicode whitespace", r)
		}
	}
	for _, r := range []rune{'\v', '\u0085', '\u2028', '\u2029'} {
		if isUnicodeWhitespace(r) {
			t.Errorf("%U is not in CommonMark's Unicode whitespace class", r)
		}
	}
}

func TestEmphasisDelimiterWorkScalesLinearly(t *testing.T) {
	makeInput := func(n int) string {
		// Alternating potentially bidirectional runs force the matcher through
		// every rule-of-three/openers-bottom bucket while leaving many runs
		// unmatched. This is the shape that turns a naive backward scan into
		// quadratic work.
		return strings.Repeat("a**b*c_", n) + " " + strings.Repeat("_d*e**f", n)
	}

	rules := New().inline
	var base int
	for _, scale := range []int{1, 2, 4} {
		src := makeInput(256 * scale)
		_, work := rules.parse(src)
		t.Logf("emphasis scale=%d bytes=%d work=%d", scale, len(src), work)
		if work <= 0 {
			t.Fatalf("scale %d: emphasis pass reported no work", scale)
		}
		if work > 16*len(src) {
			t.Fatalf("scale %d: %d work units for %d bytes is not linear", scale, work, len(src))
		}
		if scale == 1 {
			base = work
			continue
		}
		// A fixed-size separator accounts for the small additive term. Doubling
		// or quadrupling the delimiter corpus may not multiply work by more than
		// the same factor plus that constant.
		if work > base*scale+64 {
			t.Fatalf("scale %d: work grew from %d to %d", scale, base, work)
		}
	}
}

func TestNestedBracketWorkScalesLinearly(t *testing.T) {
	rules := New().inline
	var base int
	for _, scale := range []int{1, 2, 4} {
		src := strings.Repeat("[", 512*scale) + strings.Repeat("]", 512*scale)
		_, work := rules.parse(src)
		t.Logf("brackets scale=%d bytes=%d work=%d", scale, len(src), work)
		if work <= 0 {
			t.Fatalf("scale %d: inline pass reported no bracket work", scale)
		}
		if work > 8*len(src) {
			t.Fatalf("scale %d: %d work units for %d bytes is not linear", scale, work, len(src))
		}
		if scale == 1 {
			base = work
			continue
		}
		if work > base*scale+32 {
			t.Fatalf("scale %d: work grew from %d to %d", scale, base, work)
		}
	}
}

func TestNestedImageBracketWorkScalesLinearly(t *testing.T) {
	inputs := map[string]func(int) string{
		"nested openers": func(n int) string {
			return strings.Repeat("![", n) + strings.Repeat("]", n)
		},
		"failed tails": func(n int) string {
			return strings.Repeat("![](", n)
		},
	}

	for name, makeInput := range inputs {
		t.Run(name, func(t *testing.T) {
			rules := New().inline
			var base int
			for _, scale := range []int{1, 2, 4} {
				src := makeInput(512 * scale)
				_, work := rules.parse(src)
				t.Logf("image brackets scale=%d bytes=%d work=%d", scale, len(src), work)
				if work <= 0 {
					t.Fatalf("scale %d: inline pass reported no image-bracket work", scale)
				}
				if work > 8*len(src) {
					t.Fatalf("scale %d: %d work units for %d bytes is not linear", scale, work, len(src))
				}
				if scale == 1 {
					base = work
					continue
				}
				if work > base*scale+32 {
					t.Fatalf("scale %d: work grew from %d to %d", scale, base, work)
				}
			}
		})
	}
}

func TestASCIIEmphasisClassTable(t *testing.T) {
	if len(asciiBytes) != 256 {
		t.Fatalf("len(asciiBytes) = %d, want 256", len(asciiBytes))
	}
	for i := range 256 {
		b := byte(i)
		if asciiBytes[i] != b {
			t.Fatalf("asciiBytes[%d] = %d, want %d", i, asciiBytes[i], b)
		}
		if i < 128 {
			r := rune(b)
			wantPunct := unicode.IsPunct(r) || unicode.IsSymbol(r)
			if got := isASCIIPunct(b); got != wantPunct {
				t.Errorf("isASCIIPunct(%#x) = %v, want %v", b, got, wantPunct)
			}
			wantSpace := isUnicodeWhitespace(r)
			if got := asciiCharClass[b]&asciiSpaceBit != 0; got != wantSpace {
				t.Errorf("asciiSpace(%#x) = %v, want %v", b, got, wantSpace)
			}
		} else if asciiCharClass[b] != 0 {
			t.Errorf("asciiCharClass[%#x] = %d, want 0", b, asciiCharClass[b])
		}
	}
}

var ffDelimiterTag = token.NewTag("parser_test_ff_delimiter")

type ffDelimiterRule struct{}

func (ffDelimiterRule) Name() string     { return "ff_delimiter_test" }
func (ffDelimiterRule) Triggers() []byte { return []byte{0xff} }
func (ffDelimiterRule) Match(s *InlineState) bool {
	n := runLength(s.Src(), s.Pos(), 0xff)
	s.MarkDelimiter(n, ffDelimiterTag, false)
	return true
}

func TestDelimiterTextRuns(t *testing.T) {
	for _, ch := range []byte{0x00, '*', '_', '~', '!', 0x80, 0xfe, 0xff} {
		for n := 1; n <= 10; n++ {
			want := strings.Repeat(string([]byte{ch}), n)
			if got := delimiterText(ch, n); got != want {
				t.Errorf("delimiterText(%#x, %d) = %x, want %x", ch, n, got, want)
			}
		}
	}
	allocs := testing.AllocsPerRun(25, func() {
		if delimiterText('*', 1) != "*" || delimiterText('*', 8) != "********" ||
			delimiterText('_', 4) != "____" || delimiterText('~', 2) != "~~" ||
			delimiterText(0xff, 1) != "\xff" {
			t.Fatal("unexpected delimiterText mismatch")
		}
	})
	if allocs != 0 {
		t.Fatalf("short delimiterText allocated %.0f times, want 0", allocs)
	}

	rules := New()
	rules.AddInlineRule(ffDelimiterRule{})
	for _, src := range []string{"\xffa", "\xff\xffa"} {
		got := rules.Inline().Parse(src)
		want := []token.Inline{{Node: token.Text, Text: src}}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("Parse(%x) = %#v, want %#v", src, got, want)
		}
	}
}

func TestGFMNestedStrongWithStrongOpensCounter(t *testing.T) {
	rules := New()
	rules.SetEmphasisPolicy(EmphasisPolicyGFM029)
	inline := rules.Inline()

	gotSingle := inline.Parse("**a**")
	wantSingle := []token.Inline{
		{Node: token.Strong},
		{Node: token.Text, Text: "a"},
		{Node: token.Strong, Close: true},
	}
	if !reflect.DeepEqual(gotSingle, wantSingle) {
		t.Fatalf("Parse(**a**) = %#v, want %#v", gotSingle, wantSingle)
	}

	gotNested := inline.Parse("****a****")
	wantNested := []token.Inline{
		{Node: token.Strong},
		{Node: token.Text, Text: "a"},
		{Node: token.Strong, Close: true},
	}
	if !reflect.DeepEqual(gotNested, wantNested) {
		t.Fatalf("Parse(****a****) = %#v, want %#v", gotNested, wantNested)
	}
}

func TestUnescapeSourceFastPaths(t *testing.T) {
	cases := []struct {
		in, want string
	}{
		{"", ""},
		{"plain", "plain"},
		{"https://example.com/a/b/c", "https://example.com/a/b/c"},
		{`a\*b`, "a*b"},
		{"https://example.com/a&amp;b", "https://example.com/a&b"},
		{`https://example.com/a\*b`, "https://example.com/a*b"},
	}
	for _, tc := range cases {
		if got := unescapeSource(tc.in); got != tc.want {
			t.Errorf("unescapeSource(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
