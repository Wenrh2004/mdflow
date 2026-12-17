package parser

import (
	"unicode"
	"unicode/utf8"

	"github.com/Wenrh2004/mdflow/token"
)

func scanEmphasisFlanking(src string, start, length int, delimiter byte, policy EmphasisPolicy) (canOpen, canClose bool) {
	end := start + length
	beforeSpace, beforePunct := true, false
	if start > 0 {
		if b := src[start-1]; b < utf8.RuneSelf {
			cls := asciiCharClass[b]
			beforeSpace = cls&asciiSpaceBit != 0
			beforePunct = cls&asciiPunctBit != 0
		} else {
			r, _ := utf8.DecodeLastRuneInString(src[:start])
			beforeSpace = isUnicodeWhitespace(r)
			beforePunct = isEmphasisPunctuation(r, policy)
		}
	}
	afterSpace, afterPunct := true, false
	if end < len(src) {
		if b := src[end]; b < utf8.RuneSelf {
			cls := asciiCharClass[b]
			afterSpace = cls&asciiSpaceBit != 0
			afterPunct = cls&asciiPunctBit != 0
		} else {
			r, _ := utf8.DecodeRuneInString(src[end:])
			afterSpace = isUnicodeWhitespace(r)
			afterPunct = isEmphasisPunctuation(r, policy)
		}
	}

	leftFlanking := !afterSpace && (!afterPunct || beforeSpace || beforePunct)
	rightFlanking := !beforeSpace && (!beforePunct || afterSpace || afterPunct)
	if delimiter == '_' {
		return leftFlanking && (!rightFlanking || beforePunct),
			rightFlanking && (!leftFlanking || afterPunct)
	}
	return leftFlanking, rightFlanking
}

func isUnicodeWhitespace(r rune) bool {
	return r == '\t' || r == '\n' || r == '\f' || r == '\r' || unicode.Is(unicode.Zs, r)
}

func isEmphasisPunctuation(r rune, policy EmphasisPolicy) bool {
	if policy == EmphasisPolicyGFM029 {
		return (r < utf8.RuneSelf && isASCIIPunct(byte(r))) || unicode.IsPunct(r)
	}
	return unicode.IsPunct(r) || unicode.IsSymbol(r)
}

// processEmphasis is CommonMark's delimiter-stack procedure. Arena indices are
// stable even when inserting the flat open/close tokens, while openersBottom
// prevents repeated failed backward searches from becoming quadratic.
//
// The returned work count includes delimiter visits, opener probes and stack
// removals. It is used only by deterministic complexity tests.
func processEmphasis(s *InlineState, stackBottom int) int {
	current := s.delimiterHead
	if stackBottom != noInlineIndex {
		current = s.delimiters[stackBottom].next
	}
	if current == noInlineIndex {
		return 0
	}

	// Slots are '*', '_' and any other delimiter byte. Strikethrough is the
	// only other byte; a second extension character would need its own slot,
	// because a shared floor can hide one character's opener behind the other.
	var openersBottom [3][3][2]int
	for charIndex := range openersBottom {
		for mod := range openersBottom[charIndex] {
			for both := range openersBottom[charIndex][mod] {
				openersBottom[charIndex][mod][both] = stackBottom
			}
		}
	}

	work := 0
	for current != noInlineIndex {
		work++
		closer := &s.delimiters[current]
		if closer.removed || !closer.canClose {
			current = closer.next
			continue
		}

		charIndex := delimiterCharIndex(closer.char)
		bothIndex := 0
		if closer.canOpen {
			bothIndex = 1
		}
		bottom := openersBottom[charIndex][closer.original%3][bothIndex]

		openerIndex := closer.prev
		for openerIndex != noInlineIndex && openerIndex > bottom {
			work++
			opener := &s.delimiters[openerIndex]
			if opener.canOpen && opener.char == closer.char && !violatesRuleOfThree(opener, closer) {
				break
			}
			openerIndex = opener.prev
		}

		if openerIndex == noInlineIndex || openerIndex <= bottom {
			openersBottom[charIndex][closer.original%3][bothIndex] = closer.prev
			next := closer.next
			if !closer.canOpen {
				s.removeDelimiter(current)
				work++
			}
			current = next
			continue
		}

		opener := &s.delimiters[openerIndex]
		s.pairEmphasis(opener, closer)

		for between := opener.next; between != current; {
			next := s.delimiters[between].next
			s.removeDelimiter(between)
			work++
			between = next
		}

		if opener.count == 0 {
			s.removeItem(opener.item)
			s.removeDelimiter(openerIndex)
			work++
		}
		if closer.count == 0 {
			next := closer.next
			s.removeItem(closer.item)
			s.removeDelimiter(current)
			work++
			current = next
		}
		// A partially consumed closer stays current: the remaining delimiter
		// may close another, outer emphasis span.
	}

	return work
}

