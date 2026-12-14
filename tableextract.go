package mdflow

import (
	"context"
	"iter"
	"strings"

	"github.com/Wenrh2004/mdflow/token"
)

// Table is one GFM table: cell text in row-major order, plus one alignment
// per column. Rows[0] is the header. Cell text is the inline text with markup
// removed, the same way [Parser.Headings] reads a heading. Short rows are
// padded to the header width.
//
// Tables are recognised only when the table extension is enabled on the
// parser. Without it, a pipe row is an ordinary paragraph and Tables yields
// nothing.
//
// Source is the byte range of the whole table in the original input.
type Table struct {
	Rows      [][]string
	Alignment []token.Align
	Source    Range
}

// Tables returns every GFM table in src. See [Table] for when a table is
// recognised. Ranging over the sequence drives the parser.
func (p *Parser) Tables(src string) iter.Seq[Table] {
	return p.TablesContext(context.Background(), src)
}

func tables(ctx context.Context, seq iter.Seq[Event]) iter.Seq[Table] {
	return func(yield func(Table) bool) {
		var (
			cur    *Table
			row    []string
			inCell bool
			cell   strings.Builder
			depth  int
		)
		flushCell := func() {
			if inCell {
				row = append(row, cell.String())
				cell.Reset()
				inCell = false
			}
		}
		flushRow := func() {
			flushCell()
			if row != nil {
				cur.Rows = append(cur.Rows, row)
				row = nil
			}
		}
		for e := range seq {
			if cur == nil {
				if e.Type == EnterEvent && isTableNode(e) {
					cur = &Table{Source: e.Source}
				}
				continue
			}
			if e.Type == LeaveEvent && isTableNode(e) && depth == 0 {
				flushRow()
				padTable(cur)
				if ctx.Err() != nil || !yield(*cur) {
					return
				}
				cur = nil
				continue
			}
			switch {
			case e.Type == EnterEvent && e.Node == token.CustomContainer && e.Tag == extTableRowTag:
				flushRow()
				row = []string{}
			case e.Type == LeaveEvent && e.Node == token.CustomContainer && e.Tag == extTableRowTag:
				flushRow()
			case e.Type == EnterEvent && e.Node == token.CustomLeaf && e.Tag == extTableCellTag:
				flushCell()
				inCell = true
				if len(cur.Alignment) < len(row)+1 {
					cur.Alignment = append(cur.Alignment, e.Align)
				}
			case e.Type == LeaveEvent && e.Node == token.CustomLeaf && e.Tag == extTableCellTag:
				flushCell()
			case inCell && (e.Type == TextEvent || e.Type == CodeEvent):
				cell.WriteString(e.Text)
			case inCell && e.Type == EnterEvent && (e.Node == token.SoftBreak || e.Node == token.HardBreak):
				cell.WriteByte('\n')
			case e.Type == EnterEvent && e.Node == token.CustomContainer && isTablePart(e):
				depth++
			case e.Type == LeaveEvent && e.Node == token.CustomContainer && isTablePart(e):
				if depth > 0 {
					depth--
				}
			}
		}
	}
}

func padTable(t *Table) {
	width := len(t.Alignment)
	for _, row := range t.Rows {
		if len(row) > width {
			width = len(row)
		}
	}
	for len(t.Alignment) < width {
		t.Alignment = append(t.Alignment, token.AlignDefault)
	}
	for i, row := range t.Rows {
		for len(row) < width {
			row = append(row, "")
		}
		t.Rows[i] = row
	}
}
