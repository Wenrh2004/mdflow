package gfm_test

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/Wenrh2004/mdflow"
	"github.com/Wenrh2004/mdflow/extension"
	"github.com/Wenrh2004/mdflow/extension/gfm"
	"github.com/Wenrh2004/mdflow/extension/rawhtml"
	"github.com/Wenrh2004/mdflow/extension/strikethrough"
	"github.com/Wenrh2004/mdflow/extension/table"
	"github.com/Wenrh2004/mdflow/extension/tasklist"
	"github.com/Wenrh2004/mdflow/parser"
)

// gfmSpecEnabledCount and gfmSpecTotalCount are the official counts in the
// pinned GFM 0.29 spec.txt: 672 numbered examples, of which two task-list
// cases are marked disabled and skipped by the official runner.
const (
	gfmSpecEnabledCount = 670
	gfmSpecTotalCount   = 672
	gfmSpecPath         = "testdata/spec.txt"
	gfmExpectedPath     = "testdata/expected-failures.json"
)

// gfmSpecExample is one case from the official GFM spec.txt.
type gfmSpecExample struct {
	Markdown   string
	HTML       string
	Example    int
	StartLine  int
	EndLine    int
	Section    string
	Extensions []string
}

// expectedFailure is one current, deliberate miss in testdata/expected-failures.json.
// Markdown, HTML, Section, and StartLine identify the official case. Example is
// recorded as a hint only; the official file's numbering can differ from
// informal citations.
type expectedFailure struct {
	Markdown  string `json:"markdown"`
	HTML      string `json:"html"`
	Section   string `json:"section"`
	StartLine int    `json:"start_line"`
	Example   int    `json:"example"`
	Reason    string `json:"reason"`
}

func expectedKey(section, markdown, html string, startLine int) string {
	return fmt.Sprintf("%s\x00%s\x00%s\x00%d", section, markdown, html, startLine)
}

func exampleKey(e gfmSpecExample) string {
	return expectedKey(e.Section, e.Markdown, e.HTML, e.StartLine)
}

func failureKey(item expectedFailure) string {
	return expectedKey(item.Section, item.Markdown, item.HTML, item.StartLine)
}

func loadExpectedFailures(t *testing.T) (map[string]expectedFailure, []expectedFailure) {
	t.Helper()
	raw, err := os.ReadFile(gfmExpectedPath)
	if err != nil {
		t.Fatalf("read %s: %v", gfmExpectedPath, err)
	}
	var list []expectedFailure
	if err := json.Unmarshal(raw, &list); err != nil {
		t.Fatalf("parse %s: %v", gfmExpectedPath, err)
	}
	if list == nil {
		t.Fatalf("%s must contain a JSON array", gfmExpectedPath)
	}
	byKey := make(map[string]expectedFailure, len(list))
	for _, item := range list {
		if item.Reason == "" {
			t.Fatalf("expected failure at start_line %d has no reason", item.StartLine)
		}
		key := failureKey(item)
		if _, exists := byKey[key]; exists {
			t.Fatalf("duplicate expected failure for start_line %d (%s)", item.StartLine, item.Section)
		}
		byKey[key] = item
	}
	return byKey, list
}

func loadGFMSpec(t *testing.T) []gfmSpecExample {
	t.Helper()
	enabled, total, err := parseGFMSpec(gfmSpecPath)
	if err != nil {
		t.Fatalf("parse %s: %v", gfmSpecPath, err)
	}
	if total != gfmSpecTotalCount {
		t.Fatalf("pinned GFM spec has %d numbered examples, want %d", total, gfmSpecTotalCount)
	}
	if len(enabled) != gfmSpecEnabledCount {
		t.Fatalf("pinned GFM suite has %d enabled examples, want %d", len(enabled), gfmSpecEnabledCount)
	}
	seen := make(map[int]bool, len(enabled))
	for _, e := range enabled {
		if seen[e.StartLine] {
			t.Fatalf("duplicate start_line %d in official spec", e.StartLine)
		}
		seen[e.StartLine] = true
	}
	return enabled
}

func parseGFMSpec(path string) (enabled []gfmSpecExample, total int, err error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, 0, err
	}

	const fence = "````````````````````````````````"
	const examplePrefix = fence + " example"
	replaceTab := strings.NewReplacer("→", "\t")

	var (
		lineNumber    int
		startLine     int
		exampleNumber int
		markdownLines []string
		htmlLines     []string
		state         int // 0 text, 1 markdown, 2 html
		extensions    []string
		section       string
	)

	for _, line := range strings.SplitAfter(string(raw), "\n") {
		if line == "" {
			continue
		}
		if !strings.HasSuffix(line, "\n") {
			line += "\n"
		}
		lineNumber++
		trimmed := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(trimmed, examplePrefix):
			state = 1
			extensions = strings.Fields(trimmed[len(examplePrefix):])
		case trimmed == fence:
			state = 0
			exampleNumber++
			ex := gfmSpecExample{
				Markdown:   replaceTab.Replace(strings.Join(markdownLines, "")),
				HTML:       replaceTab.Replace(strings.Join(htmlLines, "")),
				Example:    exampleNumber,
				StartLine:  startLine,
				EndLine:    lineNumber,
				Section:    section,
				Extensions: append([]string(nil), extensions...),
			}
			if !hasExtension(ex.Extensions, "disabled") {
				enabled = append(enabled, ex)
			}
			startLine = 0
			markdownLines = markdownLines[:0]
			htmlLines = htmlLines[:0]
			extensions = nil
		case trimmed == ".":
			state = 2
		case state == 1:
			if startLine == 0 {
				startLine = lineNumber - 1
			}
			markdownLines = append(markdownLines, line)
		case state == 2:
			htmlLines = append(htmlLines, line)
		case state == 0 && isATXHeader(line):
			hashes := 0
			for hashes < len(line) && line[hashes] == '#' {
				hashes++
			}
			section = strings.TrimSpace(line[hashes:])
		}
	}
	return enabled, exampleNumber, nil
}

