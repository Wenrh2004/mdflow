package mdflow

import (
	"io"
	"strings"
	"testing"
)

func TestClosedStreamDropsDocumentState(t *testing.T) {
	s := New().Stream()
	s.Feed("- [label]\n\n[label]: /" + strings.Repeat("destination", 128))
	if got := s.Finish(); got == "" {
		t.Fatal("Close returned no final output")
	}
	blocks := s.BlockCount()
	if blocks == 0 {
		t.Fatal("closed stream lost its final block count")
	}

	if s.driver != nil {
		t.Fatal("closed stream retained its document driver")
	}
	if s.pending.Len() != 0 || s.pending.Cap() != 0 {
		t.Fatalf("closed stream retained pending input: len=%d cap=%d", s.pending.Len(), s.pending.Cap())
	}
	if s.out.Len() != 0 || s.out.Cap() != 0 {
		t.Fatalf("closed stream retained output scratch: len=%d cap=%d", s.out.Len(), s.out.Cap())
	}
	if got := s.BlockCount(); got != blocks {
		t.Fatalf("Blocks after cleanup = %d, want %d", got, blocks)
	}
}

func TestOpenStreamDropsCommittedOutputScratch(t *testing.T) {
	s := New().Stream()
	src := "# " + strings.Repeat("heading", 256) + "\n\n"
	first := s.Feed(src)
	if first == "" {
		t.Fatal("Feed returned no committed output")
	}
	if want := New().HTML(src); first != want {
		t.Fatalf("first delta = %q, want %q", first, want)
	}
	if s.out.Len() != 0 || s.out.Cap() != 0 {
		t.Fatalf("open stream retained committed output: len=%d cap=%d", s.out.Len(), s.out.Cap())
	}

	got := s.Feed("after\n") + s.Finish()
	if want := New().HTML("after\n"); got != want {
		t.Fatalf("stream after scratch release = %q, want %q", got, want)
	}
	if want := New().HTML(src); first != want {
		t.Fatalf("later reuse mutated the returned delta: got %q want %q", first, want)
	}
}

func TestClosedStreamsDropHeadingState(t *testing.T) {
	s := New(WithHeadingIDs()).PatchStream()
	s.Feed("# Intro\n# Intro\n")
	if s.ids.seen == nil || s.stream.ids.seen == nil {
		t.Fatal("missing committed headings")
	}
	s.Finish()
	if s.ids.seen != nil || s.stream.ids.seen != nil {
		t.Fatal("closed streams retained heading fragments")
	}
}

func TestWriterBoundsDeltaStorage(t *testing.T) {
	w := New().NewWriter(io.Discard)
	for _, src := range []string{"# " + strings.Repeat("a", 128<<10) + "\n", "# small\n"} {
		if _, err := w.WriteString(src); err != nil {
			t.Fatal(err)
		}
		if w.delta.Len() != 0 || w.delta.Cap() > 64<<10 {
			t.Fatalf("retained delta len=%d cap=%d", w.delta.Len(), w.delta.Cap())
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if w.delta != nil || w.s != nil || w.w != nil {
		t.Fatal("closed writer retained document state")
	}
}
