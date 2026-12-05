package gfm_test

import (
	"slices"
	"testing"

	"github.com/Wenrh2004/mdflow"
	"github.com/Wenrh2004/mdflow/extension/gfm"
	"github.com/Wenrh2004/mdflow/token"
)

func TestGFMIncludesTaskLists(t *testing.T) {
	p := mdflow.New(mdflow.WithExtensions(gfm.GFM))
	if got, want := p.HTML("- [ ] todo\n- [X] done\n"),
		"<ul>\n<li><input type=\"checkbox\" disabled /> todo</li>\n"+
			"<li><input type=\"checkbox\" checked disabled /> done</li>\n</ul>\n"; got != want {
		t.Fatalf("GFM task-list output:\n got: %q\nwant: %q", got, want)
	}
}

func TestGFMKeepsCommonMarkLazyContinuation(t *testing.T) {
	p := mdflow.New(mdflow.WithExtensions(gfm.GFM))
	tests := []string{
		"> paragraph\nordinary continuation\n",
		"> a\n--- | ---\n",
		"> a | b\n--- | ---\n",
	}
	for _, src := range tests {
		want := "<blockquote>\n<p>" + src[2:len(src)-1] + "</p>\n</blockquote>\n"
		if got := p.HTML(src); got != want {
			t.Errorf("GFM lazy continuation for %q:\n got: %q\nwant: %q", src, got, want)
		}
	}
}

func TestGFMEmphasisPreservesInterveningEmphasis(t *testing.T) {
	p := mdflow.New(mdflow.WithExtensions(gfm.GFM))
	const src = "**outer *italic __inner__* tail**"
	const want = "<p><strong>outer <em>italic <strong>inner</strong></em> tail</strong></p>\n"
	if got := p.HTML(src); got != want {
		t.Errorf("HTML(%q) = %q, want %q", src, got, want)
	}
}

func TestGFMEmphasisPositions(t *testing.T) {
	p := mdflow.New(mdflow.WithExtensions(gfm.GFM))
	const src = "****foo****"
	var ranges []mdflow.Range
	for e := range p.EventsWithPositions(src) {
		if e.Node == token.Strong || e.Node == token.Text {
			ranges = append(ranges, e.Source)
		}
	}
	want := []mdflow.Range{{Start: 0, End: 2}, {Start: 4, End: 7}, {Start: 9, End: 11}}
	if !slices.Equal(ranges, want) {
		t.Errorf("got inline ranges %+v, want %+v", ranges, want)
	}
}

func TestGFMNestedStrongTextRanges(t *testing.T) {
	p := mdflow.New(mdflow.WithExtensions(gfm.GFM))
	for _, tc := range []struct {
		src    string
		ranges []mdflow.Range
	}{
		{"__foo __bar__ baz__", []mdflow.Range{{Start: 2, End: 6}, {Start: 8, End: 11}, {Start: 13, End: 17}}},
		{"~~__foo __bar__ baz__~~", []mdflow.Range{{Start: 4, End: 8}, {Start: 10, End: 13}, {Start: 15, End: 19}}},
	} {
		t.Run(tc.src, func(t *testing.T) {
			want := []string{"foo ", "bar", " baz"}
			var text []string
			for e := range p.Events(tc.src) {
				if e.Node == token.Text {
					text = append(text, e.Text)
				}
			}
			if !slices.Equal(text, want) {
				t.Errorf("Events text = %q, want %q", text, want)
			}

			var positionedText []string
			var ranges []mdflow.Range
			for e := range p.EventsWithPositions(tc.src) {
				if e.Node == token.Text {
					positionedText = append(positionedText, e.Text)
					ranges = append(ranges, e.Source)
				}
			}
			if !slices.Equal(positionedText, want) || !slices.Equal(ranges, tc.ranges) {
				t.Errorf("EventsWithPositions text = %q at %+v, want %q at %+v", positionedText, ranges, want, tc.ranges)
			}
		})
	}
}

func TestGFMEmphasisPunctuation(t *testing.T) {
	p := mdflow.New(mdflow.WithExtensions(gfm.GFM))
	for _, tc := range []struct{ src, want string }{
		{"*$*alpha.", "<p>*$*alpha.</p>\n"},
		{"*£*bravo.", "<p><em>£</em>bravo.</p>\n"},
		{"*€*charlie.", "<p><em>€</em>charlie.</p>\n"},
	} {
		if got := p.HTML(tc.src); got != tc.want {
			t.Errorf("HTML(%q) = %q, want %q", tc.src, got, tc.want)
		}
	}
}

func TestGFMEmphasisProvisional(t *testing.T) {
	p := mdflow.New(mdflow.WithExtensions(gfm.GFM))
	s := p.Stream(mdflow.SpeculativeTail())
	defer s.Finish()
	s.Feed("****foo")
	const want = "<p><strong>foo</strong></p>\n"
	if got := s.Provisional(); got != want {
		t.Errorf("provisional HTML = %q, want %q", got, want)
	}
}

func TestGFMIncludesAutolinkLiterals(t *testing.T) {
	p := mdflow.New(mdflow.WithExtensions(gfm.GFM))
	cases := []struct {
		in, want string
	}{
		{"www.commonmark.org\n", `<p><a href="http://www.commonmark.org">www.commonmark.org</a></p>` + "\n"},
		{"http://example.com\n", `<p><a href="http://example.com">http://example.com</a></p>` + "\n"},
		{"foo@bar.example.com\n", `<p><a href="mailto:foo@bar.example.com">foo@bar.example.com</a></p>` + "\n"},
		{"[contact me at foo@bar.baz](https://example.com)\n", `<p><a href="https://example.com">contact me at foo@bar.baz</a></p>` + "\n"},
		{"[foo@bar.baz][x]\n", "<p>[foo@bar.baz][x]</p>\n"},
	}
	for _, tc := range cases {
		if got := p.HTML(tc.in); got != tc.want {
			t.Errorf("GFM autolink HTML(%q)\n got: %q\nwant: %q", tc.in, got, tc.want)
		}
	}
}
