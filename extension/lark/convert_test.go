package lark

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

func TestEmpty(t *testing.T) {
	got := Convert("")
	if len(got.Document.Blocks) != 0 || len(got.Document.FirstLevelBlockIDs) != 0 {
		t.Fatalf("empty: %+v", got.Document)
	}
	raw, err := json.Marshal(got.Document)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte("null")) {
		t.Fatalf("empty document encodes null: %s", raw)
	}
}

func TestParagraphStyles(t *testing.T) {
	src := "Text **Bold** *Italic* ~~Strikethrough~~ `inline code` Hyperlink: [Feishu Open Platform](https://open.feishu.cn)\n"
	got := Convert(src)
	want := Document{
		FirstLevelBlockIDs: []string{"b1"},
		Blocks: []Block{{
			BlockID:   "b1",
			BlockType: BlockText,
			Text: &Text{
				Style: &TextStyle{Align: AlignLeft, Folded: boolPtr(false)},
				Elements: []TextElement{
					runEl("Text ", style{}),
					runEl("Bold", style{bold: true}),
					runEl(" ", style{}),
					runEl("Italic", style{italic: true}),
					runEl(" ", style{}),
					runEl("Strikethrough", style{strike: true}),
					runEl(" ", style{}),
					runEl("inline code", style{code: true}),
					runEl(" Hyperlink: ", style{}),
					runEl("Feishu Open Platform", style{link: "https%3A%2F%2Fopen.feishu.cn"}),
				},
			},
		}},
	}
	if !reflect.DeepEqual(got.Document, want) {
		t.Fatalf("paragraph:\n got %s\nwant %s", mustJSON(got.Document), mustJSON(want))
	}
	raw, err := json.Marshal(got.Document)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(raw, []byte(`"bold":false`)) || !bytes.Contains(raw, []byte(`"folded":false`)) {
		t.Fatalf("explicit false styles missing: %s", raw)
	}
}

func TestHeadingsQuoteDividerAndLists(t *testing.T) {
	src := "# Title\n\n> quote\n\n---\n\n- bullet\n\n1. first\n2. second\n\npara\n\n3. third\n"
	got := Convert(src)
	types := blockTypes(got.Document)
	wantTypes := []int{BlockHeading1, BlockQuote, BlockDivider, BlockBullet, BlockOrdered, BlockOrdered, BlockText, BlockOrdered}
	if !reflect.DeepEqual(types, wantTypes) {
		t.Fatalf("types %v, document %s", types, mustJSON(got.Document))
	}
	if got.Document.Blocks[1].Quote.Elements[0].TextRun.Content != "quote" {
		t.Fatalf("quote: %s", mustJSON(got.Document.Blocks[1]))
	}
	if got.Document.Blocks[2].Divider == nil {
		t.Fatal("divider missing")
	}
	seq := []string{
		got.Document.Blocks[4].Ordered.Style.Sequence,
		got.Document.Blocks[5].Ordered.Style.Sequence,
		got.Document.Blocks[7].Ordered.Style.Sequence,
	}
	if !reflect.DeepEqual(seq, []string{"1", "auto", "3"}) {
		t.Fatalf("sequences %v", seq)
	}
}

func TestNestedList(t *testing.T) {
	got := Convert("- a\n  - b\n")
	doc := got.Document
	if len(doc.FirstLevelBlockIDs) != 1 || doc.Blocks[0].BlockType != BlockBullet {
		t.Fatalf("%s", mustJSON(doc))
	}
	parent := doc.Blocks[0]
	if parent.Bullet.Elements[0].TextRun.Content != "a" || len(parent.Children) != 1 {
		t.Fatalf("parent %s", mustJSON(parent))
	}
	child := blockByID(t, doc, parent.Children[0])
	if child.ParentID != parent.BlockID || child.BlockType != BlockBullet {
		t.Fatalf("child %s", mustJSON(child))
	}
	if child.Bullet.Elements[0].TextRun.Content != "b" {
		t.Fatalf("child text %s", mustJSON(child))
	}
}

func TestQuoteContainer(t *testing.T) {
	got := Convert("> one\n>\n> two\n")
	doc := got.Document
	if len(doc.FirstLevelBlockIDs) != 1 || doc.Blocks[0].BlockType != BlockQuoteContainer {
		t.Fatalf("%s", mustJSON(doc))
	}
	if len(doc.Blocks[0].Children) != 2 {
		t.Fatalf("children %s", mustJSON(doc))
	}
}

