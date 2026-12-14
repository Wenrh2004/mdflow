// Package autolink implements GFM autolink literals as an mdflow extension.
//
// Bare `www.`, `http://`, `https://`, and `ftp://` URLs, and email addresses,
// become links without angle brackets, following the Autolinks (extension)
// rules in GitHub Flavoured Markdown 0.29. Core CommonMark autolinks in
// `<…>` are unchanged and stay in the parser; this package does not import or
// replace them.
package autolink

import (
	"strings"

	"github.com/Wenrh2004/mdflow/extension"
	"github.com/Wenrh2004/mdflow/parser"
	"github.com/Wenrh2004/mdflow/token"
)

// atScanTag is a private memo key, never emitted or rendered.
var atScanTag = token.NewTag("github.com/Wenrh2004/mdflow/extension/autolink.at")

// Autolink is the GFM autolink-literal capability.
var Autolink = extension.Capability{
	Name:   "autolink",
	Syntax: Syntax,
}

// Syntax registers the autolink-literal inline rule on p, independent of any
// renderer. Matched literals emit core [token.Link] tokens, so the standard
// HTML renderer already knows how to write them.
func Syntax(p *parser.RuleSet) { p.AddInlineRule(literalRule{}) }

// atScanMemo caches the next '@' in the remaining source so a run of
// local-part characters without a valid email does not rescan the tail from
// every position.
type atScanMemo struct {
	nextAt    int // first '@' at or after from; -1 if unknown
	from      int // search origin for nextAt
	noAtFrom  int // smallest offset proven to hold no '@'; -1 when unknown
	deadAt    int // '@' that cannot complete a valid email; -1 when none
	deadUntil int // exclusive end of the invalid domain after deadAt
}

// noAtInLeaf is the shared memo for a leaf that contains no '@'. Inline memos
// are dropped when a pooled state is acquired, so allocating a fresh memo
// before knowing the leaf can hold an email costs one object per paragraph.
// This value is never mutated: noAtFrom == 0 makes every offset a confirmed
// miss, and CloneInlineMemo returns the same pointer.
var noAtInLeaf = &atScanMemo{nextAt: -1, from: -1, noAtFrom: 0, deadAt: -1, deadUntil: -1}

func noAtInLeafMemo() parser.InlineMemo { return noAtInLeaf }

func (m *atScanMemo) CloneInlineMemo() parser.InlineMemo {
	if m == noAtInLeaf {
		return noAtInLeaf
	}
	clone := *m
	return &clone
}

func newAtScanMemo() parser.InlineMemo {
	return &atScanMemo{nextAt: -1, from: -1, noAtFrom: -1, deadAt: -1, deadUntil: -1}
}

type literalRule struct{}

func (literalRule) Name() string     { return "gfm-autolink" }
func (literalRule) Triggers() []byte { return literalTriggers }

// MightMatch keeps letters, digits, and . _ + - from disabling the no-markup
// fast path. A real autolink still contains '@', the literal "www.", or "://".
func (literalRule) MightMatch(src string) bool {
	return strings.IndexByte(src, '@') >= 0 ||
		strings.Contains(src, "www.") ||
		strings.Contains(src, "://")
}

func (literalRule) Match(s *parser.InlineState) bool {
	src, i := s.Src(), s.Pos()
	if text, dest, n := matchLiteral(s, src, i); n > 0 {
		s.AddWork(n)
		s.Emit(token.Inline{Node: token.Link, Dest: dest})
		s.Emit(token.Inline{Node: token.Text, Text: text})
		s.Emit(token.Inline{Node: token.Link, Close: true})
		s.Advance(n)
		return true
	}
	return false
}

// matchLiteral reports a GFM autolink starting at i. n is the source length
// consumed on success.
func matchLiteral(s *parser.InlineState, src string, i int) (text, dest string, n int) {
	if i >= len(src) {
		return "", "", 0
	}
	if !isAutolinkBoundary(src, i) {
		s.AddWork(1)
		return "", "", 0
	}
	if n := wwwLen(src, i); n > 0 {
		text = src[i : i+n]
		return text, "http://" + text, n
	}
	if n := urlLen(src, i); n > 0 {
		text = src[i : i+n]
		return text, text, n
	}
	if s.IsInLinkLabel() {
		s.AddWork(1)
		return "", "", 0
	}
	if n := emailLen(s, src, i); n > 0 {
		text = src[i : i+n]
		return text, "mailto:" + text, n
	}
	return "", "", 0
}

