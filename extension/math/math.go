// Package math implements opt-in Pandoc dollar math and backslash-delimited
// math for mdflow. The single-line forms are `$x$` and `\(x\)`. The display
// forms `$$x$$` and `\[x\]` may span lines within a paragraph. A line on its
// own containing only `$$` opens a fenced literal leaf.
//
// All forms carry literal content. The HTML renderer escapes the content and
// emits it as code, with a `<pre>` wrapper for the fenced form. It does not
// evaluate TeX.
package math

import (
	"html"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Wenrh2004/mdflow"
	"github.com/Wenrh2004/mdflow/extension"
	"github.com/Wenrh2004/mdflow/parser"
	"github.com/Wenrh2004/mdflow/renderer"
	"github.com/Wenrh2004/mdflow/token"
)

// Math spans are atomic. Fenced math is a literal leaf block.
var (
	mathTag        = token.NewAtomicTag("github.com/Wenrh2004/mdflow/extension/math.math")
	mathDisplayTag = token.NewAtomicTag("github.com/Wenrh2004/mdflow/extension/math.math_display")
	mathBlockTag   = token.NewTag("github.com/Wenrh2004/mdflow/extension/math.math_block")
)

// Math enables dollar and backslash math syntax and its HTML renderers.
var Math = extension.Capability{
	Name:   "math",
	Syntax: Syntax,
	Output: output,
}

// Syntax registers the math rules on p, independent of any renderer.
func Syntax(p *parser.RuleSet) {
	p.AddLeafRule(mathBlockRule{})
	p.AddContinuation(continueMathBlock)
	p.AddInlineRule(dollarMathRule{})
	// Try the backslash openers before the core escape and hard break rules.
	p.PrependInlineRule(backslashMathRule{})
}

// IsMath reports whether e is an inline math span, a display math span or a
// fenced math block.
func IsMath(e mdflow.Event) bool {
	return (e.Node == token.Custom && (e.Tag == mathTag || e.Tag == mathDisplayTag)) ||
		(e.Node == token.CustomLeaf && e.Tag == mathBlockTag)
}

// ---- inline math spans ----

type mathDelimiter int

const (
	inlineDollar mathDelimiter = iota
	displayDollar
	parenMath
	bracketMath
	mathDelimiterCount
)

var mathScanTag = token.NewTag("github.com/Wenrh2004/mdflow/extension/math.math.scan")

// A failed scan rules out a closer for later openers of the same kind up to
// the line ending, blank line or end of source that stopped the scan.
// Keeping the range per kind lets later paragraphs or lines scan independently.
type mathScanMemo struct {
	noClose [mathDelimiterCount]struct{ from, until int }
	// The second byte of an unmatched display opener stays literal too.
	dollarTail int
}

func (m *mathScanMemo) CloneInlineMemo() parser.InlineMemo {
	clone := *m
	return &clone
}

func scanMemo(s *parser.InlineState) *mathScanMemo {
	return s.Memo(mathScanTag, func() parser.InlineMemo { return new(mathScanMemo) }).(*mathScanMemo)
}

type dollarMathRule struct{}

func (dollarMathRule) Name() string     { return "math" }
func (dollarMathRule) Triggers() []byte { return []byte{'$'} }
func (dollarMathRule) Match(s *parser.InlineState) bool {
	src, start := s.Src(), s.Pos()+1
	if start >= len(src) {
		return false
	}
	memo := scanMemo(s)
	if start-1 == memo.dollarTail && memo.dollarTail != 0 {
		return false
	}
	if src[start] == '$' {
		if memo.match(s, displayDollar, "$$") {
			return true
		}
		memo.dollarTail = start
		return false
	}
	next, _ := utf8.DecodeRuneInString(src[start:])
	return !isMathSpace(next) && memo.match(s, inlineDollar, "$")
}

type backslashMathRule struct{}

func (backslashMathRule) Name() string     { return "math_backslash" }
func (backslashMathRule) Triggers() []byte { return []byte{'\\'} }
func (backslashMathRule) Match(s *parser.InlineState) bool {
	src, start := s.Src(), s.Pos()+1
	if start >= len(src) {
		return false
	}
	switch src[start] {
	case '(':
		return scanMemo(s).match(s, parenMath, `\)`)
	case '[':
		return scanMemo(s).match(s, bracketMath, `\]`)
	default:
		return false
	}
}

