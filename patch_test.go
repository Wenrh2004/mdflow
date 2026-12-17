package mdflow_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/Wenrh2004/mdflow"
	"github.com/Wenrh2004/mdflow/internal/rawhtml"
)

func ExampleParser_PatchStream() {
	s := mdflow.New().PatchStream()
	var durable []mdflow.Patch
	for _, chunk := range []string{"A title", "\n---\n"} {
		durable = append(durable, s.Feed(chunk)...)
		view := append(slices.Clone(durable), s.Provisional()...)
		fmt.Print(mdflow.ApplyPatches(view))
	}
	durable = append(durable, s.Finish()...)
	fmt.Print(mdflow.ApplyPatches(durable))
	// Output:
	// <p>A title</p>
	// <h2>A title</h2>
	// <h2>A title</h2>
}

func TestPatchStreamCommonMark(t *testing.T) {
	p := mdflow.New(mdflow.WithExtensions(rawhtml.UnsafeHTML))
	for _, e := range loadSpecExamples(t) {
		t.Run(fmt.Sprint(e.Example), func(t *testing.T) {
			checkPatches(t, p, e.Markdown, 1)
		})
	}
}

func TestPatchStreamFixtures(t *testing.T) {
	p := mdflow.New(mdflow.WithHTML5())
	for _, src := range []string{
		"", "* * \t00", "*\n  * **", "Title here\r---\r\n\r\n***\r\n",
		"```go info\r\nfunc main() {\n\tif 1 < 2 {}\r}\r\n```\r\n",
		"    code &\n   \n    code b\n\nprose text\n",
		"First words *open then closed* &amp; \\* <https://go.dev>\nNow **more**\n",
		"- first words\n  - nested\n  - pair\n\n- second words\n\n  > quote\n  >\n  > para\n",
		"See [forward].\n\n- item\n- another\n\n[forward]: /url\n",
		"# heading\n\n1. first\n2. last\n\n> quote text\n\n---\n",
		"A long line with simple prose, some punctuation, and a final word.",
	} {
		t.Run(fmt.Sprintf("%q", src), func(t *testing.T) {
			for _, chunk := range []int{1, 2, 3, 7, 16, 64, 0} {
				checkPatches(t, p, src, chunk)
			}
		})
	}
}

func checkPatches(t *testing.T, p *mdflow.Parser, src string, chunk int) {
	t.Helper()
	s, classic := p.PatchStream(), p.Stream()
	var durable []mdflow.Patch
	var committed strings.Builder
	for i := 0; i < len(src); {
		n := chunk
		if n == 0 {
			n = 1 + i%7
		}
		end := min(i+n, len(src))
		part := src[i:end]
		durable = append(durable, s.Feed(part)...)
		committed.WriteString(classic.Feed(part))
		tentative := s.Provisional()
		if again := s.Provisional(); !slices.EqualFunc(tentative, again, equalPatch) {
			t.Fatalf("provisional changed without input for %q at byte %d", src, end)
		}
		got := mdflow.ApplyPatches(append(durable, tentative...))
		want := committed.String() + classic.Provisional()
		if got != want {
			t.Fatalf("input %q, chunk %d, prefix %q\n got: %q\nwant: %q", src, chunk, src[:end], got, want)
		}
		i = end
	}
	durable = append(durable, s.Finish()...)
	if got, want := mdflow.ApplyPatches(durable), p.HTML(src); got != want {
		t.Fatalf("finished %q, chunk %d\n got: %q\nwant: %q", src, chunk, got, want)
	}
	classic.Finish()
	if len(s.Finish())+len(s.Feed("extra"))+len(s.Provisional()) != 0 {
		t.Fatal("finished session emitted more operations")
	}
}

func equalPatch(a, b mdflow.Patch) bool {
	at, bt := a.Attrs.Tight, b.Attrs.Tight
	a.Attrs.Tight, b.Attrs.Tight = nil, nil
	return a == b && (at == nil && bt == nil || at != nil && bt != nil && *at == *bt)
}

