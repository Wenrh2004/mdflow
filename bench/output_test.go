package bench

import (
	"bytes"
	"testing"
)

func BenchmarkGFMWriter(b *testing.B) {
	src := Doc(500)
	var dst bytes.Buffer
	dst.Grow(len(mdflowGFM.HTML(src)))
	b.SetBytes(int64(len(src)))
	b.ReportAllocs()
	for b.Loop() {
		dst.Reset()
		w := mdflowGFM.NewWriter(&dst)
		for start := 0; start < len(src); start += chunkSize {
			if _, err := w.WriteString(src[start:min(start+chunkSize, len(src))]); err != nil {
				b.Fatal(err)
			}
		}
		if err := w.Close(); err != nil {
			b.Fatal(err)
		}
		sinkInt(dst.Len())
	}
}

func BenchmarkGFMCodeBlocks(b *testing.B) {
	src := Doc(500)
	b.SetBytes(int64(len(src)))
	b.ReportAllocs()
	for b.Loop() {
		n := 0
		for block := range mdflowGFM.CodeBlocks(src) {
			n += block.Source.Start + len(block.Body)
		}
		sinkInt(n)
	}
}
