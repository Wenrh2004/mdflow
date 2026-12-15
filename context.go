package mdflow

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"iter"
	"strings"

	"github.com/Wenrh2004/mdflow/internal/drive"

	"github.com/Wenrh2004/mdflow/renderer"
	"github.com/Wenrh2004/mdflow/token"
)

// The context-aware twins of the terminal operations, for the one caller a
// streaming Markdown library exists to serve: an LLM feeding tokens into a
// render loop that a user can cancel. A plain parse of a small document is over
// in microseconds and needs none of this; a parse of a large or slowly arriving
// one wants a way out that does not involve tearing down the goroutine.
//
// Cancellation is cooperative and coarse-grained on purpose. Checking
// ctx.Err() per line would put an atomic load on the hottest loop in the
// library to serve a case that only matters across many thousands of lines, so
// the line-driven paths check once every ctxCheckLines lines. A cancelled parse
// stops promptly relative to a human's patience, which is the only clock that
// matters here.
//
// A cancelled operation returns whatever it had rendered so far together with
// ctx.Err(): the string and Render twins may have already written a prefix, and
// reporting the prefix rather than discarding it is what lets a UI keep the
// partial document it was showing.

// ctxCheckLines is how often the line-driven paths consult ctx.Err(). It is a
// power of two so the check is a mask, and large enough that the check is lost
// in the noise of the work between two consultations.
const ctxCheckLines = 1 << 10

// HTMLContext is [Parser.HTML] with cancellation. On cancellation it returns
// the HTML rendered up to that point together with ctx.Err().
func (p *Parser) HTMLContext(ctx context.Context, src string) (string, error) {
	var b strings.Builder
	b.Grow(len(src) + len(src)/2)
	err := p.renderToContext(ctx, &b, src)
	return b.String(), err
}

// RenderContext is [Parser.Render] with cancellation. If writing fails
// while the context is cancelled, the returned error wraps both errors.
func (p *Parser) RenderContext(ctx context.Context, w io.Writer, src string) error {
	switch dst := w.(type) {
	case *strings.Builder:
		return p.renderToContext(ctx, dst, src)
	case *bytes.Buffer:
		return p.renderToContext(ctx, dst, src)
	}
	dst, ok := w.(renderer.Writer)
	var buffered *bufio.Writer
	if !ok {
		buffered = bufio.NewWriter(w)
		dst = buffered
	}
	out := renderSink{dst: dst}
	ctxErr := p.renderToContext(ctx, &out, src)
	if ctxErr == nil && out.err == nil && buffered != nil {
		out.err = buffered.Flush()
		ctxErr = ctx.Err()
	}
	if out.err == nil {
		return ctxErr
	}
	if ctxErr != nil {
		return errors.Join(out.err, ctxErr)
	}
	return out.err
}

// TextContext is [Parser.Text] with cancellation.
func (p *Parser) TextContext(ctx context.Context, src string) (string, error) {
	out := collectText(p.EventsContext(ctx, src))
	return out, ctx.Err()
}

// HeadingsContext is [Parser.Headings] with cancellation.
func (p *Parser) HeadingsContext(ctx context.Context, src string) ([]Heading, error) {
	out := p.collectHeadings(p.EventsContext(ctx, src))
	return out, ctx.Err()
}

// CodeBlocksContext is [Parser.CodeBlocks] with cancellation. Once ctx is
// done the sequence stops yielding. Read ctx.Err after iteration for the reason.
func (p *Parser) CodeBlocksContext(ctx context.Context, src string) iter.Seq[CodeBlock] {
	// Positioned events wait for enclosing ranges to close. Keep those
	// cancellation points even when a code leaf is complete earlier.
	if p.chain != nil || ctx.Done() != nil {
		return codeBlocks(ctx, p.EventsWithPositionsContext(ctx, src))
	}
	return func(yield func(CodeBlock) bool) {
		bp := p.borrow()
		blocks := bp.(drive.Positionable).WithBlockPositions()
		if blocks == nil {
			p.release(bp)
			codeBlocks(ctx, p.EventsWithPositionsContext(ctx, src))(yield)
			return
		}
		defer p.release(bp)
		// Code blocks are complete leaves. Their parent ranges can still be
		// open, so avoid buffering the containing list or quote.
		drivePositioned(ctx, src, blocks, drive.EachSourceLine, func(ev token.BlockEvent, _ []token.Inline) bool {
			source := blocks.TakeSource(ev)
			if ev.Type != token.LeafBlock || ev.Leaf.Node != token.CodeBlock {
				return true
			}
			lang, meta := splitInfo(ev.Leaf.Info)
			block := CodeBlock{Language: lang, Info: ev.Leaf.Info, Meta: meta, Source: Range(source.Range)}
			if ev.Leaf.Literal {
				block.Body = ev.Leaf.Content
			}
			return ctx.Err() == nil && yield(block)
		})
	}
}

// TablesContext is [Parser.Tables] with cancellation, on the same terms as
// [Parser.CodeBlocksContext].
func (p *Parser) TablesContext(ctx context.Context, src string) iter.Seq[Table] {
	return tables(ctx, p.EventsWithPositionsContext(ctx, src))
}

// MarkdownContext is [Parser.Markdown] with cancellation. On cancellation it
// returns the Markdown serialised so far together with ctx.Err.
func (p *Parser) MarkdownContext(ctx context.Context, src string) (string, error) {
	if strings.Contains(src, "]:") {
		return p.markdownWithDefinitions(ctx, src), ctx.Err()
	}
	return renderMarkdown(buildTree(p.EventsContext(ctx, src)), nil), ctx.Err()
}

