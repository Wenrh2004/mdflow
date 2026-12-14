package lark

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Wenrh2004/mdflow"
	"github.com/Wenrh2004/mdflow/token"
)

func TestConvertEventsCustomLeaf(t *testing.T) {
	// A footnote's final paragraph, for example, is a non-literal custom
	// leaf. Its inline events reflect any edits made by middleware.
	tag := token.NewTag("example.org/extension.note")
	events := []mdflow.Event{
		{Type: mdflow.EnterEvent, Node: token.CustomLeaf, Tag: tag, Content: "original"},
		{Type: mdflow.TextEvent, Text: "see "},
		{Type: mdflow.CodeEvent, Text: "updated"},
		{Type: mdflow.LeaveEvent, Node: token.CustomLeaf, Tag: tag},
	}
	doc := ConvertEvents(slices.Values(events)).Document
	if len(doc.Blocks) != 1 || doc.Blocks[0].Text == nil {
		t.Fatalf("missing custom leaf body: %s", mustJSON(doc))
	}
	want := []TextElement{runEl("see ", style{}), runEl("updated", style{code: true})}
	if !reflect.DeepEqual(doc.Blocks[0].Text.Elements, want) {
		t.Fatalf("custom leaf text: %s", mustJSON(doc))
	}
}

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

func TestEmptyHeadings(t *testing.T) {
	// CommonMark 0.31.2 example 79.
	doc := Convert("## \n#\n### ###\n").Document
	if !slices.Equal(blockTypes(doc), []int{BlockHeading2, BlockHeading1, BlockHeading3}) {
		t.Fatalf("heading levels: %s", mustJSON(doc))
	}
	for _, h := range []*Text{doc.Blocks[0].Heading2, doc.Blocks[1].Heading1, doc.Blocks[2].Heading3} {
		if h == nil || len(h.Elements) != 1 || h.Elements[0].TextRun.Content != "" {
			t.Fatalf("expected an empty heading: %s", mustJSON(doc))
		}
	}
}

