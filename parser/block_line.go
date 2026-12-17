package parser

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// blockLine is a zero-copy view of the unconsumed part of one logical input
// line. column tracks CommonMark's four-column tab stops. pad is non-zero only
// when structural indentation consumes part of a tab; the tab's remaining
// visual columns then become ordinary spaces in the remainder.
type blockLine struct {
	raw    string
	off    int
	column int
	pad    uint8
}

func newBlockLine(raw string) blockLine { return blockLine{raw: raw} }

// lineFrom rebuilds the internal view of a public Line, keeping its column so
// tab stops stay absolute.
func lineFrom(l Line) blockLine { return blockLine{raw: l.Text, column: l.Column} }

// public is the rule-facing view of the remainder. A tab split by structural
// indentation materialises as spaces in Text, and Column is where they start.
func (l blockLine) public() Line { return Line{Text: l.Text(), Column: l.column} }

func tabWidth(column int) int { return 4 - column%4 }

// Text returns the visible remainder. The ordinary path is a substring of raw;
// only a tab split by structural indentation needs a tiny materialisation.
func (l blockLine) Text() string {
	if l.pad == 0 {
		return l.raw[l.off:]
	}
	return "   "[:l.pad] + l.raw[l.off:]
}

func (l blockLine) peek() (byte, bool) {
	if l.pad > 0 {
		return ' ', true
	}
	if l.off >= len(l.raw) {
		return 0, false
	}
	return l.raw[l.off], true
}

func (l blockLine) consumeByte(want byte) (blockLine, bool) {
	c, ok := l.peek()
	if !ok || c != want {
		return l, false
	}
	if l.pad > 0 {
		l.pad--
	} else {
		l.off++
	}
	l.column++
	return l, true
}

// consumeIndent consumes at most columns visual columns of spaces or tabs.
func (l blockLine) consumeIndent(columns int) blockLine {
	consumed := 0
	for consumed < columns {
		if l.pad > 0 {
			l.pad--
			l.column++
			consumed++
			continue
		}
		if l.off >= len(l.raw) {
			break
		}
		switch l.raw[l.off] {
		case ' ':
			l.off++
			l.column++
			consumed++
		case '\t':
			width := tabWidth(l.column)
			take := min(width, columns-consumed)
			l.off++
			l.column += take
			consumed += take
			if take < width {
				l.pad = uint8(width - take)
			}
		default:
			return l
		}
	}
	return l
}

func (l blockLine) leadingIndent() int {
	start := l.column
	for {
		if l.pad > 0 {
			l.column += int(l.pad)
			l.pad = 0
			continue
		}
		if l.off >= len(l.raw) {
			return l.column - start
		}
		switch l.raw[l.off] {
		case ' ':
			l.off++
			l.column++
		case '\t':
			l.off++
			l.column += tabWidth(l.column)
		default:
			return l.column - start
		}
	}
}

// consumeLeadingUpTo3 consumes leading spaces and tabs up to 3 visual columns.
// If indentation reaches 4 or more columns, it stops without splitting a tab
// and returns ok == false.
func (l blockLine) consumeLeadingUpTo3() (rest blockLine, indent int, ok bool) {
	if l.pad > 0 {
		indent = int(l.pad)
		l.column += indent
		l.pad = 0
		if indent > 3 {
			return l, indent, false
		}
	}
	for l.off < len(l.raw) {
		switch l.raw[l.off] {
		case ' ':
			l.off++
			l.column++
			indent++
			if indent > 3 {
				return l, indent, false
			}
		case '\t':
			width := tabWidth(l.column)
			l.off++
			l.column += width
			indent += width
			if indent > 3 {
				return l, indent, false
			}
		default:
			return l, indent, true
		}
	}
	return l, indent, true
}

// leadRest strips leading spaces and tabs in one pass, returning the
// remainder, visual indentation consumed, and the dispatch byte (0 for blank
// lines or non-space/non-tab whitespace such as \v, \f, or Unicode space).
func (l blockLine) leadRest() (rest blockLine, indent int, first byte) {
	if l.pad > 0 {
		indent = int(l.pad)
		l.column += indent
		l.pad = 0
	}
	for l.off < len(l.raw) {
		switch l.raw[l.off] {
		case ' ':
			l.off++
			l.column++
			indent++
		case '\t':
			width := tabWidth(l.column)
			l.off++
			l.column += width
			indent += width
		default:
			c := l.raw[l.off]
			if c < utf8.RuneSelf {
				if c == '\v' || c == '\f' {
					return l, indent, 0
				}
			} else if r, _ := utf8.DecodeRuneInString(l.raw[l.off:]); unicode.IsSpace(r) {
				return l, indent, 0
			}
			return l, indent, c
		}
	}
	return l, indent, 0
}

// lead reports CommonMark indentation and the byte used for rule dispatch.
// Zero means no reliable marker. Some extensions trim more than spaces
// and tabs, so they must still see a line beginning with other whitespace.
func (l blockLine) lead() (indent int, first byte) {
	_, indent, first = l.leadRest()
	return indent, first
}

func (l blockLine) blank() bool {
	for i := l.off; i < len(l.raw); i++ {
		if l.raw[i] != ' ' && l.raw[i] != '\t' {
			return false
		}
	}
	return true
}

func (l blockLine) trimRightSpaceTab() string {
	return strings.TrimRight(l.Text(), " \t")
}

// afterExtensionRemainder preserves column state when an existing public
// ContainerRule returns a suffix of the string it received. A rule that builds
// an unrelated string keeps its historical behaviour through the fallback.
func (l blockLine) afterExtensionRemainder(before, rest string) blockLine {
	if len(rest) > len(before) || !strings.HasSuffix(before, rest) {
		return newBlockLine(rest)
	}
	removed := len(before) - len(rest)
	// A suffix beginning in the middle of a UTF-8 encoding is not a meaningful
	// column-preserving view. Keep the public rule's historical returned string
	// in that unusual case rather than inventing a partial-rune column.
	if !utf8.ValidString(before[:removed]) {
		return newBlockLine(rest)
	}
	return l.consumeVisibleBytes(removed)
}

func (l blockLine) consumeVisibleBytes(n int) blockLine {
	for n > 0 {
		if l.pad > 0 {
			take := min(n, int(l.pad))
			l.pad -= uint8(take)
			l.column += take
			n -= take
			continue
		}
		if l.off >= len(l.raw) {
			break
		}
		if l.raw[l.off] == '\t' {
			l.column += tabWidth(l.column)
			l.off++
			n--
			continue
		}
		_, size := utf8.DecodeRuneInString(l.raw[l.off:])
		l.off += size
		l.column++
		n -= size
	}
	return l
}
