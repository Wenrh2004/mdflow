//go:build cmarkgfm

package bench

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/Wenrh2004/mdflow"
	"github.com/Wenrh2004/mdflow/extension"
	"github.com/Wenrh2004/mdflow/extension/gfm"
	"github.com/Wenrh2004/mdflow/extension/rawhtml"
	"github.com/Wenrh2004/mdflow/extension/strikethrough"
	"github.com/Wenrh2004/mdflow/extension/table"
	"github.com/Wenrh2004/mdflow/extension/tasklist"
	mdparser "github.com/Wenrh2004/mdflow/parser"
)

type cmarkGFMApprovedDiff struct {
	Markdown     string `json:"markdown"`
	Reason       string `json:"reason"`
	Example      int    `json:"example"`
	Section      string `json:"section"`
	MdflowHTML   string `json:"mdflow_html"`
	CmarkGFMHTML string `json:"cmark_gfm_html"`
}

type cmarkGFMCase struct {
	commonMarkExample
	Extensions []string
}

// Official GFM conformance enables GFM 0.29 emphasis, tables, strikethrough
// and task lists for the whole suite. Both oracles enable autolink literals
// and tagfilter only on fences with the corresponding tag.
var (
	cmarkGFMCore = extension.Set{
		table.Table, strikethrough.Strikethrough, tasklist.TaskList,
		extension.Capability{
			Name: "gfm-emphasis",
			Syntax: func(rules *mdparser.RuleSet) {
				rules.SetEmphasisPolicy(mdparser.EmphasisPolicyGFM029)
			},
		},
	}
	mdflowGFMCoreOracle     = mdflow.New(mdflow.WithExtensions(cmarkGFMCore), rawhtml.WithUnsafeHTML())
	mdflowGFMFilteredOracle = mdflow.New(mdflow.WithExtensions(cmarkGFMCore), rawhtml.WithFilteredHTML())
	mdflowGFMAutolinkOracle = mdflow.New(mdflow.WithExtensions(gfm.GFM), rawhtml.WithUnsafeHTML())
)

func TestCmarkGFMCommonMark(t *testing.T) {
	examples := loadCommonMarkSpec(t)
	cases := make([]cmarkGFMCase, 0, len(examples))
	for _, ex := range examples {
		cases = append(cases, cmarkGFMCase{commonMarkExample: ex})
	}
	compareCmarkGFMSuite(t, cases, func(cmarkGFMCase) (*mdflow.Parser, []string) {
		return mdflowCommonMarkOracle, nil
	}, "testdata/cmark-gfm-commonmark-approved-diffs.json")
}

func TestCmarkGFMOfficialGFM(t *testing.T) {
	enabled := loadEnabledGFMSpec(t)
	cases := make([]cmarkGFMCase, 0, len(enabled))
	for _, ex := range enabled {
		cases = append(cases, cmarkGFMCase{
			commonMarkExample: commonMarkExample{
				Markdown: ex.Markdown, HTML: ex.HTML, Example: ex.Example, Section: ex.Section,
			},
			Extensions: ex.Extensions,
		})
	}
	compareCmarkGFMSuite(t, cases, officialGFMOracle, "testdata/cmark-gfm-approved-diffs.json")
}

func officialGFMOracle(ex cmarkGFMCase) (*mdflow.Parser, []string) {
	args := []string{"-e", "table", "-e", "strikethrough", "-e", "tasklist"}
	switch {
	case hasGFMExtension(ex.Extensions, "tagfilter"):
		return mdflowGFMFilteredOracle, append(args, "-e", "tagfilter")
	case hasGFMExtension(ex.Extensions, "autolink"):
		return mdflowGFMAutolinkOracle, append(args, "-e", "autolink")
	default:
		return mdflowGFMCoreOracle, args
	}
}

func compareCmarkGFMSuite(t *testing.T, examples []cmarkGFMCase, oracle func(cmarkGFMCase) (*mdflow.Parser, []string), path string) {
	t.Helper()
	binary := os.Getenv("CMARK_GFM")
	if binary == "" {
		t.Fatal("CMARK_GFM is unset; run make cmark-gfm-compare")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	var entries []cmarkGFMApprovedDiff
	if err := json.Unmarshal(raw, &entries); err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}
	approved := make(map[int]cmarkGFMApprovedDiff, len(entries))
	for _, entry := range entries {
		if entry.Markdown == "" || strings.TrimSpace(entry.Reason) == "" || entry.Example <= 0 || entry.Section == "" {
			t.Fatalf("%s: every entry needs markdown, a reason, an example number and a section", path)
		}
		if entry.MdflowHTML == entry.CmarkGFMHTML {
			t.Fatalf("%s: example %d needs the two different normalised HTML outputs", path, entry.Example)
		}
		if _, duplicate := approved[entry.Example]; duplicate {
			t.Fatalf("%s: duplicate example %d", path, entry.Example)
		}
		approved[entry.Example] = entry
	}

	documented, undocumented := 0, 0
	for _, ex := range examples {
		parser, extensions := oracle(ex)
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		cmd := exec.CommandContext(ctx, binary, append([]string{"--unsafe", "--to", "html"}, extensions...)...)
		cmd.Stdin = strings.NewReader(ex.Markdown)
		out, err := cmd.Output()
		cancel()
		if err != nil {
			if exit, ok := err.(*exec.ExitError); ok {
				t.Fatalf("example %d (%s): cmark-gfm: %v\n%s", ex.Example, ex.Section, err, exit.Stderr)
			}
			t.Fatalf("example %d (%s): cmark-gfm: %v", ex.Example, ex.Section, err)
		}
		got := normalizeHTML(parser.HTML(ex.Markdown))
		want := normalizeHTML(string(out))
		entry, listed := approved[ex.Example]
		if listed {
			delete(approved, ex.Example)
			if entry.Markdown != ex.Markdown || entry.Section != ex.Section {
				t.Errorf("%s: example %d fixture does not match the suite", path, ex.Example)
				listed = false
			}
		}
		switch {
		case got == want && listed:
			t.Errorf("example %d (%s) now matches cmark-gfm; remove it from %s", ex.Example, ex.Section, path)
		case listed && got == entry.MdflowHTML && want == entry.CmarkGFMHTML:
			documented++
		case got != want:
			undocumented++
			if listed {
				t.Errorf("%s: example %d no longer matches the documented disagreement", path, ex.Example)
			}
			t.Errorf("example %d (%s) differs from cmark-gfm\nmarkdown:  %q\nmdflow:    %q\ncmark-gfm: %q\nspec HTML: %q",
				ex.Example, ex.Section, ex.Markdown, got, want, normalizeHTML(ex.HTML))
		}
	}
	for _, entry := range entries {
		if _, unused := approved[entry.Example]; unused {
			t.Errorf("%s: unused entry for example %d (%s)", path, entry.Example, entry.Section)
		}
	}
	t.Logf("%s: %d examples compared, %d documented disagreements, %d undocumented disagreements", t.Name(), len(examples), documented, undocumented)
}
