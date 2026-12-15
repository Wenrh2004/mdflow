// Package strikethrough implements GFM strikethrough as an mdflow extension.
//
// A strikethrough is a matching delimiter run of one or two tildes (`~there~`,
// `~~Hi~~`). Three or more tildes are literal, including the case where a
// longer run would otherwise split into a shorter one. The runs share the
// emphasis delimiter stack, so they follow the same flanking rules, the rule
// of three, and the same interaction with emphasis and code spans. A single
// tilde is not closed over a speculative tail; `~~` is, matching the streaming
// preview of an unfinished double-tilde strike.
package strikethrough

import (
	"github.com/Wenrh2004/mdflow"
	"github.com/Wenrh2004/mdflow/extension"
	"github.com/Wenrh2004/mdflow/parser"
	"github.com/Wenrh2004/mdflow/renderer"
	"github.com/Wenrh2004/mdflow/token"
)

// strikeTag is allocated by name, so the rule and the renderer agree without a
// shared constant. It is paired (open/close), which is the default for NewTag.
var strikeTag = token.NewTag("github.com/Wenrh2004/mdflow/extension/strikethrough.strikethrough")

// Strikethrough is the GFM strikethrough capability.
var Strikethrough = extension.Capability{
	Name:   "strikethrough",
	Syntax: Syntax,
	Output: func(r renderer.Renderer) { extension.Paired(r, strikeTag, "<del>", "</del>") },
}

// Syntax registers the strikethrough inline rule on p, independent of any
// renderer.
func Syntax(p *parser.RuleSet) { p.AddInlineRule(strikeRule{}) }

// IsStrikethrough reports whether e enters or leaves a strikethrough run.
func IsStrikethrough(e mdflow.Event) bool {
	return e.Node == token.Custom && e.Tag == strikeTag
}

// strikeRule handles a tilde run of one or two characters. Longer runs, and the
// tail of a longer run, stay literal so `~~~not~~~` does not become a strike.
type strikeRule struct{}

func (strikeRule) CanSkipForBlocks() bool { return true }
func (strikeRule) Name() string           { return "strikethrough" }
func (strikeRule) Triggers() []byte       { return []byte{'~'} }
func (strikeRule) Match(s *parser.InlineState) bool {
	src, i := s.Src(), s.Pos()
	// A preceding tilde means this byte is the tail of a run of three or more
	// (or of a tilde that was already taken, including an escaped one). Goldmark
	// and cmark-gfm both refuse to start a new strike there.
	if i > 0 && src[i-1] == '~' {
		return false
	}
	n := 0
	for i+n < len(src) && src[i+n] == '~' {
		n++
	}
	if n == 0 || n > 2 {
		return false
	}
	// A single '~' stays literal until its closer arrives. Closing it in a
	// speculative preview would flash <del> over a half-typed subscript.
	s.MarkDelimiter(n, strikeTag, n == 2)
	return true
}
