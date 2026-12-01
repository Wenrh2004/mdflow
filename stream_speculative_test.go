package mdflow_test

import (
	"strings"
	"testing"

	"github.com/Wenrh2004/mdflow"
)

func TestProvisionalSpeculativeInlines(t *testing.T) {
	p := mdflow.New(mdflow.WithSafeLinks())
	for _, tc := range []struct {
		name, src string
		want      map[string]string
	}{
		{"strong", "Hello **bold**", map[string]string{
			"Hello **": "Hello **", "Hello **bo": "Hello <strong>bo</strong>",
		}},
		{"asterisk", "Hello *bold*", map[string]string{
			"Hello *": "Hello *", "Hello *bo": "Hello <em>bo</em>",
		}},
		{"underscore", "Hello _bold_", map[string]string{
			"Hello _": "Hello _", "Hello _bo": "Hello <em>bo</em>",
		}},
		{"triple", "Hello ***bold***", map[string]string{
			"Hello ***bo": "Hello <em><strong>bo</strong></em>",
		}},
		{"mixed", "Hello **_bold_**", map[string]string{
			"Hello **_bo": "Hello <strong><em>bo</em></strong>",
		}},
		{"leftover run", "Hello ***bo**ld*", map[string]string{
			"Hello ***bo**l": "Hello <em><strong>bo</strong>l</em>",
		}},
		{"rule of three", "Hello a*b**c***", map[string]string{
			"Hello a*b**c": "Hello a<em>b<strong>c</strong></em>",
		}},
		{"rule of three on a partially consumed opener", "a****b*c*d**", map[string]string{
			"a****b*c*d": "a**<em><em>b</em>c</em>d",
		}},
		{"code span", "Hello `code`", map[string]string{
			"Hello `": "Hello `", "Hello `cod": "Hello <code>cod</code>",
		}},
		{"code whitespace", "Hello `` code\nspan ``", map[string]string{
			"Hello `` code\nspan ": "Hello <code>code span</code>",
		}},
		{"link", "[link](https://example.com)", map[string]string{
			"[li": "[li", "[link]": "[link]", "[link](": `<a href="">link</a>`,
			"[link](https://ex": `<a href="https://ex">link</a>`,
		}},
		{"collapsed reference", "[link][]", map[string]string{"[link][]": "[link][]"}},
		{"double quoted title", `[link](/url "title")`, map[string]string{
			`[link](/url "ti`:     `<a href="/url">link</a>`,
			`[link](/url "title"`: `<a href="/url" title="title">link</a>`,
		}},
		{"single quoted title", `[link](/url 'title')`, map[string]string{
			`[link](/url 'ti`: `<a href="/url">link</a>`,
		}},
		{"parenthesised title", `[link](/url (title))`, map[string]string{
			`[link](/url (ti`: `<a href="/url">link</a>`,
		}},
		{"angle destination", `[link](</x?a=1&amp;b=2 c>)`, map[string]string{
			`[link](</x?a=1&amp;b=2 c`: `<a href="/x?a=1&amp;b=2%20c">link</a>`,
		}},
		{"nested destination", `[link](/a(bc))`, map[string]string{
			`[link](/a(b`: `<a href="/a(b">link</a>`,
		}},
		{"image", `![alt](/image.png 'caption')`, map[string]string{
			`![alt](/ima`:            `<img src="/ima" alt="alt" />`,
			`![alt](/image.png 'cap`: `<img src="/image.png" alt="alt" />`,
		}},
		{"safe link", `[link](java&#115;cript:alert(1))`, map[string]string{
			`[link](java&#115;cript:alert(1`: `<a href="">link</a>`,
		}},
		{"pipe without table syntax", "this | that\n", map[string]string{"this | that\n": "this | that"}},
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
				if body, ok := tc.want[tc.src[:end]]; ok {
					if got, want := committed.String()+prov, "<p>"+body+"</p>\n"; got != want {
						t.Errorf("prefix %q: got %q, want %q", tc.src[:end], got, want)
					}
				}
			}
			if got, want := committed.String()+s.Provisional(), p.HTML(tc.src); got != want {
				t.Errorf("complete prefix: got %q, want %q", got, want)
			}
			committed.WriteString(s.Finish())
			if got, want := committed.String(), p.HTML(tc.src); got != want {
				t.Errorf("committed: got %q, want %q", got, want)
			}
		})
	}
}

func TestProvisionalSpeculativeWriter(t *testing.T) {
	const src = "Hello **bo"
	p := mdflow.New()
	strict := p.Stream()
	strict.Feed(src)
	if got, want := strict.Provisional(), "<p>Hello **bo</p>\n"; got != want {
		t.Errorf("default Provisional = %q, want %q", got, want)
	}
	strict.Finish()

	var out strings.Builder
	w := p.NewWriter(&out, mdflow.SpeculativeTail())
	if _, err := w.WriteString(src); err != nil {
		t.Fatal(err)
	}
	if got, want := w.Provisional(), "<p>Hello <strong>bo</strong></p>\n"; got != want {
		t.Errorf("Writer.Provisional = %q, want %q", got, want)
	}
	if out.Len() != 0 {
		t.Errorf("Writer rendered provisional output to the underlying writer: %q", out.String())
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if got, want := out.String(), p.HTML(src); got != want {
		t.Errorf("Writer committed %q, want %q", got, want)
	}
}
