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

// A failed domain with an underscore in its last two labels
// cannot become valid at a later www. prefix in that same run.
// A prefix consuming the penultimate label leaves fewer than two.
var invalidDomainTag = token.NewTag("github.com/Wenrh2004/mdflow/extension/autolink.invalid-domain")

type invalidDomain struct{ start, end int }

func (d *invalidDomain) CloneInlineMemo() parser.InlineMemo {
	cloned := *d
	return &cloned
}

// Autolink is the GFM autolink-literal capability.
var Autolink = extension.Capability{
	Name:   "autolink",
	Syntax: Syntax,
}

// Syntax registers the autolink-literal inline rule on p, independent of any
// renderer. Matched literals emit core [token.Link] tokens, so the standard
// HTML renderer already knows how to write them.
func Syntax(p *parser.RuleSet) { p.AddInlineRule(literalRule{}) }

type literalRule struct{}

func (literalRule) CanSkipForBlocks() bool { return true }
func (literalRule) Name() string           { return "gfm-autolink" }
func (literalRule) Triggers() []byte       { return literalTriggers }

// Only URL prefixes can match without an at-sign.
func (literalRule) FixedTriggers() []byte { return urlTriggers }

// Find an email start by stepping back from the next at-sign. Only the
// first byte of a whole local-part run is eligible. In particular, if
// from lands inside a previously rejected run, skip that run entirely.
func (literalRule) NextTrigger(src string, from int) (pos, work int) {
	for from < len(src) {
		n := strings.IndexByte(src[from:], '@')
		if n < 0 {
			return len(src), work + len(src) - from
		}
		at := from + n
		i := at
		for i > from && isLocalPartChar(src[i-1]) {
			i--
		}
		work += n + 1 + at - i
		if i < at && (i == 0 || !isLocalPartChar(src[i-1])) && isAutolinkBoundary(src, i) {
			return i, work
		}
		from = at + 1
	}
	return len(src), work
}

// MightMatch keeps letters, digits, and . _ + - from disabling the no-markup
// fast path. A real autolink still contains '@', the literal "www.", or "://".
func (literalRule) MightMatch(src string) bool {
	if len(src) < 5 {
		return false
	}
	if strings.IndexByte(src[1:len(src)-3], '@') >= 0 {
		return true
	}
	if len(src) < 7 || strings.IndexByte(src[3:len(src)-1], '.') < 0 {
		return false
	}
	if strings.Contains(src[:len(src)-3], "www.") {
		return true
	}
	if len(src) < 9 {
		return false
	}
	for pos := 3; pos < len(src)-5; {
		off := strings.IndexByte(src[pos:len(src)-5], ':')
		if off < 0 {
			return false
		}
		colon := pos + off
		if src[colon+1] == '/' && src[colon+2] == '/' {
			return true
		}
		pos = colon + 1
	}
	return false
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
	switch src[i] {
	case 'w':
		if n := wwwLen(s, src, i); n > 0 {
			text = src[i : i+n]
			return text, "http://" + text, n
		}
	case 'h', 'H', 'f', 'F':
		if n := urlLen(s, src, i); n > 0 {
			text = src[i : i+n]
			return text, text, n
		}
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

func wwwLen(s *parser.InlineState, src string, i int) int {
	if len(src)-i < 4 || src[i] != 'w' || src[i+1] != 'w' || src[i+2] != 'w' || src[i+3] != '.' {
		return 0
	}
	domainEnd := scanDomain(s, src, i+4)
	if domainEnd == 0 {
		return 0
	}
	end := trimURL(src, i, extendPath(src, domainEnd))
	if end < domainEnd {
		return 0
	}
	return end - i
}

func urlLen(s *parser.InlineState, src string, i int) int {
	scheme := schemeLen(src, i)
	if scheme == 0 {
		return 0
	}
	domainEnd := scanDomain(s, src, i+scheme)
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
	if len(rest) < 6 {
		return 0
	}
	switch {
	case len(rest) >= 8 && rest[5] == ':' && hasSchemePrefix(rest, "https://"):
		return 8
	case len(rest) >= 7 && rest[4] == ':' && hasSchemePrefix(rest, "http://"):
		return 7
	case rest[3] == ':' && hasSchemePrefix(rest, "ftp://"):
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
func scanDomain(s *parser.InlineState, src string, i int) int {
	if prior, ok := s.Memo(invalidDomainTag, nil).(*invalidDomain); ok && prior.start <= i && i < prior.end {
		s.AddWork(1)
		return 0
	}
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
	s.AddWork(i - start)
	if nseg < 2 || i == start {
		return 0
	}
	if strings.IndexByte(prev, '_') >= 0 || strings.IndexByte(last, '_') >= 0 {
		prior := s.Memo(invalidDomainTag, func() parser.InlineMemo { return &invalidDomain{} }).(*invalidDomain)
		prior.start, prior.end = start, i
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
	opens, closes := 0, 0
	for i := start; i < end; i++ {
		switch src[i] {
		case '(':
			opens++
		case ')':
			closes++
		}
	}
	for end > start {
		switch src[end-1] {
		case '?', '!', '.', ',', ':', '*', '_', '~':
			end--
		case ')':
			if closes <= opens {
				return end
			}
			closes--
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
	// Only the beginning of a maximal local-part run can reach here.
	// The next run starts past its terminator, so each byte is examined
	// at most once for the local part even if the address is invalid.
	at := i + 1
	for at < len(src) && isLocalPartChar(src[at]) {
		at++
	}
	s.AddWork(at - i)
	if at == len(src) || src[at] != '@' {
		return 0
	}
	end, ok := scanEmailDomain(src, at+1)
	s.AddWork(end - at)
	if !ok {
		return 0
	}
	return end - i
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

var (
	urlTriggers     = []byte("whHfF")
	literalTriggers = []byte("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789._+-")
)
