package mdflow_test

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"github.com/Wenrh2004/mdflow"
	"github.com/Wenrh2004/mdflow/token"
)

// Compare both many short blocks and one long paragraph with soft breaks.
// They stress position lookups and coalescing adjacent text respectively.
func BenchmarkMdast(b *testing.B) {
	p := mdflow.New()
	for _, tc := range []struct{ name, line string }{
		{"paragraphs", "abc\n\n"},
		{"softbreaks", "abc\n"},
	} {
		for _, n := range []int{2000, 4000, 8000} {
			src := strings.Repeat(tc.line, n)
			b.Run(tc.name+"/"+strconv.Itoa(n), func(b *testing.B) {
				b.SetBytes(int64(len(src)))
				b.ReportAllocs()
				for b.Loop() {
					if _, err := p.Mdast(src); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}

type mdastPoint struct{ Line, Column, Offset int }

type mdastNode struct {
	Type, Value string
	Children    []mdastNode
	Position    struct{ Start, End mdastPoint }
}

func readMdast(t *testing.T, src string) mdastNode {
	t.Helper()
	raw, err := mdflow.Mdast(src)
	if err != nil {
		t.Fatal(err)
	}
	var root mdastNode
	if err := json.Unmarshal(raw, &root); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestMdastJSONBytes(t *testing.T) {
	// Pin key order and the distinction between absent, null and empty fields.
	const imagePos = `"position":{"end":{"column":6,"line":1,"offset":5},"start":{"column":1,"line":1,"offset":0}}`
	const linkPos = `"position":{"end":{"column":10,"line":1,"offset":9},"start":{"column":1,"line":1,"offset":0}}`
	const codePos = `"position":{"end":{"column":4,"line":1,"offset":3},"start":{"column":1,"line":1,"offset":0}}`
	const listPos = `"position":{"end":{"column":3,"line":1,"offset":2},"start":{"column":1,"line":1,"offset":0}}`
	for _, tc := range []struct{ src, want string }{
		{"", `{"children":[],"type":"root"}`},
		{"![]()", `{"children":[{"children":[{"alt":"",` + imagePos + `,"title":null,"type":"image","url":""}],` +
			imagePos + `,"type":"paragraph"}],` + imagePos + `,"type":"root"}`},
		{`[](& "<")`, `{"children":[{"children":[{"children":[],` + linkPos + `,"title":"\u003c","type":"link","url":"\u0026"}],` +
			linkPos + `,"type":"paragraph"}],` + linkPos + `,"type":"root"}`},
		{"~~~", `{"children":[{"lang":null,"meta":null,` + codePos + `,"type":"code","value":""}],` +
			codePos + `,"type":"root"}`},
		{"0.", `{"children":[{"children":[{"children":[],` + listPos + `,"spread":false,"type":"listItem"}],` +
			`"ordered":true,` + listPos + `,"spread":false,"start":0,"type":"list"}],` + listPos + `,"type":"root"}`},
	} {
		got, err := mdflow.Mdast(tc.src)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != tc.want {
			t.Errorf("Mdast(%q)\n got %s\nwant %s", tc.src, got, tc.want)
		}
	}
}

func TestMdastUnknownExtensions(t *testing.T) {
	tag := token.NewTag("example.com/mdast.unknown")
	p := mdflow.New().Map(func(e mdflow.Event) mdflow.Event {
		switch e.Node {
		case token.Blockquote:
			e.Node, e.Tag = token.CustomContainer, tag
		case token.Emph:
			e.Node, e.Tag = token.Custom, tag
		}
		return e
	})
	// The paragraph keeps its own range. The merged text ends after "b",
	// before the closing marker of the transparent inline.
	const src = "> a*b*"
	const want = `{"children":[{"children":[{"position":{"end":{"column":6,"line":1,"offset":5},"start":{"column":3,"line":1,"offset":2}},"type":"text","value":"ab"}],` +
		`"position":{"end":{"column":7,"line":1,"offset":6},"start":{"column":3,"line":1,"offset":2}},"type":"paragraph"}],` +
		`"position":{"end":{"column":7,"line":1,"offset":6},"start":{"column":1,"line":1,"offset":0}},"type":"root"}`
	got, err := p.Mdast(src)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Fatalf("got %s\nwant %s", got, want)
	}
}

func TestMdastInlinePositionsIncludeClosingSyntax(t *testing.T) {
	const src = "*go*\r\n\r**[你](url \"title\")** ![x][r]\n\n[r]: /img\n"
	root := readMdast(t, src)
	want := map[string]string{
		"root":     src,
		"emphasis": "*go*",
		"strong":   "**[你](url \"title\")**",
		"link":     "[你](url \"title\")",
		"image":    "![x][r]",
	}
	point := func(offset int) mdastPoint {
		line, column := mdflow.LineCol(src, offset)
		return mdastPoint{line, column, offset}
	}
	var check func(mdastNode)
	check = func(n mdastNode) {
		if span, ok := want[n.Type]; ok {
			start := strings.Index(src, span)
			if n.Position.Start != point(start) || n.Position.End != point(start+len(span)) {
				t.Errorf("%s position %+v does not span %q", n.Type, n.Position, span)
			}
			delete(want, n.Type)
		}
		for _, c := range n.Children {
			check(c)
		}
	}
	check(root)
	if len(want) != 0 {
		t.Fatalf("missing nodes: %v", want)
	}
}

func TestMdastCoalescesTextWithOriginalRange(t *testing.T) {
	const src = "汉\r\nb\rc\nend *word* tail"
	root := readMdast(t, src)
	children := root.Children[0].Children
	if len(children) != 3 {
		t.Fatalf("children: %+v", children)
	}
	first := children[0]
	if first.Type != "text" || first.Value != "汉\nb\nc\nend " ||
		first.Position.Start != (mdastPoint{1, 1, 0}) ||
		first.Position.End != (mdastPoint{4, 5, len("汉\r\nb\rc\nend ")}) {
		t.Errorf("first text: %+v", first)
	}
	if children[2].Value != " tail" || children[2].Position.End != (mdastPoint{4, 16, len(src)}) {
		t.Errorf("last text: %+v", children[2])
	}
}
