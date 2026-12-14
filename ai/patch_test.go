package ai_test

import (
	"strings"
	"testing"

	"github.com/Wenrh2004/mdflow"
	"github.com/Wenrh2004/mdflow/ai"
)

func TestProfilePatches(t *testing.T) {
	p := ai.New()
	check := func(t *testing.T, src string) {
		t.Helper()
		for _, size := range []int{1, 3, len(src)} {
			s, classic := p.PatchStream(), p.Stream()
			var ops []mdflow.Patch
			var committed strings.Builder
			for i := 0; i < len(src); i += size {
				end := min(i+size, len(src))
				part := src[i:end]
				ops = append(ops, s.Feed(part)...)
				committed.WriteString(classic.Feed(part))
				got := mdflow.ApplyPatches(append(ops, s.Provisional()...))
				if want := committed.String() + classic.Provisional(); got != want {
					t.Fatalf("chunk %d prefix %q\n got: %q\nwant: %q", size, src[:end], got, want)
				}
			}
			ops = append(ops, s.Finish()...)
			if got, want := mdflow.ApplyPatches(ops), p.HTML(src); got != want {
				t.Fatalf("chunk %d input %q\n got: %q\nwant: %q", size, src, got, want)
			}
		}
	}
	check(t, "See 【1†src】 now")
	check(t, "Cite 【4:0†a 中文 source】 then 【5†b】 here.\n")
	for _, tc := range corpus {
		t.Run(tc.name, func(t *testing.T) { check(t, tc.src) })
	}
}
