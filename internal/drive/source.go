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

// Positioned is the driver used only by the source-position event stream.
type Positioned interface {
	Block
	SetLine(start, end int)
	TakeSource(event token.BlockEvent) *BlockSource
}

// Positionable is implemented by the parser's block driver.
type Positionable interface {
	WithSourcePositions() Positioned
}

// EachSourceLine reports the byte offsets of a line and its full ending.
func EachSourceLine(src string, fn func(line string, start, end int) bool) bool {
	for start := 0; start < len(src); {
		i := strings.IndexAny(src[start:], "\r\n")
		if i < 0 {
			return fn(src[start:], start, len(src))
		}
		stop := start + i
		end := stop + 1
		if src[stop] == '\r' && end < len(src) && src[end] == '\n' {
			end++
		}
		if !fn(src[start:stop], start, end) {
			return false
		}
		start = end
	}
	return true
}
