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
)

type cmarkGFMApprovedDiff struct {
	Markdown     string `json:"markdown"`
	Reason       string `json:"reason"`
	Example      int    `json:"example"`
	Section      string `json:"section"`
	MdflowHTML   string `json:"mdflow_html"`
	CmarkGFMHTML string `json:"cmark_gfm_html"`
}

func TestCmarkGFMCommonMark(t *testing.T) {
	compareCmarkGFMSuite(t, loadCommonMarkSpec(t), mdflowCommonMarkOracle, "testdata/cmark-gfm-commonmark-approved-diffs.json", nil)
}

func TestCmarkGFMOfficialGFM(t *testing.T) {
	enabled := loadEnabledGFMSpec(t)
	examples := make([]commonMarkExample, 0, len(enabled))
	for _, ex := range enabled {
		examples = append(examples, commonMarkExample{
			Markdown: ex.Markdown, HTML: ex.HTML, Example: ex.Example, Section: ex.Section,
		})
	}
	compareCmarkGFMSuite(t, examples, mdflowGFMOracle, "testdata/cmark-gfm-approved-diffs.json",
		[]string{"-e", "table", "-e", "strikethrough", "-e", "autolink", "-e", "tasklist", "-e", "tagfilter"})
}

func compareCmarkGFMSuite(t *testing.T, examples []commonMarkExample, parser *mdflow.Parser, path string, extensions []string) {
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

	args := append([]string{"--unsafe", "--to", "html"}, extensions...)
	documented, undocumented := 0, 0
	for _, ex := range examples {
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		cmd := exec.CommandContext(ctx, binary, args...)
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
