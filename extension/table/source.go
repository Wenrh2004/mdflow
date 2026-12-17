package table

import (
	"strings"

	"github.com/Wenrh2004/mdflow/parser"
	"github.com/Wenrh2004/mdflow/token"
)

func finalisePositionedTable(s *parser.BlockState, header string, body, rest []string, aligns []token.Align) {
	end := len(body) + 1
	emit := func(op token.BlockOp, tag token.Tag, first, end int) {
		s.SetAccumulatorRange(first, end)
		s.Emit(token.BlockEvent{Type: op, Container: token.CustomContainer, Tag: tag})
	}
	emit(token.OpenBlock, tableTag, 0, end)
	emit(token.OpenBlock, tableHeadTag, 0, 1)
	emitPositionedRow(s, header, 0, aligns)
	emit(token.CloseBlock, tableHeadTag, 0, 1)
	if len(body) != 0 {
		emit(token.OpenBlock, tableBodyTag, 1, end)
		for i, row := range body {
			emitPositionedRow(s, row, i+1, aligns)
		}
		emit(token.CloseBlock, tableBodyTag, 1, end)
	}
	emit(token.CloseBlock, tableTag, 0, end)
	emitRemainder(s, rest, end)
}

func emitPositionedRow(s *parser.BlockState, row string, line int, aligns []token.Align) {
	// Skip block indentation. Keep the pipes and spacing between cells.
	rowStart := 0
	for rowStart < len(row) && (row[rowStart] == ' ' || row[rowStart] == '\t') {
		rowStart++
	}
	s.SetAccumulatorSlice(line, rowStart, len(row), nil)
	s.Emit(token.BlockEvent{Type: token.OpenBlock, Container: token.CustomContainer, Tag: tableRowTag})
	var cellBuf [8]string
	cells := splitRow(cellBuf[:0], row)
	// Same trim as splitRow. Unicode spaces such as NBSP stay in the cell;
	// skipping them here makes the cell search start past the bytes it looks for.
	cursor := rowStart
	if cursor < len(row) && row[cursor] == '|' {
		cursor++
	}
	for i, align := range aligns {
		cell := ""
		start := len(row)
		if i < len(cells) {
			cell = cells[i]
			// Find the next boundary in row order so identical and empty
			// cells remain distinct. The splitter also skips escaped pipes.
			end := cursor
			for end < len(row) && row[end] != '|' {
				if row[end] == '\\' && end+1 < len(row) {
					end++
				}
				end++
			}
			start = cursor + strings.Index(row[cursor:end], cell)
			cursor = min(len(row), end+1)
		}
		var omitted []int
		for at := 0; at+1 < len(cell); at++ {
			if cell[at] == '\\' && cell[at+1] == '|' {
				omitted = append(omitted, at)
				at++
			}
		}
		s.SetAccumulatorSlice(line, start, start+len(cell), omitted)
		s.Emit(token.BlockEvent{Type: token.LeafBlock, Leaf: token.Leaf{
			Node: token.CustomLeaf, Tag: tableCellTag, Content: unescapePipes(cell), Align: align, Header: line == 0,
		}})
	}
	s.SetAccumulatorSlice(line, rowStart, len(row), nil)
	s.Emit(token.BlockEvent{Type: token.CloseBlock, Container: token.CustomContainer, Tag: tableRowTag})
}
