# CJK-friendly Markdown

Enable CJK-friendly emphasis and soft line breaks with `cjk.Friendly`.

```go
import (
    "github.com/Wenrh2004/mdflow"
    "github.com/Wenrh2004/mdflow/extension/cjk"
)

p := mdflow.New(mdflow.WithExtensions(cjk.Friendly))
```

Pass `cjk.Emphasis` or `cjk.SoftBreak` to enable either feature on its own.
These capabilities are opt-in. The default CommonMark profile, `all.New()`,
`gfm.GFM` and Memos leave them disabled. The planned LLM profile should include
`cjk.Friendly` when it is implemented. [Issue #9](https://github.com/Wenrh2004/mdflow/issues/9)

## Emphasis

`cjk.Emphasis` applies the CJK-friendly flanking amendment. For example,
`**注意：**这是重点` renders as `<strong>注意：</strong>这是重点`. CJK
punctuation acts like ordinary text for flanking, and a CJK neighbour can also
allow emphasis next to ASCII punctuation, as in `中**!**文`. Underscores still
follow the intraword restrictions, including the exceptions for punctuation
next to the run. The rules recognise preceding non-emoji variation selectors,
ideographic variation selectors and fullwidth quotation sequences such as
`**“︁Git”︁**Hub`. [CJK-friendly amendment](https://github.com/tats-u/markdown-cjk-friendly/blob/main/specification.md)

Both capabilities recognise Hangul and characters with East Asian Width Wide,
Fullwidth or Halfwidth. Default-emoji-presentation characters such as `😀` are
excluded. Text-presentation symbols such as `〰` and `🈷` qualify. The width and
emoji presentation data come from Unicode 17.0.0.

## Soft line breaks

`cjk.SoftBreak` drops a soft line break between two CJK characters, so `中`
and `文` on consecutive lines in one paragraph render as `中文`. It ignores
trailing ASCII spaces and tabs trimmed by the parser. Other whitespace, such
as an ideographic space, stays in the text. Breaks next to Latin text and hard
breaks stay intact. Adjacency uses individual source code points, so a preceding
variation selector or a character reference spelling can keep a break that
would be suppressed next to a literal CJK character.

A suppressed break has no event and introduces no space in HTML, plain text or
image alt text. `EventsWithPositions` retains the byte ranges of the text on
either side, and the enclosing block range still covers the line ending.

The default profile passes all 652 CommonMark 0.31.2 examples. The same suite
passes with `cjk.Friendly` enabled. The official GitHub Flavored Markdown
profile still passes 661 of 670 cases, with nine documented emphasis
differences. GFM 0.29 emphasis compatibility is outside this extension's scope.
