package mdflow

import (
	"context"
	"iter"

	"github.com/Wenrh2004/mdflow/internal/drive"
	"github.com/Wenrh2004/mdflow/token"
)

// Range is a half-open byte interval [Start, End) in the original source.
// Equal endpoints denote a zero-width range.
type Range struct{ Start, End int }

// LineCol returns the 1-based line and 1-based byte column at offset in src.
// Offsets outside src are clamped to its bounds. LF, CR and CRLF each end one
// line. Both bytes of CRLF belong to the line they end.
func LineCol(src string, offset int) (line, col int) {
	offset = min(len(src), max(0, offset))
	line, col = 1, offset+1
	drive.EachSourceLine(src, func(text string, start, end int) bool {
		if offset < end || end == start+len(text) {
			col = offset - start + 1
			return false
		}
		line++
		col = offset - end + 1
		return true
	})
	return line, col
}

// EventsWithPositions is [Parser.Events] with byte ranges into src. For input
// received in chunks, src is the concatenation of those chunks.
//
// Block pairs share the range of the whole construct, including its markers
// and internal line endings. A blank line that merely terminates a block is
// excluded. Inline ranges start after any consumed container prefixes and
// indentation. A range crossing lines also spans the intervening prefixes.
// Paired inline events mark the opening and closing syntax separately. Link
// and image destinations and titles stay on Enter and have no separate ranges.
// Code spans include their backticks. Soft breaks cover the original line
// ending and hard breaks also include the space or backslash spelling.
//
// Text and code refer to the bytes as written. Event.Text can differ after
// escape and entity decoding, code whitespace normalisation, or replacement
// of NUL and invalid UTF-8. A source NUL still occupies one byte. Synthetic
// extension events may have zero-width ranges. Middleware that rebuilds an
// Event literal must copy Source to preserve the position.
func (p *Parser) EventsWithPositions(src string) iter.Seq[Event] {
	return p.eventsWithPositions(context.Background(), src)
}

// EventsWithPositionsBytes is [Parser.EventsWithPositions] for a byte slice.
// The source may be aliased by the returned sequence and its events.
func (p *Parser) EventsWithPositionsBytes(src []byte) iter.Seq[Event] {
	return p.EventsWithPositions(asString(src))
}

// EventsWithPositionsContext is [Parser.EventsWithPositions] with cooperative
// cancellation. Read ctx.Err after iteration for the cancellation reason.
func (p *Parser) EventsWithPositionsContext(ctx context.Context, src string) iter.Seq[Event] {
	return p.eventsWithPositions(ctx, src)
}

func (p *Parser) eventsWithPositions(ctx context.Context, src string) iter.Seq[Event] {
	var seq iter.Seq[Event] = func(yield func(Event) bool) {
		p.drivePositions(ctx, src, drive.EachSourceLine, yield)
	}
	if p.chain != nil {
		return p.chain(seq)
	}
	return seq
}

func (p *Parser) drivePositions(ctx context.Context, src string, lines func(string, func(string, int, int) bool) bool, yield func(Event) bool) {
	bp := p.borrow()
	defer p.release(bp)
	blocks := bp.(drive.Positionable).WithSourcePositions()

	// A container's opening event needs its final end. Buffer the open
	// container's events until it closes, keeping the shared ranges by pointer.
	type pendingEvent struct {
		event     Event
		container *drive.BlockSource
	}
	var pending []pendingEvent
	depth := 0
	yieldAt := func(e Event, r drive.Range) bool {
		e.Source = Range(r)
		return ctx.Err() == nil && yield(e)
	}
	emit := func(block token.BlockEvent, inlines []token.Inline) bool {
		source := blocks.TakeSource(block)
		switch block.Type {
		case token.OpenBlock:
			depth++
			pending = append(pending, pendingEvent{ContainerEvent(EnterEvent, block), source})
			return true
		case token.CloseBlock:
			depth--
			pending = append(pending, pendingEvent{ContainerEvent(LeaveEvent, block), source})
			if depth == 0 {
				for _, e := range pending {
					if e.container != nil {
						e.event.Source = Range(e.container.Range)
					}
					if !yieldAt(e.event, drive.Range(e.event.Source)) {
						return false
					}
				}
				clear(pending)
				pending = pending[:0]
			}
			return true
		default:
			i := 0
			return p.emitLeaf(block.Leaf, block.Seq, inlines, func(e Event) bool {
				r := source.Range
				if !e.IsBlock() {
					r = source.Inline[i]
					i++
				}
				if depth == 0 {
					return yieldAt(e, r)
				}
				e.Source = Range(r)
				pending = append(pending, pendingEvent{event: e})
				return true
			})
		}
	}
	drivePositioned(ctx, src, blocks, lines, emit)
}

func drivePositioned(ctx context.Context, src string, blocks drive.Positioned, lines func(string, func(string, int, int) bool) bool, emit documentEmitter) {
	driver := newBatchDriver(blocks, src)
	defer driver.Release()
	if lines(src, func(line string, start, end int) bool {
		if ctx.Err() != nil {
			return false
		}
		blocks.SetLine(start, end)
		return driver.FeedLine(line, emit)
	}) && ctx.Err() == nil {
		driver.Close(emit)
	}
}
