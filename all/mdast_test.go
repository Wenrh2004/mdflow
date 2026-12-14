package all_test

import (
	"encoding/json"
	"testing"

	"github.com/Wenrh2004/mdflow/all"
)

func TestMdastDistinguishesLiteralMathFromRawHTML(t *testing.T) {
	const src = "$$\nx+y\n$$\n\n$<b>$ <i>\n\n<div>\n"
	raw, err := all.New().Mdast(src)
	if err != nil {
		t.Fatal(err)
	}
	type node struct {
		Type, Value string
		Children    []node
	}
	var root node
	if err := json.Unmarshal(raw, &root); err != nil {
		t.Fatal(err)
	}
	if len(root.Children) != 3 {
		t.Fatalf("blocks: %s", raw)
	}
	math, para, html := root.Children[0], root.Children[1], root.Children[2]
	if math.Type != "paragraph" || len(math.Children) != 1 ||
		math.Children[0].Type != "text" || math.Children[0].Value != "x+y\n" {
		t.Errorf("math block: %+v", math)
	}
	if len(para.Children) != 2 || para.Children[0].Type != "text" ||
		para.Children[0].Value != "<b> " || para.Children[1].Type != "html" || para.Children[1].Value != "<i>" {
		t.Errorf("inline math and HTML: %+v", para)
	}
	if html.Type != "html" || html.Value != "<div>\n" {
		t.Errorf("HTML block: %+v", html)
	}
}
