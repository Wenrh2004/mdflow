package mdflow

import (
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/Wenrh2004/mdflow/internal/drive"
	"github.com/Wenrh2004/mdflow/parser"
	"github.com/Wenrh2004/mdflow/token"
)

// patchText tracks the inspected portion of the first line. A whole plain
// word followed by space cannot acquire a delimiter or become an autolink.
// Stop before syntax that can change an earlier token, including the whole
// word containing an email opener. Trailing space stays in the suffix.
type patchText struct {
	scanned, word, cut int
	stopped            bool
	// base is the prefix of the line advance last walked. A later pending
	// line is not that line, and cut is not an index into it.
	base string
}

func (t *patchText) advance(text string, rules *parser.InlineRules) string {
	before := t.cut
	for !t.stopped && t.scanned < len(text) {
		at := t.scanned
		t.scanned++
		c := text[at]
		switch {
		case c == ' ':
			if at > t.word {
				word := text[t.word:at]
				if strings.HasPrefix(word, "www.") || !utf8.ValidString(word) {
					t.stopped = true
					break
				}
				t.cut = at
			}
			t.word = at + 1
		case c >= utf8.RuneSelf && rules.IsTrigger(c):
			// An extension may replace a multi-byte opener and its entire
			// span, even across spaces. No bytes of this word are durable.
			t.stopped = true
		case patchLetter(c), c >= '0' && c <= '9', c >= 0x80, strings.IndexByte(".,!?':;-+", c) >= 0:
		default:
			t.stopped = true
		}
	}
	if n := t.scanned; n <= len(text) && n != len(t.base) && (t.base == "" || strings.HasPrefix(text, t.base)) {
		t.base = strings.Clone(text[:n])
	}
	return text[before:t.cut]
}

func patchLetter(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }

func patchPendingText(pending string) (string, bool) {
	text := strings.TrimLeft(pending, " ")
	if text == "" || len(pending)-len(text) > 3 {
		return "", false
	}
	c := text[0]
	return text, patchLetter(c) || c >= '0' && c <= '9' || strings.IndexByte("#-+*_$~`", c) >= 0
}

func (s *PatchStream) advanceText(id int, text string, pending bool) {
	if s.leaf == nil && pending && !patchLetter(text[0]) && !s.pendingIsParagraph() {
		return
	}
	leaf := s.openLeaf(Patch{ID: id, Op: PatchOpOpen, Kind: "paragraph"})
	if len(text) == 0 || pending && !patchLetter(text[0]) {
		return
	}
	body := leaf.text.advance(text, s.stream.p.cfg.Rules.Inline())
	leaf.bodyBytes += len(body)
	s.ops = addPatchBody(s.ops, id, body)
}

func (s *PatchStream) pendingIsParagraph() bool {
	d := s.stream.driver.clone()
	defer d.Release()
	paragraph := false
	classify := func(ev token.BlockEvent, _ []token.Inline) bool {
		if ev.Seq == s.next {
			paragraph = ev.Type == token.LeafBlock && ev.Leaf.Node == token.Paragraph
		}
		return true
	}
	d.FeedLine(s.stream.pending.String(), classify)
	d.Close(classify)
	return paragraph
}

type patchSnapshotEvent struct {
	ev      token.BlockEvent
	inlines []token.Inline
}

// Provisional returns the current unstable suffix and any provisional layout,
// reclassification or suppression patches. The batch is disposable and does
// not advance the session. A later call replaces the entire batch.
func (s *PatchStream) Provisional() []Patch {
	if s.stream.closed {
		return nil
	}
	if s.rendered {
		return []Patch{{Op: PatchOpReplaceTail, HTML: s.stream.Provisional()}}
	}
	events, offset, suppressed := s.snapshot()
	stack, ops := s.snapshotLayout(events, suppressed)
	var out strings.Builder
	p := s.stream.p
	var ids *Slugger
	if p.headingIDs {
		cloned := s.ids.preview()
		ids = &cloned
	}
	for _, e := range events {
		ev := e.ev
		if ev.Type == token.CloseBlock {
			frame := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			_, close := patchWrappers(frame.node, false)
			if frame.node.Attrs.Container {
				close = p.patchRender(ev, nil)
			}
			out.WriteString(close)
			continue
		}
		node := p.patchNode(ev)
		if ids != nil && ev.Type == token.LeafBlock && ev.Leaf.Node == token.Heading {
			node.Attrs.ID = p.headingID(ids, headingInlineText(e.inlines))
		}
		existing := s.leaf != nil && ev.Seq == s.leaf.node.ID && !suppressed
		if existing && (s.leaf.node.Kind != node.Kind || s.leaf.node.Attrs != node.Attrs) {
			ops = append(ops, Patch{Op: PatchOpPatch, ID: node.ID, Kind: node.Kind, Attrs: node.Attrs})
		}
		tight := snapshotChild(&out, stack, node.Kind, existing)
		open, close := patchWrappers(node, tight)
		if !existing {
			out.WriteString(open)
		}
		if ev.Type == token.OpenBlock {
			if ev.Container == token.List {
				node.Attrs.Tight = &ev.Tight
			}
			stack = append(stack, patchFrame{node: node})
			continue
		}
		body := p.patchBody(node, ev, e.inlines)
		if existing {
			body = body[offset:]
		}
		out.WriteString(body)
		out.WriteString(close)
	}
	return append(ops, Patch{Op: PatchOpReplaceTail, HTML: out.String()})
}

