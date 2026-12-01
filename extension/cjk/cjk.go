// Package cjk provides opt-in CJK-friendly emphasis and soft line breaks.
package cjk

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Wenrh2004/mdflow/extension"
	"github.com/Wenrh2004/mdflow/parser"
)

// Emphasis applies the CJK-friendly amendment to emphasis delimiter flanking.
var Emphasis = extension.Capability{
	Name: "cjk-emphasis",
	Syntax: func(p *parser.RuleSet) {
		p.SetEmphasisFlanking(emphasisFlanking)
	},
}

// SoftBreak suppresses soft line breaks between two CJK characters.
var SoftBreak = extension.Capability{
	Name: "cjk-soft-break",
	Syntax: func(p *parser.RuleSet) {
		p.SetSoftBreakPolicy(softBreakPolicy)
	},
}

// Friendly enables both CJK-friendly emphasis and soft-break suppression.
var Friendly = extension.Set{Emphasis, SoftBreak}

func isCJKCharacter(r rune) bool {
	return r >= 0x1100 && (unicode.Is(cjkWidth, r) || unicode.Is(unicode.Hangul, r))
}

func isIVS(r rune) bool { return r >= 0xe0100 && r <= 0xe01ef }

func isNonEmojiGeneralUseVS(r rune) bool { return r >= 0xfe00 && r <= 0xfe0e }

func isFullwidthQuotation(base, selector rune) bool {
	return selector == 0xfe01 && (base == 0x2018 || base == 0x2019 || base == 0x201c || base == 0x201d)
}

func isUnicodeWhitespace(r rune) bool {
	return r == '\t' || r == '\n' || r == '\f' || r == '\r' || unicode.Is(unicode.Zs, r)
}

func isUnicodePunctuation(r rune) bool { return unicode.IsPunct(r) || unicode.IsSymbol(r) }

func emphasisFlanking(src string, start, length int, delimiter byte) (canOpen, canClose bool) {
	before, beforeSize := utf8.DecodeLastRuneInString(src[:start])
	var selector rune
	if isNonEmojiGeneralUseVS(before) {
		base, size := utf8.DecodeLastRuneInString(src[:start-beforeSize])
		if size > 0 && !isUnicodeWhitespace(base) && !isIVS(base) {
			before, selector = base, before
		}
	}
	after, afterSize := utf8.DecodeRuneInString(src[start+length:])
	beforeSpace := beforeSize == 0 || isUnicodeWhitespace(before)
	afterSpace := afterSize == 0 || isUnicodeWhitespace(after)
	if beforeSpace || afterSpace {
		return !afterSpace, !beforeSpace
	}

	beforePunct := isUnicodePunctuation(before)
	afterPunct := isUnicodePunctuation(after)
	beforeCJK := isCJKCharacter(before) || isFullwidthQuotation(before, selector)
	afterCJK := isCJKCharacter(after)
	beforeNonCJKPunct := beforePunct && !beforeCJK
	afterNonCJKPunct := afterPunct && !afterCJK

	leftFlanking := !afterNonCJKPunct || beforeNonCJKPunct || beforeCJK || isIVS(before)
	rightFlanking := !beforeNonCJKPunct || afterNonCJKPunct || afterCJK
	if delimiter == '_' {
		// The intraword restriction still uses all Unicode punctuation.
		return leftFlanking && (!rightFlanking || beforePunct),
			rightFlanking && (!leftFlanking || afterPunct)
	}
	return leftFlanking, rightFlanking
}

func softBreakPolicy(src string, start, end int) bool {
	before, _ := utf8.DecodeLastRuneInString(strings.TrimRight(src[:start], " \t"))
	after, _ := utf8.DecodeRuneInString(src[end:])
	return !isCJKCharacter(before) || !isCJKCharacter(after)
}
