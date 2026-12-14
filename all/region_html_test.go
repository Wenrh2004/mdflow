package all_test

import (
	"testing"

	"github.com/Wenrh2004/mdflow"
	"github.com/Wenrh2004/mdflow/all"
)

func TestBundledRegionHTMLMatchesEvents(t *testing.T) {
	p := all.New()
	cases := []string{
		"## Chapter 3\n\nPlain prose with no inline markup whatsoever, the sort of paragraph that makes up the bulk of documentation.\n",
		"## Section\n\nPlain before.\n\n- first item\n- second item\n\n> A quoted line.\n\nPlain after the quote.\n",
		"a | b\n---|---\n1 | 2\n\nAfter the table.\n",
		"$$\nx\n$$\n\nAfter the math.\n",
		"![[file]]\n\nAfter the embed.\n",
		"> [!NOTE]\n> Look here.\n\nAfter the alert.\n",
		"Text with a footnote.[^1]\n\n[^1]: The note.\n\nAfter.\n",
		"See [foo].\n\nPlain between.\n\n[foo]: /url\n\nAfter.\n",
		"<div>\n\ninside\n\n</div>\n\nAfter html.\n",
		"~~strike~~ and ==mark== then plain.\n\nPlain after.\n",
	}
	for _, src := range cases {
		want := p.Map(func(e mdflow.Event) mdflow.Event { return e }).HTML(src)
		got := p.HTML(src)
		if got != want {
			t.Fatalf("direct HTML differs from the event pipeline\n src: %q\n got: %q\nwant: %q", src, got, want)
		}
	}
}
