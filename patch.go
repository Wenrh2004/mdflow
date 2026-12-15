package mdflow

import (
	"encoding/json"
	"strings"

	"github.com/Wenrh2004/mdflow/internal/drive"
	"github.com/Wenrh2004/mdflow/renderer/html"
	"github.com/Wenrh2004/mdflow/token"
)

// PatchOp is an operation in the incremental HTML protocol.
type PatchOp string

const (
	PatchOpOpen        PatchOp = "open"
	PatchOpAppend      PatchOp = "append"
	PatchOpPatch       PatchOp = "patch"
	PatchOpClose       PatchOp = "close"
	PatchOpReplaceTail PatchOp = "replaceTail"
)

// Patch is one incremental HTML operation. The JSON object can be sent as an
// SSE data value or as an element of a WebSocket JSON array. ID is the block's
// zero-based token.BlockEvent.Seq (including ID 0). Only replaceTail omits ID.
// Close names the ID of the corresponding open, rather than the ordinal of
// the parser's container-close event.
//
// Open kinds are paragraph, heading, code_block, thematic_break, blockquote,
// list, list_item, table, table_head, table_body, table_row, table_cell and
// custom. A custom node carries attrs.tag from token.Tag.String. Append adds
// inner HTML. Close ends the appendable body. A closed node accepts only
// layout attribute patches. List tightness governs the wrappers around
// direct item paragraphs and the newlines between item children, including
// children that have already closed.
//
// A patch may carry kind and attrs to reclassify a still-open node at the
// same ID. A setext heading keeps the paragraph's body. A paragraph promoted
// to a table (or reparsed as a list or another container) discards the leaf
// body on serialisation. Its children open at their own event ordinals and
// receive any needed body HTML. Pending line classification follows the
// classic stream snapshot, so a later view can reclassify an open node.
//
// Provisional views can patch attrs.suppressed to true on a still-open node.
// A suppressed node is omitted entirely. This is how SpeculativeTail and
// AddProvisionalPrepare can hide a possible table header after durable appends
// have started. Discarding the view also discards suppression, so the next
// view can show the same body without repeating appends.
//
// ReplaceTail carries HTML from the durable frontier to the end of the view,
// including any closing markup of still-open nodes. Apply each provisional
// batch on top of the durable operations, discarding the preceding view.
type Patch struct {
	Op    PatchOp `json:"op"`
	ID    int     `json:"id,omitempty"`
	Kind  string  `json:"kind,omitempty"`
	Attrs Attrs   `json:"attrs,omitzero"`
	HTML  string  `json:"html,omitempty"`
}

// Attrs carries render-affecting attributes for a Patch. Tight is optional and
// distinguishes false (loose) from an absent update. Lists render as tight
// until their layout is known. Prefix and Suffix carry renderer-provided
// wrappers for custom nodes. A custom leaf without wrappers appends its
// complete rendered HTML. XHTML controls the thematic break spelling.
type Attrs struct {
	Tight    *bool  `json:"tight,omitempty"`
	Ordered  bool   `json:"ordered,omitempty"`
	Start    int    `json:"start,omitempty"`
	Level    int    `json:"level,omitempty"`
	Info     string `json:"info,omitempty"`
	Language string `json:"language,omitempty"`
	// ID is the heading fragment when heading anchors are enabled. It is not
	// the block ordinal; that is Patch.ID.
	ID         string `json:"id,omitempty"`
	Align      string `json:"align,omitempty"`
	Header     bool   `json:"header,omitempty"`
	Newline    bool   `json:"newline,omitempty"`
	BreakAfter bool   `json:"breakAfter,omitempty"`
	Tag        string `json:"tag,omitempty"`
	Prefix     string `json:"prefix,omitempty"`
	Suffix     string `json:"suffix,omitempty"`
	Container  bool   `json:"container,omitempty"`
	XHTML      bool   `json:"xhtml,omitempty"`
	Suppressed bool   `json:"suppressed,omitempty"`
}

// Keep the original JSON field order, including the trailing block ID.
type patchJSON struct {
	Op    PatchOp `json:"op"`
	Kind  string  `json:"kind,omitempty"`
	Attrs *Attrs  `json:"attrs,omitempty"`
	HTML  string  `json:"html,omitempty"`
	ID    *int    `json:"id,omitempty"`
}