func (m *mathScanMemo) match(s *parser.InlineState, kind mathDelimiter, closer string) bool {
	src, pos := s.Src(), s.Pos()
	start := pos + len(closer)
	display := kind == displayDollar || kind == bracketMath
	miss := &m.noClose[kind]
	var end, width int
	if start >= miss.from && start < miss.until {
		s.AddWork(1)
		end = miss.until - 1
	} else {
		var found bool
		end, found = scanMathClose(src, start, closer, display)
		if found {
			width = len(closer)
			s.AddWork(end + width - start)
		} else {
			s.AddWork(min(end+1, len(src)) - start)
			miss.from, miss.until = start, end+1
		}
	}
	if width == 0 {
		if !s.Speculative() || end <= start {
			return false
		}
		if kind == inlineDollar {
			next, _ := utf8.DecodeRuneInString(src[start:])
			if unicode.IsDigit(next) {
				return false // leave a possible currency amount as prose
			}
		}
	}

	tag := mathTag
	if display {
		tag = mathDisplayTag
	}
	s.Emit(token.Inline{Node: token.Custom, Tag: tag, Text: src[start:end]})
	s.Advance(end + width - pos)
	return true
}

func scanMathClose(src string, start int, closer string, display bool) (int, bool) {
	blank := false
	for i := start; i < len(src); i++ {
		switch src[i] {
		case '\r', '\n':
			if !display || blank {
				return i, false
			}
			if src[i] == '\r' && i+1 < len(src) && src[i+1] == '\n' {
				i++
			}
			blank = true
			continue
		case ' ', '\t':
			continue
		}
		blank = false

		if strings.HasPrefix(src[i:], closer) && (closer != "$" || isDollarClose(src, i)) {
			return i, true
		}
		// Consume escaped backslashes in pairs so only an unescaped backslash
		// starts a closer or escapes a dollar.
		if src[i] == '\\' && i+1 < len(src) && (src[i+1] == '\\' || src[i+1] == '$') {
			i++
		}
	}
	return len(src), false
}

func isDollarClose(src string, pos int) bool {
	if pos+1 < len(src) && src[pos+1] >= '0' && src[pos+1] <= '9' {
		return false
	}
	prev, _ := utf8.DecodeLastRuneInString(src[:pos])
	return !isMathSpace(prev)
}

func isMathSpace(r rune) bool {
	return r == '\t' || r == '\n' || r == '\f' || r == '\r' || unicode.Is(unicode.Zs, r)
}

// ---- block: $$ ----

// mathBlockRule opens a `$$` fenced math block on a line that is exactly `$$`.
type mathBlockRule struct{}

func (mathBlockRule) Name() string       { return "math_block" }
func (mathBlockRule) StartBytes() []byte { return mathBlockStartBytes }

var mathBlockStartBytes = []byte{'$'}

func (mathBlockRule) InterruptsParagraph(in parser.Line) bool {
	line := in.Text
	return isMathBlockFence(line)
}
func (mathBlockRule) Open(s *parser.BlockState, in parser.Line) bool {
	line := in.Text
	if s.AccumulatorTag() == mathBlockTag {
		return false // an open block's lines are claimed by continueMathBlock
	}
	if !isMathBlockFence(line) {
		return false
	}
	s.StartLiteral(mathBlockTag)
	return true
}

// continueMathBlock folds one more line into the open math block, closing it on
// the terminating `$$`.
func continueMathBlock(s *parser.BlockState, in parser.Line) bool {
	line := in.Text
	if s.AccumulatorTag() != mathBlockTag {
		return false
	}
	if isMathBlockFence(line) {
		s.CloseLeafIncludingLine()
		return true
	}
	s.AppendLine(line)
	return true
}

func isMathBlockFence(line string) bool { return strings.TrimSpace(line) == "$$" }

// ---- output (HTML) ----

func output(r renderer.Renderer) {
	renderSpan := func(w renderer.Writer, t token.Inline) {
		w.WriteString(`<code class="language-math">`)
		w.WriteString(html.EscapeString(t.Text))
		w.WriteString("</code>")
	}
	renderer.RegisterCustom(r, mathTag, renderSpan)
	renderer.RegisterCustom(r, mathDisplayTag, renderSpan)
	renderer.RegisterCustomLeaf(r, mathBlockTag,
		func(w renderer.Writer, leaf token.Leaf, _ []token.Inline, _ renderer.Renderer) {
			w.WriteString(`<pre><code class="language-math">`)
			w.WriteString(html.EscapeString(leaf.Content))
			w.WriteString("</code></pre>\n")
		})
}
