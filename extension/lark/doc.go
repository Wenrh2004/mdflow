// Package lark converts Markdown into Feishu/Lark document blocks.
//
// [Convert] returns the data object of the public docx API
// "Convert Markdown/HTML content into blocks"
// (POST /open-apis/docx/v1/documents/blocks/convert): first_level_block_ids,
// blocks, and block_id_to_image_urls. It does not call that API. Block fields
// follow the published block schema:
// https://open.feishu.cn/document/docs/docs/data-structure/block
//
// A fenced code block whose info string is mermaid is a code block
// (block_type 14). The published CodeLanguage enumeration has no Mermaid
// value, so language is omitted and the fence body is the code text. This
// package does not build whiteboard nodes and does not call Lark APIs.
//
// The core module does not import this package.
package lark
