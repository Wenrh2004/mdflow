// Package chunkstream feeds a parser in fixed-size pieces for tests.
//
// Package all and package all_test cannot share an unexported helper, and
// ClusterFuzzLite keeps the fuzzer in package all. One helper here is what
// both call, so the two copies cannot drift.
package chunkstream

import (
	"strings"

	"github.com/Wenrh2004/mdflow"
)

// Stream feeds src to p in chunks and returns the committed HTML.
// Provisional is rendered and discarded, as the fuzz and regression drivers do,
// so a chunk boundary is checked against the finished document only.
func Stream(p *mdflow.Parser, src string, chunk int, opts ...mdflow.StreamOption) string {
	var b strings.Builder
	s := p.Stream(opts...)
	for len(src) > 0 {
		n := min(chunk, len(src))
		_, _ = b.WriteString(s.Feed(src[:n]))
		_ = s.Provisional()
		src = src[n:]
	}
	_, _ = b.WriteString(s.Finish())
	return b.String()
}