// isAutolinkBoundary reports whether an extended autolink may start
// at i: beginning of the leaf, after whitespace, or after `*`, `_`, `~`, or `(`.
func isAutolinkBoundary(src string, i int) bool {
	if i == 0 {
		return true
	}
	switch src[i-1] {
	case ' ', '\t', '\n', '\r', '\f', '\v', '*', '_', '~', '(':
		return true
	default:
		return false
	}
}

func wwwLen(src string, i int) int {
	const prefix = "www."
	if !strings.HasPrefix(src[i:], prefix) {
		return 0
	}
	domainEnd := scanDomain(src, i+len(prefix))
	if domainEnd == 0 {
		return 0
	}
	end := trimURL(src, i, extendPath(src, domainEnd))
	if end < domainEnd {
		return 0
	}
	return end - i
}

func urlLen(src string, i int) int {
	scheme := schemeLen(src, i)
	if scheme == 0 {
		return 0
	}
	domainEnd := scanDomain(src, i+scheme)
	if domainEnd == 0 {
		return 0
	}
	end := trimURL(src, i, extendPath(src, domainEnd))
	if end < domainEnd {
		return 0
	}
	return end - i
}

func schemeLen(src string, i int) int {
	rest := src[i:]
	switch {
	case hasSchemePrefix(rest, "https://"):
		return 8
	case hasSchemePrefix(rest, "http://"):
		return 7
	case hasSchemePrefix(rest, "ftp://"):
		return 6
	default:
		return 0
	}
}

func hasSchemePrefix(s, prefix string) bool {
	if len(s) < len(prefix) {
		return false
	}
	for j := 0; j < len(prefix); j++ {
		c, p := s[j], prefix[j]
		if c == p {
			continue
		}
		if p >= 'a' && p <= 'z' && c == p-'a'+'A' {
			continue
		}
		return false
	}
	return true
}

// scanDomain returns the index after a valid GFM domain starting at i, or 0.
// A valid domain is one or more segments of alphanumeric characters,
// underscores and hyphens, separated by periods, with at least one period
// and no underscores in the last two segments.
func scanDomain(src string, i int) int {
	start := i
	segStart := i
	nseg := 0
	var last, prev string
	for {
		j := segStart
		for j < len(src) && isDomainChar(src[j]) {
			j++
		}
		if j == segStart {
			break
		}
		seg := src[segStart:j]
		prev, last = last, seg
		nseg++
		i = j
		if i < len(src) && src[i] == '.' {
			// A trailing period is not part of the domain; path trimming
			// decides whether it stays in the autolink.
			if i+1 < len(src) && isDomainChar(src[i+1]) {
				i++
				segStart = i
				continue
			}
		}
		break
	}
	if nseg < 2 || i == start {
		return 0
	}
	if strings.ContainsRune(prev, '_') || strings.ContainsRune(last, '_') {
		return 0
	}
	return i
}

func extendPath(src string, i int) int {
	for i < len(src) && !isPathEnd(src[i]) {
		i++
	}
	return i
}

func isPathEnd(c byte) bool {
	switch c {
	case ' ', '\t', '\n', '\r', '\f', '\v', '<':
		return true
	default:
		return false
	}
}

// trimURL applies extended autolink path validation: strip trailing
// punctuation, unmatched closing parentheses, and trailing entity references.
func trimURL(src string, start, end int) int {
	open, close := 0, 0
	for i := start; i < end; i++ {
		switch src[i] {
		case '(':
			open++
		case ')':
			close++
		}
	}
	for end > start {
		switch src[end-1] {
		case '?', '!', '.', ',', ':', '*', '_', '~':
			end--
		case ')':
			if close <= open {
				return end
			}
			close--
			end--
		case ';':
			j := end - 2
			for j >= start && isAlnum(src[j]) {
				j--
			}
			if j >= start && j < end-2 && src[j] == '&' {
				end = j
				continue
			}
			return end
		default:
			return end
		}
	}
	return end
}

