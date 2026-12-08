// Package typography implements the Memos-flavoured wrappers `==highlight==`,
// `~subscript~`, `^superscript^` and `||spoiler||` as an mdflow extension.
//
// Each wrapper parses its content recursively, so `==a **b**==` nests properly.
// Subscript shares the `~` trigger with strikethrough. It is prepended so a
// single tilde is tried first. The opener and the closer must each be one
// independent '~', and the body must be non-empty, so `~~x~~` and `~~a~b~~`
// fall through to strikethrough. A parser with typography but not
// strikethrough still reads those as text.
package typography

import (
	"strings"

	"github.com/Wenrh2004/mdflow"
	"github.com/Wenrh2004/mdflow/extension"
	"github.com/Wenrh2004/mdflow/parser"
	"github.com/Wenrh2004/mdflow/renderer"
	"github.com/Wenrh2004/mdflow/token"
)

// The four wrapper tags, each paired (open/close). Allocated by name.
var (
	highlightTag   = token.NewTag("github.com/Wenrh2004/mdflow/extension/typography.highlight")
	subscriptTag   = token.NewTag("github.com/Wenrh2004/mdflow/extension/typography.subscript")
	superscriptTag = token.NewTag("github.com/Wenrh2004/mdflow/extension/typography.superscript")
	spoilerTag     = token.NewTag("github.com/Wenrh2004/mdflow/extension/typography.spoiler")
)

// Typography is the wrapper capability: highlight, sub/superscript and spoiler.
var Typography = extension.Capability{
	Name:   "typography",
	Syntax: Syntax,
	Output: output,
}

// Syntax registers the four wrapper rules on p, independent of any renderer.
// Subscript is prepended so it runs before strikethrough on `~`. It returns
// false unless both tildes are a single independent '~' with a non-empty
// body, which is what lets `~~strike~~` and `~~a~b~~` reach strikethrough.
func Syntax(p *parser.RuleSet) {
	p.PrependInlineRule(wrapRule{"subscript", "~", subscriptTag})
	p.AddInlineRule(wrapRule{"highlight", "==", highlightTag})
	p.AddInlineRule(wrapRule{"superscript", "^", superscriptTag})
	p.AddInlineRule(wrapRule{"spoiler", "||", spoilerTag})
}

// IsHighlight reports whether e enters or leaves a `==highlight==` run.
func IsHighlight(e mdflow.Event) bool { return e.Node == token.Custom && e.Tag == highlightTag }

// IsSubscript reports whether e enters or leaves a `~subscript~` run.
func IsSubscript(e mdflow.Event) bool { return e.Node == token.Custom && e.Tag == subscriptTag }

// IsSuperscript reports whether e enters or leaves a `^superscript^` run.
func IsSuperscript(e mdflow.Event) bool { return e.Node == token.Custom && e.Tag == superscriptTag }

// IsSpoiler reports whether e enters or leaves a `||spoiler||` run.
func IsSpoiler(e mdflow.Event) bool { return e.Node == token.Custom && e.Tag == spoilerTag }

// wrapRule matches `<open>content<close>` and emits a paired node whose content
// is parsed with the same rule set. One implementation serves all four wrappers;
// they differ only in delimiter and tag.
type wrapRule struct {
	name  string
	delim string
	tag   token.Tag
}

func (r wrapRule) Name() string     { return r.name }
func (r wrapRule) Triggers() []byte { return []byte{r.delim[0]} }
func (r wrapRule) Match(s *parser.InlineState) bool {
	src, i := s.Src(), s.Pos()
	if !strings.HasPrefix(src[i:], r.delim) {
		return false
	}
	rest := src[i+len(r.delim):]
	end := strings.Index(rest, r.delim)
	width := len(r.delim)
	if r.delim == "~" {
		if !singleTildeAt(src, i) {
			return false
		}
		end = indexSingleTilde(rest)
	}
	if end < 0 && r.tag == highlightTag && s.Speculative() {
		end, width = len(rest), 0
	}
	if end <= 0 {
		return false
	}
	body := rest[:end]
	if strings.IndexByte(body, '\n') >= 0 {
		return false // these constructs never span lines
	}
	inner := s.Parse(body)
	s.Emit(token.Inline{Node: token.Custom, Tag: r.tag})
	s.EmitAll(inner)
	s.Emit(token.Inline{Node: token.Custom, Tag: r.tag, Close: true})
	s.Advance(len(r.delim) + end + width)
	return true
}

// singleTildeAt reports whether src[i] is a '~' that is not part of a longer
// run. Subscript openers and closers are each one such byte.
func singleTildeAt(src string, i int) bool {
	if i < 0 || i >= len(src) || src[i] != '~' {
		return false
	}
	if i > 0 && src[i-1] == '~' {
		return false
	}
	return i+1 >= len(src) || src[i+1] != '~'
}

func indexSingleTilde(rest string) int {
	for j := 0; j < len(rest); j++ {
		if singleTildeAt(rest, j) {
			return j
		}
	}
	return -1
}

func output(r renderer.Renderer) {
	extension.Paired(r, highlightTag, "<mark>", "</mark>")
	extension.Paired(r, subscriptTag, "<sub>", "</sub>")
	extension.Paired(r, superscriptTag, "<sup>", "</sup>")
	extension.Paired(r, spoilerTag, "<details><summary>", "</summary></details>")
}
