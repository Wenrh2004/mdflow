// Package alert implements GitHub Markdown alerts as an mdflow extension.
//
// A top-level blockquote whose first line is a lone `[!NOTE]`, `[!TIP]`,
// `[!IMPORTANT]`, `[!WARNING]`, or `[!CAUTION]` marker (any case) becomes an
// alert. Unknown types, empty markers, custom titles, and alerts nested in
// lists or quotes stay ordinary blockquotes, matching GitHub's documented
// syntax and the GitHub Markdown API behaviour recorded by Comrak.
//
// Include this capability through all.New. It is not part of gfm.GFM or the
// official GFM 0.29 suite.
package alert

import (
	"strings"

	"github.com/Wenrh2004/mdflow"
	"github.com/Wenrh2004/mdflow/extension"
	"github.com/Wenrh2004/mdflow/parser"
	"github.com/Wenrh2004/mdflow/renderer"
	"github.com/Wenrh2004/mdflow/token"
)

var alertTypes = [...]struct {
	marker string
	suffix string
	title  string
	tag    token.Tag
}{
	{"[!NOTE]", "note", "Note", token.NewTag("github.com/Wenrh2004/mdflow/extension/alert.note")},
	{"[!TIP]", "tip", "Tip", token.NewTag("github.com/Wenrh2004/mdflow/extension/alert.tip")},
	{"[!IMPORTANT]", "important", "Important", token.NewTag("github.com/Wenrh2004/mdflow/extension/alert.important")},
	{"[!WARNING]", "warning", "Warning", token.NewTag("github.com/Wenrh2004/mdflow/extension/alert.warning")},
	{"[!CAUTION]", "caution", "Caution", token.NewTag("github.com/Wenrh2004/mdflow/extension/alert.caution")},
}

// Alert is the GitHub alert syntax and its HTML output.
var Alert = extension.Capability{Name: "alert", Syntax: Syntax, Output: output}

// Syntax registers alert syntax ahead of the ordinary blockquote rule.
func Syntax(p *parser.RuleSet) { p.PrependContainerRule(alertRule{}) }

// IsAlert reports whether e enters or leaves a GitHub alert.
func IsAlert(e mdflow.Event) bool {
	if e.Node == token.CustomContainer {
		for _, kind := range alertTypes {
			if e.Tag == kind.tag {
				return true
			}
		}
	}
	return false
}

type alertRule struct{}

func (alertRule) Name() string { return "alert" }

func (alertRule) StartBytes() []byte { return alertStartBytes }

var alertStartBytes = []byte{'>'}

func (alertRule) Open(s *parser.BlockState, line parser.Line) (string, bool) {
	if s.AtDocumentLevel() {
		if tag, marker := matchMarker(line); tag != token.NoTag {
			s.PushQuotedContainer(tag, marker)
			return "", true
		}
	}
	return line.Text, false
}

func (alertRule) InterruptsParagraph(line parser.Line) bool {
	tag, _ := matchMarker(line)
	return tag != token.NoTag
}

// GitHub requires a literal marker on its own at the start of a top-level
// quote with a body. The comparison documents the differences around custom
// titles, empty alerts, nesting and lazy body lines.
// https://docs.github.com/en/get-started/writing-on-github/getting-started-with-writing-and-formatting-on-github/basic-writing-and-formatting-syntax#alerts
// https://comrak.ee/extensions/alerts.html#differences-from-github
func matchMarker(line parser.Line) (token.Tag, string) {
	rest, ok := parser.StripBlockquoteMarker(line)
	if !ok {
		return token.NoTag, ""
	}
	text := strings.TrimLeft(rest.Text, " \t")
	column := rest.Column
	for _, ch := range rest.Text[:len(rest.Text)-len(text)] {
		if ch == '\t' {
			column += 4 - column%4
		} else {
			column++
		}
		if column-rest.Column >= 4 {
			return token.NoTag, ""
		}
	}
	marker := strings.TrimRight(text, " \t")
	for _, kind := range alertTypes {
		if strings.EqualFold(marker, kind.marker) {
			return kind.tag, marker
		}
	}
	return token.NoTag, ""
}

// GitHub HTML shape, with the title icon omitted.
// https://github.com/jgm/pandoc/issues/11365
func output(r renderer.Renderer) {
	for _, kind := range alertTypes {
		open := `<div class="markdown-alert markdown-alert-` + kind.suffix + `">` + "\n" +
			`<p class="markdown-alert-title">` + kind.title + "</p>\n"
		extension.Container(r, kind.tag, open, "</div>\n")
	}
}
