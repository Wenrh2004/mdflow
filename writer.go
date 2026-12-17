package mdflow

import (
	"bytes"
	"errors"
	"io"
	"strings"

	"github.com/Wenrh2004/mdflow/token"
)

// ErrClosed is returned by a [Writer] used after Close.
var ErrClosed = errors.New("mdflow: write to closed Writer")

// Writer is an incremental renderer in the shape of gzip.Writer and
// csv.Writer: Markdown written to it arrives in the underlying io.Writer as
// HTML the moment that HTML becomes final, and Close flushes the rest.
//
//	w := md.NewWriter(resp)
//	io.Copy(w, modelOutput) // an LLM token stream, a tailed file, a socket
//	w.Close()
//
// It is a [Stream] adapted to io.WriteCloser, so everything that holds for a
// Stream holds here: chunk boundaries never affect the result, and the output
// is byte-identical to [Parser.HTML] of the concatenated input.
//
// Errors are sticky, as in bufio.Writer: once the underlying writer fails,
// every later call returns that error without writing.
//
// A Writer is not safe for concurrent use.
type Writer struct {
	s     *Stream
	w     io.Writer
	err   error
	delta *bytes.Buffer // one Write or Close, including all blocks it commits
}

// NewWriter returns a Writer that renders Markdown written to it into w.
func (p *Parser) NewWriter(w io.Writer, opts ...StreamOption) *Writer {
	return &Writer{s: p.Stream(opts...), w: w, delta: new(bytes.Buffer)}
}

// Write feeds p and writes the HTML that became final to the underlying
// writer. It reports len(p) on success: every byte was consumed, even when the
// HTML it completes is still pending.
func (w *Writer) Write(p []byte) (int, error) {
	return w.WriteString(string(p))
}

// WriteString is [Writer.Write] for a string, avoiding the []byte copy;
// io.WriteString and io.Copy from a strings.Reader use it.
func (w *Writer) WriteString(s string) (int, error) {
	if err := w.err; err != nil {
		return 0, err
	}
	w.s.feed(s, w.emit)
	if err := w.flush(); err != nil {
		return 0, err
	}
	return len(s), nil
}

// Provisional renders the not-yet-final tail without writing it, for a UI
// that shows a tentative view between writes. See [Stream.Provisional].
func (w *Writer) Provisional() string {
	if w.err != nil {
		return ""
	}
	return w.s.Provisional()
}

// Close closes every open block and writes the remaining HTML. It does not
// close the underlying writer. Closing twice returns ErrClosed.
func (w *Writer) Close() error {
	if err := w.err; err != nil {
		return err
	}
	w.s.finish(w.emit)
	if err := w.flush(); err != nil {
		return err
	}
	*w = Writer{err: ErrClosed}
	return nil
}

func (w *Writer) emit(ev token.BlockEvent, inlines []token.Inline) bool {
	w.s.commit(w.delta, ev, inlines)
	return true
}

func (w *Writer) flush() error {
	if w.delta.Len() == 0 {
		return nil
	}
	n, err := writeDelta(w.w, w.delta.Bytes())
	if err = writeError(n, w.delta.Len(), err); err != nil {
		// No call may resume a failed document. Drop its pending input too.
		*w = Writer{err: err}
		return err
	}
	// A large paste must not set the buffer size for the rest of the stream.
	if w.delta.Cap() > 64<<10 {
		*w.delta = bytes.Buffer{}
	} else {
		w.delta.Reset()
	}
	return nil
}

func writeDelta(dst io.Writer, b []byte) (int, error) {
	switch w := dst.(type) {
	case *bytes.Buffer, *strings.Builder:
		// These support both spellings. Write avoids a copy to a string.
	case io.StringWriter:
		// Preserve custom WriteString behaviour, including retained strings.
		return w.WriteString(string(b))
	}
	return dst.Write(b)
}

// Interface checks: a Writer is an io.WriteCloser and an io.StringWriter.
var (
	_ io.WriteCloser  = (*Writer)(nil)
	_ io.StringWriter = (*Writer)(nil)
)
