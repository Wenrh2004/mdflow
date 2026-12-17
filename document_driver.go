package mdflow

import (
	"strings"

	"github.com/Wenrh2004/mdflow/internal/drive"

	"github.com/Wenrh2004/mdflow/token"
)

// documentEmitter consumes one block event whose inline phase is complete.
// The callback is synchronous: inlines only has to remain valid for the call.
type documentEmitter func(token.BlockEvent, []token.Inline) bool

// documentDriver joins the sequential block phase to the resumable inline
// phase. Ordinary documents never enter suffix: each block event goes straight
// from BlockState to the emitter. Once an inline cursor pauses, the driver holds
// that event and the raw suffix behind it until the earliest cursor can resume.
//
// This is deliberately a queue rather than a document buffer. Definitions keep
// arriving through BlockState one line at a time, and every resolved prefix is
// released immediately. Each queued event is started once, cleared when
// consumed, and moved only by amortised compaction.
type documentDriver struct {
	blocks drive.Block

	suffix     []token.BlockEvent
	suffixHead int
	cursor     drive.Cursor
	closed     bool
	released   bool

	// sealUndefinedAfter, when > 0, is the streaming seal-undefined policy: once
	// this many block events queue behind a cursor blocked on an undefined
	// shortcut reference, the reference commits as literal text rather than
	// withholding all output until Close. Zero keeps strict CommonMark behaviour.
	sealUndefinedAfter int

	scratch []token.Inline // reused token buffer; see start
}

func newDocumentDriver(blocks drive.Block) *documentDriver {
	return &documentDriver{blocks: blocks}
}

// newBatchDriver is the driver for a whole document that is already in hand.
//
// A link reference definition always spells its label's closing bracket
// immediately followed by a colon, so a source with no "]:" anywhere can never
// define a reference. Sealing the resolver up front then lets an undefined
// shortcut reference ([1], [x], [citation needed]) resolve to literal text on
// the spot instead of holding every later block until end of input — which
// keeps Render streaming and bounded for exactly the text LLMs produce. Output
// is unchanged: with no definitions, Close would have sealed the same way.
func newBatchDriver(blocks drive.Block, src string) documentDriver {
	if !strings.Contains(src, "]:") {
		blocks.SealLinkReferences()
	}
	return documentDriver{blocks: blocks}
}

// FeedLine advances the block machine, then tries the earliest unresolved
// suffix even when the block batch is empty. A definition-only paragraph emits
// no block event, but closing it may still unlock that suffix.
func (d *documentDriver) FeedLine(line string, emit documentEmitter) bool {
	if d.closed || d.released {
		return false
	}
	events := d.blocks.FeedLine(line)
	if !d.hasSuffix() && len(events) == 0 {
		return true
	}
	var keepGoing bool
	if d.hasSuffix() {
		d.queue(events)
		keepGoing = d.drain(emit)
	} else {
		keepGoing = d.consumeFresh(events, emit)
	}
	if keepGoing {
		keepGoing = d.applySealPolicy(emit)
	}
	d.blocks.ReleaseEvents()
	return keepGoing
}

// Blocked reports whether the driver is currently withholding output behind an
// unresolved reference, and the definition key it waits on.
func (d *documentDriver) Blocked() (string, bool) {
	if d.cursor == nil {
		return "", false
	}
	return d.cursor.PendingLabel()
}

// applySealPolicy enforces the streaming seal-undefined policy: while a cursor
// is blocked on an undefined reference and at least sealUndefinedAfter block
// events have queued behind it, resolve that leaf to literal text and drain what
// follows. Off (and a no-op) unless the policy is configured.
func (d *documentDriver) applySealPolicy(emit documentEmitter) bool {
	if d.sealUndefinedAfter <= 0 {
		return true
	}
	for d.cursor != nil && d.queuedBehindHead() >= d.sealUndefinedAfter {
		if !d.forceHeadLiteral(emit) {
			return false
		}
		if !d.drain(emit) {
			return false
		}
	}
	return true
}

// queuedBehindHead counts the block events queued behind the blocked head leaf.
func (d *documentDriver) queuedBehindHead() int {
	return len(d.suffix) - d.suffixHead - 1
}

// forceHeadLiteral resolves the blocked head leaf with undefined references
// turned to literal text, emits it, and clears the cursor. The shared resolver
// is left untouched, so forward definitions elsewhere still resolve.
func (d *documentDriver) forceHeadLiteral(emit documentEmitter) bool {
	tokens, _ := d.cursor.ForceLiteral()
	d.cursor.Release()
	d.cursor = nil
	event := d.suffix[d.suffixHead]
	keepGoing := emit(event, tokens)
	d.popSuffix()
	return keepGoing
}

