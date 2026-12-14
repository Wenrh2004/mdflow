// Package lark converts Markdown into Feishu/Lark document blocks.
//
// [Convert] returns the data object of the public docx API
// "Convert Markdown/HTML content into blocks"
// (POST /open-apis/docx/v1/documents/blocks/convert): first_level_block_ids,
// blocks, and block_id_to_image_urls. It does not call that API. Block fields
// follow the published block schema:
// https://open.feishu.cn/document/docs/docs/data-structure/block
//
// A fenced code block whose info word is mermaid, plantuml, puml, or svg
// becomes a board block (block_type 43). The board BlockData is empty: token
// is read-only and assigned by the server, and width and height are optional.
// The fence body is returned separately as the request body of the whiteboard
// syntactic parse API
// (POST /open-apis/board/v1/whiteboards/:whiteboard_id/nodes/plantuml).
// Insert the board block first; after the server returns its token, submit
// the matching Whiteboards entry. That API is not called here, and this
// package does not build whiteboard nodes.
//
// The core module does not import this package.
package lark
