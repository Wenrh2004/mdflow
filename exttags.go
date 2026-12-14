package mdflow

import (
	internalrawhtml "github.com/Wenrh2004/mdflow/internal/rawhtml"
	"github.com/Wenrh2004/mdflow/token"
)

// Tags the bundled extensions allocate for themselves. NewTag is idempotent and
// paired, which is how those extensions allocate these names, so the core can
// recognise their events without importing their modules. Atomic tags are not
// allocated here: NewTag panics if the same name was registered with
// NewAtomicTag, and the raw-HTML inline tag already comes from that package.
var (
	rawInlineTag = internalrawhtml.InlineTag
	rawBlockTag  = internalrawhtml.BlockTag

	extTableTag     = token.NewTag("github.com/Wenrh2004/mdflow/extension/table.table")
	extTableHeadTag = token.NewTag("github.com/Wenrh2004/mdflow/extension/table.table_head")
	extTableBodyTag = token.NewTag("github.com/Wenrh2004/mdflow/extension/table.table_body")
	extTableRowTag  = token.NewTag("github.com/Wenrh2004/mdflow/extension/table.table_row")
	extTableCellTag = token.NewTag("github.com/Wenrh2004/mdflow/extension/table.table_cell")
	extStrikeTag    = token.NewTag("github.com/Wenrh2004/mdflow/extension/strikethrough.strikethrough")
)

func isTableNode(e Event) bool {
	return e.Node == token.CustomContainer && e.Tag == extTableTag
}

func isTablePart(e Event) bool {
	if e.Node == token.CustomLeaf {
		return e.Tag == extTableCellTag
	}
	if e.Node != token.CustomContainer {
		return false
	}
	switch e.Tag {
	case extTableTag, extTableHeadTag, extTableBodyTag, extTableRowTag:
		return true
	default:
		return false
	}
}