// Close registers final definitions, seals the document, and drains the inline
// work before running document closers.
func (d *documentDriver) Close(emit documentEmitter) bool {
	if d.closed || d.released {
		return true
	}
	events := d.blocks.CloseAll()
	d.blocks.SealReferences()
	d.closed = true
	var keepGoing bool
	if d.hasSuffix() {
		d.queue(events)
		keepGoing = d.drain(emit)
	} else {
		keepGoing = d.consumeFresh(events, emit)
	}
	d.blocks.ReleaseEvents()
	if !keepGoing {
		return false
	}
	keepGoing = d.consumeFresh(d.blocks.TrailingEvents(), emit)
	d.blocks.ReleaseEvents()
	return keepGoing
}

// clone snapshots both phases for Stream.Provisional. The live cursor must be
// rebound to the cloned BlockState so speculative sealing cannot affect the
// live resolver.
func (d *documentDriver) clone() *documentDriver {
	return d.cloneWithBlocks(d.blocks.Clone())
}

func (d *documentDriver) cloneWithBlocks(blocks drive.Block) *documentDriver {
	// sealUndefinedAfter is intentionally not copied: the clone exists for a
	// Provisional snapshot, whose Close seals the resolver unconditionally, so an
	// undefined reference already resolves to literal text without the policy.
	out := &documentDriver{blocks: blocks, closed: d.closed}
	if !d.hasSuffix() {
		return out
	}
	out.suffix = append([]token.BlockEvent(nil), d.suffix[d.suffixHead:]...)
	if d.cursor != nil {
		out.cursor = d.cursor.CloneFor(blocks)
	}
	return out
}

// Release abandons a tentative suffix. It is idempotent so every early-break,
// cancellation and normal-close path can defer it without coordinating.
func (d *documentDriver) Release() {
	if d == nil || d.released {
		return
	}
	if d.cursor != nil {
		d.cursor.Release()
		d.cursor = nil
	}
	for i := d.suffixHead; i < len(d.suffix); i++ {
		d.suffix[i] = token.BlockEvent{}
	}
	d.suffix = d.suffix[:0]
	d.suffixHead = 0
	// The scratch tokens alias leaf source; drop them so a finished document is
	// not kept alive through a buffer nobody will read again.
	d.scratch = nil
	d.released = true
}

func (d *documentDriver) hasSuffix() bool { return d.suffixHead < len(d.suffix) }

// consumeFresh preserves the no-reference hot path: completed events call the
// emitter directly and never touch the suffix queue.
func (d *documentDriver) consumeFresh(events []token.BlockEvent, emit documentEmitter) bool {
	for i := range events {
		ev := &events[i]
		if ev.Type != token.LeafBlock {
			if !emit(*ev, nil) {
				return false
			}
			continue
		}
		tokens, cursor := d.start(ev)
		if cursor != nil {
			d.cursor = cursor
			d.suffix = append(d.suffix, *ev)
			d.queue(events[i+1:])
			return true
		}
		if !emit(*ev, tokens) {
			return false
		}
	}
	return true
}

func (d *documentDriver) queue(events []token.BlockEvent) {
	d.suffix = append(d.suffix, events...)
}

func (d *documentDriver) drain(emit documentEmitter) bool {
	for d.hasSuffix() {
		event := d.suffix[d.suffixHead]
		var tokens []token.Inline
		if d.cursor == nil {
			if event.Type == token.LeafBlock {
				var cursor drive.Cursor
				tokens, cursor = d.start(&event)
				if cursor != nil {
					d.cursor = cursor
					return true
				}
			}
		} else {
			var complete bool
			tokens, complete = d.cursor.Resume()
			if !complete {
				return true
			}
		}

		keepGoing := emit(event, tokens)
		if d.cursor != nil {
			d.cursor.Release()
			d.cursor = nil
		}
		d.popSuffix()
		if !keepGoing {
			return false
		}
	}
	return true
}

func (d *documentDriver) start(event *token.BlockEvent) ([]token.Inline, drive.Cursor) {
	if event.Type != token.LeafBlock {
		return nil, nil
	}
	// The emitter contract makes tokens valid only for the call, so one scratch
	// buffer serves every leaf of the document.
	tokens, cursor := d.blocks.AppendInline(d.scratch, event.Leaf)
	if cap(tokens) > cap(d.scratch) {
		d.scratch = tokens[:0]
	}
	return tokens, cursor
}

func (d *documentDriver) popSuffix() {
	d.suffix[d.suffixHead] = token.BlockEvent{}
	d.suffixHead++
	if d.suffixHead == len(d.suffix) {
		d.suffix = d.suffix[:0]
		d.suffixHead = 0
		return
	}
	// Moving only after at least half the buffer became dead makes compaction
	// amortised linear; the small floor avoids copying short reference bursts.
	if d.suffixHead < 64 || d.suffixHead*2 < len(d.suffix) {
		return
	}
	remaining := copy(d.suffix, d.suffix[d.suffixHead:])
	clear(d.suffix[remaining:])
	d.suffix = d.suffix[:remaining]
	d.suffixHead = 0
}