func isATXHeader(line string) bool {
	n := 0
	for n < len(line) && line[n] == '#' {
		n++
	}
	return n > 0 && n < len(line) && line[n] == ' '
}

func hasExtension(exts []string, name string) bool {
	for _, e := range exts {
		if e == name {
			return true
		}
	}
	return false
}

func formatExample(e gfmSpecExample) string {
	return fmt.Sprintf("example %d (%s) start_line %d", e.Example, e.Section, e.StartLine)
}

// TestGFMConformance runs the official GFM 0.29 suite against the GFM profile
// (GFM 0.29 emphasis, tables, strikethrough, task lists, and autolink literals
// when the official example is tagged `autolink`). The official runner enables
// the extensions named on each fence, and the CommonMark Autolinks examples
// keep their expected HTML when autolink literals are off. HTML policy
// follows each official example: tagfilter cases use rawhtml.WithFilteredHTML,
// and every other case uses trusted verbatim raw HTML, matching the official
// expected markup. Known current misses are listed in
// testdata/expected-failures.json. The test fails if a listed miss starts
// passing, a new miss appears, or an allowlist entry does not match an
// official example.
func TestGFMConformance(t *testing.T) {
	examples := loadGFMSpec(t)
	expected, expectedList := loadExpectedFailures(t)

	official := make(map[string]gfmSpecExample, len(examples))
	for _, e := range examples {
		official[exampleKey(e)] = e
	}
	for _, item := range expectedList {
		if _, ok := official[failureKey(item)]; !ok {
			t.Errorf("expected failure does not match any official example: example %d (%s) start_line %d (%s)",
				item.Example, item.Section, item.StartLine, item.Reason)
		}
	}

	// Tables, strikethrough and task lists do not change untagged CommonMark
	// examples, so they stay on for the whole suite. Autolink literals do, and
	// are enabled only for fences tagged `autolink`, matching the official
	// runner.
	gfmCore := extension.Set{
		table.Table, strikethrough.Strikethrough, tasklist.TaskList,
		extension.Capability{
			Name: "gfm-emphasis",
			Syntax: func(rules *parser.RuleSet) {
				rules.SetEmphasisPolicy(parser.EmphasisPolicyGFM029)
			},
		},
	}
	standard := mdflow.New(mdflow.WithExtensions(gfmCore), rawhtml.WithUnsafeHTML())
	standardWithAutolink := mdflow.New(mdflow.WithExtensions(gfm.GFM), rawhtml.WithUnsafeHTML())
	filtered := mdflow.New(mdflow.WithExtensions(gfmCore), rawhtml.WithFilteredHTML())

	for _, e := range examples {
		p := standard
		switch {
		case hasExtension(e.Extensions, "tagfilter"):
			p = filtered
		case hasExtension(e.Extensions, "autolink"):
			p = standardWithAutolink
		}
		got := p.HTML(e.Markdown)
		item, listed := expected[exampleKey(e)]
		switch {
		case listed && got == e.HTML:
			t.Errorf("%s is listed as an expected failure but now passes; remove it from %s (%s)",
				formatExample(e), gfmExpectedPath, item.Reason)
		case listed:
			// Still a known miss.
		case got != e.HTML:
			t.Errorf("%s\nmarkdown: %q\n got: %q\nwant: %q", formatExample(e), e.Markdown, got, e.HTML)
		}
	}
}

func TestGFMSpecIdentifiesPipelessRowByInput(t *testing.T) {
	const pipelessMarkdown = "| abc | def |\n| --- | --- |\n| bar | baz |\nbar\n\nbar\n"
	var found *gfmSpecExample
	for _, e := range loadGFMSpec(t) {
		if e.Markdown == pipelessMarkdown {
			cp := e
			found = &cp
			break
		}
	}
	if found == nil {
		t.Fatal("pinned GFM spec is missing the pipeless table row case")
	}
	// Issue #8 cites this case as example 201. This official pin numbers it 202.
	if found.StartLine != 3425 || found.Example != 202 {
		t.Errorf("pipeless table row is official example %d at start_line %d; want example 202 at start_line 3425 in this pin",
			found.Example, found.StartLine)
	}
}
