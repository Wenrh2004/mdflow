package mdflow_test

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/Wenrh2004/mdflow"
)

func TestCodeBlocksLanguageMetaBodyAndUnclosedFence(t *testing.T) {
	src := "before\n\n```go title\nfmt.Println(1)\n```\n\n    indented\n\n```\nno close\n"
	var got []mdflow.CodeBlock
	for b := range mdflow.CodeBlocks(src) {
		got = append(got, b)
		if b.Source.End < b.Source.Start || b.Source.End > len(src) {
			t.Fatalf("bad range %+v", b.Source)
		}
		if !strings.Contains(src[b.Source.Start:b.Source.End], strings.TrimRight(b.Body, "\n")) {
			t.Fatalf("body %q not in source %q", b.Body, src[b.Source.Start:b.Source.End])
		}
	}
	if len(got) != 3 {
		t.Fatalf("got %d blocks, want 3: %+v", len(got), got)
	}
	if got[0].Language != "go" || got[0].Info != "go title" || got[0].Meta != "title" || got[0].Body != "fmt.Println(1)\n" {
		t.Fatalf("fenced block = %+v", got[0])
	}
	if got[1].Language != "" || got[1].Info != "" || got[1].Body != "indented\n" {
		t.Fatalf("indented block = %+v", got[1])
	}
	if got[2].Body != "no close\n" {
		t.Fatalf("unclosed body = %q", got[2].Body)
	}
	if got[2].Source.End != len(src) {
		t.Fatalf("unclosed fence source end = %d, want %d", got[2].Source.End, len(src))
	}
}

func TestCodeBlocksStopsEarly(t *testing.T) {
	src := "```\na\n```\n\n```\nb\n```\n"
	n := 0
	for range mdflow.CodeBlocks(src) {
		n++
		break
	}
	if n != 1 {
		t.Fatalf("yielded %d blocks before break, want 1", n)
	}
}

func TestTablesAbsentWithoutExtension(t *testing.T) {
	src := "| a | b |\n| --- | ---: |\n| 1 | 2 |\n"
	n := 0
	for range mdflow.New().Tables(src) {
		n++
	}
	if n != 0 {
		t.Fatalf("default parser yielded %d tables", n)
	}
}

func TestChunkInvariants(t *testing.T) {
	var paras strings.Builder
	paras.WriteString("# A\n\n")
	for i := 0; i < 8; i++ {
		paras.WriteString("para ")
		paras.WriteString(strings.Repeat("word ", 6))
		paras.WriteString("\n\n")
	}
	paras.WriteString("## B\n\n")
	paras.WriteString("```\n")
	paras.WriteString(strings.Repeat("code line\n", 12))
	paras.WriteString("```\n\n")
	paras.WriteString("tail\n")
	src := paras.String()

	p := mdflow.New()
	budget := 40
	var chunks []mdflow.Chunk
	var blocks []mdflow.Range
	depth := 0
	for e := range p.EventsWithPositions(src) {
		if e.Type != mdflow.EnterEvent || !e.IsBlock() {
			if e.Type == mdflow.LeaveEvent && e.IsBlock() && !mdflow.IsLeafNode(e.Node) && depth > 0 {
				depth--
			}
			continue
		}
		if depth == 0 {
			blocks = append(blocks, e.Source)
		}
		if !mdflow.IsLeafNode(e.Node) {
			depth++
		}
	}

	for c := range p.Chunks(src, budget, nil) {
		chunks = append(chunks, c)
		if c.Text != src[c.Source.Start:c.Source.End] {
			t.Fatalf("chunk text is not the source slice %+v", c.Source)
		}
		contained := 0
		for _, b := range blocks {
			if c.Source.Start <= b.Start && c.Source.End >= b.End && b.End > b.Start {
				contained++
			}
		}
		if utf8.RuneCountInString(c.Text) > budget && contained != 1 {
			t.Fatalf("chunk over budget holds %d blocks\n%q", contained, c.Text)
		}
	}
	if len(chunks) < 2 {
		t.Fatalf("got %d chunks, want a split", len(chunks))
	}
	for i := 1; i < len(chunks); i++ {
		if chunks[i].Source.Start < chunks[i-1].Source.End {
			t.Fatalf("chunks overlap: %+v then %+v", chunks[i-1].Source, chunks[i].Source)
		}
	}

	var sawB bool
	for _, c := range chunks {
		if len(c.Breadcrumb) > 0 && c.Breadcrumb[0].Text == "A" && len(c.Breadcrumb) > 1 && c.Breadcrumb[1].Text == "B" {
			sawB = true
		}
	}
	if !sawB {
		t.Fatalf("no chunk carried breadcrumb [A B]: %+v", chunks)
	}

	for b := range p.CodeBlocks(src) {
		n := 0
		for _, c := range chunks {
			overlaps := c.Source.Start < b.Source.End && b.Source.Start < c.Source.End
			contains := c.Source.Start <= b.Source.Start && c.Source.End >= b.Source.End
			if overlaps && !contains {
				t.Fatalf("code block %+v split by chunk %+v", b.Source, c.Source)
			}
			if contains {
				n++
			}
		}
		if n != 1 {
			t.Fatalf("code block %+v in %d chunks, want 1", b.Source, n)
		}
	}
}

