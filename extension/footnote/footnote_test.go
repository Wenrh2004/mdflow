package footnote_test

import (
	"strings"
	"testing"

	"github.com/Wenrh2004/mdflow"
	"github.com/Wenrh2004/mdflow/extension/footnote"
	"github.com/Wenrh2004/mdflow/token"
)

const section = "<section data-footnotes=\"\" class=\"footnotes\"><h2 id=\"footnote-label\" class=\"sr-only\">Footnotes</h2>\n<ol>\n"
const endSection = "</ol>\n</section>\n"

func ref(id, suffix, number string) string {
	return `<sup><a href="#user-content-fn-` + id + `" id="user-content-fnref-` + id + suffix +
		`" data-footnote-ref="" aria-describedby="footnote-label">` + number + `</a></sup>`
}

func backref(id, suffix, text string) string {
	return `<a href="#user-content-fnref-` + id + suffix +
		`" data-footnote-backref="" class="data-footnote-backref" aria-label="Back to content">` + text + `</a>`
}

func item(id, content string) string {
	return `<li id="user-content-fn-` + id + "\">\n" + content + "</li>\n"
}

func TestFootnoteHTML(t *testing.T) {
	p := mdflow.New(mdflow.WithExtensions(footnote.Footnote))
	first := ref("1", "", "1")
	back := backref("1", "", "↩")
	basic := section + item("1", "<p>note "+back+"</p>\n") + endSection
	for _, tc := range []struct{ name, src, want string }{
		{"basic", "text[^1]\n\n[^1]: note\n", "<p>text" + first + "</p>\n" + basic},
		{"unused", "text\n\n[^1]: note\n", "<p>text</p>\n"},
		{"missing", "text[^1]\n", "<p>text[^1]</p>\n"},
		{"repeated", "text[^1] and [^1]\n\n[^1]: note", "<p>text" + first + " and " + ref("1", "-2", "1") + "</p>\n" +
			section + item("1", "<p>note "+back+" "+backref("1", "-2", "↩<sup>2</sup>")+"</p>\n") + endSection},
		{"first reference order", "[^1]: note\n[^2]: other\n\n[^2] [^1]", "<p>" + ref("2", "", "1") + " " + ref("1", "", "2") + "</p>\n" +
			section + item("2", "<p>other "+backref("2", "", "↩")+"</p>\n") + item("1", "<p>note "+back+"</p>\n") + endSection},
		{"definition interrupts and paragraph follows", "text[^1]\n   [^1]:note\n\nnext\n", "<p>text" + first + "</p>\n<p>next</p>\n" + basic},
		{"heading and list", "# Title[^1]\n\n- item[^1]\n\n[^1]: note\n", "<h1>Title" + first + "</h1>\n<ul>\n<li>item" + ref("1", "-2", "1") + "</li>\n</ul>\n" +
			section + item("1", "<p>note "+back+" "+backref("1", "-2", "↩<sup>2</sup>")+"</p>\n") + endSection},
		// GitHub's multiline example continues without indentation.
		{"lazy line and hard break", "text[^1]\n\n[^1]: To add line breaks within a footnote, prefix new lines with 2 spaces.  \nThis is a second line.\n",
			"<p>text" + first + "</p>\n" + section + item("1", "<p>To add line breaks within a footnote, prefix new lines with 2 spaces.<br />\nThis is a second line. "+back+"</p>\n") + endSection},
		{"hanging paragraph", "text[^1]\n\n[^1]: first\n\n    second **bold**\n\n# outside\n", "<p>text" + first + "</p>\n<h1>outside</h1>\n" +
			section + item("1", "<p>first</p>\n<p>second <strong>bold</strong> "+back+"</p>\n") + endSection},
		{"hanging fenced code", "text[^1]\n\n[^1]: first\n\n\t```go\n    line\n    ```\n# outside\n", "<p>text" + first + "</p>\n<h1>outside</h1>\n" +
			section + item("1", "<p>first</p>\n<pre><code class=\"language-go\">line\n</code></pre>\n<p>"+back+"</p>\n") + endSection},
		{"hanging nested list", "text[^1]\n\n[^1]: first\n\n    - item\n", "<p>text" + first + "</p>\n" +
			section + item("1", "<p>first</p>\n<ul>\n<li>item</li>\n</ul>\n<p>"+back+"</p>\n") + endSection},
		{"definition inside list", "text[^1]\n\n- item\n  [^1]: note\n", "<p>text" + first + "</p>\n<ul>\n<li>item</li>\n</ul>\n" + basic},
		{"block interrupts definition", "text[^1]\n\n[^1]: note\n# next\n", "<p>text" + first + "</p>\n<h1>next</h1>\n" + basic},
		{"empty definition", "[^1]\n\n[^1]:\n", "<p>" + first + "</p>\n" + section + item("1", "<p>"+back+"</p>\n") + endSection},
		{"bad labels", "[^] [^a b] [^a\nb]\n", "<p>[^] [^a b] [^a\nb]</p>\n"},
		{"image spelling", "![^1](/image.png)\n\n[^1]: note\n", "<p><img src=\"/image.png\" alt=\"^1\" /></p>\n"},
		{"indented code", "    [^1]: note\n", "<pre><code>[^1]: note\n</code></pre>\n"},
		{"case fold and duplicate", "[^Straße] [^STRASSE]\n\n[^strasse]: first\n[^Straße]: duplicate\n", "<p>" + ref("Stra%C3%9Fe", "", "1") + " " + ref("Stra%C3%9Fe", "-2", "1") + "</p>\n" +
			section + item("Stra%C3%9Fe", "<p>first "+backref("Stra%C3%9Fe", "", "↩")+" "+backref("Stra%C3%9Fe", "-2", "↩<sup>2</sup>")+"</p>\n") + endSection},
		{"id escaping", "[^a\"&é]\n\n[^a\"&é]: note\n", "<p>" + ref("a%22&amp;%C3%A9", "", "1") + "</p>\n" +
			section + item("a%22&amp;%C3%A9", "<p>note "+backref("a%22&amp;%C3%A9", "", "↩")+"</p>\n") + endSection},
		// Goldmark v1.8.6 gives each note and call its own target. Keep the
		// GitHub-style markup and mdflow's label-based IDs and backlinks.
		{"suffix collision", "A[^x] B[^x] C[^x-2]\n\n[^x]: first\n[^x-2]: second\n", "<p>A" + ref("x", "", "1") + " B" + ref("x", "-2", "1") + " C" + ref("x-2-2", "", "2") + "</p>\n" +
			section + item("x", "<p>first "+backref("x", "", "↩")+" "+backref("x", "-2", "↩<sup>2</sup>")+"</p>\n") + item("x-2-2", "<p>second "+backref("x-2-2", "", "↩")+"</p>\n") + endSection},
		{"repeat collides with earlier labels", "[^x-2] [^x-2-2] [^x] [^x]\n\n[^x-2]: first\n[^x-2-2]: second\n[^x]: third\n",
			"<p>" + ref("x-2", "", "1") + " " + ref("x-2-2", "", "2") + " " + ref("x", "", "3") + " " + ref("x", "-2-3", "3") + "</p>\n" +
				section + item("x-2", "<p>first "+backref("x-2", "", "↩")+"</p>\n") + item("x-2-2", "<p>second "+backref("x-2-2", "", "↩")+"</p>\n") +
				item("x", "<p>third "+backref("x", "", "↩")+" "+backref("x", "-2-3", "↩<sup>2</sup>")+"</p>\n") + endSection},
		{"percent collision", "[^é] [^%C3%A9]\n\n[^é]: first\n[^%C3%A9]: second\n", "<p>" + ref("%C3%A9", "", "1") + " " + ref("%C3%A9-2", "", "2") + "</p>\n" +
			section + item("%C3%A9", "<p>first "+backref("%C3%A9", "", "↩")+"</p>\n") + item("%C3%A9-2", "<p>second "+backref("%C3%A9-2", "", "↩")+"</p>\n") + endSection},
		{"link label", "[read [^n]](/page)\n\n[^n]: note\n", "<p><a href=\"/page\">read [^n]</a></p>\n"},
		{"image alt", "![alt [^n]](/img.png)\n\n[^n]: note\n", "<p><img src=\"/img.png\" alt=\"alt [^n]\" /></p>\n"},
		{"sealed nested fragment", "text[^1]\n\n[^1]: [doc] and [local]\n\n    [local]: /local\n\n[doc]: /doc\n", "<p>text" + first + "</p>\n" +
			section + item("1", `<p><a href="/doc">doc</a> and [local] `+back+"</p>\n") + endSection},
		{"frozen nested usage", "text[^1]\n\n[^1]: used [^1], unused [^2], missing [^3]\n\n[^2]: other\n", "<p>text" + first + "</p>\n" +
			section + item("1", "<p>used [^1], unused [^2], missing [^3] "+back+"</p>\n") + endSection},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := p.HTML(tc.src); got != tc.want {
				t.Errorf("HTML() = %q\n want %q", got, tc.want)
			}
		})
	}
}

