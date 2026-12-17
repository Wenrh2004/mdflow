package mdflow

import (
	"context"
	"errors"
	"io"
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/Wenrh2004/mdflow/token"
)

func TestHTMLCapHintSizingAndOverflow(t *testing.T) {
	if got := htmlCapHint(""); got != 0 {
		t.Fatalf("htmlCapHint(\"\") = %d, want 0", got)
	}

	plain := strings.Repeat("a", 1200)
	if got, want := htmlCapHint(plain), 1200+600; got != want {
		t.Fatalf("htmlCapHint(plain) = %d, want %d", got, want)
	}

	// Triggers after byte 1024 do not bump the estimate above 1.5x.
	lateTrigger := strings.Repeat("a", 1024) + "*late*"
	if got, want := htmlCapHint(lateTrigger), len(lateTrigger)+len(lateTrigger)/2; got != want {
		t.Fatalf("htmlCapHint(lateTrigger) = %d, want %d", got, want)
	}

	for _, trigger := range []byte{'|', '`', '*', '['} {
		for _, pos := range []int{0, 511, 1023} {
			buf := []byte(strings.Repeat("a", 1200))
			buf[pos] = trigger
			src := string(buf)
			want := len(src) + len(src)/2 + len(src)/4
			if got := htmlCapHint(src); got != want {
				t.Fatalf("trigger %q at %d: htmlCapHint = %d, want %d", trigger, pos, got, want)
			}
		}
	}

	for _, tc := range []struct {
		n     int
		dense bool
		want  int
	}{
		{0, false, 0},
		{0, true, 0},
		{100, false, 150},
		{100, true, 175},
		{math.MaxInt, false, math.MaxInt},
		{math.MaxInt, true, math.MaxInt},
		{math.MaxInt - 1, false, math.MaxInt - 1},
		{math.MaxInt - 1, true, math.MaxInt - 1},
		{(math.MaxInt / 3) * 2, false, (math.MaxInt/3)*2 + ((math.MaxInt/3)*2)/2},
		{(math.MaxInt / 3) * 2, true, (math.MaxInt / 3) * 2},
	} {
		if got := capHintForSize(tc.n, tc.dense); got != tc.want {
			t.Fatalf("capHintForSize(%d, %v) = %d, want %d", tc.n, tc.dense, got, tc.want)
		}
	}
}

func TestProseStackRegionWriterAllocs(t *testing.T) {
	var sb strings.Builder
	for i := 0; i < 150; i++ {
		sb.WriteString("## Chapter " + strconv.Itoa(i) + "\n\n")
		sb.WriteString("Plain prose with no inline markup whatsoever, the sort of " +
			"paragraph that makes up the bulk of documentation and blog posts.\n\n")
	}
	src := sb.String()

	p := New()
	want := p.HTML(src)
	gotCtx, err := p.HTMLContext(context.Background(), src)
	if err != nil {
		t.Fatalf("HTMLContext error: %v", err)
	}
	if gotCtx != want {
		t.Fatalf("HTMLContext differed from HTML")
	}

	var out string
	allocsHTML := testing.AllocsPerRun(20, func() {
		out = p.HTML(src)
	})
	if allocsHTML > 2 {
		t.Fatalf("HTML(prose) allocated %v times, want <= 2 (stack regionWriter)", allocsHTML)
	}
	if out != want {
		t.Fatalf("HTML output mismatch")
	}

	allocsCtx := testing.AllocsPerRun(20, func() {
		out, err = p.HTMLContext(context.Background(), src)
		if err != nil {
			t.Fatal(err)
		}
	})
	if allocsCtx > 2 {
		t.Fatalf("HTMLContext(prose) allocated %v times, want <= 2 (stack regionWriter)", allocsCtx)
	}
}