func TestTaskList(t *testing.T) {
	got := Convert("- [x] done\n- [ ] open\n1. [ ] numbered\n")
	doc := got.Document
	if len(doc.Blocks) < 3 {
		t.Fatalf("%s", mustJSON(doc))
	}
	done, open, numbered := doc.Blocks[0], doc.Blocks[1], doc.Blocks[2]
	if done.BlockType != BlockTodo || done.Todo.Style.Done == nil || !*done.Todo.Style.Done {
		t.Fatalf("done %s", mustJSON(done))
	}
	if done.Todo.Elements[0].TextRun.Content != "done" {
		t.Fatalf("done text %q", done.Todo.Elements[0].TextRun.Content)
	}
	if open.BlockType != BlockTodo || open.Todo.Style.Done == nil || *open.Todo.Style.Done {
		t.Fatalf("open %s", mustJSON(open))
	}
	if numbered.BlockType != BlockTodo || numbered.Todo.Style.Sequence != "" {
		t.Fatalf("numbered task keeps no sequence: %s", mustJSON(numbered))
	}
}

func TestCodeLanguage(t *testing.T) {
	got := Convert("```go\nfmt.Println(\"hi\")\n```\n\n```zig\nfn\n```\n\n```js\n1\n```\n")
	doc := got.Document
	if doc.Blocks[0].BlockType != BlockCode || doc.Blocks[0].Code.Style.Language != 22 {
		t.Fatalf("go: %s", mustJSON(doc.Blocks[0]))
	}
	if doc.Blocks[0].Code.Elements[0].TextRun.Content != `fmt.Println("hi")` {
		t.Fatalf("go body %q", doc.Blocks[0].Code.Elements[0].TextRun.Content)
	}
	if doc.Blocks[0].Code.Style.Wrap == nil || *doc.Blocks[0].Code.Style.Wrap {
		t.Fatal("wrap")
	}
	raw := mustJSON(doc.Blocks[1])
	if doc.Blocks[1].Code.Style.Language != 0 || bytes.Contains(raw, []byte(`"language"`)) {
		t.Fatalf("unknown language should be omitted: %s", raw)
	}
	if doc.Blocks[2].Code.Style.Language != 30 {
		t.Fatalf("js: %s", mustJSON(doc.Blocks[2]))
	}
}

func TestMermaidIsCode(t *testing.T) {
	src := "```mermaid\ngraph TD\n  A-->B\n```\n\n```Mermaid title\nsequenceDiagram\n```\n"
	got := Convert(src)
	doc := got.Document
	if len(doc.Blocks) != 2 {
		t.Fatalf("%s", mustJSON(doc))
	}
	for i, body := range []string{"graph TD\n  A-->B", "sequenceDiagram"} {
		block := doc.Blocks[i]
		if block.BlockType != BlockCode {
			t.Fatalf("block %d type %d", i, block.BlockType)
		}
		if block.Code == nil || block.Code.Elements[0].TextRun.Content != body {
			t.Fatalf("block %d body %s", i, mustJSON(block))
		}
		raw, err := json.Marshal(block)
		if err != nil {
			t.Fatal(err)
		}
		if block.Code.Style == nil || block.Code.Style.Language != 0 || bytes.Contains(raw, []byte(`"language"`)) || bytes.Contains(raw, []byte(`"board"`)) {
			t.Fatalf("language or board present: %s", raw)
		}
	}
	docRaw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{`"block_type":43`, "plant_uml_code", "composite_shape"} {
		if bytes.Contains(docRaw, []byte(forbidden)) {
			t.Fatalf("document contains %q: %s", forbidden, docRaw)
		}
	}
	if !bytes.Contains(docRaw, []byte("graph TD")) {
		t.Fatal("fence body missing from the code block")
	}
}

func TestImage(t *testing.T) {
	got := Convert("![alt](https://example.com/a.png)\n")
	doc := got.Document
	if len(doc.Blocks) != 1 || doc.Blocks[0].BlockType != BlockImage {
		t.Fatalf("%s", mustJSON(doc))
	}
	img := doc.Blocks[0].Image
	if img == nil || img.Token != "" || img.Width != 0 || img.Height != 0 {
		t.Fatalf("image %s", mustJSON(doc.Blocks[0]))
	}
	if img.Caption == nil || img.Caption.Content != "alt" {
		t.Fatalf("caption %s", mustJSON(doc.Blocks[0]))
	}
	if len(doc.BlockIDToImageURLs) != 1 || doc.BlockIDToImageURLs[0].ImageURL != "https://example.com/a.png" || doc.BlockIDToImageURLs[0].BlockID != "b1" {
		t.Fatalf("urls %+v", doc.BlockIDToImageURLs)
	}
	raw := mustJSON(doc.Blocks[0])
	if bytes.Contains(raw, []byte(`"token"`)) || bytes.Contains(raw, []byte(`"width"`)) || bytes.Contains(raw, []byte(`"height"`)) {
		t.Fatalf("invented image metrics: %s", raw)
	}
}