// Batches borrow optional fields from the slice. Single operations copy
// only the fields present so the entire value receiver needn't escape.
func (p *Patch) jsonFields() (fields patchJSON, hasID, hasAttrs bool) {
	fields = patchJSON{Op: p.Op, Kind: p.Kind, HTML: p.HTML}
	return fields, p.Op != PatchOpReplaceTail, p.Attrs != (Attrs{})
}

// MarshalJSON encodes one operation, preserving ID 0 on all block operations.
func (p Patch) MarshalJSON() ([]byte, error) {
	fields, hasID, hasAttrs := p.jsonFields()
	if hasID {
		fields.ID = new(p.ID)
	}
	if hasAttrs {
		fields.Attrs = new(p.Attrs)
	}
	return json.Marshal(fields)
}

// MarshalPatches returns the same JSON as json.Marshal(ops), encoding a
// [PatchStream] batch in one pass without marshalling each operation separately.
// A nil slice encodes as null and an empty non-nil slice as [].
func MarshalPatches(ops []Patch) ([]byte, error) {
	if ops == nil {
		return []byte("null"), nil
	}
	fields := make([]patchJSON, len(ops))
	for i := range ops {
		p := &ops[i]
		f, hasID, hasAttrs := p.jsonFields()
		if hasID {
			f.ID = &p.ID
		}
		if hasAttrs {
			f.Attrs = &p.Attrs
		}
		fields[i] = f
	}
	return json.Marshal(fields)
}

// PatchStream is an incremental parse session with stable block IDs. It is
// a sibling of Stream and is enabled explicitly with [Parser.PatchStream]. It
// targets the built-in HTML renderer and its HTML5 and XHTML options. Like
// Stream, it uses direct rendering before event middleware. Use one session
// per document.
//
// A leaf or text override can replace the entire literal prefix. With
// either override or a different renderer, all blocks use custom ops and
// become durable at the same boundaries as Stream. Their tag is the node
// name for built-ins. Provisional still covers the entire uncommitted tail.
//
// Accumulate Feed results as durable operations. For each UI refresh, apply
// them followed by the current Provisional result. Finish returns the last
// durable operations, giving the complete HTML without a provisional tail.
//
// Plain prose is appended a stable prefix at a time. The conservative scan
// leaves inline syntax it cannot prove stable in the provisional suffix.
// An opener near the beginning can keep the whole body provisional, so
// repeatedly requesting that view can still take quadratic time and bytes.
// Unresolved references and accumulators without an incremental preview can
// likewise keep a suffix provisional until the parser resolves it. The
// stable-prefix scanner currently cuts at an ASCII space after a plain word,
// so a long paragraph without spaces (including a CJK run) can also remain
// in the provisional suffix.
type PatchStream struct {
	stream   *Stream
	rendered bool
	ops      []Patch
	next     int // ordinal of the next complete block event
	stack    []patchFrame
	leaf     *patchLeaf
	table    patchPreview
	// ids mirrors Stream.ids for the patch protocol. ApplyPatches rebuilds
	// heading tags from attributes, so the fragment has to travel on the open
	// rather than inside renderer output. Provisional clones it.
	ids Slugger
}

type patchFrame struct {
	node     Patch
	children int
	lastKind string
}

func (f *patchFrame) child(kind string) {
	f.children++
	f.lastKind = kind
}

type patchLeaf struct {
	node      Patch
	bodyBytes int
	lines     int
	text      patchText
	lastKind  string // parent's previous child, before this leaf opened
}

type patchPreview struct {
	start, lines int
	cursor       any
}

// PatchStream starts an incremental HTML patch session. Stream options apply
// to the underlying session. SpeculativeTail changes only Provisional.
func (p *Parser) PatchStream(opts ...StreamOption) *PatchStream {
	s := &PatchStream{stream: p.Stream(opts...)}
	h, builtIn := p.cfg.Renderer.(*html.Renderer)
	s.rendered = !builtIn || !h.AllowsIncrementalBlocks()
	s.stream.patches = s
	return s
}

// Stream returns the underlying session. Read-only calls such as Provisional,
// BlockCount and Blocked are available. Call Feed and Finish on PatchStream
// alone, since those methods advance the underlying session.
func (s *PatchStream) Stream() *Stream { return s.stream }

