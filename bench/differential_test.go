package bench

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yuin/goldmark"
	gmhtml "github.com/yuin/goldmark/renderer/html"

	"github.com/Wenrh2004/mdflow"
	"github.com/Wenrh2004/mdflow/extension/gfm"
	"github.com/Wenrh2004/mdflow/extension/rawhtml"
)

// goldmarkCommonMark is the CommonMark-only goldmark oracle. XHTML is left
// off: normalisation already treats <br /> and <br> as the same, and matching
// mdflow's HTML dialect keeps the approved-diff list about real disagreements.
var goldmarkCommonMark = goldmark.New(
	goldmark.WithRendererOptions(gmhtml.WithUnsafe()),
)

type specExample struct {
	Markdown string `json:"markdown"`
	HTML     string `json:"html"`
	Example  int    `json:"example"`
	Section  string `json:"section"`
}

type approvedDiff struct {
	Example int    `json:"example"`
	Section string `json:"section,omitempty"`
	Reason  string `json:"reason"`
}

func loadCommonMarkSpec(t *testing.T) []specExample {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "testdata", "spec.json"))
	if err != nil {
		t.Fatalf("read CommonMark spec.json: %v", err)
	}
	var examples []specExample
	if err := json.Unmarshal(raw, &examples); err != nil {
		t.Fatalf("parse spec.json: %v", err)
	}
	if len(examples) != 652 {
		t.Fatalf("spec.json: got %d examples, want 652", len(examples))
	}
	return examples
}

func loadApprovedGoldmarkDiffs(t *testing.T) map[int]approvedDiff {
	t.Helper()
	path := filepath.Join("testdata", "goldmark-approved-diffs.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	var diffs []approvedDiff
	if err := json.Unmarshal(raw, &diffs); err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}
	out := make(map[int]approvedDiff, len(diffs))
	for _, d := range diffs {
		if d.Example == 0 || d.Reason == "" {
			t.Fatalf("%s: every entry needs a non-zero example and a reason", path)
		}
		if _, dup := out[d.Example]; dup {
			t.Fatalf("%s: duplicate example %d", path, d.Example)
		}
		out[d.Example] = d
	}
	return out
}

func renderGoldmark(t *testing.T, md goldmark.Markdown, src string) string {
	t.Helper()
	var buf bytes.Buffer
	if err := md.Convert([]byte(src), &buf); err != nil {
		t.Fatalf("goldmark: %v", err)
	}
	return buf.String()
}

// TestGoldmarkCommonMarkDifferential compares mdflow's HTML with goldmark on
// every CommonMark 0.31.2 example after normalisation. New disagreements fail.
// Known disagreements must be listed in testdata/goldmark-approved-diffs.json
// with a reason. An approved entry is a recorded deviation, not a fix.
//
// This is the core of issue #15: goldmark is the live oracle. cmark-gfm is
// not wired in this change (it would add a CGO or system-library dependency
// to CI). Gomark is not an oracle; the README documents intentional disagreements.
func TestGoldmarkCommonMarkDifferential(t *testing.T) {
	// Trusted raw HTML, same profile as the CommonMark conformance suite.
	// The default safe profile escapes raw HTML on purpose and is covered
	// elsewhere; using it here would record that policy as a goldmark "diff".
	parser := mdflow.New(rawhtml.WithUnsafeHTML())
	approved := loadApprovedGoldmarkDiffs(t)
	seen := make(map[int]bool)

	for _, ex := range loadCommonMarkSpec(t) {
		got := normalizeHTML(strings.ReplaceAll(parser.HTML(ex.Markdown), "\u2192", "\t"))
		want := normalizeHTML(strings.ReplaceAll(renderGoldmark(t, goldmarkCommonMark, ex.Markdown), "\u2192", "\t"))
		_, allow := approved[ex.Example]
		if got == want {
			if allow {
				t.Errorf("example %d (%s) matches goldmark; remove it from goldmark-approved-diffs.json", ex.Example, ex.Section)
			}
			continue
		}
		if !allow {
			t.Errorf("example %d (%s) diverged from goldmark without an approved-diff entry\nmarkdown: %q\nmdflow:   %q\ngoldmark: %q", ex.Example, ex.Section, ex.Markdown, got, want)
			continue
		}
		seen[ex.Example] = true
	}

	for id, d := range approved {
		if !seen[id] {
			t.Errorf("approved-diff example %d (%s) was not observed as a goldmark disagreement; remove it or fix the reason: %s", id, d.Section, d.Reason)
		}
	}
}

// TestGFMPipelessTableRowDifferential records the GFM pipeless-row deviation
// tracked by issue #8 (often cited there as example 201). goldmark follows
// the GFM spec and treats the pipeless line as a table row; mdflow currently
// ends the table. When mdflow matches goldmark, this test should be deleted
// and issue #8 updated — do not keep a stale expected mismatch.
func TestGFMPipelessTableRowDifferential(t *testing.T) {
	markdown := "| abc | def |\n| --- | --- |\n| bar | baz |\nbar\n\nbar\n"
	wantRow := normalizeHTML(`<table>
<thead>
<tr>
<th>abc</th>
<th>def</th>
</tr>
</thead>
<tbody>
<tr>
<td>bar</td>
<td>baz</td>
</tr>
<tr>
<td>bar</td>
<td></td>
</tr>
</tbody>
</table>
<p>bar</p>
`)
	mdflowHTML := normalizeHTML(mdflow.New(mdflow.WithExtensions(gfm.GFM)).HTML(markdown))
	goldmarkHTML := normalizeHTML(renderGoldmark(t, goldmarkGFM, markdown))

	if goldmarkHTML != wantRow {
		t.Fatalf("goldmark no longer treats the pipeless line as a table row; the issue #8 oracle moved\n got: %q\nwant: %q", goldmarkHTML, wantRow)
	}
	if mdflowHTML == goldmarkHTML {
		t.Fatal("mdflow now matches goldmark on the GFM pipeless table row; remove this test and close or update issue #8")
	}
}
