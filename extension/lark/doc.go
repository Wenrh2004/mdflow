// Package lark converts Markdown into Feishu/Lark document blocks.
//
// [Convert] returns the data object of the public docx API
// "Convert Markdown/HTML content into blocks"
// (POST /open-apis/docx/v1/documents/blocks/convert): first_level_block_ids,
// blocks, and block_id_to_image_urls. It does not call that API. Block fields
// follow the published block schema:
// https://open.feishu.cn/document/docs/docs/data-structure/block
//
// A fenced code block whose info string is mermaid becomes a board block
// (block_type 43). The board BlockData is left empty: token is read-only and
// assigned by the server, and width and height are optional. The Mermaid
// source is returned separately as the request body of the whiteboard
// syntactic parse API
// (POST /open-apis/board/v1/whiteboards/:whiteboard_id/nodes/plantuml,
// syntax_type 2, diagram_type 0). That API is not called. The published
// whiteboard node schema
// (https://open.feishu.cn/document/docs/board-v1/data-structure) does not
// define how a Mermaid statement maps onto node fields, and the parse API
// returns a created node id rather than that mapping, so this package does
// not emit whiteboard nodes.
//
// The core module does not import this package.
package lark
