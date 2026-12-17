package parser

import (
	"github.com/Wenrh2004/mdflow/internal/drive"
	"github.com/Wenrh2004/mdflow/token"
)

// The facade's side of the block machine. BlockState's driver operations are
// unexported so they stay out of the extension API; blockDriver exposes them
// to package drive, which the mdflow facade imports. blockDriver shares
// BlockState's memory layout, so converting between them is free.

func init() {
	drive.NewBlock = func(rules any) drive.Block {
		return (*blockDriver)(newBlockState(rules.(*RuleSet)))
	}
}

func eachLine(src string, fn func(line string) bool) { drive.EachLine(src, fn) }

type blockDriver BlockState

var (
	_ drive.Block      = (*blockDriver)(nil)
	_ drive.PatchBlock = (*blockDriver)(nil)
	_ drive.Cursor     = (*inlineCursor)(nil)
)

func (d *blockDriver) state() *BlockState { return (*BlockState)(d) }

func (d *blockDriver) FeedLine(line string) []token.BlockEvent { return d.state().feedLine(line) }
func (d *blockDriver) CloseAll() []token.BlockEvent            { return d.state().closeAll() }
func (d *blockDriver) TrailingEvents() []token.BlockEvent      { return d.state().trailingEvents() }
func (d *blockDriver) SealLinkReferences()                     { d.references.seal() }
func (d *blockDriver) ReleaseEvents()                          { d.state().releaseEvents() }
func (d *blockDriver) SealReferences()                         { d.state().sealReferences() }
func (d *blockDriver) HeldCount() int                          { return d.state().heldCount() }
func (d *blockDriver) ReferenceFingerprint() uint64            { return d.state().referenceFingerprint() }
func (d *blockDriver) Total() int                              { return d.state().total() }
func (d *blockDriver) Clone() drive.Block                      { return (*blockDriver)(d.state().clone()) }
func (d *blockDriver) Reset()                                  { d.state().reset(d.rules) }
func (d *blockDriver) AtDocumentRest() bool                    { return d.state().atDocumentRest() }

func (d *blockDriver) CaptureListDefinitions(defs map[int]drive.ListDefinition) {
	d.listDefinitions = defs
}

func (d *blockDriver) PatchState() drive.PatchState {
	view := drive.PatchState{Seq: d.seq, Depth: len(d.stack), Held: d.held}
	if lf := d.leaf; lf != nil {
		view.HasLeaf = true
		view.Leaf = token.Leaf{Node: lf.node, Tag: lf.tag, Info: lf.info, Literal: lf.literal, Context: lf.context}
		view.Lines = lf.lines[:len(lf.lines)-lf.pendingBlank]
		view.Preview = d.rules.previews[lf.tag] != nil
	}
	return view
}

func (d *blockDriver) PatchLooseLists(yield func(int)) {
	for _, c := range d.stack {
		if c.node == token.List && c.loose {
			yield(d.seq + c.openEvent)
		}
	}
}

func (d *blockDriver) PatchPreview(lines []string, cursor any, final bool, yield func(token.BlockEvent)) (int, any) {
	return d.rules.previews[d.leaf.tag](lines, d.leaf.scratch, cursor, final, yield)
}

func (d *blockDriver) PatchClone(held, lines, events int, cursor any) drive.Block {
	out := d.state().cloneTail(held, lines)
	if events > 0 {
		out.previewTail = &previewTail{events: events, cursor: cursor}
	}
	return (*blockDriver)(out)
}

func (d *blockDriver) SetSpeculativeInline(enabled bool) { d.speculativeInline = enabled }

func (d *blockDriver) PrepareProvisional() {
	for _, prepare := range d.rules.provisionalPrepares {
		prepare(d.state())
	}
}

func (d *blockDriver) AppendInline(dst []token.Inline, leaf token.Leaf) ([]token.Inline, drive.Cursor) {
	tokens, cursor := d.state().appendInline(dst, leaf)
	if cursor == nil {
		return tokens, nil // a typed nil would read as a paused cursor
	}
	return tokens, cursor
}

// WithSourcePositions installs a sidecar for this borrowed parse only.
func (d *blockDriver) WithSourcePositions() drive.Positioned {
	d.positions = &blockSource{bySeq: make(map[int]*positionedBlockEvent)}
	return positionedDriver{d}
}

func (d *blockDriver) WithBlockPositions() drive.Positioned {
	r := d.rules
	if !r.canSkipInlines || len(r.documentClosers) != 0 || r.inline.emphasisFlanking != nil || r.inline.softBreakPolicy != nil {
		return nil
	}
	blocks := d.WithSourcePositions()
	d.positions.blocksOnly = true
	return blocks
}

type positionedDriver struct{ *blockDriver }

func (d positionedDriver) SetLine(start, end int) {
	d.positions.line.start, d.positions.line.end = start, end
}

func (d positionedDriver) AppendInline(dst []token.Inline, leaf token.Leaf) ([]token.Inline, drive.Cursor) {
	p := d.positions
	if p.blocksOnly {
		return nil, nil
	}
	seq := p.leafSeq[p.inlineHead]
	p.inlineHead++
	if p.inlineHead == len(p.leafSeq) {
		p.leafSeq = p.leafSeq[:0]
		p.inlineHead = 0
	}
	if leaf.Literal || leaf.Content == "" {
		return nil, nil
	}
	switch leaf.Node {
	case token.Heading, token.Paragraph, token.CustomLeaf:
	default:
		return nil, nil
	}
	info := p.bySeq[seq]
	tokens, cursor := d.rules.inline.startPositioned(dst, leaf.Content, leaf.Context, &d.references, d.document, &info.source.Inline)
	if cursor == nil {
		return tokens, nil
	}
	return tokens, cursor
}

func (d positionedDriver) TakeSource(event token.BlockEvent) *drive.BlockSource {
	info := d.positions.bySeq[event.Seq]
	delete(d.positions.bySeq, event.Seq)
	if !d.positions.blocksOnly && event.Type == token.LeafBlock {
		if event.Leaf.Literal {
			info.source.Inline = []drive.Range{info.content.source(drive.Range{End: len(event.Leaf.Content)})}
		} else {
			for i, r := range info.source.Inline {
				info.source.Inline[i] = info.content.source(r)
			}
		}
	}
	return info.source
}

// CloneFor implements drive.Cursor; the Block is always a blockDriver.
func (c *inlineCursor) CloneFor(b drive.Block) drive.Cursor {
	var block *BlockState
	if b != nil {
		block = b.(*blockDriver).state()
	}
	if cloned := c.cloneFor(block); cloned != nil {
		return cloned
	}
	return nil
}
