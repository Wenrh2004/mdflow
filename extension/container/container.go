// Package container recognises XML-ish tags and applies a per-tag policy.
//
// A configured tag is no longer CommonMark raw HTML. Depending on its policy
// the tag and its body are dropped, rendered as a details element, or emitted
// as a tagged custom node for the caller. Tag names are ASCII and matched
// case-insensitively. Attributes on the opening tag are accepted and discarded;
// they are never copied into the output.
//
// A block tag occupies a line of its own (up to three leading spaces). Its body
// runs until the matching closing line and is parsed as Markdown. A same-name
// tag nested directly inside is paired; a third level is not, because the inner
// body is reparsed without the outer depth count. An unclosed block runs to
// the end of its parent container.
//
// An inline tag is a `<name…>…</name>` span inside a paragraph. Nesting of the
// same name is paired up to [maxInlineDepth]; a deeper nest is left for raw
// HTML. Inline content is parsed with the surrounding rules, except a strip
// policy, which drops the span without parsing it.
package container

import (
	"html"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/Wenrh2004/mdflow"
	"github.com/Wenrh2004/mdflow/extension"
	"github.com/Wenrh2004/mdflow/parser"
	"github.com/Wenrh2004/mdflow/renderer"
	"github.com/Wenrh2004/mdflow/token"
)

// maxInlineDepth is how many same-name inline tags may nest before the opener
// is declined. The cap keeps a nest of unclosed tags on one paragraph linear:
// a failed scan that reaches the end is remembered, and a scan that would pass
// the cap stops instead of walking the rest of the paragraph from every opener.
const maxInlineDepth = 16

// Policy decides what a configured tag becomes.
type Policy uint8

const (
	// Strip drops the tag and its body. Neither the markers nor the body appear
	// in the event stream or the HTML.
	Strip Policy = iota
	// Details parses the body as Markdown and wraps it in a details element
	// whose summary is the tag name.
	Details
	// Events parses the body and emits a custom container or inline pair tagged
	// for the caller. The HTML renderer writes no wrapper, so the markers do
	// not leak and the children still render.
	Events
)

// Spec is one tag and the policy applied to it.
type Spec struct {
	Name   string
	Policy Policy
}

// Containers is a capability over the tags passed to [New].
type Containers struct {
	byName map[string]spec
	byAcc  map[token.Tag]spec
	order  []spec
	memo   token.Tag
}

type spec struct {
	name   string
	policy Policy
	event  token.Tag
	acc    token.Tag
	index  int
}

type scratch struct {
	policy Policy
	event  token.Tag
}

// inlineDepth is per-paragraph nesting plus a failed-scan range. A scan that
// reaches the end without a closer proves every later opener of that name on
// the same paragraph also has no closer.
type inlineDepth struct {
	n         []int
	failFrom  []int
	failUntil []int
}

func (d *inlineDepth) CloneInlineMemo() parser.InlineMemo {
	return &inlineDepth{
		n:         append([]int(nil), d.n...),
		failFrom:  append([]int(nil), d.failFrom...),
		failUntil: append([]int(nil), d.failUntil...),
	}
}

var seq atomic.Uint64

// blockDepth is the open count of the container currently accumulating. A
// fragment parsed for an inner tag has no document, so it does not see this
// memo and its first closing line ends it. The outer container, which does
// have a document, counts same-name openers and keeps the inner closer.
type blockDepth struct {
	name string
	n    int
}

func (d *blockDepth) CloneDocumentMemo() parser.DocumentMemo {
	clone := *d
	return &clone
}

var blockDepthTag = token.NewTag("github.com/Wenrh2004/mdflow/extension/container.block_depth")

// New builds a capability for the named tags. Names that are not an ASCII
// letter followed by letters, digits or hyphens are ignored. A repeated name
// keeps the last policy. The event tag for a non-strip name is
// github.com/Wenrh2004/mdflow/extension/container.<name> in lower case, so two
// capabilities that name the same tag share that identity.
func New(specs ...Spec) Containers {
	id := seq.Add(1)
	c := Containers{
		byName: make(map[string]spec),
		byAcc:  make(map[token.Tag]spec),
		memo:   token.NewTag("github.com/Wenrh2004/mdflow/extension/container.depth." + strconv.FormatUint(id, 10)),
	}
	var names []string
	chosen := make(map[string]Policy)
	for _, in := range specs {
		name, ok := canonicalName(in.Name)
		if !ok {
			continue
		}
		if _, seen := chosen[name]; !seen {
			names = append(names, name)
		}
		chosen[name] = in.Policy
	}
	for i, name := range names {
		policy := chosen[name]
		sp := spec{name: name, policy: policy, index: i}
		sp.acc = token.NewTag("github.com/Wenrh2004/mdflow/extension/container.acc." + name)
		if policy != Strip {
			sp.event = token.NewTag("github.com/Wenrh2004/mdflow/extension/container." + name)
		}
		c.order = append(c.order, sp)
		c.byName[name] = sp
		c.byAcc[sp.acc] = sp
	}
	return c
}