func TestImageOnlyHeading(t *testing.T) {
	doc := Convert("## ![cat](cat.png)\n\nnext").Document
	if !slices.Equal(blockTypes(doc), []int{BlockHeading2, BlockImage, BlockText}) ||
		doc.Blocks[0].Heading2.Elements[0].TextRun.Content != "" ||
		doc.Blocks[1].Image.Caption.Content != "cat" {
		t.Fatalf("image-only heading: %s", mustJSON(doc))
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

func TestListItemKeepsTextAfterChildren(t *testing.T) {
	for _, tc := range []struct {
		src   string
		first int
		after string
	}{
		{"- - child\n\n  after", BlockBullet, "after"},
		{"- ![img](a) end", BlockImage, " end"},
		{"- [x] ![img](a) end", BlockImage, " end"},
	} {
		doc := Convert(tc.src).Document
		item := doc.Blocks[0]
		if len(item.Children) != 2 {
			t.Errorf("%q: expected two ordered children: %s", tc.src, mustJSON(doc))
			continue
		}
		first := blockByID(t, doc, item.Children[0])
		after := blockByID(t, doc, item.Children[1])
		if first.BlockType != tc.first || after.Text == nil || after.Text.Elements[0].TextRun.Content != tc.after {
			t.Errorf("%q: misplaced text: %s", tc.src, mustJSON(doc))
		}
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

func TestImageOnlyTaskItems(t *testing.T) {
	doc := Convert("- [x] ![proof](proof.png)\n1. [ ] ![draft](draft.png)").Document
	if !slices.Equal(blockTypes(doc), []int{BlockTodo, BlockTodo}) {
		t.Fatalf("task items: %s", mustJSON(doc))
	}
	for i, done := range []bool{true, false} {
		item := blockByID(t, doc, doc.FirstLevelBlockIDs[i])
		style := item.Todo.Style
		if style.Done == nil || *style.Done != done || style.Sequence != "" ||
			item.Todo.Elements[0].TextRun.Content != "" || len(item.Children) != 1 {
			t.Fatalf("task: %s", mustJSON(item))
		}
		child := blockByID(t, doc, item.Children[0])
		if child.BlockType != BlockImage || child.ParentID != item.BlockID {
			t.Fatalf("image: %s", mustJSON(child))
		}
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

func TestNestedImageCaption(t *testing.T) {
	doc := Convert("![a ![b](inner) c](outer) ![d](next)").Document
	if !slices.Equal(blockTypes(doc), []int{BlockImage, BlockText, BlockImage}) {
		t.Fatalf("nested image escaped its caption: %s", mustJSON(doc))
	}
	first, gap, next := doc.Blocks[0], doc.Blocks[1], doc.Blocks[2]
	if first.Image.Caption.Content != "a b c" || gap.Text.Elements[0].TextRun.Content != " " ||
		next.Image.Caption.Content != "d" {
		t.Fatalf("image boundaries: %s", mustJSON(doc))
	}
	want := []BlockImageURL{{BlockID: first.BlockID, ImageURL: "outer"}, {BlockID: next.BlockID, ImageURL: "next"}}
	if !slices.Equal(doc.BlockIDToImageURLs, want) {
		t.Fatalf("image URLs: %v", doc.BlockIDToImageURLs)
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

func TestEmptyCellKeepsAlignment(t *testing.T) {
	doc := Convert("| a | b |\n| --- | ---: |\n| x |  |\n").Document
	table := doc.Blocks[0].Table
	cell := blockByID(t, doc, table.Cells[3])
	if len(cell.Children) != 1 {
		t.Fatalf("empty cell: %s", mustJSON(cell))
	}
	content := blockByID(t, doc, cell.Children[0]).Text
	if content == nil || content.Style.Align != AlignRight || content.Elements[0].TextRun.Content != "" {
		t.Fatalf("expected an empty right-aligned text block: %s", mustJSON(content))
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

func TestAdjacentRunAllocations(t *testing.T) {
	// A caller may feed the same style in many separate events. The run
	// should grow geometrically, without allocating a new string per event.
	allocs := func(count int) float64 {
		events := make([]mdflow.Event, count+2)
		events[0] = mdflow.Event{Type: mdflow.EnterEvent, Node: token.Paragraph}
		for i := 1; i <= count; i++ {
			events[i] = mdflow.Event{Type: mdflow.TextEvent, Node: token.Text, Text: "ab"}
		}
		events[count+1] = mdflow.Event{Type: mdflow.LeaveEvent, Node: token.Paragraph}
		var result Result
		n := testing.AllocsPerRun(10, func() {
			result = ConvertEvents(slices.Values(events))
		})
		runs := result.Document.Blocks[0].Text.Elements
		if len(runs) != 1 || runs[0].TextRun.Content != strings.Repeat("ab", count) {
			t.Fatalf("incorrect run for %d adjacent events", count)
		}
		return n
	}
	if small, large := allocs(256), allocs(1024); large > 2*small {
		t.Fatalf("allocations for 256 vs 1024 events: %.0f vs %.0f", small, large)
	}
}

func TestRunBoundaries(t *testing.T) {
	doc := Convert("a\nb **c\nd** e\nf![caption](src)g\nh\n\ni\nj").Document
	if !slices.Equal(blockTypes(doc), []int{BlockText, BlockImage, BlockText, BlockText}) {
		t.Fatalf("block boundaries: %s", mustJSON(doc))
	}
	want := []TextElement{runEl("a\nb ", style{}), runEl("c\nd", style{bold: true}), runEl(" e\nf", style{})}
	if !reflect.DeepEqual(doc.Blocks[0].Text.Elements, want) ||
		!reflect.DeepEqual(doc.Blocks[2].Text.Elements, []TextElement{runEl("g\nh", style{})}) ||
		!reflect.DeepEqual(doc.Blocks[3].Text.Elements, []TextElement{runEl("i\nj", style{})}) {
		t.Fatalf("run boundaries: %s", mustJSON(doc))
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

func TestConvertEventsUsesTextAndCodeEventType(t *testing.T) {
	p := Parser().Map(func(e mdflow.Event) mdflow.Event {
		switch e.Type {
		case mdflow.TextEvent:
			return mdflow.Event{Type: mdflow.TextEvent, Text: "edited"}
		case mdflow.CodeEvent:
			e.Type = mdflow.TextEvent
		}
		return e
	})
	for _, tc := range []struct{ src, want string }{
		{"A `x` B", "editedxedited"},
		{"~~~\ncode\n~~~\n", "edited"},
	} {
		doc := ConvertEvents(p.Events(tc.src)).Document
		if len(doc.Blocks) != 1 {
			t.Fatalf("lost block: %s", mustJSON(doc))
		}
		block := doc.Blocks[0]
		text := block.Text
		if block.Code != nil {
			text = block.Code
		}
		if text == nil || len(text.Elements) != 1 || text.Elements[0].TextRun.Content != tc.want {
			t.Fatalf("%q: %s", tc.src, mustJSON(doc))
		}
	}
}
