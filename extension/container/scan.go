package container

import "strings"

func canonicalName(s string) (string, bool) {
	if s == "" || !isNameStart(s[0]) {
		return "", false
	}
	for i := 1; i < len(s); i++ {
		if !isNameRest(s[i]) {
			return "", false
		}
	}
	return strings.ToLower(s), true
}

func isNameStart(c byte) bool {
	return c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z'
}

func isNameRest(c byte) bool {
	return isNameStart(c) || (c >= '0' && c <= '9') || c == '-'
}

type tagAt struct {
	name string
	end  int
	self bool
}

func scanOpen(src string, at int, c Containers) (tagAt, bool) {
	if at >= len(src) || src[at] != '<' {
		return tagAt{}, false
	}
	i := at + 1
	if i < len(src) && src[i] == '/' {
		return tagAt{}, false
	}
	raw, next, ok := scanName(src, i)
	if !ok {
		return tagAt{}, false
	}
	name := strings.ToLower(raw)
	if _, known := c.byName[name]; !known {
		return tagAt{}, false
	}
	end, self, ok := finishOpen(src, next)
	if !ok {
		return tagAt{}, false
	}
	return tagAt{name: name, end: end, self: self}, true
}

func finishOpen(src string, i int) (end int, self bool, ok bool) {
	if i >= len(src) {
		return 0, false, false
	}
	switch src[i] {
	case '>':
		return i + 1, false, true
	case '/':
		if i+1 < len(src) && src[i+1] == '>' {
			return i + 2, true, true
		}
		return 0, false, false
	case ' ', '\t':
		// Attributes must be separated from the tag name.
	default:
		// An autolink such as <think@example.com> is not a tag.
		return 0, false, false
	}
	quote := byte(0)
	for ; i < len(src); i++ {
		c := src[i]
		if c == '\n' || c == '\r' {
			return 0, false, false
		}
		if quote != 0 {
			if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '<':
			return 0, false, false
		case '"', '\'':
			quote = c
		case '>':
			return i + 1, false, true
		case '/':
			if i+1 < len(src) && src[i+1] == '>' {
				return i + 2, true, true
			}
		}
	}
	return 0, false, false
}

func scanClose(src string, at int) (end int, name string, ok bool) {
	if at+2 >= len(src) || src[at] != '<' || src[at+1] != '/' {
		return 0, "", false
	}
	raw, next, ok := scanName(src, at+2)
	if !ok {
		return 0, "", false
	}
	for next < len(src) && (src[next] == ' ' || src[next] == '\t') {
		next++
	}
	if next >= len(src) || src[next] != '>' {
		return 0, "", false
	}
	return next + 1, strings.ToLower(raw), true
}

func scanName(src string, i int) (string, int, bool) {
	if i >= len(src) || !isNameStart(src[i]) {
		return "", i, false
	}
	j := i + 1
	for j < len(src) && isNameRest(src[j]) {
		j++
	}
	return src[i:j], j, true
}

func matchBlockLine(line string, c Containers) (sp spec, closing, self, ok bool) {
	i := blockIndent(line)
	if i < 0 || i >= len(line) || line[i] != '<' {
		return spec{}, false, false, false
	}
	if end, name, closeTag := scanClose(line, i); closeTag {
		sp, known := c.byName[name]
		return sp, true, false, known && strings.TrimRight(line[end:], " \t") == ""
	}
	sc, ok := scanOpen(line, i, c)
	if !ok || strings.TrimRight(line[sc.end:], " \t") != "" {
		return spec{}, false, false, false
	}
	return c.byName[sc.name], false, sc.self, true
}

// blockIndent returns the index after at most three leading spaces, or -1 when
// the line is indented further or begins with a tab. That is the same window
// CommonMark uses before a raw HTML block.
func blockIndent(line string) int {
	i := 0
	for i < len(line) && line[i] == ' ' {
		i++
		if i > 3 {
			return -1
		}
	}
	if i < len(line) && line[i] == '\t' {
		return -1
	}
	return i
}