func TestChunkCounterIsPluggable(t *testing.T) {
	src := "one\n\ntwo\n\nthree\n"
	huge := func(string) int { return 100 }
	var split []mdflow.Chunk
	for c := range mdflow.Chunks(src, 1, huge) {
		split = append(split, c)
	}
	if len(split) < 2 {
		t.Fatalf("counter that prices every block at 100 yielded %d chunks", len(split))
	}
	free := func(string) int { return 0 }
	var one []mdflow.Chunk
	for c := range mdflow.Chunks(src, 1, free) {
		one = append(one, c)
	}
	if len(one) != 1 {
		t.Fatalf("zero-cost counter yielded %d chunks, want 1", len(one))
	}
}

func TestMdastShape(t *testing.T) {
	src := "# Hi\n\nSee `go` and *go*.\n\n```go title\nfmt.Println(1)\n```\n"
	raw, err := mdflow.Mdast(src)
	if err != nil {
		t.Fatal(err)
	}
	var root map[string]any
	if err := json.Unmarshal(raw, &root); err != nil {
		t.Fatal(err)
	}
	if root["type"] != "root" {
		t.Fatalf("type = %v", root["type"])
	}
	children, _ := root["children"].([]any)
	if len(children) != 3 {
		t.Fatalf("children = %d, want 3\n%s", len(children), raw)
	}
	heading := children[0].(map[string]any)
	if heading["type"] != "heading" || heading["depth"] != float64(1) {
		t.Fatalf("heading = %v", heading)
	}
	hKids := heading["children"].([]any)
	if hKids[0].(map[string]any)["value"] != "Hi" {
		t.Fatalf("heading text = %v", hKids[0])
	}
	para := children[1].(map[string]any)["children"].([]any)
	if para[1].(map[string]any)["type"] != "inlineCode" || para[3].(map[string]any)["type"] != "emphasis" {
		t.Fatalf("paragraph children = %v", para)
	}
	code := children[2].(map[string]any)
	if code["type"] != "code" || code["lang"] != "go" || code["meta"] != "title" || code["value"] != "fmt.Println(1)\n" {
		t.Fatalf("code = %v", code)
	}
	pos, _ := code["position"].(map[string]any)
	if pos == nil {
		t.Fatal("code block missing position")
	}
	start := pos["start"].(map[string]any)
	if start["line"] != float64(5) || start["offset"] != float64(strings.Index(src, "```")) {
		t.Fatalf("code position start = %v", start)
	}
}

func TestMdastListAndBreak(t *testing.T) {
	src := "- a\n- b\n\nloose\n\n- c\n\n  d\n"
	raw, err := mdflow.Mdast(src)
	if err != nil {
		t.Fatal(err)
	}
	var root map[string]any
	if err := json.Unmarshal(raw, &root); err != nil {
		t.Fatal(err)
	}
	children := root["children"].([]any)
	tight := children[0].(map[string]any)
	if tight["type"] != "list" || tight["ordered"] != false || tight["spread"] != false || tight["start"] != nil {
		t.Fatalf("tight list = %v", tight)
	}
	soft := "para\nline\n"
	raw, err = mdflow.Mdast(soft)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &root); err != nil {
		t.Fatal(err)
	}
	para := root["children"].([]any)[0].(map[string]any)
	text := para["children"].([]any)[0].(map[string]any)
	if text["value"] != "para\nline" {
		t.Fatalf("soft break text = %v", text["value"])
	}

	raw, err = mdflow.Mdast("a  \nb\n")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &root); err != nil {
		t.Fatal(err)
	}
	kids := root["children"].([]any)[0].(map[string]any)["children"].([]any)
	if kids[1].(map[string]any)["type"] != "break" {
		t.Fatalf("hard break children = %v", kids)
	}
}
