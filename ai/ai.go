// Package ai is a batteries-included profile for model transcripts.
//
// It composes CommonMark, GFM, both math delimiter styles, CJK-friendly
// emphasis and soft breaks, footnotes, citation markers and reasoning tags
// (think and reasoning, rendered as details elements). Link schemes are
// filtered and absolute images are refused, which is the safe default for
// untrusted model output. [Stream] also seals unresolved references after one
// following block so a chat stream does not stall on a shortcut the model
// will not define.
package ai

import (
	"sync"

	"github.com/Wenrh2004/mdflow"
	"github.com/Wenrh2004/mdflow/extension"
	"github.com/Wenrh2004/mdflow/extension/citation"
	"github.com/Wenrh2004/mdflow/extension/cjk"
	"github.com/Wenrh2004/mdflow/extension/container"
	"github.com/Wenrh2004/mdflow/extension/footnote"
	"github.com/Wenrh2004/mdflow/extension/gfm"
	"github.com/Wenrh2004/mdflow/extension/math"
	"github.com/Wenrh2004/mdflow/extension/rawhtml"
	"github.com/Wenrh2004/mdflow/renderer/html"
)

// Profile is the capability set used by [New].
//
// Order is load-bearing. Footnotes are registered after citations, so both
// prepend on "[" and a [^label] is tried before a numeric citation; each
// rule declines the markers it does not own. Reasoning tags are registered
// after raw HTML and prepend themselves, so <think> is claimed before the
// safe HTML renderer can escape it. Autolinks and every other tag still fall
// through.
var Profile = extension.Set{
	gfm.GFM,
	math.Math,
	cjk.Friendly,
	citation.Citation,
	footnote.Footnote,
	rawhtml.RawHTML,
	container.Reasoning,
}

// New builds the profile with [mdflow.WithSafeLinks] and
// [mdflow.WithURLPolicy]([html.AllowImageHosts]()) already applied. Extra
// options run after those, so a later URL policy replaces the image allowlist.
// With no options the parser is allocated once and shared.
func New(opts ...mdflow.Option) *mdflow.Parser {
	if len(opts) == 0 {
		return shared()
	}
	return build(opts...)
}

var shared = sync.OnceValue(func() *mdflow.Parser { return build() })

func build(opts ...mdflow.Option) *mdflow.Parser {
	base := []mdflow.Option{
		mdflow.WithOnly(Profile),
		mdflow.WithSafeLinks(),
		mdflow.WithURLPolicy(html.AllowImageHosts()),
	}
	return mdflow.New(append(base, opts...)...)
}

// SealAfter commits an unresolved shortcut or extension reference once one
// later block is queued. Citation markers are nodes and do not use this path.
// A definition that arrives after the threshold has fired stays unresolved;
// that is the core option's documented trade.
func SealAfter() mdflow.StreamOption { return mdflow.SealUndefinedReferencesAfter(1) }

// Stream starts an incremental session with [SealAfter] applied before opts,
// so a later seal option replaces the threshold.
func Stream(p *mdflow.Parser, opts ...mdflow.StreamOption) *mdflow.Stream {
	combined := make([]mdflow.StreamOption, 0, 1+len(opts))
	combined = append(combined, SealAfter())
	combined = append(combined, opts...)
	return p.Stream(combined...)
}
