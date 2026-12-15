package parser

// scanInlineLinkTail parses the `(destination "title")` following a closed
// link-text bracket. It never scans link text itself: the bracket stack has
// already consumed that prefix once.
func scanInlineLinkTail(s *InlineState, start int) (dest, title string, next int, ok bool) {
	src, work := s.src, &s.work
	if start >= len(src) || src[start] != '(' {
		return "", "", 0, false
	}
	*work++
	pos := scanInlineLinkSpace(src, start+1, work)

	var destOK bool
	dest, pos, destOK = scanInlineLinkDestination(s, pos)
	if !destOK {
		return "", "", 0, false
	}

	beforeSeparator := pos
	pos = scanInlineLinkSpace(src, pos, work)
	if pos > beforeSeparator && pos < len(src) && isLinkTitleOpener(src[pos]) {
		var titleOK bool
		title, pos, titleOK = scanInlineLinkTitle(src, pos, work)
		if !titleOK && !(s.Speculative() && pos == len(src)) {
			return "", "", 0, false
		}
		pos = scanInlineLinkSpace(src, pos, work)
	}

	if pos >= len(src) || src[pos] != ')' {
		if s.Speculative() && pos == len(src) {
			return unescapeSource(dest), unescapeSource(title), pos, true
		}
		return "", "", 0, false
	}
	*work++
	return unescapeSource(dest), unescapeSource(title), pos + 1, true
}

// scanInlineLinkSpace consumes spaces/tabs and at most one line ending. A
// second line ending is left for the caller to reject as non-syntax.
func scanInlineLinkSpace(src string, start int, work *int) int {
	pos := start
	for pos < len(src) && (src[pos] == ' ' || src[pos] == '\t') {
		pos++
		*work++
	}
	if width := lineEndingWidth(src, pos); width > 0 {
		pos += width
		*work += width
		for pos < len(src) && (src[pos] == ' ' || src[pos] == '\t') {
			pos++
			*work++
		}
	}
	return pos
}

func lineEndingWidth(src string, pos int) int {
	if pos >= len(src) {
		return 0
	}
	if src[pos] == '\n' {
		return 1
	}
	if src[pos] != '\r' {
		return 0
	}
	if pos+1 < len(src) && src[pos+1] == '\n' {
		return 2
	}
	return 1
}

func scanInlineLinkDestination(s *InlineState, start int) (string, int, bool) {
	src, work := s.src, &s.work
	if start < len(src) && src[start] == '<' {
		pos := start + 1
		*work++
		for pos < len(src) {
			c := src[pos]
			*work++
			switch {
			case c == '\n' || c == '\r' || c == '<':
				return "", 0, false
			case c == '\\' && pos+1 < len(src) && isASCIIPunct(src[pos+1]):
				pos += 2
				*work++
			case c == '>':
				return src[start+1 : pos], pos + 1, true
			default:
				pos++
			}
		}
		if s.Speculative() {
			return src[start+1:], pos, true
		}
		return "", 0, false
	}

	pos := s.bareLinkEnd(start)
	if pos == noInlineIndex {
		return "", 0, false
	}
	return src[start:pos], pos, true
}

// bareLinkEnd scans a destination directly until another ]( could start
// a second attempt inside it. Only overlapping attempts need an index.
func (s *InlineState) bareLinkEnd(start int) int {
	if len(s.bareLinkEnds) != 0 {
		s.work++
		return s.bareLinkEnds[start]
	}
	src := s.src
	depth := 0
	for i := start; i < len(src); i++ {
		s.work++
		c := src[i]
		switch {
		case c == '\\' && i+1 < len(src) && isASCIIPunct(src[i+1]):
			i++
			s.work++
		case c == '(':
			if i > start && src[i-1] == ']' {
				s.indexBareLinkEnds()
				return s.bareLinkEnds[start]
			}
			depth++
		case c == ')':
			if depth == 0 {
				return i
			}
			depth--
		case c <= 0x20 || c == 0x7f:
			if depth != 0 {
				return noInlineIndex
			}
			return i
		}
	}
	if depth != 0 && !s.Speculative() {
		return noInlineIndex
	}
	return len(src)
}

// Each suffix ends at a separator, an unmatched ')' or EOF. At an opening
// parenthesis the next suffix already tells us where its closer is. Skip
// that pair in one step, without a separate bracket stack or pair table.
func (s *InlineState) indexBareLinkEnds() {
	src := s.src
	n := len(src)
	end := s.bareLinkEnds
	if cap(end) < n+1 {
		end = make([]int, n+1)
	} else {
		end = end[:n+1]
	}
	end[n] = n
	for i := n - 1; i >= 0; i-- {
		c := src[i]
		switch {
		case c == '\\' && i+1 < n && isASCIIPunct(src[i+1]):
			end[i] = end[i+2]
		case c <= 0x20 || c == 0x7f || c == ')':
			end[i] = i
		case c == '(':
			close := end[i+1]
			switch {
			case close >= 0 && close < n && src[close] == ')':
				end[i] = end[close+1]
			case close == n && s.Speculative():
				end[i] = n
			default:
				end[i] = noInlineIndex
			}
		default:
			end[i] = end[i+1]
		}
	}
	s.bareLinkEnds = end
	s.work += n
}

func isLinkTitleOpener(c byte) bool { return c == '"' || c == '\'' || c == '(' }

func scanInlineLinkTitle(src string, start int, work *int) (string, int, bool) {
	open := src[start]
	close := open
	if open == '(' {
		close = ')'
	}
	pos := start + 1
	*work++
	afterLineEnding := false
	for pos < len(src) {
		c := src[pos]
		*work++
		if c == '\\' && pos+1 < len(src) && isASCIIPunct(src[pos+1]) {
			pos += 2
			*work++
			afterLineEnding = false
			continue
		}
		if c == close {
			return src[start+1 : pos], pos + 1, true
		}
		if open == '(' && c == '(' {
			return "", 0, false
		}
		if width := lineEndingWidth(src, pos); width > 0 {
			if afterLineEnding {
				return "", 0, false
			}
			pos += width
			*work += width - 1
			afterLineEnding = true
			continue
		}
		if c != ' ' && c != '\t' {
			afterLineEnding = false
		}
		pos++
	}
	return "", pos, false // reached EOF inside the title
}
