// Package all bundles the four GFM syntax extensions, GitHub alerts and
// footnotes, and the Memos extensions with mdflow's complete CommonMark 0.31.2
// profile. It preserves nested strong emphasis under CommonMark 0.31.2.
package all

import (
	"sync"

	"github.com/Wenrh2004/mdflow"
	"github.com/Wenrh2004/mdflow/extension"
	"github.com/Wenrh2004/mdflow/extension/alert"
	"github.com/Wenrh2004/mdflow/extension/autolink"
	"github.com/Wenrh2004/mdflow/extension/footnote"
	"github.com/Wenrh2004/mdflow/extension/memos"
	"github.com/Wenrh2004/mdflow/extension/rawhtml"
	"github.com/Wenrh2004/mdflow/extension/strikethrough"
	"github.com/Wenrh2004/mdflow/extension/table"
	"github.com/Wenrh2004/mdflow/extension/tasklist"
)

// All is the explicit capability set used by [New]. It includes safe CommonMark
// raw HTML, GFM syntax (tables, strikethrough, task lists, autolink literals),
// GitHub alerts and footnotes, and Memos (math, hashtags, typography, resources).
//
// The order is load-bearing — the raw-HTML rule must follow the core autolink
// on `<`. Subscript prepends itself ahead of strikethrough on `~` and only
// matches one independent '~' on each side, so `H~2~O` stays a subscript and
// `~~strike~~` / `~~a~b~~` still strike.
var All = extension.Set{
	table.Table, strikethrough.Strikethrough, tasklist.TaskList, autolink.Autolink,
	alert.Alert, footnote.Footnote, memos.Memos, rawhtml.RawHTML,
}

// New builds a complete CommonMark 0.31.2 parser with the four GFM syntax
// extensions, GitHub alerts and footnotes, and the bundled Memos extensions.
// Raw HTML remains escaped unless rawhtml.WithUnsafeHTML is supplied for
// trusted input.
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