func TestFootnoteStream(t *testing.T) {
	p := mdflow.New(mdflow.WithExtensions(footnote.Footnote))
	const prefix = "text[^1]\n\n"
	const definition = "[^1]: note\n"
	s := p.Stream()
	if got := s.Feed(prefix); got != "" {
		t.Fatalf("Feed committed a missing reference: %q", got)
	}
	if label, ok := s.Blocked(); !ok || label != "1" {
		t.Fatalf("Blocked() = (%q, %t), want (1, true)", label, ok)
	}
	for range 2 {
		if got := s.Provisional(); got != "<p>text[^1]</p>\n" {
			t.Fatalf("Provisional() before definition = %q", got)
		}
	}
	out := s.Feed(definition)
	for range 2 {
		if got, want := out+s.Provisional(), p.HTML(prefix+definition); got != want {
			t.Fatalf("Provisional() after definition = %q, want %q", got, want)
		}
	}
	const after = "\n# next\n"
	out += s.Feed(after)
	if !strings.Contains(out, ref("1", "", "1")) || strings.Contains(out, "<section") {
		t.Fatalf("Feed after the closed definition = %q, want resolved reference before the section", out)
	}
	if got, want := out+s.Finish(), p.HTML(prefix+definition+after); got != want {
		t.Fatalf("stream = %q, want %q", got, want)
	}
}

