// Package container recognises XML-ish tags and applies a per-tag policy.
//
// A configured tag is no longer CommonMark raw HTML. Depending on its policy
// the tag and its body are dropped, rendered as a details element, or emitted
// as a tagged custom node for the caller. Tag names are ASCII and matched
// case-insensitively. Attributes on the opening tag are accepted and discarded;
// they are never copied into the output.
//
// A block tag occupies a line of its own (up to three leading spaces). Its body
// runs until the matching closing line and is parsed as Markdown. Fence
// contents do not open or close a block tag. An unclosed block runs to the
// end of its parent container.
//
// An inline tag is a `<name…>…</name>` span inside a paragraph. The inline
// scanner recognises pairs outside code spans and other literal syntax.
// Unmatched inline tags remain literal.
package container

import (
	"html"
	"strings"

	"github.com/Wenrh2004/mdflow"
	"github.com/Wenrh2004/mdflow/extension"
	"github.com/Wenrh2004/mdflow/parser"
	"github.com/Wenrh2004/mdflow/renderer"
	"github.com/Wenrh2004/mdflow/token"
)

// Policy decides what a configured tag becomes.
type Policy uint8

const (
	// Strip omits the tag and its body from rendered HTML and child events.
	// As always, a paragraph's Event.Content retains the raw source.
	// Source ranges and diagnostic labels can still describe that input.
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
	order  []spec
}

type spec struct {
	name   string
	policy Policy
	event  token.Tag
}

// New builds a capability for the named tags. Names that are not an ASCII
// letter followed by letters, digits or hyphens are ignored. A repeated name
// keeps the last policy. The event tag for a non-strip name is
// github.com/Wenrh2004/mdflow/extension/container.<name> in lower case, so two
// capabilities that name the same tag share that identity.
func New(specs ...Spec) Containers {
	c := Containers{
		byName: make(map[string]spec),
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
	for _, name := range names {
		policy := chosen[name]
		sp := spec{name: name, policy: policy}
		sp.event = token.NewTag("github.com/Wenrh2004/mdflow/extension/container." + name)
		c.order = append(c.order, sp)
		c.byName[name] = sp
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

type blockRule struct{ c Containers }

func (blockRule) Name() string       { return "container" }
func (blockRule) StartBytes() []byte { return []byte{'<'} }

func (r blockRule) ClosingTag(line parser.Line) token.Tag {
	sp, closing, _, ok := matchBlockLine(line.Text, r.c)
	if !ok || !closing {
		return token.NoTag
	}
	return sp.event
}

func (r blockRule) InterruptsParagraph(line parser.Line) bool {
	_, _, _, ok := matchBlockLine(line.Text, r.c)
	return ok
}

func (r blockRule) Open(s *parser.BlockState, line parser.Line) bool {
	sp, closing, self, ok := matchBlockLine(line.Text, r.c)
	if !ok {
		return false
	}
	if closing {
		return s.CloseDelimitedContainer(sp.event)
	}
	if self && sp.policy == Strip {
		s.CloseLeaf()
		return true
	}
	s.PushDelimitedContainer(sp.event, sp.policy == Strip)
	if self {
		s.CloseDelimitedContainer(sp.event)
	}
	return true
}

type inlineRule struct{ c Containers }

func (inlineRule) Name() string     { return "container_inline" }
func (inlineRule) Triggers() []byte { return []byte{'<'} }

func (r inlineRule) Match(s *parser.InlineState) bool {
	src, pos := s.Src(), s.Pos()
	end, name, closing := scanClose(src, pos)
	var self bool
	if !closing {
		sc, ok := scanOpen(src, pos, r.c)
		if !ok {
			return false
		}
		name, end, self = sc.name, sc.end, sc.self
	}
	sp, known := r.c.byName[name]
	if !known {
		return false
	}
	width := end - pos
	s.AddWork(width)
	if self {
		if sp.policy == Strip {
			s.Suppress(width)
			return true
		}
		s.Emit(token.Inline{Node: token.Custom, Tag: sp.event})
		s.Emit(token.Inline{Node: token.Custom, Tag: sp.event, Close: true})
		s.Advance(width)
		return true
	}
	return s.MarkSpan(width, sp.event, closing, sp.policy == Strip)
}