// Feed consumes markdown and returns newly durable operations.
func (s *PatchStream) Feed(chunk string) []Patch {
	if s.stream.closed || chunk == "" {
		return nil
	}
	s.stream.Feed(chunk)
	if !s.rendered {
		s.advance()
	}
	return s.takeOps()
}

// Finish emits the remaining durable operations. Repeated calls are empty.
func (s *PatchStream) Finish() []Patch {
	s.stream.Finish()
	s.stream.patches = nil
	s.ids = Slugger{}
	s.stack, s.leaf, s.table = nil, nil, patchPreview{}
	return s.takeOps()
}

func (s *PatchStream) takeOps() []Patch {
	ops := s.ops
	s.ops = nil
	return ops
}

// consumeRendered preserves the exact bytes emitted by the live renderer.
// A hook can depend on the complete block. Calling it again or appending a
// literal prefix in advance would change the result.
func (s *PatchStream) consumeRendered(ev token.BlockEvent, body string) {
	if ev.Type == token.CloseBlock {
		last := len(s.stack) - 1
		id := s.stack[last].node.ID
		s.stack = s.stack[:last]
		s.ops = append(s.ops, Patch{Op: PatchOpClose, ID: id, Attrs: Attrs{Suffix: body}})
		return
	}
	kind, tag := ev.Container, ev.Tag
	if ev.Type == token.LeafBlock {
		kind, tag = ev.Leaf.Node, ev.Leaf.Tag
	}
	node := Patch{Op: PatchOpOpen, ID: ev.Seq, Kind: "custom", Attrs: Attrs{Tag: kind.String()}}
	if kind == token.CustomLeaf || kind == token.CustomContainer {
		node.Attrs.Tag = tag.String()
	}
	if ev.Type == token.OpenBlock {
		node.Attrs.Container, node.Attrs.Prefix = true, body
		s.ops = append(s.ops, node)
		s.stack = append(s.stack, patchFrame{node: node})
		return
	}
	s.ops = append(s.ops, node)
	s.ops = addPatchBody(s.ops, ev.Seq, body)
	s.ops = append(s.ops, Patch{Op: PatchOpClose, ID: ev.Seq})
}

func (s *PatchStream) consume(ev token.BlockEvent, inlines []token.Inline) {
	if ev.Seq < s.next {
		return // already consumed from a held buffer or accumulator preview
	}
	s.next = ev.Seq + 1
	if ev.Type == token.CloseBlock {
		last := len(s.stack) - 1
		node := s.stack[last].node
		s.stack = s.stack[:last]
		var attrs Attrs
		if node.Kind == "list" {
			attrs.Tight = &ev.Tight
		}
		if node.Attrs.Container {
			attrs.Suffix = s.stream.p.patchRender(ev, nil)
		}
		s.ops = append(s.ops, Patch{Op: PatchOpClose, ID: node.ID, Attrs: attrs})
		return
	}
	node := s.stream.p.patchNode(ev)
	if s.stream.p.headingIDs && ev.Type == token.LeafBlock && ev.Leaf.Node == token.Heading {
		node.Attrs.ID = s.stream.p.headingID(&s.ids, headingInlineText(inlines))
	}
	bodyBytes := 0
	if leaf := s.leaf; leaf != nil {
		bodyBytes = leaf.bodyBytes
		s.reclassify(node)
		s.leaf = nil
	} else {
		s.open(node)
	}
	if ev.Type == token.OpenBlock {
		s.stack = append(s.stack, patchFrame{node: node})
		return
	}
	body := s.stream.p.patchBody(node, ev, inlines)
	s.ops = addPatchBody(s.ops, node.ID, body[bodyBytes:])
	s.ops = append(s.ops, Patch{Op: PatchOpClose, ID: node.ID})
}

func (s *PatchStream) open(node Patch) {
	if len(s.stack) > 0 {
		s.stack[len(s.stack)-1].child(node.Kind)
	}
	s.ops = append(s.ops, node)
}

func (s *PatchStream) reclassify(node Patch) {
	if s.leaf.node.Kind == node.Kind && s.leaf.node.Attrs == node.Attrs {
		return
	}
	s.ops = append(s.ops, Patch{Op: PatchOpPatch, ID: node.ID, Kind: node.Kind, Attrs: node.Attrs})
	if len(s.stack) > 0 {
		s.stack[len(s.stack)-1].lastKind = node.Kind
	}
}

