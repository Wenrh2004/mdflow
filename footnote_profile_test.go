package mdflow_test

import (
	"testing"

	"github.com/Wenrh2004/mdflow"
)

func TestFootnoteSpellingInCore(t *testing.T) {
	p := mdflow.New()
	for _, tc := range []struct{ src, want string }{
		{"Here is a simple footnote[^1].\n\n[^1]: note\n", "<p>Here is a simple footnote<a href=\"note\">^1</a>.</p>\n"},
		{"Here is a simple footnote[^1].\n\n[^1]: My reference.\n", "<p>Here is a simple footnote[^1].</p>\n<p>[^1]: My reference.</p>\n"},
	} {
		if got := p.HTML(tc.src); got != tc.want {
			t.Errorf("default HTML for %q = %q, want %q", tc.src, got, tc.want)
		}
	}
}