// Reasoning renders think and reasoning tags as details elements.
var Reasoning = New(
	Spec{Name: "think", Policy: Details},
	Spec{Name: "reasoning", Policy: Details},
)

// Tag reports the event tag for a non-strip name.
func (c Containers) Tag(name string) (token.Tag, bool) {
	sp, ok := c.byName[strings.ToLower(name)]
	if !ok || sp.policy == Strip {
		return token.NoTag, false
	}
	return sp.event, true
}

// Is reports whether e is a container or inline node produced for name.
func (c Containers) Is(e mdflow.Event, name string) bool {
	tag, ok := c.Tag(name)
	if !ok || e.Tag != tag {
		return false
	}
	return e.Node == token.Custom || e.Node == token.CustomContainer
}

// Rules implements [extension.Extension].
func (c Containers) Rules(p *parser.RuleSet) {
	if len(c.byName) == 0 {
		return
	}
	p.PrependLeafRule(blockRule{c})
	p.AddContinuation(c.continueBlock)
	for _, sp := range c.order {
		parser.AddFinalise(p, sp.acc, c.finish)
	}
	p.PrependInlineRule(inlineRule{c})
}

// Render implements [extension.Extension]. Strip and Events register nothing:
// strip has no node, and Events leaves the wrapper to the caller.
func (c Containers) Render(r renderer.Renderer) {
	for _, sp := range c.order {
		if sp.policy != Details {
			continue
		}
		name := html.EscapeString(sp.name)
		extension.Container(r, sp.event,
			"<details>\n<summary>"+name+"</summary>\n",
			"</details>\n")
		extension.Paired(r, sp.event,
			"<details><summary>"+name+"</summary>",
			"</details>")
	}
}

func (c Containers) finish(s *parser.BlockState, lines []string, sc scratch) {
	if sc.policy == Strip {
		return
	}
	s.Emit(token.BlockEvent{Type: token.OpenBlock, Container: token.CustomContainer, Tag: sc.event})
	if body := strings.Join(lines, "\n"); strings.TrimSpace(body) != "" {
		for _, ev := range s.ParseFragment(body) {
			s.Emit(ev)
		}
	}
	s.Emit(token.BlockEvent{Type: token.CloseBlock, Container: token.CustomContainer, Tag: sc.event})
}

func (c Containers) continueBlock(s *parser.BlockState, line parser.Line) bool {
	sp, ok := c.byAcc[s.AccumulatorTag()]
	if !ok {
		return false
	}
	// A nested fragment has no document memo. Its first closing line is the
	// match, which is what an inner tag parsed out of an outer body needs.
	d, _ := s.Memo(blockDepthTag, nil).(*blockDepth)
	if d == nil || d.name != sp.name {
		if isCloseLine(line.Text, sp.name) {
			s.CloseLeafIncludingLine()
			return true
		}
		s.AppendLine(line.Text)
		return true
	}
	if isCloseLine(line.Text, sp.name) {
		d.n--
		if d.n == 0 {
			s.CloseLeafIncludingLine()
			return true
		}
		s.AppendLine(line.Text)
		return true
	}
	if name, self, ok := matchBlockLine(line.Text, c); ok && name == sp.name && !self {
		d.n++
	}
	s.AppendLine(line.Text)
	return true
}

type blockRule struct{ c Containers }

func (blockRule) Name() string { return "container" }

func (r blockRule) InterruptsParagraph(line parser.Line) bool {
	_, _, ok := matchBlockLine(line.Text, r.c)
	return ok
}

func (r blockRule) Open(s *parser.BlockState, line parser.Line) bool {
	name, self, ok := matchBlockLine(line.Text, r.c)
	if !ok {
		return false
	}
	sp := r.c.byName[name]
	if existing, _ := s.Memo(blockDepthTag, nil).(*blockDepth); existing != nil {
		existing.name = name
		existing.n = 1
	} else {
		s.Memo(blockDepthTag, func() parser.DocumentMemo {
			return &blockDepth{name: name, n: 1}
		})
	}
	parser.StartAccumulator(s, sp.acc, scratch{policy: sp.policy, event: sp.event})
	if self {
		s.CloseLeaf()
	}
	return true
}

