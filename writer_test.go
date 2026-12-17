package mdflow_test

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/Wenrh2004/mdflow"
)

func TestWriterMatchesHTML(t *testing.T) {
	src := "# Title\n\nSome *text* and [a link][l].\n\n- one\n- two\n\n```go\nx := 1\n```\n\n[l]: /u\n"
	md := mdflow.New()
	for _, chunk := range []int{1, 3, 7, 64, len(src)} {
		var out strings.Builder
		w := md.NewWriter(&out)
		for rest := src; rest != ""; {
			n := min(chunk, len(rest))
			if _, err := io.WriteString(w, rest[:n]); err != nil {
				t.Fatal(err)
			}
			rest = rest[n:]
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		if got, want := out.String(), md.HTML(src); got != want {
			t.Fatalf("chunk %d: got %q want %q", chunk, got, want)
		}
	}
}

func TestWriterIoCopy(t *testing.T) {
	var out strings.Builder
	w := mdflow.New().NewWriter(&out)
	if _, err := io.Copy(w, strings.NewReader("a *b*\n\nc\n")); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if got, want := out.String(), "<p>a <em>b</em></p>\n<p>c</p>\n"; got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

type failWriter struct{ err error }

func (f failWriter) Write([]byte) (int, error) { return 0, f.err }

func TestWriterErrorsAreSticky(t *testing.T) {
	boom := errors.New("boom")
	w := mdflow.New().NewWriter(failWriter{boom})
	if _, err := w.Write([]byte("para\n\n")); !errors.Is(err, boom) {
		t.Fatalf("first failing write: got %v want %v", err, boom)
	}
	if _, err := w.Write([]byte("more\n")); !errors.Is(err, boom) {
		t.Fatalf("write after failure: got %v want sticky %v", err, boom)
	}
	if err := w.Close(); !errors.Is(err, boom) {
		t.Fatalf("close after failure: got %v want sticky %v", err, boom)
	}
}

func TestWriterClosed(t *testing.T) {
	w := mdflow.New().NewWriter(io.Discard)
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte("x")); !errors.Is(err, mdflow.ErrClosed) {
		t.Fatalf("write after close: got %v want ErrClosed", err)
	}
	if err := w.Close(); !errors.Is(err, mdflow.ErrClosed) {
		t.Fatalf("second close: got %v want ErrClosed", err)
	}
}

func TestParserWithChains(t *testing.T) {
	base := mdflow.New().Transform(mdflow.ShiftHeadings(1))
	derived := base.With(mdflow.WithSafeLinks(), mdflow.WithHTML5())
	src := "# h\n\n[x](javascript:alert(1))  \nnext\n"
	if got, want := derived.HTML(src), "<h2>h</h2>\n<p><a href=\"\">x</a><br>\nnext</p>\n"; got != want {
		t.Fatalf("derived: got %q want %q", got, want)
	}
	if got, want := base.HTML(src), "<h2>h</h2>\n<p><a href=\"javascript:alert(1)\">x</a><br />\nnext</p>\n"; got != want {
		t.Fatalf("receiver changed: got %q want %q", got, want)
	}
	if base.With() != base {
		t.Fatal("With() with no options should return the receiver")
	}
}

func TestWriterShortWriteIsSticky(t *testing.T) {
	for _, method := range []string{"Write", "WriteString"} {
		dst := &failingSink{method: method}
		var out io.Writer = dst
		if method == "Write" {
			out = struct{ io.Writer }{dst}
		}
		w := mdflow.New().NewWriter(out)
		if n, err := w.WriteString("one\n\n"); n != 0 || !errors.Is(err, io.ErrShortWrite) {
			t.Fatalf("%s: got %d, %v", method, n, err)
		}
		if err := w.Close(); !errors.Is(err, io.ErrShortWrite) || dst.after != 0 {
			t.Fatalf("%s: Close %v, writes after error %d", method, err, dst.after)
		}
	}
}

func TestWriterDeltasAndPreview(t *testing.T) {
	p := mdflow.New(mdflow.WithHeadingIDs())
	chunks := []string{"# 你\r", "\n# 你\n\n[a][x]", "\n\n# 你\n\n", "[x]: /url\r", "\n\n*end"}
	for _, parser := range []*mdflow.Parser{p, p.Map(func(e mdflow.Event) mdflow.Event { return e })} {
		var dst bytes.Buffer
		w := parser.NewWriter(&dst, mdflow.SpeculativeTail())
		s := parser.Stream(mdflow.SpeculativeTail())
		var committed strings.Builder
		for _, chunk := range chunks {
			n, err := w.WriteString(chunk)
			if n != len(chunk) || err != nil {
				t.Fatalf("WriteString(%q) = %d, %v", chunk, n, err)
			}
			committed.WriteString(s.Feed(chunk))
			if got, want := w.Provisional(), s.Provisional(); got != want {
				t.Fatalf("preview after %q = %q, want %q", chunk, got, want)
			}
			if got := dst.String(); got != committed.String() {
				t.Fatalf("committed after %q = %q, want %q", chunk, got, committed.String())
			}
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		if got, want := dst.String(), parser.HTML(strings.Join(chunks, "")); got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	}
}

type retainedStrings []string

func (s *retainedStrings) Write([]byte) (int, error) { return 0, errors.New("expected WriteString") }
func (s *retainedStrings) WriteString(v string) (int, error) {
	*s = append(*s, v)
	return len(v), nil
}

func TestWriterStringOwnership(t *testing.T) {
	var out retainedStrings
	w := mdflow.New().NewWriter(&out)
	for _, src := range []string{"# a\n# b\n", "# c\n", "tail"} {
		if _, err := w.WriteString(src); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if len(out) != 3 || out[0] != "<h1>a</h1>\n<h1>b</h1>\n" || out[1] != "<h1>c</h1>\n" || out[2] != "<p>tail</p>\n" {
		t.Fatalf("retained deltas = %q", out)
	}
}

func TestWriterPreservesBufferedStringWrites(t *testing.T) {
	dst := &failingSink{method: "WriteString", err: errors.New("string rejected")}
	buf := bufio.NewWriterSize(dst, 4)
	w := mdflow.New().NewWriter(buf)
	if _, err := w.WriteString("one\n\n"); !errors.Is(err, dst.err) {
		t.Fatalf("buffered WriteString = %v, want %v", err, dst.err)
	}
	if err := w.Close(); !errors.Is(err, dst.err) || dst.after != 0 {
		t.Fatalf("Close = %v, later writes = %d", err, dst.after)
	}
}
