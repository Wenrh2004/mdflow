// Package all bundles GFM, GitHub alerts and footnotes, and the Memos
// extensions with mdflow's complete CommonMark profile. Alerts and footnotes
// are additional capabilities outside the official GFM profile.
package all

import (
	"sync"

	"github.com/Wenrh2004/mdflow"
	"github.com/Wenrh2004/mdflow/extension"
	"github.com/Wenrh2004/mdflow/extension/alert"
	"github.com/Wenrh2004/mdflow/extension/footnote"
	"github.com/Wenrh2004/mdflow/extension/gfm"
	"github.com/Wenrh2004/mdflow/extension/memos"
	"github.com/Wenrh2004/mdflow/extension/rawhtml"
)

// All is the explicit capability set used by [New]: safe CommonMark raw HTML,
// GFM (tables, strikethrough, task lists, autolink literals), GitHub alerts and
// footnotes, and Memos (math, hashtags, typography, resources).
//
// The order is load-bearing — strikethrough must precede typography's subscript
// on the shared `~` trigger, and the raw-HTML rule must follow the core autolink
// on `<`.
var All = extension.Set{gfm.GFM, alert.Alert, footnote.Footnote, memos.Memos, rawhtml.RawHTML}

// New builds a complete CommonMark 0.31.2 parser with GFM, GitHub alerts and
// footnotes, and the bundled Memos extensions. Raw HTML remains escaped unless
// rawhtml.WithUnsafeHTML is supplied explicitly for trusted input.
func New(opts ...mdflow.Option) *mdflow.Parser {
	if len(opts) == 0 {
		// A Parser is immutable: build the full profile once and share it.
		return shared()
	}
	return build(opts...)
}

var shared = sync.OnceValue(func() *mdflow.Parser { return build() })

func build(opts ...mdflow.Option) *mdflow.Parser {
	// Replace mdflow.New's safe raw-HTML default instead of adding All on top of
	// it: All already contains RawHTML, and registering the same syntax twice
	// would duplicate every `<` probe and block continuation.
	return mdflow.New(append([]mdflow.Option{mdflow.WithOnly(All)}, opts...)...)
}
