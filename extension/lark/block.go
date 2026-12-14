package lark

// Block types from the published BlockType enumeration.
// https://open.feishu.cn/document/docs/docs/data-structure/block
const (
	BlockText           = 2
	BlockHeading1       = 3
	BlockHeading2       = 4
	BlockHeading3       = 5
	BlockHeading4       = 6
	BlockHeading5       = 7
	BlockHeading6       = 8
	BlockBullet         = 12
	BlockOrdered        = 13
	BlockCode           = 14
	BlockQuote          = 15
	BlockTodo           = 17
	BlockDivider        = 22
	BlockImage          = 27
	BlockTable          = 31
	BlockTableCell      = 32
	BlockQuoteContainer = 34
	BlockBoard          = 43
)

// Values for the whiteboard syntactic parse request.
// https://open.feishu.cn/document/ukTMukTMukTM/uUDN04SN0QjL1QDN/board-v1/whiteboard-node/create_plantuml
const (
	// SyntaxPlantUML is syntax_type 1, "Plantuml analysis".
	SyntaxPlantUML = 1
	// SyntaxMermaid is syntax_type 2, "Mermaid analysis".
	SyntaxMermaid = 2
	// SyntaxSVG is syntax_type 3. The public parse-API enumeration lists only
	// 0, 1, and 2. The official CLI sends 3 for SVG on that same endpoint.
	SyntaxSVG = 3
	// DiagramAuto is diagram_type 0. Mermaid passes 0, and 0 auto-detects
	// PlantUML. SVG has no separate diagram kind in that enumeration.
	DiagramAuto = 0
	// BoardStyleNodes is style_type 1, "artboard style": the server parses
	// the syntax into whiteboard nodes. style_type 2 is documented as
	// PlantUML-only ("classic style"), so every fence here uses 1.
	BoardStyleNodes = 1
)

// Align values from the published Align enumeration.
const (
	AlignLeft   = 1
	AlignCenter = 2
	AlignRight  = 3
)

// Document is the data object returned by the convert API.
// Block ids are local placeholders. The create-nested-blocks API accepts any
// unique temporary id and replaces it with a server id.
type Document struct {
	FirstLevelBlockIDs []string        `json:"first_level_block_ids"`
	Blocks             []Block         `json:"blocks"`
	BlockIDToImageURLs []BlockImageURL `json:"block_id_to_image_urls,omitempty"`
}

// BlockImageURL is one entry of block_id_to_image_urls.
type BlockImageURL struct {
	BlockID  string `json:"block_id"`
	ImageURL string `json:"image_url"`
}

// Block is one published document block.
// Only the BlockData field that matches BlockType is set.
type Block struct {
	BlockID   string   `json:"block_id"`
	ParentID  string   `json:"parent_id"`
	Children  []string `json:"children,omitempty"`
	BlockType int      `json:"block_type"`

	Text           *Text           `json:"text,omitempty"`
	Heading1       *Text           `json:"heading1,omitempty"`
	Heading2       *Text           `json:"heading2,omitempty"`
	Heading3       *Text           `json:"heading3,omitempty"`
	Heading4       *Text           `json:"heading4,omitempty"`
	Heading5       *Text           `json:"heading5,omitempty"`
	Heading6       *Text           `json:"heading6,omitempty"`
	Bullet         *Text           `json:"bullet,omitempty"`
	Ordered        *Text           `json:"ordered,omitempty"`
	Code           *Text           `json:"code,omitempty"`
	Quote          *Text           `json:"quote,omitempty"`
	Todo           *Text           `json:"todo,omitempty"`
	Divider        *Divider        `json:"divider,omitempty"`
	Image          *Image          `json:"image,omitempty"`
	Table          *Table          `json:"table,omitempty"`
	TableCell      *TableCell      `json:"table_cell,omitempty"`
	QuoteContainer *QuoteContainer `json:"quote_container,omitempty"`
	Board          *Board          `json:"board,omitempty"`
}

// Text is the BlockData of page, text, heading, bullet, ordered, code, quote,
// and todo blocks.
type Text struct {
	Style    *TextStyle    `json:"style,omitempty"`
	Elements []TextElement `json:"elements"`
}

