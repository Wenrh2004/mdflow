package table_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/Wenrh2004/mdflow"
	"github.com/Wenrh2004/mdflow/extension/table"
	"github.com/Wenrh2004/mdflow/parser"
	"github.com/Wenrh2004/mdflow/renderer/html"
	"github.com/Wenrh2004/mdflow/token"
)

func parserWithTables() *mdflow.Parser {
	return mdflow.NewWith(parser.New(), html.NewRenderer(), table.Table)
}

func TestExtractTables(t *testing.T) {
	src := "before\n\n| a | b |\n| --- | ---: |\n| *1* | 2 |\n\nafter\n"
	p := parserWithTables()
	var got []mdflow.Table
	for tbl := range p.Tables(src) {
		got = append(got, tbl)
	}
	if len(got) != 1 {
		t.Fatalf("got %d tables", len(got))
	}
	tbl := got[0]
	if len(tbl.Rows) != 2 || len(tbl.Rows[0]) != 2 || tbl.Rows[0][0] != "a" || tbl.Rows[0][1] != "b" {
		t.Fatalf("header = %q", tbl.Rows)
	}
	if tbl.Rows[1][0] != "1" || tbl.Rows[1][1] != "2" {
		t.Fatalf("body = %q", tbl.Rows[1])
	}
	if len(tbl.Alignment) != 2 || tbl.Alignment[0] != token.AlignDefault || tbl.Alignment[1] != token.AlignRight {
		t.Fatalf("alignment = %v", tbl.Alignment)
	}
	if !strings.Contains(src[tbl.Source.Start:tbl.Source.End], "| a | b |") {
		t.Fatalf("source %q", src[tbl.Source.Start:tbl.Source.End])
	}
}

func TestMarkdownRoundTripTable(t *testing.T) {
	p := parserWithTables()
	src := "| a | b |\n| --- | ---: |\n| 1 | 2 |\n"
	if got, want := p.HTML(p.Markdown(src)), p.HTML(src); got != want {
		t.Fatalf("md:\n%s\n got: %q\nwant: %q", p.Markdown(src), got, want)
	}
}

func TestChunkDoesNotSplitTable(t *testing.T) {
	p := parserWithTables()
	var b strings.Builder
	b.WriteString("# Section\n\n")
	for i := 0; i < 6; i++ {
		b.WriteString("words words words words\n\n")
	}
	b.WriteString("| a | b |\n| --- | --- |\n| 1 | 2 |\n| 3 | 4 |\n\n")
	b.WriteString("tail\n")
	src := b.String()
	var tables []mdflow.Table
	for tbl := range p.Tables(src) {
		tables = append(tables, tbl)
	}
	if len(tables) != 1 {
		t.Fatalf("tables = %d", len(tables))
	}
	tbl := tables[0]
	n := 0
	for c := range p.Chunks(src, 20, func(s string) int { return utf8.RuneCountInString(s) }) {
		overlaps := c.Source.Start < tbl.Source.End && tbl.Source.Start < c.Source.End
		contains := c.Source.Start <= tbl.Source.Start && c.Source.End >= tbl.Source.End
		if overlaps && !contains {
			t.Fatalf("table %+v split by chunk %+v\n%q", tbl.Source, c.Source, c.Text)
		}
		if contains {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("table contained by %d chunks, want 1", n)
	}
}

func TestMdastTable(t *testing.T) {
	p := parserWithTables()
	raw, err := p.Mdast("| a | b |\n| :-: | ---: |\n| 1 | 2 |\n")
	if err != nil {
		t.Fatal(err)
	}
	var root map[string]any
	if err := json.Unmarshal(raw, &root); err != nil {
		t.Fatal(err)
	}
	tableNode := root["children"].([]any)[0].(map[string]any)
	if tableNode["type"] != "table" {
		t.Fatalf("type = %v", tableNode["type"])
	}
	align := tableNode["align"].([]any)
	if align[0] != "center" || align[1] != "right" {
		t.Fatalf("align = %v", align)
	}
	rows := tableNode["children"].([]any)
	if len(rows) != 2 {
		t.Fatalf("rows = %d", len(rows))
	}
	cell := rows[0].(map[string]any)["children"].([]any)[0].(map[string]any)
	if cell["type"] != "tableCell" {
		t.Fatalf("cell = %v", cell["type"])
	}
}

func TestTablesContextChecksCancellationAfterMiddleware(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var outer token.Tag
	p := parserWithTables().Map(func(e mdflow.Event) mdflow.Event {
		if outer == token.NoTag && table.IsTable(e) {
			outer = e.Tag
		}
		if e.Type == mdflow.LeaveEvent && e.Tag == outer {
			cancel()
		}
		return e
	})
	for tbl := range p.TablesContext(ctx, "| a | b |\n| --- | --- |\n") {
		t.Errorf("yielded after cancellation: %+v", tbl)
	}
	if ctx.Err() == nil {
		t.Fatal("did not reach table close")
	}
}
