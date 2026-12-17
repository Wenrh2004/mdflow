package bench

import (
	"bytes"
	"strings"
	"testing"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	gmhtml "github.com/yuin/goldmark/renderer/html"

	"github.com/Wenrh2004/mdflow"
	"github.com/Wenrh2004/mdflow/extension/gfm"
)

// goldmark is the de-facto fast Go Markdown library, measured as a reference
// point for throughput: a comparison against gomark alone would say more about
// gomark's superlinear parser than about mdflow's speed. Both sides run
// CommonMark plus GFM tables, strikethrough and task lists in XHTML output.
// mdflow also enables literal autolinks. Goldmark's Linkify is off.
var (
	goldmarkGFM = goldmark.New(
		goldmark.WithExtensions(extension.Table, extension.Strikethrough, extension.TaskList),
		goldmark.WithRendererOptions(gmhtml.WithXHTML()),
	)
	mdflowGFM = mdflow.New(mdflow.WithExtensions(gfm.GFM))
)

func BenchmarkGoldmarkReference(b *testing.B) {
	// Preserve the historical benchmark names. SetBytes uses the actual
	// corpus size, which changes as the mixed document evolves.
	docs := []struct{ name, src string }{
		{"mixed-200KB", Doc(500)},
		{"prose-46KB", ProseDoc(150)},
	}
	for _, d := range docs {
		b.Run(d.name+"/mdflow", func(b *testing.B) {
			b.SetBytes(int64(len(d.src)))
			b.ReportAllocs()
			for b.Loop() {
				sink(mdflowGFM.HTML(d.src))
			}
		})
		b.Run(d.name+"/goldmark", func(b *testing.B) {
			b.SetBytes(int64(len(d.src)))
			b.ReportAllocs()
			src := []byte(d.src)
			for b.Loop() {
				var buf bytes.Buffer
				_ = goldmarkGFM.Convert(src, &buf)
				sink(buf.String())
			}
		})
	}
}

// BenchmarkGFMInline isolates the kinds of text mixed together in Doc.
// Include rejected candidates and a long leaf with a single late match.
func BenchmarkGFMInline(b *testing.B) {
	for _, tc := range []struct{ name, src string }{
		{"markup", strings.Repeat("Plain prose with *emphasis* and `code` in it.\n\n", 400)},
		{"links", strings.Repeat("[simple](/a) and [nested](a(b)c) with [escapes](a\\(b\\)).\n\n", 300)},
		{"literal", strings.Repeat("See www.example.org and HTTP://host.test or mail a+b@example.org.\n\n", 300)},
		{"late-email", strings.Repeat("more *mixed* prose ", 1000) + "user@example.org"},
		{"invalid-domain", strings.Repeat("www.a_", 512)},
		{"overlap", strings.Repeat("[x](", 512) + "end)"},
	} {
		b.Run(tc.name, func(b *testing.B) {
			b.SetBytes(int64(len(tc.src)))
			b.ReportAllocs()
			for b.Loop() {
				sink(mdflowGFM.HTML(tc.src))
			}
		})
	}
}

// Position tracking has different allocation costs from rendering HTML.
func BenchmarkGFMPositions(b *testing.B) {
	for _, tc := range []struct{ name, src string }{
		{"mixed", Doc(500)},
		{"verbatim", strings.Repeat("word! ", 8192) + "*last*"},
		{"one-entity", strings.Repeat("word! ", 8192) + "&amp; end"},
		{"escapes", strings.Repeat("\\.", 4096)},
	} {
		b.Run(tc.name, func(b *testing.B) {
			b.SetBytes(int64(len(tc.src)))
			b.ReportAllocs()
			for b.Loop() {
				n := 0
				for e := range mdflowGFM.EventsWithPositions(tc.src) {
					n += e.Source.End
				}
				sinkInt(n)
			}
		})
	}
}

// Preview a paused paragraph with an index that was built before the
// unresolved reference. Repeated snapshots need only the remaining input.
func BenchmarkGFMLinkPreview(b *testing.B) {
	src := strings.Repeat("x", 128<<10) + "[a]([b](/u)) [ref]\n\n"
	stream := mdflowGFM.Stream()
	sink(stream.Feed(src))
	if !strings.Contains(stream.Provisional(), "[ref]") {
		b.Fatal("expected a preview of the unresolved reference")
	}
	b.ReportAllocs()
	for b.Loop() {
		sink(stream.Provisional())
	}
	sink(stream.Finish())
}