// TextStyle is the published text style.
type TextStyle struct {
	Align    int    `json:"align,omitempty"`
	Folded   *bool  `json:"folded,omitempty"`
	Language int    `json:"language,omitempty"`
	Wrap     *bool  `json:"wrap,omitempty"`
	Done     *bool  `json:"done,omitempty"`
	Sequence string `json:"sequence,omitempty"`
}

// TextElement is one element. This package only produces text_run elements.
type TextElement struct {
	TextRun *TextRun `json:"text_run,omitempty"`
}

// TextRun is a text_run element.
type TextRun struct {
	Content          string            `json:"content"`
	TextElementStyle *TextElementStyle `json:"text_element_style,omitempty"`
}

// TextElementStyle is the published inline style.
// Link.URL is percent-encoded, as the schema requires.
type TextElementStyle struct {
	Bold          bool  `json:"bold"`
	Italic        bool  `json:"italic"`
	Strikethrough bool  `json:"strikethrough"`
	Underline     bool  `json:"underline"`
	InlineCode    bool  `json:"inline_code"`
	Link          *Link `json:"link,omitempty"`
}

// Link is a hyperlink. The schema publishes url and no title.
type Link struct {
	URL string `json:"url"`
}

// Divider is the empty BlockData of a divider block.
type Divider struct{}

// Image is the BlockData of an image block.
// Token is read-only. Width and height are left unset: the convert API fills
// them after it fetches the image, and this package does not fetch it.
// The source URL is recorded in [Document.BlockIDToImageURLs].
type Image struct {
	Token   string   `json:"token,omitempty"`
	Width   int      `json:"width,omitempty"`
	Height  int      `json:"height,omitempty"`
	Align   int      `json:"align,omitempty"`
	Caption *Caption `json:"caption,omitempty"`
}

// Caption is an image caption. The schema publishes a plain string.
type Caption struct {
	Content string `json:"content,omitempty"`
}

// Table is the BlockData of a table block.
// merge_info and column_width are omitted. merge_info is read-only and
// system-generated, and the convert API's notes say to remove it before
// creating nested blocks. column_width has no published default.
type Table struct {
	Cells    []string       `json:"cells"`
	Property *TableProperty `json:"property,omitempty"`
}

// TableProperty is the published table property this package fills.
// HeaderRow follows the schema (the first row is a header). The published
// convert-response example leaves header_row false for its sample Markdown
// table; this package follows the field's definition.
type TableProperty struct {
	RowSize      int  `json:"row_size"`
	ColumnSize   int  `json:"column_size"`
	HeaderRow    bool `json:"header_row"`
	HeaderColumn bool `json:"header_column"`
}

// TableCell is the empty BlockData of a table cell.
// Cell text is a child text block.
type TableCell struct{}

// QuoteContainer is the empty BlockData of a quote container.
// A blockquote whose only child is a paragraph is a quote block instead.
type QuoteContainer struct{}

// Board is the published BlockData of a board block (block_type 43).
// Token is read-only and generated when a board is created. Width and height
// are optional and are calculated by the client when omitted. A local
// conversion therefore leaves every field unset.
type Board struct {
	Token  string `json:"token,omitempty"`
	Align  int    `json:"align,omitempty"`
	Width  int    `json:"width,omitempty"`
	Height int    `json:"height,omitempty"`
}

// WhiteboardSyntax is the JSON body of the whiteboard syntactic parse API
// for one diagram fence. BlockID selects the local board block and is not
// part of that body. whiteboard_id is a path parameter the server assigns
// when the board exists; this package does not invent one.
type WhiteboardSyntax struct {
	BlockID      string `json:"-"`
	PlantUMLCode string `json:"plant_uml_code"`
	StyleType    int    `json:"style_type"`
	SyntaxType   int    `json:"syntax_type"`
	DiagramType  int    `json:"diagram_type"`
}

// Result is a local conversion.
// Document matches the convert API's data object.
// Whiteboards is not a field of that object. Each entry is the parse request
// for one board block, sent after that block's server token exists.
type Result struct {
	Document    Document
	Whiteboards []WhiteboardSyntax
}