func addPatchBody(ops []Patch, id int, body string) []Patch {
	if body != "" {
		ops = append(ops, Patch{Op: PatchOpAppend, ID: id, HTML: body})
	}
	return ops
}

func (s *PatchStream) advance() {
	driver := s.stream.driver
	blocks := driver.blocks.(drive.PatchBlock)
	view := blocks.PatchState()
	if !driver.hasSuffix() {
		for i := max(0, s.next-view.Seq); i < driver.blocks.HeldCount(); i++ {
			ev := view.Held[i]
			inlines, ok := s.previewInline(ev)
			if !ok {
				break
			}
			ev.Seq = view.Seq + i
			s.consume(ev, inlines)
		}
		if s.next >= view.Seq+len(view.Held) {
			s.advanceLeaf(blocks, view)
		}
	}
	blocks.PatchLooseLists(s.loosen)
}

func (s *PatchStream) loosen(id int) {
	for i := len(s.stack) - 1; i >= 0; i-- {
		node := &s.stack[i].node
		if node.ID == id && node.Attrs.Tight == nil {
			loose := false
			node.Attrs.Tight = &loose
			s.ops = append(s.ops, Patch{Op: PatchOpPatch, ID: id, Attrs: Attrs{Tight: &loose}})
			return
		}
	}
}

// A held leaf can contain references whose rendering depends on later input
// or on document-wide inline state. Leave those leaves to the live driver.
func (s *PatchStream) previewInline(ev token.BlockEvent) ([]token.Inline, bool) {
	if ev.Type != token.LeafBlock || ev.Leaf.Literal {
		return nil, true
	}
	if strings.Contains(ev.Leaf.Content, "[") {
		return nil, false
	}
	return s.stream.p.cfg.Rules.ParseInline(ev.Leaf), true
}

func (s *PatchStream) advanceLeaf(blocks drive.PatchBlock, view drive.PatchState) {
	id := view.Seq + len(view.Held)
	switch {
	case view.Preview:
		s.advancePreview(blocks, id, view.Lines)
	case view.Leaf.Literal && (view.Leaf.Node == token.CodeBlock || isPatchMath(view.Leaf)):
		node := s.stream.p.patchNode(token.BlockEvent{Seq: id, Leaf: view.Leaf})
		leaf := s.openLeaf(node)
		for _, line := range view.Lines[leaf.lines:] {
			body := patchEscapeLiteral(view.Leaf, line) + "\n"
			s.ops = addPatchBody(s.ops, id, body)
			leaf.bodyBytes += len(body)
		}
		leaf.lines = len(view.Lines)
	case view.Leaf.Node == token.Paragraph:
		if len(view.Lines) != 0 && !strings.HasPrefix(view.Lines[0], "[") {
			s.advanceText(id, view.Lines[0], false)
		}
	case !view.HasLeaf && view.Depth == 0:
		pending := s.stream.pending.String()
		// These starters can change block kind mid-line. A leading [ can
		// instead disappear into a reference definition, so leave it in the tail.
		if text, ok := patchPendingText(pending); ok {
			s.advanceText(id, text, true)
		}
	}
}

func (s *PatchStream) openLeaf(node Patch) *patchLeaf {
	if s.leaf == nil {
		s.leaf = &patchLeaf{node: node}
		if len(s.stack) > 0 {
			s.leaf.lastKind = s.stack[len(s.stack)-1].lastKind
		}
		s.open(node)
	} else {
		s.reclassify(node)
		s.leaf.node = node
	}
	return s.leaf
}

func (s *PatchStream) advancePreview(blocks drive.PatchBlock, id int, lines []string) {
	if s.table.cursor == nil || s.table.start != id {
		s.table = patchPreview{start: id}
	}
	if s.table.lines == len(lines) {
		return
	}
	// Stage a preview batch before consuming any of it in case it contains
	// an inline that depends on a reference definition.
	var events []patchSnapshotEvent
	ready := true
	count, cursor := blocks.PatchPreview(lines[s.table.lines:], s.table.cursor, false, func(ev token.BlockEvent) {
		if ready {
			var inlines []token.Inline
			inlines, ready = s.previewInline(ev)
			ev.Seq = s.next + len(events)
			events = append(events, patchSnapshotEvent{ev: ev, inlines: inlines})
		}
	})
	if ready {
		for _, e := range events {
			s.consume(e.ev, e.inlines)
		}
		s.table.lines += count
		s.table.cursor = cursor
	}
}
