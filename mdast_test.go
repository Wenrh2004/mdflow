package mdflow_test

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"github.com/Wenrh2004/mdflow"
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
