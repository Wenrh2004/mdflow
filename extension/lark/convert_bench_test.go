package lark

import (
	"strconv"
	"strings"
	"testing"
)

// Each line contributes a text event and a soft break to one text run.
// Varying the line count exposes repeated copying of the whole prefix.
func BenchmarkConvertSoftBreaks(b *testing.B) {
	for _, lines := range []int{1, 1000, 2000, 4000, 8000} {
		src := strings.Repeat("ab\n", lines)
		b.Run(strconv.Itoa(lines), func(b *testing.B) {
			b.ReportAllocs()
			b.SetBytes(int64(len(src)))
			for b.Loop() {
				Convert(src)
			}
		})
	}
}