func delimiterCharIndex(ch byte) int {
	switch ch {
	case '_':
		return 1
	case '*':
		return 0
	default:
		return 2
	}
}

func (s *InlineState) pairEmphasis(opener, closer *delimiter) {
	use := 1
	tok := token.Inline{Node: token.Emph}
	if opener.tag != token.NoTag {
		tok = token.Inline{Node: token.Custom, Tag: opener.tag}
	}
	if opener.count >= 2 && closer.count >= 2 {
		use = 2
		if opener.tag == token.NoTag {
			tok.Node = token.Strong
			if s.strongOpens < 2 {
				s.strongOpens++
			}
		}
	}

	open := s.insertAfter(opener.item, tok)
	tok.Close = true
	closeItem := s.insertBefore(closer.item, tok)
	if p := s.positions; p != nil {
		p.pair(opener.item, closer.item, open, closeItem, use)
	}
	opener.count -= use
	closer.count -= use
	s.items[opener.item].delimiterLen = opener.count
	s.items[closer.item].delimiterLen = closer.count
	// A leftover extended delimiter is no longer the run that opted into a
	// speculative close. `~~bold~` pairs one tilde and must not wrap the
	// remaining '~' around the span it just closed.
	if opener.tag != token.NoTag && opener.count > 0 {
		opener.speculativeClose = false
	}
	if closer.tag != token.NoTag && closer.count > 0 {
		closer.speculativeClose = false
	}
}

// flattenNestedStrong applies the GFM 0.29 direct-parent rule after pairing
// has consumed the delimiters, including any virtual closers. Strong markers
// directly inside strong become text boundaries so their source bytes stay
// outside the adjacent text ranges. Suppressed opens are still pushed so their
// matching closes see the same parent. A single pass keeps deeply nested runs
// linear.
func (s *InlineState) flattenNestedStrong() int {
	var parents [16]token.Node
	stack := parents[:0]
	work := 0
	for index := s.head; index != noInlineIndex; index = s.items[index].next {
		work++
		tok := s.items[index].tok
		switch tok.Node {
		case token.Emph, token.Strong, token.Link, token.Image:
		case token.Custom:
			if tok.Tag.IsAtomic() {
				continue
			}
		default:
			continue
		}
		if tok.Close {
			if len(stack) == 0 || stack[len(stack)-1] != tok.Node {
				continue
			}
			stack = stack[:len(stack)-1]
		}
		if tok.Node == token.Strong && len(stack) > 0 && stack[len(stack)-1] == token.Strong {
			s.items[index].tok = token.Inline{Node: textBoundary}
			s.hasTextBoundary = true
		}
		if !tok.Close {
			stack = append(stack, tok.Node)
		}
	}
	return work
}

func (s *InlineState) clearDelimiters(stackBottom int) int {
	// Delimiters in a completed link's text must not match delimiters outside
	// that link. Their marker items remain literal; only stack metadata goes.
	work := 0
	for s.delimiterTail != stackBottom && s.delimiterTail != noInlineIndex {
		s.removeDelimiter(s.delimiterTail)
		work++
	}

	return work
}

// completeOpenEmphasis pairs remaining openers from the inside out, placing
// each virtual closer after the entire body, including any inner emphasis.
func (s *InlineState) completeOpenEmphasis() int {
	work := 0
	for s.delimiterTail != noInlineIndex {
		index := s.delimiterTail
		candidate := s.delimiters[index]
		s.removeDelimiter(index)
		work++
		if !candidate.canOpen || !candidate.speculativeClose || candidate.item == s.tail {
			continue
		}
		// A virtual closer needs an item for pairing but never becomes text.
		closer := delimiter{
			item: s.appendItem(inlineItem{}), char: candidate.char,
			count: candidate.count, original: candidate.count, canClose: true,
		}
		opener := &s.delimiters[index]
		if !violatesRuleOfThree(opener, &closer) {
			for opener.count > 0 {
				s.pairEmphasis(opener, &closer)
				work++
			}
			s.removeItem(opener.item)
		}
		s.removeItem(closer.item)
	}
	return work
}

func violatesRuleOfThree(opener, closer *delimiter) bool {
	if !closer.canOpen && !opener.canClose {
		return false
	}
	return (opener.original+closer.original)%3 == 0 &&
		(opener.original%3 != 0 || closer.original%3 != 0)
}

func (s *InlineState) removeDelimiter(index int) {
	d := &s.delimiters[index]
	if d.removed {
		return
	}
	if d.prev == noInlineIndex {
		s.delimiterHead = d.next
	} else {
		s.delimiters[d.prev].next = d.next
	}
	if d.next == noInlineIndex {
		s.delimiterTail = d.prev
	} else {
		s.delimiters[d.next].prev = d.prev
	}
	d.removed = true
}

// flattenItems traverses presentation order, not arena allocation order. Any
// unconsumed delimiter runs materialise as literal text only at this boundary.
