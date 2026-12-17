package mdflow_test

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/Wenrh2004/mdflow"
	"github.com/Wenrh2004/mdflow/renderer"
	"github.com/Wenrh2004/mdflow/renderer/html"
	"github.com/Wenrh2004/mdflow/token"
)

// Each method fails independently. A renderer is free to use all three.
type failingSink struct {
	method string
	err    error
	failed bool
	after  int
}

func (s *failingSink) write(method string, n int) (int, error) {
	if s.failed {
		s.after++
	}
	if method == s.method {
		s.failed = true
		return n - 1, s.err
	}
	return n, nil
}

func (s *failingSink) Write(p []byte) (int, error)       { return s.write("Write", len(p)) }
func (s *failingSink) WriteString(p string) (int, error) { return s.write("WriteString", len(p)) }
func (s *failingSink) WriteByte(byte) error {
	_, err := s.write("WriteByte", 1)
	return err
}

func TestRenderReturnsFirstWriteError(t *testing.T) {
	r := html.NewRenderer()
	r.OverrideLeaf(token.Paragraph, func(w renderer.Writer, _ token.Leaf, _ []token.Inline, _ renderer.Renderer) {
		w.WriteString("hello")
		w.Write([]byte(" world"))
		w.WriteByte('\n')
	})
	p := mdflow.New(mdflow.WithRenderer(r))
	boom := errors.New("write failed")
	for _, tc := range []struct {
		method    string
		err, want error
	}{
		{"WriteString", boom, boom},
		{"Write", boom, boom},
		{"WriteByte", boom, boom},
		{"WriteString", nil, io.ErrShortWrite},
		{"Write", nil, io.ErrShortWrite},
	} {
		for _, parser := range []*mdflow.Parser{p, p.Map(func(e mdflow.Event) mdflow.Event { return e })} {
			for _, render := range []func(io.Writer, string) error{
				parser.Render, func(w io.Writer, input string) error { return parser.RenderContext(context.Background(), w, input) },
			} {
				dst := &failingSink{method: tc.method, err: tc.err}
				err := render(dst, "first\n\nlast\n")
				if !errors.Is(err, tc.want) || !dst.failed || dst.after != 0 {
					t.Errorf("%s: got %v, want %v, writes after failure: %d", tc.method, err, tc.want, dst.after)
				}
			}
		}
	}
}

func TestRenderLeavesCallerBufferUnflushed(t *testing.T) {
	var dst bytes.Buffer
	w := bufio.NewWriter(&dst)
	if err := mdflow.Render(w, "abc"); err != nil {
		t.Fatal(err)
	}
	if dst.Len() != 0 || w.Buffered() == 0 {
		t.Fatal("Render flushed the caller's buffer")
	}
	if err := w.Flush(); err != nil || dst.String() != "<p>abc</p>\n" {
		t.Fatalf("Flush: %q, %v", dst.String(), err)
	}
}

func TestRenderPropagatesCallerBufferFailure(t *testing.T) {
	boom := errors.New("flush failed")
	w := bufio.NewWriterSize(failWriter{boom}, 4)
	if err := mdflow.Render(w, "hello"); !errors.Is(err, boom) {
		t.Fatalf("Render = %v, want %v", err, boom)
	}
}

type cancelOnWrite struct {
	cancel context.CancelFunc
	err    error
	calls  int
}

func (w *cancelOnWrite) Write([]byte) (int, error)       { w.calls++; w.cancel(); return 0, w.err }
func (w *cancelOnWrite) WriteString(string) (int, error) { return w.Write(nil) }
func (w *cancelOnWrite) WriteByte(byte) error            { _, err := w.Write(nil); return err }

func TestRenderContextWriteFailureAndCancellation(t *testing.T) {
	boom := errors.New("write cancelled the request")
	p := mdflow.New()
	for _, parser := range []*mdflow.Parser{p, p.Map(func(e mdflow.Event) mdflow.Event { return e })} {
		for _, direct := range []bool{false, true} {
			ctx, cancel := context.WithCancel(t.Context())
			dst := &cancelOnWrite{cancel: cancel, err: boom}
			var out io.Writer = dst
			if !direct {
				out = struct{ io.Writer }{dst}
			}
			err := parser.RenderContext(ctx, out, strings.Repeat("a", 5000))
			cancel()
			if !errors.Is(err, boom) || !errors.Is(err, context.Canceled) || dst.calls != 1 {
				t.Fatalf("direct=%v err=%v writes=%d", direct, err, dst.calls)
			}
		}
	}
}