func TestDocumentDriverFastReturnAndContainerSkip(t *testing.T) {
	p := New()
	bp := p.borrow()
	defer p.release(bp)

	src := "> quote line 1\n> quote [ref] line 2\n\n[ref]: /target\n"
	drv := newDocumentDriver(bp)
	defer drv.Release()

	var events []token.BlockEvent
	emit := func(ev token.BlockEvent, _ []token.Inline) bool {
		events = append(events, ev)
		return true
	}
	for _, line := range strings.Split(strings.TrimSuffix(src, "\n"), "\n") {
		if !drv.FeedLine(line, emit) {
			t.Fatal("FeedLine returned false unexpectedly")
		}
	}
	if !drv.Close(emit) {
		t.Fatal("Close returned false unexpectedly")
	}
	if len(events) == 0 {
		t.Fatal("expected emitted block events")
	}

	// Verify early-stop propagation when emitter returns false on a container event.
	bp2 := p.borrow()
	defer p.release(bp2)
	drv2 := newDocumentDriver(bp2)
	defer drv2.Release()
	stopEmit := func(ev token.BlockEvent, _ []token.Inline) bool {
		return ev.Type != token.OpenBlock
	}
	if drv2.FeedLine("> quoted", stopEmit) {
		t.Fatal("FeedLine should return false when emitter declines OpenBlock")
	}

	// Verify early-stop propagation when Close emits a container event.
	bp3 := p.borrow()
	defer p.release(bp3)
	drv3 := newDocumentDriver(bp3)
	defer drv3.Release()
	if !drv3.FeedLine("- item", func(token.BlockEvent, []token.Inline) bool { return true }) {
		t.Fatal("FeedLine(- item) returned false unexpectedly")
	}
	if drv3.Close(stopEmit) {
		t.Fatal("Close should return false when emitter declines held OpenBlock")
	}
}

type cancelSinkWriter struct {
	err    error
	short  bool
	cancel context.CancelFunc
	calls  int
}

func (s *cancelSinkWriter) Write(p []byte) (int, error) {
	s.calls++
	if s.cancel != nil {
		s.cancel()
	}
	if s.short {
		return len(p) - 1, nil
	}
	return 0, s.err
}

func (s *cancelSinkWriter) WriteString(str string) (int, error) {
	s.calls++
	if s.cancel != nil {
		s.cancel()
	}
	if s.short {
		return len(str) - 1, nil
	}
	return 0, s.err
}

func (s *cancelSinkWriter) WriteByte(byte) error {
	s.calls++
	if s.cancel != nil {
		s.cancel()
	}
	return s.err
}

func TestRenderContextSinkErrorAndCancellation(t *testing.T) {
	p := New()
	boom := errors.New("sink write failure")

	t.Run("short write returns ErrShortWrite", func(t *testing.T) {
		w := &cancelSinkWriter{short: true}
		err := p.RenderContext(context.Background(), w, "hello\n")
		if !errors.Is(err, io.ErrShortWrite) {
			t.Fatalf("got %v, want io.ErrShortWrite", err)
		}
	})

	t.Run("write error joins cancelled context error", func(t *testing.T) {
		for _, wrapped := range []bool{false, true} {
			ctx, cancel := context.WithCancel(context.Background())
			w := &cancelSinkWriter{err: boom, cancel: cancel}
			var out io.Writer = w
			if wrapped {
				out = struct{ io.Writer }{w}
			}
			err := p.RenderContext(ctx, out, strings.Repeat("hello\n\n", 1024))
			cancel()
			if !errors.Is(err, boom) || !errors.Is(err, context.Canceled) {
				t.Fatalf("wrapped=%v err=%v, want both boom and context.Canceled", wrapped, err)
			}
			if !wrapped && w.calls != 1 {
				t.Fatalf("direct sink calls=%d, want 1", w.calls)
			}
		}
	})

	t.Run("HTMLContext returns partial prefix and ctx.Err on cancellation", func(t *testing.T) {
		src := strings.Repeat("hello\n\n", 1200)
		full := p.HTML(src)

		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		pCancel := p.Map(func(e Event) Event {
			if e.Type == LeaveEvent && e.Node == token.Paragraph {
				cancel()
			}
			return e
		})
		got, err := pCancel.HTMLContext(ctx, src)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("got err=%v, want context.Canceled", err)
		}
		if !strings.HasPrefix(got, "<p>hello</p>\n") || len(got) >= len(full) {
			t.Fatalf("got len=%d (full=%d), want non-empty partial HTML prefix", len(got), len(full))
		}
	})
}