func TestFootnoteProvisionalInvalidatesHeldList(t *testing.T) {
	p := mdflow.New(mdflow.WithExtensions(footnote.Footnote))
	const prefix = "- one[^n]\n- two\n"
	const definition = "  [^n]: note"
	s := p.Stream()
	out := s.Feed(prefix)
	if got := out + s.Provisional(); !strings.Contains(got, "one[^n]") {
		t.Fatalf("expected literal footnote in provisional list: %q", got)
	}
	out += s.Feed(definition)
	for range 2 {
		if got, want := out+s.Provisional(), p.HTML(prefix+definition); got != want {
			t.Fatalf("provisional list = %q, want %q", got, want)
		}
	}
	if got, want := out+s.Finish(), p.HTML(prefix+definition); got != want {
		t.Fatalf("stream = %q, want %q", got, want)
	}
}

func TestFootnoteProvisionalClonesUsage(t *testing.T) {
	p := mdflow.New(mdflow.WithExtensions(footnote.Footnote))
	const prefix = "[^a]: first\n\n[^a]\n\n[^a] and [^b] and [^a]\n\n"
	const definition = "[^b]: second"
	s := p.Stream()
	out := s.Feed(prefix)
	if !strings.Contains(out, ref("a", "", "1")) {
		t.Fatalf("expected an earlier footnote to commit before the snapshot: %q", out)
	}
	if label, ok := s.Blocked(); !ok || label != "b" {
		t.Fatalf("Blocked() = (%q, %t), want (b, true)", label, ok)
	}
	for range 2 {
		if got, want := out+s.Provisional(), p.HTML(prefix); got != want {
			t.Fatalf("provisional = %q, want %q", got, want)
		}
	}
	out += s.Feed(definition)
	if got, want := out+s.Provisional(), p.HTML(prefix+definition); got != want {
		t.Fatalf("provisional definition = %q, want %q", got, want)
	}
	const finalChunk = " note\n"
	out += s.Feed(finalChunk)
	if got, want := out+s.Finish(), p.HTML(prefix+definition+finalChunk); got != want {
		t.Fatalf("stream = %q, want %q", got, want)
	}
}

