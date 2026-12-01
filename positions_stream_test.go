package mdflow

import (
	"bufio"
	"context"
	"io"
	"slices"
	"strings"
	"testing"
)

func TestSourcePositionsIncrementalLines(t *testing.T) {
	chunks := []string{"> he", "llo  \r", "\n> wor", "ld\r", "> [", "x]\n\n[x]: /url", "\n\nlast"}
	src := strings.Join(chunks, "")
	inputs := make([]io.Reader, len(chunks))
	for i, chunk := range chunks {
		inputs[i] = strings.NewReader(chunk)
	}
	p := New()
	want := slices.Collect(p.EventsWithPositions(src))
	got := slices.Collect(func(yield func(Event) bool) {
		p.drivePositions(context.Background(), src, func(_ string, feed func(string, int, int) bool) bool {
			// Read the chunks independently, retaining a running byte cursor
			// and coalescing CRLF even when the pair straddles two chunks.
			r := bufio.NewReader(io.MultiReader(inputs...))
			var line strings.Builder
			start, cursor := 0, 0
			for {
				b, err := r.ReadByte()
				if err == io.EOF {
					return line.Len() == 0 || feed(line.String(), start, cursor)
				}
				if err != nil {
					t.Fatal(err)
				}
				cursor++
				if b != '\r' && b != '\n' {
					line.WriteByte(b)
					continue
				}
				if next, _ := r.Peek(1); b == '\r' && len(next) == 1 && next[0] == '\n' {
					_, _ = r.Discard(1)
					cursor++
				}
				if !feed(line.String(), start, cursor) {
					return false
				}
				start = cursor
				line.Reset()
			}
		}, yield)
	})
	if !slices.Equal(got, want) {
		t.Fatalf("incremental positions differ\ngot  %+v\nwant %+v", got, want)
	}
}
