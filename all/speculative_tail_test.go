package all

import (
	"strings"
	"testing"

	"github.com/Wenrh2004/mdflow"
	"github.com/Wenrh2004/mdflow/all/internal/chunkstream"
)

const tableHTML = "<table>\n<thead>\n<tr>\n<th>a</th>\n<th>b</th>\n</tr>\n</thead>\n</table>\n"

func TestProvisionalSpeculativeExtensions(t *testing.T) {
	// Derive a parser to exercise cloning the table's provisional hook.
	p := New().With(mdflow.WithSafeLinks())
	for _, tc := range []struct {
		name, src string
		want      map[string]string
	}{
		{"strikethrough", "Hello ~~bold~~", map[string]string{
			"Hello ~~": "<p>Hello ~~</p>\n", "Hello ~~bo": "<p>Hello <del>bo</del></p>\n",
		}},
		{"leftover tilde is not a second del", "~~bold~", map[string]string{
			"~~bold~": "<p>~<del>bold</del></p>\n",
		}},
		{"highlight", "Hello ==bold==", map[string]string{
			"Hello ==": "<p>Hello ==</p>\n", "Hello ==bo": "<p>Hello <mark>bo</mark></p>\n",
		}},
		{"multiline highlight stays literal", "Hello ==one\ntwo==", map[string]string{
			"Hello ==one\ntwo": "<p>Hello ==one\ntwo</p>\n",
		}},
		{"subscript and superscript stay literal", "Hello ~sub\nx ^sup", map[string]string{
			"Hello ~su": "<p>Hello ~su</p>\n", "Hello ~sub\nx ^su": "<p>Hello ~sub\nx ^su</p>\n",
		}},
		{"spoiler stays literal", "Hello\n||spoiler", map[string]string{
			"Hello\n||spo": "<p>Hello\n||spo</p>\n",
		}},
		{"inline dollar", "Formula $E=mc^2$", map[string]string{
			"Formula $": "<p>Formula $</p>\n", "Formula $E=mc": "<p>Formula <code class=\"language-math\">E=mc</code></p>\n",
		}},
		{"currency", "cost $5 and $10", map[string]string{
			"cost $5": "<p>cost $5</p>\n", "cost $5 and $10": "<p>cost $5 and $10</p>\n",
		}},
		{"currency with non-ASCII digits", "cost $٥٠", map[string]string{
			"cost $٥": "<p>cost $٥</p>\n", "cost $٥٠": "<p>cost $٥٠</p>\n",
		}},
		{"math after currency", "cost $5 and $x$", map[string]string{
			"cost $5 and $x": "<p>cost $5 and <code class=\"language-math\">x</code></p>\n",
		}},
		{"real math starts with digit", "$5x$", map[string]string{
			"$5x": "<p>$5x</p>\n", "$5x$": "<p><code class=\"language-math\">5x</code></p>\n",
		}},
		{"escaped and invalid dollar openers", `\$x and $ y`, map[string]string{
			`\$x`: "<p>$x</p>\n", `\$x and $ y`: "<p>$x and $ y</p>\n",
		}},
		{"display dollar", "Formula $$a\nb$$", map[string]string{
			"Formula $$": "<p>Formula $$</p>\n", "Formula $$a\nb": "<p>Formula <code class=\"language-math\">a\nb</code></p>\n",
		}},
		{"parentheses", `\(abc\)`, map[string]string{
			`\(`: "<p>(</p>\n", `\(a`: "<p><code class=\"language-math\">a</code></p>\n",
		}},
		{"brackets", "\\[a\nb\\]", map[string]string{
			`\[`: "<p>[</p>\n", `\[a`: "<p><code class=\"language-math\">a</code></p>\n",
			"\\[a\nb": "<p><code class=\"language-math\">a\nb</code></p>\n",
		}},
		{"blank line ends display math", "\\[a\nb\n\nafter", map[string]string{
			"\\[a\nb\n\na": "<p>[a\nb</p>\n<p>a</p>\n",
		}},
		{"fenced math", "$$\n*x\n$$", map[string]string{
			"$$\n*x": "<pre><code class=\"language-math\">*x\n</code></pre>\n",
		}},
		{"table", "| a | b |\n|---|---|\n", map[string]string{
			"| a | b |": "", "| a | b |\n": "", "| a | b |\n|---|---|\n": tableHTML,
		}},
		{"pipe prose", "this | that\ncontinues here", map[string]string{
			"this | that": "", "this | that\n": "", "this | that\nc": "<p>this | that\nc</p>\n",
		}},
		{"definitions before table candidate", "[ref]\n\n[ref]: /url\na | b\n", map[string]string{
			"[ref]\n\n[ref]: /url\na | b\n": "<p><a href=\"/url\">ref</a></p>\n",
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := p.Stream(mdflow.SpeculativeTail())
			defer s.Finish()
			var committed strings.Builder
			for end := 1; end <= len(tc.src); end++ {
				committed.WriteString(s.Feed(tc.src[end-1 : end]))
				prov := s.Provisional()
				if again := s.Provisional(); again != prov {
					t.Fatalf("prefix %q: repeated Provisional = %q, first %q", tc.src[:end], again, prov)
				}
				if want, ok := tc.want[tc.src[:end]]; ok && committed.String()+prov != want {
					t.Errorf("prefix %q: got %q, want %q", tc.src[:end], committed.String()+prov, want)
				}
			}
		})
	}
}

