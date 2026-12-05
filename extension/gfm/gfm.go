// Package gfm provides the official GitHub-flavoured Markdown 0.29 profile
// as a composable [extension.Set]. It adds tables, strikethrough, task lists
// and autolink literals and selects the GFM 0.29 emphasis policy, which
// flattens a strong span directly inside another strong span.
package gfm

import (
	"github.com/Wenrh2004/mdflow/extension"
	"github.com/Wenrh2004/mdflow/extension/autolink"
	"github.com/Wenrh2004/mdflow/extension/strikethrough"
	"github.com/Wenrh2004/mdflow/extension/table"
	"github.com/Wenrh2004/mdflow/extension/tasklist"
	"github.com/Wenrh2004/mdflow/parser"
)

var emphasis = extension.Capability{
	Name: "gfm-emphasis",
	Syntax: func(p *parser.RuleSet) {
		p.SetEmphasisPolicy(parser.EmphasisPolicyGFM029)
	},
}

// GFM enables the four GFM syntax extensions and the GFM 0.29 emphasis policy.
var GFM = extension.Set{table.Table, strikethrough.Strikethrough, tasklist.TaskList, autolink.Autolink, emphasis}