func emailLen(s *parser.InlineState, src string, i int) int {
	if i > 0 && isLocalPartChar(src[i-1]) {
		s.AddWork(1)
		return 0
	}
	if i >= len(src) || !isLocalPartChar(src[i]) {
		return 0
	}
	memo := atMemo(s, src, i)
	if memo == nil {
		return 0
	}
	at, ok := nextAt(s, memo, src, i)
	if !ok {
		return 0
	}
	if memo.deadAt == at && i <= at {
		s.AddWork(1)
		return 0
	}
	// Local part is [i, at). It must be nonempty and only local-part chars.
	if at == i {
		s.AddWork(1)
		return 0
	}
	for j := i; j < at; j++ {
		if !isLocalPartChar(src[j]) {
			s.AddWork(at - i)
			return 0
		}
	}
	s.AddWork(at - i + 1)
	end, ok := scanEmailDomain(src, at+1)
	if !ok {
		memo.deadAt = at
		if end > at+1 {
			memo.deadUntil = end
		} else {
			memo.deadUntil = at + 1
		}
		return 0
	}
	return end - i
}

// atMemo returns the leaf's '@' cache. A leaf with no '@' at or after i is
// recorded with noAtInLeaf and reported as nil, so the cache object is not
// allocated. The scan that proves the absence is counted once.
func atMemo(s *parser.InlineState, src string, i int) *atScanMemo {
	raw := s.Memo(atScanTag, nil)
	if raw == noAtInLeaf {
		s.AddWork(1)
		return nil
	}
	if raw != nil {
		return raw.(*atScanMemo)
	}
	if strings.IndexByte(src[i:], '@') < 0 {
		s.AddWork(len(src) - i)
		s.Memo(atScanTag, noAtInLeafMemo)
		return nil
	}
	return s.Memo(atScanTag, newAtScanMemo).(*atScanMemo)
}

func nextAt(s *parser.InlineState, memo *atScanMemo, src string, from int) (int, bool) {
	if memo == noAtInLeaf {
		s.AddWork(1)
		return 0, false
	}
	if memo.noAtFrom >= 0 && from >= memo.noAtFrom {
		s.AddWork(1)
		return 0, false
	}
	if memo.nextAt >= from && memo.from >= 0 && memo.from <= from {
		return memo.nextAt, true
	}
	rel := strings.IndexByte(src[from:], '@')
	if rel < 0 {
		s.AddWork(len(src) - from)
		memo.noAtFrom = from
		memo.nextAt = -1
		return 0, false
	}
	s.AddWork(rel + 1)
	memo.from = from
	memo.nextAt = from + rel
	return memo.nextAt, true
}

// scanEmailDomain parses the domain of an extended email autolink starting at
// i (the byte after '@'). On success end is the index after the address
// (trailing '.' excluded). On failure end may hint how far the domain was
// scanned.
func scanEmailDomain(src string, i int) (end int, ok bool) {
	start := i
	nseg := 0
	for {
		j := i
		for j < len(src) && isEmailDomainChar(src[j]) {
			j++
		}
		if j == i {
			return start, false
		}
		nseg++
		i = j
		if i < len(src) && src[i] == '.' {
			// A dot continues the address only when the next label starts
			// with an alphanumeric. `0@-.-.-.-A` stops at the first dot.
			if i+1 < len(src) && isAlnum(src[i+1]) {
				i++
				continue
			}
			// Trailing period is not part of the address.
			break
		}
		break
	}
	if nseg < 2 {
		return i, false
	}
	// cmark-gfm accepts the address only when the last domain byte is a
	// letter. A trailing digit (`0@-.-.-.-0`) is not an email autolink.
	if !isASCIILetter(src[i-1]) {
		return i, false
	}
	return i, true
}

func isASCIILetter(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

func isAlnum(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
}

func isDomainChar(c byte) bool { return isAlnum(c) || c == '_' || c == '-' }

func isEmailDomainChar(c byte) bool { return isAlnum(c) || c == '-' || c == '_' }

func isLocalPartChar(c byte) bool {
	return isAlnum(c) || c == '.' || c == '-' || c == '_' || c == '+'
}

var literalTriggers = func() []byte {
	var out []byte
	seen := [256]bool{}
	add := func(c byte) {
		if !seen[c] {
			seen[c] = true
			out = append(out, c)
		}
	}
	add('w')
	add('h')
	add('H')
	add('f')
	add('F')
	for c := byte('0'); c <= '9'; c++ {
		add(c)
	}
	for c := byte('A'); c <= 'Z'; c++ {
		add(c)
	}
	for c := byte('a'); c <= 'z'; c++ {
		add(c)
	}
	add('.')
	add('_')
	add('+')
	add('-')
	return out
}()