func TestProvisionalSpeculativeInlineMathStopsAtLineEnd(t *testing.T) {
	p := New()
	for _, opener := range []string{"$", `\(`} {
		s := p.Stream(mdflow.SpeculativeTail())
		s.Feed("Formula " + opener + "a\nb")
		if got, want := s.Provisional(), "<p>Formula <code class=\"language-math\">a</code>\nb</p>\n"; got != want {
			t.Errorf("opener %q: got %q, want %q", opener, got, want)
		}
		s.Finish()
	}
}

func TestProvisionalSpeculativeHeldListCache(t *testing.T) {
	p := New()
	steps := []struct{ chunk, view string }{
		{"[ref]\n\n", "[ref]\n\n"},
		{"- first [ref]\n", "[ref]\n\n- first [ref]\n"},
		{"- **bo", "[ref]\n\n- first [ref]\n- **bo**"},
		{"ld\n", "[ref]\n\n- first [ref]\n- **bold**\n"},
		{"- a | b\n", "[ref]\n\n- first [ref]\n- **bold**\n-\n"},
		{"  --- | ---\n", "[ref]\n\n- first [ref]\n- **bold**\n- a | b\n  --- | ---\n"},
		{"\n[ref]: /url\n", "[ref]\n\n- first [ref]\n- **bold**\n- a | b\n  --- | ---\n\n[ref]: /url\n"},
	}
	s := p.Stream(mdflow.SpeculativeTail())
	defer s.Finish()
	var committed, fed strings.Builder
	for _, step := range steps {
		fed.WriteString(step.chunk)
		committed.WriteString(s.Feed(step.chunk))
		for range 2 {
			if got, want := committed.String()+s.Provisional(), p.HTML(step.view); got != want {
				t.Fatalf("after %q: got %q, want %q", step.chunk, got, want)
			}
		}
	}
	committed.WriteString(s.Finish())
	if got, want := committed.String(), p.HTML(fed.String()); got != want {
		t.Fatalf("committed: got %q, want %q", got, want)
	}
}

var speculativeSeeds = []string{
	"before\n\nHello **bold** and _em_ with **unclosed",
	"Hello `code` and ``unclosed\nwith spaces",
	"$x$ and \\(y\\) and $$unfinished\ndisplay",
	"\\[unclosed\nmath\n\n$$\nfenced\n$$\n",
	"cost $5 and $10",
	"[link](https://example.com) and ![alt](</partial",
	"| a | b |\n|---|---|\n| row | **bold** |\n\nthis | that",
	"- [x] ~~strike~~ ==mark and **em**\n- ^sup^ ~sub~ ||spoiler|| [[wiki]] #tag\n",
	"- [ref]\n- **unclosed\n\n[ref]: /url\n",
	"[ref]\r\n\r\n- **unclosed\r[ref]: /url\r\n",
}

func TestSpeculativeTailCommittedBytes(t *testing.T) {
	p := New()
	for _, src := range speculativeSeeds {
		for _, chunk := range []int{1, 3, 7, len(src)} {
			checkSpeculativeCommitted(t, p, src, chunk)
		}
	}
}

func FuzzSpeculativeTailCommittedBytes(f *testing.F) {
	for _, src := range speculativeSeeds {
		f.Add(src, 3)
	}
	p := New()
	f.Fuzz(func(t *testing.T, src string, chunk int) {
		checkSpeculativeCommitted(t, p, src, max(1, chunk))
	})
}

func checkSpeculativeCommitted(t *testing.T, p *mdflow.Parser, src string, chunk int) {
	t.Helper()
	strict := chunkstream.Stream(p, src, chunk)
	speculative := chunkstream.Stream(p, src, chunk, mdflow.SpeculativeTail())
	batch := p.HTML(src)
	if speculative != strict || strict != batch {
		t.Fatalf("src %q, chunk %d\nspeculative: %q\n     strict: %q\n      batch: %q", src, chunk, speculative, strict, batch)
	}
}