func TestLinkEncoding(t *testing.T) {
	got := Convert("[a](<https://example.com/a b>)\n")
	link := got.Document.Blocks[0].Text.Elements[0].TextRun.TextElementStyle.Link
	if link == nil || link.URL != "https%3A%2F%2Fexample.com%2Fa%20b" {
		t.Fatalf("%s", mustJSON(got.Document))
	}
}

func TestTable(t *testing.T) {
	src := "| a | b |\n| --- | ---: |\n| 1 | 2 |\n"
	got := Convert(src)
	doc := got.Document
	if len(doc.FirstLevelBlockIDs) != 1 || doc.Blocks[0].BlockType != BlockTable {
		t.Fatalf("%s", mustJSON(doc))
	}
	table := doc.Blocks[0]
	if table.Table.Property.RowSize != 2 || table.Table.Property.ColumnSize != 2 || !table.Table.Property.HeaderRow || table.Table.Property.HeaderColumn {
		t.Fatalf("property %+v", table.Table.Property)
	}
	if len(table.Children) != 4 || !reflect.DeepEqual(table.Table.Cells, table.Children) {
		t.Fatalf("cells %s", mustJSON(table))
	}
	raw := mustJSON(table)
	if bytes.Contains(raw, []byte("merge_info")) || bytes.Contains(raw, []byte("column_width")) {
		t.Fatalf("system table fields present: %s", raw)
	}
	var right int
	for _, id := range table.Children {
		cell := blockByID(t, doc, id)
		if cell.BlockType != BlockTableCell || cell.ParentID != table.BlockID || len(cell.Children) != 1 {
			t.Fatalf("cell %s", mustJSON(cell))
		}
		text := blockByID(t, doc, cell.Children[0])
		if text.BlockType != BlockText || text.ParentID != cell.BlockID {
			t.Fatalf("cell text %s", mustJSON(text))
		}
		if text.Text.Style.Align == AlignRight {
			right++
		}
	}
	if right != 2 {
		t.Fatalf("right-aligned cells = %d, document %s", right, mustJSON(doc))
	}
	if _, ok := indexFirstLevel(doc, table.Children[0]); ok {
		t.Fatal("cell is first-level")
	}
}

func TestInlineImageAndNestedMermaid(t *testing.T) {
	got := Convert("Hello ![alt](https://example.com/a.png)\n\n- item\n\n  ```mermaid\n  graph TD\n  ```\n")
	types := blockTypes(got.Document)
	if !reflect.DeepEqual(types, []int{BlockText, BlockImage, BlockBullet}) {
		t.Fatalf("types %v\n%s", types, mustJSON(got.Document))
	}
	item := got.Document.Blocks[2]
	if len(item.Children) != 1 {
		t.Fatalf("item %s", mustJSON(got.Document))
	}
	code := blockByID(t, got.Document, item.Children[0])
	if code.BlockType != BlockCode || code.ParentID != item.BlockID {
		t.Fatalf("code %s", mustJSON(code))
	}
	if code.Code == nil || code.Code.Style == nil || code.Code.Style.Language != 0 || code.Code.Elements[0].TextRun.Content != "graph TD" {
		t.Fatalf("mermaid code %s", mustJSON(code))
	}
}

func TestSoftBreak(t *testing.T) {
	got := Convert("foo\nbar\n")
	if got.Document.Blocks[0].Text.Elements[0].TextRun.Content != "foo\nbar" {
		t.Fatalf("%q", got.Document.Blocks[0].Text.Elements[0].TextRun.Content)
	}
}

func TestModuleIsNotRequiredByCore(t *testing.T) {
	body, err := os.ReadFile("../../go.mod")
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(body, []byte("extension/lark")) {
		t.Fatal("core go.mod requires extension/lark")
	}
}

func boolPtr(v bool) *bool { return &v }

func runEl(content string, s style) TextElement {
	return TextElement{TextRun: &TextRun{
		Content: content,
		TextElementStyle: &TextElementStyle{
			Bold:          s.bold,
			Italic:        s.italic,
			Strikethrough: s.strike,
			InlineCode:    s.code,
			Link:          linkOf(s.link),
		},
	}}
}

func blockTypes(doc Document) []int {
	var out []int
	for _, id := range doc.FirstLevelBlockIDs {
		for _, b := range doc.Blocks {
			if b.BlockID == id {
				out = append(out, b.BlockType)
			}
		}
	}
	return out
}

func blockByID(t *testing.T, doc Document, id string) Block {
	t.Helper()
	for _, b := range doc.Blocks {
		if b.BlockID == id {
			return b
		}
	}
	t.Fatalf("missing block %s in %s", id, mustJSON(doc))
	return Block{}
}

func indexFirstLevel(doc Document, id string) (int, bool) {
	for i, got := range doc.FirstLevelBlockIDs {
		if got == id {
			return i, true
		}
	}
	return 0, false
}

func mustJSON(v any) []byte {
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return []byte(err.Error())
	}
	return raw
}
