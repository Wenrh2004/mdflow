package bench

import (
	"testing"

	"github.com/Wenrh2004/mdflow"
)

func BenchmarkMdastMixed(b *testing.B) {
	src := Doc(50)
	b.SetBytes(int64(len(src)))
	b.ReportAllocs()
	var size int
	for b.Loop() {
		data, err := parser.Mdast(src)
		if err != nil {
			b.Fatal(err)
		}
		size = len(data)
	}
	b.ReportMetric(float64(size), "emitted-B/op")
}

func TestMdastExtensionJSONBytes(t *testing.T) {
	// Middleware can omit source ranges. Only the root then has a position.
	p := parser.Map(func(e mdflow.Event) mdflow.Event {
		e.Source = mdflow.Range{}
		return e
	})
	const src = "- [ ] ~~x~~\n- [x] y\n- z\n\n| a | |\n|---|---:|\n"
	const want = `{"children":[{"children":[` +
		`{"checked":false,"children":[{"children":[{"children":[{"type":"text","value":"x"}],"type":"delete"}],"type":"paragraph"}],"spread":false,"type":"listItem"},` +
		`{"checked":true,"children":[{"children":[{"type":"text","value":"y"}],"type":"paragraph"}],"spread":false,"type":"listItem"},` +
		`{"children":[{"children":[{"type":"text","value":"z"}],"type":"paragraph"}],"spread":false,"type":"listItem"}],` +
		`"ordered":false,"spread":false,"start":null,"type":"list"},` +
		`{"align":[null,"right"],"children":[{"children":[{"children":[{"type":"text","value":"a"}],"type":"tableCell"},` +
		`{"children":[],"type":"tableCell"}],"type":"tableRow"}],"type":"table"}],` +
		`"position":{"end":{"column":1,"line":7,"offset":44},"start":{"column":1,"line":1,"offset":0}},"type":"root"}`
	got, err := p.Mdast(src)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Fatalf("got %s\nwant %s", got, want)
	}
}
