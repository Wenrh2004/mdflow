# Changelog

All notable changes to mdflow are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project follows [Semantic Versioning](https://semver.org/spec/v2.0.0.html).
Before v1.0.0 the exported API may change in any release; see
[API stability (v0.x)](README.md#api-stability-v0x).

No version has been tagged. The entry below is the upcoming first release.
The date is filled in when `v0.1.0` is tagged. There is no previous release
to diff against.

## [0.1.0] - Unreleased

First official release of the library as it exists in this tree. Published
modules are versioned and tagged in lockstep. Every module declares `go 1.26.0`.
The `bench` module is not published.

### Added

- Opt-in `ai` module for model transcripts. `ai.New` composes citations,
  reasoning containers, GFM, CJK, math and footnotes. `ai.Stream` enables
  `SealUndefinedReferencesAfter(1)` for incremental answers.
- `extension/container` supports strip, details and tagged events.
  `extension/citation` handles numeric and fullwidth citations.
  Extension authors can use `BlockState.PushDelimitedContainer`,
  `CloseDelimitedContainer` and `EndsDelimitedContainer` for block markers,
  and `InlineState.MarkSpan`, `Suppress` and `InlineRules.IsTrigger` for
  inline markers, omitted bytes and conservative streaming boundaries.
- Streaming CommonMark parser for Go with a chainable API and no third-party
  dependencies in the core module. Parsing emits a flat
  `Enter` / `Leave` / `Text` / `Code` event stream (the pulldown-cmark model)
  and does not build a syntax tree.
- Default profile, `mdflow.New`: complete CommonMark 0.31.2, including ATX and
  setext headings, paragraphs, thematic breaks, indented and fenced code,
  blockquotes, tight and loose lists, lazy continuation, link reference
  definitions, entities, tabs, emphasis and strong, code spans, links and
  images, autolinks, and hard and soft breaks. Raw HTML blocks and inlines are
  recognised through `extension/rawhtml` and escaped on output.
  `rawhtml.WithUnsafeHTML` emits that HTML verbatim. With verbatim raw HTML,
  the official CommonMark 0.31.2 examples match 652/652. `rawhtml.WithFilteredHTML`
  emits raw HTML verbatim except the opening `<` of `title`, `textarea`,
  `style`, `xmp`, `iframe`, `noembed`, `noframes`, `script`, and `plaintext`.
- One-shot helpers `HTML`, `Render`, and `Events`, plus an immutable `Parser`
  that is safe to share across goroutines. `Builder` is the wiring path;
  `New` and `NewWith` delegate to it. Derivation methods `With`,
  `WithExtensions`, `Transform`, `Map`, `Filter`, `Reject`, and `Tap` return a
  new parser. Middleware helpers are `ShiftHeadings`, `RewriteLinks`,
  `MapText`, `Drop`, and `Unwrap`. Sequence combinators live in `iterx`
  (`Map`, `FilterMap`, `Filter`, `Reject`, `TakeWhile`, `Take`, `Reduce`,
  `Each`, `Count`, `Find`, `Compose`). `Text` and `Headings` fold a document
  in one pass. `CodeBlocks` yields fenced and indented code blocks, including
  an unclosed final fence, with language, info, meta and source range.
  `Parser.Tables` yields GFM tables as cell text plus alignment when the
  table extension is enabled. `Chunks` splits a document along its heading
  hierarchy under a pluggable token budget without cutting a code block or
  table. `Markdown` serialises events back to Markdown, and `Mdast` exports
  mdast-compatible JSON. `EventsWithPositions` and `LineCol` report half-open byte
  ranges and 1-based line and byte column. Context-cancellable and `[]byte`
  entry points sit beside the string API.
- Incremental input. `Parser.Stream` returns HTML that has become final from
  `Feed`, a not-yet-closed preview from `Provisional`, and the tail from
  `Finish`. `Blocked` reports an unresolved reference label that is holding
  output. `SealUndefinedReferencesAfter` is the opt-in policy that seals a
  still-undefined shortcut reference as literal text. `SpeculativeTail`
  completes some open inline spans in the preview only. `NewWriter` is the
  same stream as an `io.WriteCloser`. `PatchStream` emits an incremental HTML
  patch list (`open`, `append`, `patch`, `close`, `replaceTail`) with stable
  block ids. `MarshalPatches` encodes the list as one JSON array, and
  `ApplyPatches` folds a batch back into HTML. With text or
  leaf overrides, patches carry rendered blocks at `Stream` commit boundaries.
  `renderer.HeadingSlugPolicy` lets extensions reserve fragment namespaces
  before the per-document `Slugger` resolves duplicates.
- HTML renderer (`renderer/html`), including XHTML void elements by default
  and `WithHTML5` for unclosed `<br>`, `<hr>`, and `<img>`. `OverrideLeaf`
  replaces a built-in leaf block (a code-block highlighter, for example) the
  way `OverrideNode` replaces an inline. `WithHeadingIDs` writes a
  de-duplicated `Slugify` fragment on each heading; `Heading.ID` and `TOC`
  use the same fragments. The default profile does not add ids. Plain-text
  renderer (`renderer/text`) implements the renderer floor and does not host
  custom nodes. `WithSafeLinks` restricts link and image destinations to
  `http`, `https`, `mailto`, `tel`, and relative references, after entity
  decoding. `WithURLPolicy` and `html.AllowImageHosts` vet destinations;
  a refused image is rendered as its alt text.
- Optional `parser.BlockStart` and `parser.ParagraphRewriter` describe block
  starts and paragraph rewrites. `RuleSet.ClassifyDocumentLine` and
  `PlainLiteral` support direct HTML output for proven literal regions.
  Undeclared extensions keep the ordinary block parser.
- Reference-expansion and GFM table-padding budgets keep output linear in the
  input (cmark's `max(input, 100 KiB)` expansion floor, and cmark-gfm's limit
  of 512 Ki synthesised table cells).
- Extension seam: `extension.Extension`, `Capability`, and `Set`, with syntax
  and output registered together. Custom nodes use `token.Custom`,
  `token.CustomLeaf`, and `token.CustomContainer` plus a `token.Tag` from
  `token.NewTag` or `token.NewAtomicTag`. Rule authors use the exported
  `parser` types (`RuleSet`, `BlockState`, `InlineState`, `ContainerRule`,
  `LeafRule`, `InlineRule`, and the document-definition seam). A new output
  format implements `renderer.Renderer`; custom nodes and cloning are optional
  capabilities.
- Optional `parser.FastPathBypass` allows an inline rule to exclude matches in
  plain prose. Optional `parser.TriggerFinder` lets a rule skip impossible
  starts within mixed markup. GFM autolinks use this to find email candidates.
  `parser.SkippableInlineRule` lets rules without side effects opt out of
  inline parsing during `CodeBlocks` extraction. Middleware still sees events.
- `Render` and `RenderContext` report write errors from direct renderer sinks.
  Short writes with no error return `io.ErrShortWrite`, including in `NewWriter`.
- Official GFM 0.29 syntax via `gfm.GFM`: tables (including alignment,
  escaped pipes, and a pipeless continuation row), strikethrough of one or
  two matching tildes (three or more stay literal; output is `<del>`), task
  lists (`<input type="checkbox" disabled>`), and autolink literals (`www.`,
  `http://`, `https://`, `ftp://`, and email addresses). The bundle also
  selects the GFM 0.29 emphasis policy, which flattens a strong span directly
  inside another strong span. The pinned GFM 0.29 suite
  (`extension/gfm/testdata`, cmark-gfm `0.29.0.gfm.13`) matches all 670
  enabled examples. Two examples in that file are marked disabled.
- `all.New`: CommonMark 0.31.2 emphasis (nested strong spans kept), the four
  GFM syntax extensions, GitHub alerts, GitHub footnotes, and the Memos
  bundle. Alerts are `[!NOTE]`, `[!TIP]`, `[!IMPORTANT]`, `[!WARNING]`, and
  `[!CAUTION]` on a top-level blockquote, rendered as
  `div.markdown-alert`. Footnotes are `[^label]` references and definitions.
  Alerts and footnotes are not part of `gfm.GFM` or the official GFM 0.29
  suite.
- Memos flavours, also importable alone and bundled by `memos.Memos`:
  - `math.Math` — Pandoc dollar rules, `\(...\)` and `\[...\]`, and fenced
    `$$` blocks. Spans render as `<code class="language-math">`; fenced math
    as `<pre><code class="language-math">`. No TeX evaluation.
  - `hashtag.Hashtag` — `#tag` as `<span class="tag">`.
  - `typography.Typography` — `==highlight==` (`<mark>`), `~subscript~`
    (`<sub>`), `^superscript^` (`<sup>`), `||spoiler||`
    (`<details><summary>`). Bodies are parsed recursively and do not span
    lines.
  - `resource.Resource` — `[[name]]` and `[[name?params]]` as
    `<span class="reference">`, and a whole line `![[...]]` as
    `<div class="embed">`.
- Opt-in `cjk.Friendly` (`cjk.Emphasis` and `cjk.SoftBreak`). Emphasis follows
  the CJK-friendly flanking amendment. A soft break between two CJK characters
  is dropped. `mdflow.New`, `gfm.GFM`, `memos.Memos`, and `all.New` leave it
  disabled. Unicode width and emoji-presentation data are from Unicode 17.0.0.
- Opt-in `extension/lark`. `lark.Convert` writes Feishu/Lark document blocks
  in the public docx block schema. A fenced `mermaid`, `plantuml`, `puml`, or
  `svg` block becomes a board block (`block_type` 43) plus the whiteboard
  syntactic-parse request body. Insert the board first, then submit that body
  with the token the server assigns. The module does not call Lark APIs and
  does not expand the diagram into whiteboard nodes. The core module does not
  import it.

### Security

- Recognised raw HTML is escaped unless the caller opts into verbatim or
  tag-filtered output. Link and image URI schemes are not filtered unless
  `WithSafeLinks` or `WithURLPolicy` is set. Both are part of the v0.1.0
  profile described above.

## API stability

[API stability (v0.x)](README.md#api-stability-v0x) is the rule for callers
before v1.0.0. Any v0 release, including a patch, may change the exported API.
`scripts/api-report.sh` runs `gorelease` against the latest tag, prints
incompatible changes, and still succeeds while the major version is 0. From
v1.0.0 that same incompatible change fails the check. There is no tag yet, so
the report skips every module. `internal/`, `bench`, and unexported names are
not an API. `Provisional` and `SpeculativeTail` are previews. Every module
declares `go 1.26.0`; that directive is not a promise that the minimum stays
there.
