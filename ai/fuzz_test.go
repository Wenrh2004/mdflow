package ai

import (
	"strings"
	"testing"

	"github.com/Wenrh2004/mdflow"
)

// FuzzProfile runs the batteries-included profile through batch and streaming
// parses. The seal preset is exercised for panics and for the script check;
// byte identity is against a strict stream, because sealing an unresolved
// reference on purpose disagrees with the batch render.
func FuzzProfile(f *testing.F) {
	for _, s := range []string{
		"<think>\nsecret\n</think>\n\nAnswer [1] and 【2†src】.\n",
		"See 【1†src】 now",
		"<reasoning>\\(x\\) and $y$</reasoning>\n",
		"中文\n换行\n\n**注意：**这是重点\n",
		"- [x] done\n\n| a |\n| - |\n| 1 |\n",
		"<script>alert(1)</script>\n",
		"See [1](https://example.com) and [^1].\n\n[^1]: n\n",
		"![a](https://attacker.example/x.png)\n",
	} {
		f.Add(s, 3)
	}
	p := New()
	f.Fuzz(func(t *testing.T, src string, chunk int) {
		got := p.HTML(src)
		if limit := 64*len(src) + 256<<10; len(got) > limit {
			t.Fatalf("output %d bytes from %d bytes of input exceeds %d\n src: %q", len(got), len(src), limit, src)
		}
		if strings.Contains(strings.ToLower(got), "<script") {
			t.Fatalf("profile emitted a raw <script tag\n src: %q\n out: %q", src, got)
		}
		if chunk <= 0 {
			chunk = 1
		}
		if streamed := stream(p, src, chunk); streamed != got {
			t.Fatalf("strict stream mismatch\n src: %q\n got: %q\nwant: %q", src, streamed, got)
		}
		s := p.PatchStream()
		var ops []mdflow.Patch
		for rest := src; len(rest) > 0; {
			n := min(chunk, len(rest))
			ops = append(ops, s.Feed(rest[:n])...)
			rest = rest[n:]
		}
		if patched := mdflow.ApplyPatches(append(ops, s.Finish()...)); patched != got {
			t.Fatalf("patch replay mismatch\n src: %q\n got: %q\nwant: %q", src, patched, got)
		}
		sealed := stream(p, src, chunk, SealAfter())
		if strings.Contains(strings.ToLower(sealed), "<script") {
			t.Fatalf("sealed stream emitted a raw <script tag\n src: %q\n out: %q", src, sealed)
		}
		if limit := 64*len(src) + 256<<10; len(sealed) > limit {
			t.Fatalf("sealed output %d bytes from %d bytes exceeds %d", len(sealed), len(src), limit)
		}
	})
}

func stream(p *mdflow.Parser, src string, chunk int, opts ...mdflow.StreamOption) string {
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