func TestFootnoteStreamSealLocal(t *testing.T) {
	p := mdflow.New(mdflow.WithExtensions(footnote.Footnote))
	s := p.Stream(mdflow.SealUndefinedReferencesAfter(1))
	if got, want := s.Feed("[^n] [^m]\n\nnext\n\n"), "<p>[^n] [^m]</p>\n<p>next</p>\n"; got != want {
		t.Fatalf("Feed() = %q, want %q", got, want)
	}
	const rest = "[^n]: note\n\n[^n]\n"
	if got, want := s.Feed(rest)+s.Finish(), p.HTML(rest); got != want {
		t.Fatalf("later footnote = %q, want %q", got, want)
	}
}

func TestFootnoteRoundTripsEvents(t *testing.T) {
	const src = "text[^1]\n\n[^1]: **note**\n"
	p := mdflow.New(mdflow.WithExtensions(footnote.Footnote))
	piped := p.Map(func(e mdflow.Event) mdflow.Event { return e })
	if got, want := piped.HTML(src), p.HTML(src); got != want {
		t.Fatalf("HTML through middleware = %q, want %q", got, want)
	}
	for event := range p.Events(src) {
		if event.Node == token.Custom && event.Text == "1" {
			if !event.IsAtomic() {
				t.Fatal("footnote reference should be atomic")
			}
			return
		}
	}
	t.Fatal("footnote reference absent from events")
}

func TestHeadingFragmentsAvoidFootnoteIDs(t *testing.T) {
	const src = "# Footnote Label\n# User Content Fn 1\n# User Content Fnref 1\n# User Content Fnref 1 2\n# Heading Footnote Label\n\nHi[^1] and [^1]\n\n[^1]: note\n"
	base := mdflow.New(mdflow.WithHeadingIDs())
	p := base.WithExtensions(footnote.Footnote).With(mdflow.WithHTML5())
	heads := p.Headings(src)
	if len(heads) != 5 {
		t.Fatalf("headings: %v", heads)
	}
	if got := base.Headings(src)[0].ID; got != "footnote-label" {
		t.Fatalf("extension affected original parser: %s", got)
	}
	got, toc := p.HTML(src), mdflow.TOC(heads)
	for _, id := range []string{"footnote-label", "user-content-fn-1", "user-content-fnref-1", "user-content-fnref-1-2"} {
		if strings.Count(got, `id="`+id+`"`) != 1 {
			t.Errorf("expected one %q in %s", id, got)
		}
	}
	for i, id := range []string{"heading-footnote-label", "heading-user-content-fn-1", "heading-user-content-fnref-1", "heading-user-content-fnref-1-2", "heading-footnote-label-1"} {
		if heads[i].ID != id || !strings.Contains(toc, `href="#`+id+`"`) || !strings.Contains(got, `<h1 id="`+id+`"`) {
			t.Errorf("heading %d: want %q in %v, %s and %s", i, id, heads, toc, got)
		}
	}
	s, ps := p.Stream(), p.PatchStream()
	var buf strings.Builder
	var ops []mdflow.Patch
	for i := range len(src) {
		part := src[i : i+1]
		buf.WriteString(s.Feed(part))
		ops = append(ops, ps.Feed(part)...)
		if mdflow.ApplyPatches(append(ops, ps.Provisional()...)) != buf.String()+s.Provisional() {
			t.Fatalf("preview differs after %q", src[:i+1])
		}
	}
	buf.WriteString(s.Finish())
	if buf.String() != got || mdflow.ApplyPatches(append(ops, ps.Finish()...)) != got {
		t.Fatalf("inconsistent render for %s", src)
	}
}