func TestPatchProtocol(t *testing.T) {
	p := mdflow.New()
	s := p.PatchStream()
	ops := s.Feed("A plain prefix ")
	if len(ops) != 2 || ops[0].ID != 0 || ops[0].Kind != "paragraph" || ops[1].Op != mdflow.PatchOpAppend || ops[1].HTML != "A plain prefix" {
		t.Fatalf("mid-line feed returned %+v", ops)
	}
	ops = append(ops, s.Feed("body\n---\n")...)
	if ops[2].Op != mdflow.PatchOpPatch || ops[2].ID != 0 || ops[2].Kind != "heading" {
		t.Fatalf("setext promotion returned %+v", ops[2:])
	}
	if got := mdflow.ApplyPatches(ops); got != "<h2>A plain prefix body</h2>\n" {
		t.Fatalf("setext promotion rendered %q", got)
	}
	for _, tc := range []struct {
		op   mdflow.Patch
		want string
	}{
		{mdflow.Patch{Op: mdflow.PatchOpAppend, HTML: "text"}, `{"op":"append","html":"text","id":0}`},
		{mdflow.Patch{Op: mdflow.PatchOpPatch, ID: 1, Attrs: mdflow.Attrs{Tight: new(bool)}}, `{"op":"patch","attrs":{"tight":false},"id":1}`},
		{mdflow.Patch{Op: mdflow.PatchOpReplaceTail, HTML: "text"}, `{"op":"replaceTail","html":"text"}`},
	} {
		data, err := json.Marshal(tc.op)
		if err != nil || string(data) != tc.want {
			t.Fatalf("marshal %+v = %s, %v, want %s", tc.op, data, err, tc.want)
		}
		var decoded mdflow.Patch
		if err := json.Unmarshal(data, &decoded); err != nil || !equalPatch(decoded, tc.op) {
			t.Fatalf("unmarshal %s = %+v, %v", data, decoded, err)
		}
	}
}

func TestPatchJSON(t *testing.T) {
	// encoding/json can spell an invalid byte as \ufffd or as a literal
	// replacement character. Match the active encoder's spelling exactly.
	replacement, err := json.Marshal("\xff")
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		op   mdflow.Patch
		want string
	}{
		{mdflow.Patch{}, `{"op":"","id":0}`},
		{mdflow.Patch{Op: mdflow.PatchOpOpen, Kind: "list", Attrs: mdflow.Attrs{Tight: new(true), Ordered: true}},
			`{"op":"open","kind":"list","attrs":{"tight":true,"ordered":true},"id":0}`},
		{mdflow.Patch{Op: mdflow.PatchOpOpen, ID: 1, Kind: "heading", Attrs: mdflow.Attrs{Level: 2, ID: "a&b"}},
			`{"op":"open","kind":"heading","attrs":{"level":2,"id":"a\u0026b"},"id":1}`},
		{mdflow.Patch{Op: mdflow.PatchOpPatch, ID: 3, Attrs: mdflow.Attrs{Tight: new(false)}},
			`{"op":"patch","attrs":{"tight":false},"id":3}`},
		{mdflow.Patch{Op: mdflow.PatchOpAppend, HTML: "<&>\n\"\u2028\u2029"},
			`{"op":"append","html":"\u003c\u0026\u003e\n\"\u2028\u2029","id":0}`},
		{mdflow.Patch{Op: mdflow.PatchOpAppend, HTML: "\xff"},
			`{"op":"append","html":` + string(replacement) + `,"id":0}`},
		{mdflow.Patch{Op: mdflow.PatchOpClose, ID: 3}, `{"op":"close","id":3}`},
		{mdflow.Patch{Op: mdflow.PatchOpReplaceTail, ID: 9, HTML: "tail"}, `{"op":"replaceTail","html":"tail"}`},
		{mdflow.Patch{Op: "other", ID: -1, Kind: "custom", Attrs: mdflow.Attrs{Tag: "x"}, HTML: "body"},
			`{"op":"other","kind":"custom","attrs":{"tag":"x"},"html":"body","id":-1}`},
	}
	ops := make([]mdflow.Patch, len(cases))
	want := make([]string, len(cases))
	for i, tc := range cases {
		data, err := tc.op.MarshalJSON()
		if err != nil || string(data) != tc.want {
			t.Fatalf("MarshalJSON(%+v) = %s, %v, want %s", tc.op, data, err, tc.want)
		}
		ops[i], want[i] = tc.op, tc.want
	}
	check := func(ops []mdflow.Patch, want string) {
		t.Helper()
		standard, err := json.Marshal(ops)
		if err != nil || string(standard) != want {
			t.Fatalf("json.Marshal(%+v) = %s, %v, want %s", ops, standard, err, want)
		}
		data, err := mdflow.MarshalPatches(ops)
		if err != nil || string(data) != want {
			t.Fatalf("MarshalPatches(%+v) = %s, %v, want %s", ops, data, err, want)
		}
	}
	check(nil, "null")
	check([]mdflow.Patch{}, "[]")
	check(ops, "["+strings.Join(want, ",")+"]")
}

