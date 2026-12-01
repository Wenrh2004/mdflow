# Math

Enable `math.Math` with `mdflow.New(mdflow.WithExtensions(math.Math))`.
`memos.Memos` and `all.New()` include this capability. The default CommonMark
profile, `mdflow.New()`, leaves math disabled.

Inline `$…$` follows Pandoc's dollar rules. The opening dollar must be followed
by a non-space character, and the first unescaped closing dollar preceded by a
non-space character and followed by no digit ends the span. Thus `$5$` is math
and `cost $5 and $10` stays prose. Escape a dollar as `\$` to keep it from acting
as a delimiter. [Pandoc `tex_math_dollars`](https://pandoc.org/MANUAL.html#extension-tex_math_dollars)

`$…$` and `\(…\)` stay within a single line. Display math `$$…$$` and `\[…\]`
can span lines within one paragraph, with no blank line before the closer.
Unmatched span delimiters stay literal, subject to normal Markdown escaping
(for example, an unmatched `\[` becomes `[` in the output).

A line containing only `$$` after trimming opens a fenced literal leaf that
closes on another such line. Spans render as `<code class="language-math">…</code>`.
Fenced math retains `<pre><code class="language-math">…</code></pre>`.
The renderer HTML-escapes the formula and does no TeX evaluation.
