package drive

import (
	"strings"

	"github.com/Wenrh2004/mdflow/token"
)

// Range is a half-open byte interval. Parsers use it for both original input
// and intermediate content coordinates.
type Range struct{ Start, End int }

// BlockSource is shared by the open and close events of a container. Only the
// close finalises its range. Inline ranges are in original source coordinates.
type BlockSource struct {
	Range
	Inline []Range
}

// Positioned associates block events with their original source ranges.
type Positioned interface {
	Block
	SetLine(start, end int)
	TakeSource(event token.BlockEvent) *BlockSource
}

// Positionable is implemented by the parser's block driver.
type Positionable interface {
	WithSourcePositions() Positioned
	// WithBlockPositions omits the inline phase. It returns nil if any
	// installed hook or rule requires the complete event stream.
	WithBlockPositions() Positioned
}

// NextLine returns the text and exclusive end of a logical line. The caller
// supplies a valid line start. Searching both endings together keeps a run of
// bare CRs linear, even if the first LF is at the very end of the document.
func NextLine(src string, start int) (string, int) {
	i := strings.IndexAny(src[start:], "\r\n")
	if i < 0 {
		return src[start:], len(src)
	}
	stop := start + i
	end := stop + 1
	if src[stop] == '\r' && end < len(src) && src[end] == '\n' {
		end++
	}
	return src[start:stop], end
}

// EachSourceLine reports the byte offsets of a line and its full ending.
func EachSourceLine(src string, fn func(line string, start, end int) bool) bool {
	for start := 0; start < len(src); {
		line, end := NextLine(src, start)
		if !fn(line, start, end) {
			return false
		}
		start = end
	}
	return true
}
