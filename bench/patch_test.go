package bench

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/Wenrh2004/mdflow"
	"github.com/Wenrh2004/mdflow/all"
)

// BenchmarkPatch uses all.New and 16-byte chunks. Emitted bytes count bare
// HTML for Naive and JSON objects (one per operation, before transport framing)
// for Patch. Both include Finish. Compare Half and Full to see how CPU and
// output grow as the same open construct doubles in size.
func BenchmarkPatch(b *testing.B) {
	p := all.New()
	for _, workload := range []struct {
		name string
		size int
		make func(int) string
	}{
		{"FencedCode", 2000, func(n int) string {
			return "```go\n" + strings.Repeat("fmt.Println(\"hello\")\n", n) + "```\n"
		}},
		{"Table", 1000, func(n int) string {
			return "| Name | Value | Units |\n| :--- | ---: | :---: |\n" + strings.Repeat("| alpha | 1234 | ms |\n", n)
		}},
		{"List", 1000, func(n int) string {
			return strings.Repeat("- One item with plain text.\n", n)
		}},
		{"Paragraph", 15 * 1024, func(n int) string {
			const sentence = "A paragraph of plain prose with enough words, spaces, and punctuation. "
			return strings.Repeat(sentence, n/len(sentence)+1)[:n]
		}},
	} {
		for _, size := range []int{workload.size / 2, workload.size} {
			src := workload.make(size)
			name := fmt.Sprintf("%s/%d", workload.name, size)
			b.Run(name+"/Naive", func(b *testing.B) {
				b.SetBytes(int64(len(src)))
				b.ReportAllocs()
				bytes := 0
				for b.Loop() {
					s := p.Stream()
					for at := 0; at < len(src); at += 16 {
						bytes += len(s.Feed(src[at:min(at+16, len(src))])) + len(s.Provisional())
					}
					bytes += len(s.Finish())
				}
				b.ReportMetric(float64(bytes)/float64(b.N), "emitted-B/op")
			})
			b.Run(name+"/Patch", func(b *testing.B) {
				b.SetBytes(int64(len(src)))
				b.ReportAllocs()
				bytes := 0
				for b.Loop() {
					s := p.PatchStream()
					for at := 0; at < len(src); at += 16 {
						bytes += jsonPatchBytes(b, s.Feed(src[at:min(at+16, len(src))])) + jsonPatchBytes(b, s.Provisional())
					}
					bytes += jsonPatchBytes(b, s.Finish())
				}
				b.ReportMetric(float64(bytes)/float64(b.N), "emitted-B/op")
			})
		}
	}
}

func jsonPatchBytes(b *testing.B, ops []mdflow.Patch) int {
	b.Helper()
	bytes := 0
	for _, op := range ops {
		data, err := json.Marshal(op)
		if err != nil {
			b.Fatal(err)
		}
		bytes += len(data)
	}
	return bytes
}

// BenchmarkPatchJSON includes parsing 64-byte chunks. Compare each pair
// separately: the array encoders also emit brackets and commas for each
// non-empty Feed, Provisional and Finish result.
func BenchmarkPatchJSON(b *testing.B) {
	src := Doc(50)
	type countBytes func([]byte, error)
	run := func(name string, marshal func([]mdflow.Patch, countBytes)) {
		b.Run(name, func(b *testing.B) {
			b.SetBytes(int64(len(src)))
			b.ReportAllocs()
			emitted := 0
			add := func(data []byte, err error) {
				if err != nil {
					b.Fatal(err)
				}
				emitted += len(data)
			}
			encode := func(ops []mdflow.Patch) {
				if len(ops) != 0 {
					marshal(ops, add)
				}
			}
			for b.Loop() {
				s := parser.PatchStream()
				for at := 0; at < len(src); at += chunkSize {
					encode(s.Feed(src[at:min(at+chunkSize, len(src))]))
					encode(s.Provisional())
				}
				encode(s.Finish())
			}
			b.ReportMetric(float64(emitted)/float64(b.N), "emitted-B/op")
		})
	}
	run("Object/Marshal", func(ops []mdflow.Patch, add countBytes) {
		for i := range ops {
			add(json.Marshal(ops[i]))
		}
	})
	run("Object/MarshalJSON", func(ops []mdflow.Patch, add countBytes) {
		for i := range ops {
			add(ops[i].MarshalJSON())
		}
	})
	run("Array/Marshal", func(ops []mdflow.Patch, add countBytes) {
		add(json.Marshal(ops))
	})
	run("Array/MarshalPatches", func(ops []mdflow.Patch, add countBytes) {
		add(mdflow.MarshalPatches(ops))
	})
}