type inlineRule struct{ c Containers }

func (inlineRule) Name() string     { return "container_inline" }
func (inlineRule) Triggers() []byte { return []byte{'<'} }

func (r inlineRule) Match(s *parser.InlineState) bool {
	src, pos := s.Src(), s.Pos()
	if pos >= len(src) || src[pos] != '<' {
		return false
	}
	if end, sp, ok := r.closing(src, pos); ok {
		d := r.depth(s)
		if d.n[sp.index] == 0 {
			return false
		}
		d.n[sp.index]--
		s.Emit(token.Inline{Node: token.Custom, Tag: sp.event, Close: true})
		s.AddWork(end - pos)
		s.Advance(end - pos)
		return true
	}
	return r.open(s)
}

func (r inlineRule) depth(s *parser.InlineState) *inlineDepth {
	n := len(r.c.order)
	return s.Memo(r.c.memo, func() parser.InlineMemo {
		return &inlineDepth{n: make([]int, n), failFrom: make([]int, n), failUntil: make([]int, n)}
	}).(*inlineDepth)
}

func (r inlineRule) closing(src string, pos int) (int, spec, bool) {
	end, name, ok := scanClose(src, pos)
	if !ok {
		return 0, spec{}, false
	}
	sp, known := r.c.byName[name]
	if !known || sp.policy == Strip {
		return 0, spec{}, false
	}
	return end, sp, true
}

func (r inlineRule) open(s *parser.InlineState) bool {
	src, pos := s.Src(), s.Pos()
	sc, ok := scanOpen(src, pos, r.c)
	if !ok {
		return false
	}
	sp := r.c.byName[sc.name]
	if sc.self {
		s.AddWork(sc.end - pos)
		s.Advance(sc.end - pos)
		r.emitPair(s, sp)
		return true
	}
	d := r.depth(s)
	if d.failUntil[sp.index] > pos && pos >= d.failFrom[sp.index] {
		s.AddWork(1)
		if sp.policy != Strip && s.Speculative() {
			return r.emitOpenTail(s, sp)
		}
		return false
	}
	closeEnd, found, reachedEnd := findMatchingClose(src, sc.end, sc.name, r.c)
	if !found {
		if reachedEnd {
			d.failFrom[sp.index] = pos
			d.failUntil[sp.index] = len(src)
			s.AddWork(len(src) - pos)
		} else if closeEnd > pos {
			s.AddWork(closeEnd - pos)
		}
		if sp.policy != Strip && s.Speculative() {
			return r.emitOpenTail(s, sp)
		}
		return false
	}
	if sp.policy == Strip {
		s.AddWork(closeEnd - pos)
		s.Advance(closeEnd - pos)
		return true
	}
	d.n[sp.index]++
	s.Emit(token.Inline{Node: token.Custom, Tag: sp.event})
	s.AddWork(closeEnd - pos)
	s.Advance(sc.end - pos)
	return true
}

func (r inlineRule) emitOpenTail(s *parser.InlineState, sp spec) bool {
	r.depth(s).n[sp.index]++
	s.Emit(token.Inline{Node: token.Custom, Tag: sp.event})
	width := 0
	if sc, ok := scanOpen(s.Src(), s.Pos(), r.c); ok {
		width = sc.end - s.Pos()
	}
	if width < 1 {
		width = 1
	}
	s.Advance(width)
	return true
}

func (r inlineRule) emitPair(s *parser.InlineState, sp spec) {
	if sp.policy == Strip {
		return
	}
	s.Emit(token.Inline{Node: token.Custom, Tag: sp.event})
	s.Emit(token.Inline{Node: token.Custom, Tag: sp.event, Close: true})
}

// findMatchingClose reports the byte after the closer that pairs with an opener
// whose body starts at from. reachedEnd is set when the scan ran to the end of
// src without finding that closer, which is the fact a later opener can reuse.
func findMatchingClose(src string, from int, name string, c Containers) (end int, found, reachedEnd bool) {
	depth := 1
	for i := from; i < len(src); {
		if src[i] != '<' {
			i++
			continue
		}
		if sc, ok := scanOpen(src, i, c); ok && sc.name == name && !sc.self {
			depth++
			if depth > maxInlineDepth {
				return i, false, false
			}
			i = sc.end
			continue
		}
		if closeEnd, n, ok := scanClose(src, i); ok && n == name {
			depth--
			if depth == 0 {
				return closeEnd, true, false
			}
			i = closeEnd
			continue
		}
		i++
	}
	return len(src), false, true
}