// MdastContext is [Parser.Mdast] with cancellation.
func (p *Parser) MdastContext(ctx context.Context, src string) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	root := buildTree(p.EventsWithPositionsContext(ctx, src))
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	out, err := mdastJSON(src, root)
	if err != nil {
		return nil, err
	}
	return out, ctx.Err()
}

// ChunksContext is [Parser.Chunks] with cancellation, on the same terms as
// [Parser.CodeBlocksContext].
func (p *Parser) ChunksContext(ctx context.Context, src string, budget int, counter TokenCounter) iter.Seq[Chunk] {
	return func(yield func(Chunk) bool) {
		if ctx.Err() != nil {
			return
		}
		pk := packer{src: src, budget: budget, counter: counter}
		var ids Slugger
		var b *segBuild
		depth := 0
		for e := range p.EventsWithPositionsContext(ctx, src) {
			if ctx.Err() != nil {
				return
			}
			switch e.Type {
			case EnterEvent:
				if !e.IsBlock() {
					if b != nil && b.inHeading && (e.Node == token.SoftBreak || e.Node == token.HardBreak) {
						b.heading.WriteByte('\n')
					}
					continue
				}
				if depth == 0 {
					b = &segBuild{source: clampRange(e.Source, len(src))}
					if e.Node == token.Heading {
						b.startHeading(e.Level, true)
					}
				} else if b != nil && e.Node == token.Heading {
					b.startHeading(e.Level, false)
				}
				if !IsLeafNode(e.Node) {
					depth++
				}
			case LeaveEvent:
				if !e.IsBlock() {
					continue
				}
				if b != nil && b.inHeading && e.Node == token.Heading {
					b.finishHeading(p, &ids)
				}
				if !IsLeafNode(e.Node) && depth > 0 {
					depth--
				}
				if depth == 0 && b != nil {
					if c, ok := pk.add(b.done()); ok && (ctx.Err() != nil || !yield(c)) {
						return
					}
					b = nil
				}
			case TextEvent, CodeEvent:
				if b != nil && b.inHeading {
					b.heading.WriteString(e.Text)
				}
			}
		}
		if ctx.Err() != nil {
			return
		}
		if b != nil {
			if c, ok := pk.add(b.done()); ok && (ctx.Err() != nil || !yield(c)) {
				return
			}
		}
		if pk.cur.End != 0 && ctx.Err() == nil {
			yield(pk.chunk())
		}
	}
}

// EventsContext is [Parser.Events] with cancellation: once ctx is done the
// sequence stops yielding, so a range over it ends cooperatively. It carries no
// error itself — a consumer that needs the reason reads ctx.Err() after the
// range, the way TextContext and HeadingsContext do.
func (p *Parser) EventsContext(ctx context.Context, src string) iter.Seq[Event] {
	return p.eventsContext(ctx, src, nil)
}

func (p *Parser) eventsContext(ctx context.Context, src string, defs map[int]drive.ListDefinition) iter.Seq[Event] {
	raw := p.rawEventsContext(ctx, src, defs)
	if p.chain == nil {
		return raw
	}
	return p.chain(raw)
}

// renderToContext is [Parser.renderTo] with cancellation, mirroring its two
// paths so the context spelling makes the same fast/slow choices.
func (p *Parser) renderToContext(ctx context.Context, w renderer.Writer, src string) error {
	ids := p.documentSlugs()
	switch {
	case p.chain == nil:
		return p.renderDirectContext(ctx, w, src, ids)
	default:
		p.renderEvents(w, p.EventsContext(ctx, src), ids)
		return ctx.Err()
	}
}

// renderDirectContext is [Parser.renderDirect] with a periodic cancellation
// check on the line loop.
func (p *Parser) renderDirectContext(ctx context.Context, w renderer.Writer, src string, ids *Slugger) error {
	if ok, err := p.renderRegions(ctx, w, src); ok {
		return err
	}
	bp := p.borrow()
	defer p.release(bp)
	driver := newBatchDriver(bp, src)
	defer driver.Release()
	render := func(ev token.BlockEvent, inlines []token.Inline) bool {
		p.writeBlock(w, ev, inlines, ids)
		return true
	}
	var (
		n    int
		cerr error
	)
	drive.EachLine(src, func(line string) bool {
		if n&(ctxCheckLines-1) == 0 {
			if err := ctx.Err(); err != nil {
				cerr = err
				return false
			}
		}
		n++
		return driver.FeedLine(line, render)
	})
	if cerr != nil {
		return cerr
	}
	driver.Close(render)
	return ctx.Err()
}

// rawEventsContext is [Parser.rawEvents] that stops feeding lines once ctx is
// done, so the sequence it drives ends cooperatively.
func (p *Parser) rawEventsContext(ctx context.Context, src string, defs map[int]drive.ListDefinition) iter.Seq[Event] {
	return func(yield func(Event) bool) {
		bp := p.borrow()
		defer p.release(bp)
		if defs != nil {
			bp.CaptureListDefinitions(defs)
		}
		driver := newBatchDriver(bp, src)
		defer driver.Release()
		emit := func(ev token.BlockEvent, inlines []token.Inline) bool {
			if len(defs) != 0 && ev.Leaf.Node == token.Paragraph {
				bindListDefinition(defs, ev.Seq, inlines)
			}
			return p.emitDocumentEvent(ev, inlines, yield)
		}
		ok := true
		n := 0
		drive.EachLine(src, func(line string) bool {
			if n&(ctxCheckLines-1) == 0 && ctx.Err() != nil {
				ok = false
				return false
			}
			n++
			ok = driver.FeedLine(line, emit)
			return ok
		})
		if ok {
			driver.Close(emit)
		}
	}
}
