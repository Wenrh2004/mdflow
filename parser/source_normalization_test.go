package parser

import (
	"strings"
	"testing"

	"github.com/Wenrh2004/mdflow/internal/drive"
)

var normalizedSourceSink string

func TestNormalizeSourceLineCleanInputDoesNotAllocate(t *testing.T) {
	const src = "clean UTF-8 文本 with no NUL"
	if got := testing.AllocsPerRun(1000, func() {
		normalizedSourceSink = normalizeSourceLine(src)
	}); got != 0 {
		t.Fatalf("normalizeSourceLine(clean) allocated %v times, want 0", got)
	}
	if normalizedSourceSink != src {
		t.Fatalf("normalizeSourceLine(clean) = %q, want %q", normalizedSourceSink, src)
	}
}

func TestContiguousBlockSourceOffsets(t *testing.T) {
	line := strings.Repeat("文a", 1024)
	n := len(line)
	at := func(start int) sourceContent {
		p := blockSource{line: sourceLine{start: start, stop: start + n, end: start + n + 1}}
		return p.content(newBlockLine(line), 0, n)
	}
	lines := []sourceContent{at(17), at(18 + n)}
	joined := joinSourceContent(lines, false, 0)
	sub := joined.slice(n-1, n+4)
	want := drive.Range{Start: 17 + n - 1, End: 17 + n + 4}
	if got := sub.source(drive.Range{End: 5}); got != want {
		t.Fatalf("joined range %+v, want %+v", got, want)
	}
	if len(joined.bytes) > 0 || len(lines[0].bytes) > 0 {
		t.Fatalf("continuous lines allocated %d and %d byte mappings", len(lines[0].bytes), len(joined.bytes))
	}
}

func TestBlockSourceGapsAndEndings(t *testing.T) {
	first := blockSource{line: sourceLine{start: 2, stop: 5, end: 7}}
	second := blockSource{line: sourceLine{start: 7, stop: 10, end: 10}}
	lines := []sourceContent{first.content(newBlockLine("abc"), 0, 3), second.content(newBlockLine("> z"), 2, 1)}
	joined := joinSourceContent(lines, true, 0)
	for i, want := range []drive.Range{{Start: 2, End: 3}, {Start: 3, End: 4}, {Start: 4, End: 5}, {Start: 5, End: 7}, {Start: 9, End: 10}, {Start: 10, End: 10}} {
		if got := joined.source(drive.Range{Start: i, End: i + 1}); got != want {
			t.Errorf("byte %d: %+v, want %+v", i, got, want)
		}
	}
}
