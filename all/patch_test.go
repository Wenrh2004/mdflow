package all

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/Wenrh2004/mdflow"
)

func TestPatchStreamAll(t *testing.T) {
	for _, src := range []string{
		"Left | Right\n:--- | ---:\n*a* | `b`\nno pipe\n\nEnd",
		"- table | C\n  --- | ---\n  a | b\n- after\n",
		"- [x] done\n- [ ] now\n\n- loose\n",
		"ordinary text $m$ and ==lit==\n\n$$\n<math> 'quoted'\nnext\n$$\n",
		"> [!NOTE]\n\n> [!TIP]\n> A tip\n",
		"some words www.example.org and http://domain.net or test@example.net\n",
		"a footnote[^first] and [id]\n\n[^first]: details\n\n[id]: /u\n",
		"中文 words *强调*\n后文",
		"+ 00 [0000\n\n000000",
	} {
		for _, n := range []int{1, 2, 3, 7, 16, 64, 0} {
			checkAllPatches(t, src, n, true)
		}
	}
}

func checkAllPatches(t *testing.T, src string, size int, speculative bool) {
	t.Helper()
	p := New()
	s, classic := p.PatchStream(), p.Stream()
	withSpeculation := p.PatchStream(mdflow.SpeculativeTail())
	var ops []mdflow.Patch
	var committed strings.Builder
	for i := 0; i < len(src); {
		n := size
		if n == 0 {
			n = 1 + i%7
		}
		end := min(i+n, len(src))
		delta := s.Feed(src[i:end])
		if speculative {
			assertSamePatchJSON(t, delta, withSpeculation.Feed(src[i:end]))
			withSpeculation.Provisional()
		}
		ops = append(ops, delta...)
		committed.WriteString(classic.Feed(src[i:end]))
		got := mdflow.ApplyPatches(append(ops, s.Provisional()...))
		if want := committed.String() + classic.Provisional(); got != want {
			t.Fatalf("source %q, chunk %d, prefix %q\n got: %q\nwant: %q", src, size, src[:end], got, want)
		}
		i = end
	}
	delta := s.Finish()
	if speculative {
		assertSamePatchJSON(t, delta, withSpeculation.Finish())
	}
	ops = append(ops, delta...)
	classic.Finish()
	if got, want := mdflow.ApplyPatches(ops), p.HTML(src); got != want {
		t.Fatalf("finished %q\n got: %q\nwant: %q", src, got, want)
	}
}

func TestPatchTablePromotionAndSuppression(t *testing.T) {
	p := New()
	s, strict := p.PatchStream(mdflow.SpeculativeTail()), p.PatchStream()
	var durable []mdflow.Patch
	feed := func(chunk string) []mdflow.Patch {
		ops := s.Feed(chunk)
		assertSamePatchJSON(t, ops, strict.Feed(chunk))
		durable = append(durable, ops...)
		return ops
	}
	feed("Left column text ")
	feed("| Right")
	view := s.Provisional()
	if len(view) == 0 || view[0].Op != mdflow.PatchOpPatch || view[0].ID != 0 || !view[0].Attrs.Suppressed {
		t.Fatalf("missing provisional suppression: %+v", view)
	}
	if got := mdflow.ApplyPatches(append(durable, view...)); got != "" {
		t.Fatalf("suppressed node rendered %q", got)
	}
	promotion := feed("\n--- | ---:\n")
	if len(promotion) < 4 || promotion[0].Op != mdflow.PatchOpPatch || promotion[0].Kind != "table" || promotion[0].ID != 0 {
		t.Fatalf("missing table promotion: %+v", promotion)
	}
	row := feed("one | two\n")
	if !slices.ContainsFunc(row, func(op mdflow.Patch) bool { return op.Op == mdflow.PatchOpAppend && op.HTML == "two" }) {
		t.Fatalf("completed row missing from Feed: %+v", row)
	}
	last := s.Finish()
	assertSamePatchJSON(t, last, strict.Finish())
	durable = append(durable, last...)
	src := "Left column text | Right\n--- | ---:\none | two\n"
	if got, want := mdflow.ApplyPatches(durable), p.HTML(src); got != want {
		t.Fatalf("table rendered %q, want %q", got, want)
	}
	for ev := range p.EventsWithPositions(src) {
		if ev.Type != mdflow.EnterEvent || !ev.IsBlock() {
			continue
		}
		if !slices.ContainsFunc(durable, func(op mdflow.Patch) bool { return op.Op == mdflow.PatchOpOpen && op.ID == ev.Seq }) {
			t.Fatalf("no open matches event ordinal %d (%s)", ev.Seq, ev.Tag)
		}
	}
}

func assertSamePatchJSON(t *testing.T, a, b []mdflow.Patch) {
	t.Helper()
	left, err := json.Marshal(a)
	if err != nil {
		t.Fatal(err)
	}
	right, err := json.Marshal(b)
	if err != nil || string(left) != string(right) {
		t.Fatalf("durable patches vary with SpeculativeTail\n%s\n%s (%v)", left, right, err)
	}
}

func FuzzAllPatchStreams(f *testing.F) {
	for _, seed := range []string{
		"a long header | b\n---|---\nX | Y\n", "- [ ] task\n\n- second\n", "some words |\nplain body",
		"> [!NOTE]\n> quote\n", "some words with ==highlight== and $math$", "a[^x]\n\n[^x]: note\n",
		"a$A00000000000|00\n  -|  -\n000000",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, src string) {
		if len(src) > 4096 {
			t.Skip()
		}
		for _, n := range []int{1, 2, 3, 7, 16, 64, 0} {
			checkAllPatches(t, src, n, n == 0)
		}
	})
}