func TestMarshalPatchesMatchesJSON(t *testing.T) {
	check := func(ops []mdflow.Patch) {
		t.Helper()
		want, err := json.Marshal(ops)
		if err != nil {
			t.Fatal(err)
		}
		got, err := mdflow.MarshalPatches(ops)
		if err != nil || !bytes.Equal(got, want) {
			t.Fatalf("MarshalPatches(%+v) = %s, %v, want %s", ops, got, err, want)
		}
	}
	s := mdflow.New().PatchStream()
	for _, chunk := range []string{"Title here ", "& more\n---\n\n", "- one\n- two\n", "\n- three\n\n", "Code *unfinished"} {
		check(s.Feed(chunk))
		check(s.Provisional())
	}
	check(s.Finish())
}

func TestPatchProvisionalReclassification(t *testing.T) {
	p := mdflow.New()
	for _, tc := range []struct{ start, rest, kind string }{{"1", ". item", "list"}, {"`", "``go", "code_block"}, {"#", "more", "paragraph"}, {"#", "# heading", "heading"}} {
		s := p.PatchStream()
		ops := s.Feed(tc.start)
		if tc.start == "#" {
			if len(ops) != 0 {
				t.Fatalf("%q should stay provisional, got %+v", tc.start, ops)
			}
		} else if len(ops) != 1 || ops[0].Op != mdflow.PatchOpOpen || ops[0].Kind != "paragraph" {
			t.Fatalf("%q should initially look like a paragraph, got %+v", tc.start, ops)
		}
		ops = append(ops, s.Feed(tc.rest)...)
		view := s.Provisional()
		if tc.start != "#" && !slices.ContainsFunc(view, func(op mdflow.Patch) bool {
			return op.Op == mdflow.PatchOpPatch && op.ID == 0 && op.Kind == tc.kind
		}) {
			t.Fatalf("%q should promote to %s, got %+v", tc.start+tc.rest, tc.kind, view)
		}
		if got, want := mdflow.ApplyPatches(append(ops, view...)), s.Stream().Provisional(); got != want {
			t.Fatalf("%q rendered %q, want %q", tc.start+tc.rest, got, want)
		}
		if got, want := mdflow.ApplyPatches(append(ops, s.Finish()...)), p.HTML(tc.start+tc.rest); got != want {
			t.Fatalf("finished %q rendered %q, want %q", tc.start+tc.rest, got, want)
		}
	}
}

func TestPatchSpeculativeSuffix(t *testing.T) {
	s := mdflow.New().PatchStream(mdflow.SpeculativeTail())
	ops := s.Feed("Plain words *unfinished")
	view := s.Provisional()
	if len(view) != 1 || view[0].Op != mdflow.PatchOpReplaceTail || view[0].HTML != " <em>unfinished</em></p>\n" {
		t.Fatalf("speculative completion should affect the unstable suffix, got %+v", view)
	}
	if got, want := mdflow.ApplyPatches(append(ops, s.Finish()...)), "<p>Plain words *unfinished</p>\n"; got != want {
		t.Fatalf("finalised unfinished emphasis rendered %q, want %q", got, want)
	}
}

func TestPatchListLoosensAfterItemCloses(t *testing.T) {
	s := mdflow.New().PatchStream()
	ops := s.Feed("- first item\n- second item\n")
	if !slices.ContainsFunc(ops, func(op mdflow.Patch) bool {
		return op.Op == mdflow.PatchOpClose && op.ID == 1
	}) {
		t.Fatalf("first item should already be closed, got %+v", ops)
	}
	delta := s.Feed("\n- third item\n")
	if !slices.ContainsFunc(delta, func(op mdflow.Patch) bool {
		return op.Op == mdflow.PatchOpPatch && op.ID == 0 && op.Attrs.Tight != nil && !*op.Attrs.Tight
	}) {
		t.Fatalf("list should already be loose, got %+v", delta)
	}
	ops = append(ops, delta...)
	ops = append(ops, s.Finish()...)
	want := "<ul>\n<li>\n<p>first item</p>\n</li>\n<li>\n<p>second item</p>\n</li>\n<li>\n<p>third item</p>\n</li>\n</ul>\n"
	if got := mdflow.ApplyPatches(ops); got != want {
		t.Fatalf("loose list rendered %q, want %q", got, want)
	}
}

func FuzzPatchStream(f *testing.F) {
	for _, src := range []string{
		"", "* * \t00", "*\n  * **", "# heading\n\n***", "Words here\r---\r\n", "- one\n\n- second\n",
		"First words [forward]\n\n[forward]: /url\n", "```go\nline & <\n```\n", "Words with \x00 and \u00e9",
	} {
		f.Add(src)
	}
	p := mdflow.New()
	f.Fuzz(func(t *testing.T, src string) {
		if len(src) > 4096 {
			t.Skip()
		}
		for _, chunk := range []int{1, 2, 3, 7, 16, 64, 0} {
			checkPatches(t, p, src, chunk)
		}
	})
}