func snapshotChild(out *strings.Builder, stack []patchFrame, kind string, existing bool) bool {
	if len(stack) < 2 || stack[len(stack)-1].node.Kind != "list_item" {
		return false
	}
	item := &stack[len(stack)-1]
	tight := patchTight(stack[len(stack)-2].node)
	if existing {
		item.lastKind = kind
	} else {
		writeItemBoundary(out, item, tight, kind)
		item.child(kind)
	}
	return tight && kind == "paragraph"
}

func (s *PatchStream) snapshotLayout(events []patchSnapshotEvent, suppressed bool) ([]patchFrame, []Patch) {
	stack := slices.Clone(s.stack)
	var ops []Patch
	if suppressed {
		ops = append(ops, Patch{Op: PatchOpPatch, ID: s.leaf.node.ID, Attrs: Attrs{Suppressed: true}})
		if len(stack) > 0 {
			parent := &stack[len(stack)-1]
			parent.children--
			parent.lastKind = s.leaf.lastKind
		}
	}
	depth, existing := len(stack), len(stack)
	for _, e := range events {
		ev := e.ev
		switch ev.Type {
		case token.OpenBlock:
			depth++
		case token.CloseBlock:
			depth--
			if depth < existing {
				existing = depth
				node := &stack[depth].node
				if ev.Container == token.List && patchTight(*node) != ev.Tight {
					node.Attrs.Tight = &ev.Tight
					ops = append(ops, Patch{Op: PatchOpPatch, ID: node.ID, Attrs: Attrs{Tight: &ev.Tight}})
				}
			}
		}
	}
	return stack, ops
}

func (s *PatchStream) snapshot() (events []patchSnapshotEvent, offset int, suppressed bool) {
	stream := s.stream
	live := stream.driver
	blocks := live.blocks.(drive.PatchBlock)
	view := blocks.PatchState()
	pending := stream.pending.String()
	held := min(max(0, s.next-view.Seq), len(view.Held))
	var lines, virtual int
	var cursor any
	if leaf := s.leaf; leaf != nil {
		offset = leaf.bodyBytes
		if leaf.lines > 0 {
			lines, offset = leaf.lines, 0
		} else if leaf.text.cut > 0 && !view.HasLeaf && !live.hasSuffix() {
			// Preserve the word boundary while excluding stable text from the
			// snapshot scan. The first line starts with ordinary prose.
			text, ok := patchPendingText(pending)
			// cut indexes the line advance walked. A blank line can leave that
			// leaf open while pending is the next line (`+ 00 [0000\n\n0`),
			// which is shorter than cut and panics if sliced.
			same := ok && leaf.text.scanned <= len(leaf.text.base) && strings.HasPrefix(text, leaf.text.base[:leaf.text.scanned])
			if same && leaf.text.cut <= len(text) && !strings.Contains(text[leaf.text.cut:], "[") {
				pending, offset = "a"+text[leaf.text.cut:], 1
			}
		}
	} else if s.table.cursor != nil && view.Preview && view.Seq+len(view.Held) == s.table.start {
		lines, virtual, cursor = s.table.lines, s.next-s.table.start, s.table.cursor
	}
	d := live.cloneWithBlocks(blocks.PatchClone(held, lines, virtual, cursor))
	defer d.Release()
	if stream.speculativeTail {
		d.blocks.SetSpeculativeInline(true)
	}
	collect := func(ev token.BlockEvent, inlines []token.Inline) bool {
		if ev.Seq >= s.next {
			events = append(events, patchSnapshotEvent{ev: ev, inlines: slices.Clone(inlines)})
		}
		return true
	}
	if pending != "" {
		d.FeedLine(pending, collect)
	}
	if stream.speculativeTail {
		before := d.blocks.(drive.PatchBlock).PatchState()
		d.blocks.PrepareProvisional()
		after := d.blocks.(drive.PatchBlock).PatchState()
		suppressed = s.leaf != nil && before.HasLeaf && !after.HasLeaf && before.Seq+len(before.Held) == s.leaf.node.ID
	}
	d.Close(collect)
	if s.leaf != nil && (len(events) == 0 || events[0].ev.Type == token.CloseBlock) {
		suppressed = true
	}
	return events, offset, suppressed
}
