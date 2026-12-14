# Lark

`lark.Convert` turns Markdown into Feishu/Lark document blocks. It is its own
module. The core module does not import it, and `all.New` does not enable it.

```go
result := lark.Convert(src)
document, err := json.Marshal(result.Document)
```

`result.Document` is the data object of
[Convert Markdown/HTML content into blocks](https://open.feishu.cn/document/ukTMukTMukTM/uUDN04SN0QjL1QDN/document-docx/docx-v1/document/convert)
(`first_level_block_ids`, `blocks`, `block_id_to_image_urls`). Block fields
follow the published
[block schema](https://open.feishu.cn/document/docs/docs/data-structure/block).
Block ids are local placeholders (`b1`, `b2`, …). The package does not call
Lark or Feishu APIs.

The parser is CommonMark 0.31.2 plus GFM tables, strikethrough, and task
lists. It keeps CommonMark emphasis. `ConvertEvents` accepts a stream from
another parser.

## Blocks

| Markdown | Block |
| --- | --- |
| Paragraph | text (`block_type` 2) |
| ATX and setext headings 1–6 | heading1–heading6 (3–8) |
| Bullet item | bullet (12) |
| Ordered item | ordered (13), `style.sequence` `"1"` / `"3"` / `"auto"` |
| Task item | todo (17), `style.done` |
| Fenced or indented code | code (14), `style.language` when the info string names a published `CodeLanguage` |
| Thematic break | divider (22), empty BlockData |
| Blockquote of one paragraph | quote (15) |
| Any other blockquote | quote_container (34), empty BlockData, children are the inner blocks |
| Image on its own, or an inline image | image (27). The URL is `block_id_to_image_urls`. Alt text is `caption.content` |
| GFM table | table (31) and table_cell (32). Cell text is a child text block. `header_row` is true |

Nested list items are children of the parent item. There is no list container
in the schema. `parent_id` is the parent block id from the schema. The
published convert-response example leaves `parent_id` empty and relies on
`children`.

A code info string is the first word, compared case-insensitively with the
published `CodeLanguage` labels and usual Markdown aliases of those labels
(`js`, `ts`, `py`, `go`/`golang`, `sh`, `yml`, …). Anything else, including a
label the enumeration does not publish, omits `language`. It is not reported
as PlainText.

## Mermaid

A fenced code block whose info word is `mermaid` (any case) is a code block,
`block_type` 14. The fence body is the code text, with one trailing newline
removed, the same as any other fence. The published `CodeLanguage` enumeration
has no Mermaid value, so `style.language` is omitted. It is not reported as
PlainText, and this package does not emit a board block.

## Gaps

The published block schema does not list a code language for Mermaid, so the
diagram source stays in the code block. This package does not call Lark APIs.

Other gaps:

- Image `token`, `width`, and `height` are left unset. The convert API fills
  the pixel size after fetching the image. The URL is only in
  `block_id_to_image_urls`. `TextElement` has no image, so an inline image is
  a sibling image block, or a child of a list item.
- Link titles are dropped. `link` publishes `url` only, percent-encoded.
- Image titles are dropped. `caption.content` is the alt text, which is a
  plain string, so emphasis in the alt is flattened.
- Table `merge_info` and `column_width` are omitted. `merge_info` is
  system-generated and read-only on create, and the convert API says to
  remove it before creating nested blocks. `column_width` has no published
  default. The convert example sets `header_row` false for a Markdown table;
  the schema defines that flag as "first row is a header", so a GFM table
  sets it true.
- `content_type` `"html"` is not implemented. Recognised raw HTML in Markdown
  is kept as text.
- Autolink literals are not enabled. Headings stop at 6. An ordered task item
  becomes a todo block, and todo style has no `sequence`.
