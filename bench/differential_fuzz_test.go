package bench

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	gmhtml "github.com/yuin/goldmark/renderer/html"

	"github.com/Wenrh2004/mdflow"
	mdext "github.com/Wenrh2004/mdflow/extension"
	"github.com/Wenrh2004/mdflow/extension/autolink"
	"github.com/Wenrh2004/mdflow/extension/rawhtml"
	"github.com/Wenrh2004/mdflow/extension/strikethrough"
	"github.com/Wenrh2004/mdflow/extension/table"
	"github.com/Wenrh2004/mdflow/extension/tasklist"
)

// goldmarkCommonMarkOracle is CommonMark-only goldmark with trusted raw HTML,
// matching mdflow.New(rawhtml.WithUnsafeHTML()) and the official CommonMark suite.
// XHTML is left off: normalizeHTML already treats <br /> and <br> as the same.
var goldmarkCommonMarkOracle = goldmark.New(
	goldmark.WithRendererOptions(gmhtml.WithUnsafe()),
)

// goldmarkGFMOracle is goldmark's GFM bundle (Linkify, Table, Strikethrough,
// TaskList) with trusted raw HTML and nested strong emphasis.
// Typographer is omitted because it is not official GFM. Tagfilter is applied
// per official example and goldmark has no equivalent, so this comparison
// keeps trusted raw HTML on both sides rather than mixing policies.
var goldmarkGFMOracle = goldmark.New(
	goldmark.WithExtensions(extension.GFM),
	goldmark.WithRendererOptions(gmhtml.WithUnsafe()),
)

var (
	mdflowCommonMarkOracle = mdflow.New(rawhtml.WithUnsafeHTML())
	mdflowGFMOracle        = mdflow.New(
		mdflow.WithExtensions(mdext.Set{table.Table, strikethrough.Strikethrough, tasklist.TaskList, autolink.Autolink}),
		rawhtml.WithUnsafeHTML(),
	)
)

const (
	commonMarkApprovedDiffsPath = "testdata/goldmark-approved-diffs.json"
	gfmApprovedDiffsPath        = "testdata/goldmark-gfm-approved-diffs.json"
	maxFuzzInputBytes           = 16 << 10
)

// interestingGoldmarkSeeds are cases worth comparing beyond the official
// suites: GFM tables, autolink literals, and raw HTML.
var interestingGoldmarkSeeds = []string{
	"| abc | def |\n| --- | --- |\n| bar | baz |\nbar\n\nbar\n",
	"| abc | def |\n| --- | --- |\n| bar\\|baz |\n",
	"www.example.com\n",
	"https://example.com/foo\n",
	"http://example.com\n",
	"foo@bar.example.com\n",
	"<https://example.com>\n",
	"<script>alert(1)</script>\n",
	"a <svg onload=alert(1)> b\n",
	"\x00",
	"*\x00*00",
	"# \f0",
	"# \u00a0x",
	"*\r0",
	"*\r\n0",
	"<!A>",
	"<!DOCTYPE html>",
	"<!doctype html>",
}

type goldmarkApprovedDiff struct {
	Markdown string `json:"markdown"`
	Reason   string `json:"reason"`
	Example  int    `json:"example,omitempty"`
	Section  string `json:"section,omitempty"`
}

type commonMarkExample struct {
	Markdown string `json:"markdown"`
	HTML     string `json:"html"`
	Example  int    `json:"example"`
	Section  string `json:"section"`
}

type gfmSpecExample struct {
	Markdown   string
	HTML       string
	Example    int
	StartLine  int
	Section    string
	Extensions []string
	Disabled   bool
}

// fatalHelper is the shared *testing.T / *testing.F surface used while
// loading fixtures from both ordinary tests and fuzz seed setup.
type fatalHelper interface {
	Helper()
	Fatalf(format string, args ...any)
}

// ClusterFuzzLite ships the fixture tree beside the executable so its build
// checks and fuzz runs can relocate the binaries. Go tests run from bench/.
func readGoldmarkFixture(path string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if !os.IsNotExist(err) {
		return data, err
	}
	executable, exeErr := os.Executable()
	if exeErr != nil {
		return nil, err
	}
	return os.ReadFile(filepath.Join(filepath.Dir(executable), "fixtures", "bench", path))
}

func loadApprovedGoldmarkDiffs(t fatalHelper, path string) map[string]goldmarkApprovedDiff {
	t.Helper()
	raw, err := readGoldmarkFixture(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	var diffs []goldmarkApprovedDiff
	if err := json.Unmarshal(raw, &diffs); err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}
	out := make(map[string]goldmarkApprovedDiff, len(diffs))
	for _, d := range diffs {
		if d.Markdown == "" || d.Reason == "" {
			t.Fatalf("%s: every entry needs markdown and a reason", path)
		}
		if _, dup := out[d.Markdown]; dup {
			t.Fatalf("%s: duplicate markdown %q", path, d.Markdown)
		}
		out[d.Markdown] = d
	}
	return out
}

func loadCommonMarkSpec(t fatalHelper) []commonMarkExample {
	t.Helper()
	raw, err := readGoldmarkFixture(filepath.Join("..", "testdata", "spec.json"))
	if err != nil {
		t.Fatalf("read CommonMark spec.json: %v", err)
	}
	var examples []commonMarkExample
	if err := json.Unmarshal(raw, &examples); err != nil {
		t.Fatalf("parse spec.json: %v", err)
	}
	if len(examples) != 652 {
		t.Fatalf("spec.json: got %d examples, want 652", len(examples))
	}
	return examples
}

func loadEnabledGFMSpec(t fatalHelper) []gfmSpecExample {
	t.Helper()
	enabled, total, err := parseGFMSpec(filepath.Join("..", "extension", "gfm", "testdata", "spec.txt"))
	if err != nil {
		t.Fatalf("parse official GFM spec.txt: %v", err)
	}
	if total != 672 {
		t.Fatalf("pinned GFM spec has %d numbered examples, want 672", total)
	}
	if len(enabled) != 670 {
		t.Fatalf("pinned GFM suite has %d enabled examples, want 670", len(enabled))
	}
	return enabled
}

func parseGFMSpec(path string) (enabled []gfmSpecExample, total int, err error) {
	raw, err := readGoldmarkFixture(path)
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
				Section:    section,
				Extensions: append([]string(nil), extensions...),
			}
			if !hasGFMExtension(ex.Extensions, "disabled") {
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
		case state == 0 && isGFMATXHeader(line):
			hashes := 0
			for hashes < len(line) && line[hashes] == '#' {
				hashes++
			}
			section = strings.TrimSpace(line[hashes:])
		}
	}
	return enabled, exampleNumber, nil
}

func isGFMATXHeader(line string) bool {
	n := 0
	for n < len(line) && line[n] == '#' {
		n++
	}
	return n > 0 && n < len(line) && line[n] == ' '
}

func hasGFMExtension(exts []string, name string) bool {
	for _, e := range exts {
		if e == name {
			return true
		}
	}
	return false
}

// goldmarkAlignStyle matches goldmark's table alignment, which uses a style
// attribute instead of the align attribute the official GFM suite expects.
var goldmarkAlignStyle = regexp.MustCompile(`style="text-align:\s*(left|center|right)"`)

// spacesBeforeBR matches residual spaces goldmark's GFM renderer leaves
// before a hard break. CommonMark and mdflow emit only <br>.
var spacesBeforeBR = regexp.MustCompile(` +<br>`)

// normalizeHTML removes inter-tag whitespace and XHTML self-closing slashes.
func normalizeHTML(s string) string {
	s = strings.ReplaceAll(s, " />", ">")
	s = strings.ReplaceAll(s, "/>", ">")
	var b strings.Builder
	for _, line := range strings.Split(s, "\n") {
		b.WriteString(strings.TrimSpace(line))
	}
	s = b.String()
	for {
		t := strings.ReplaceAll(strings.ReplaceAll(s, "> <", "><"), ">  <", "><")
		if t == s {
			return s
		}
		s = t
	}
}

func normalizedOracleHTML(s string) string {
	// goldmark may pass invalid UTF-8 through into the HTML; CommonMark
	// and mdflow replace it with U+FFFD. Canonicalise before the rest
	// of the comparison so that is not recorded as a parse disagreement.
	s = strings.ToValidUTF8(s, "\uFFFD")
	s = normalizeHTML(strings.ReplaceAll(s, "\u2192", "\t"))
	// These are goldmark HTML-dialect equivalences, not mdflow bugs.
	// goldmark GFM writes style="text-align:..." for table alignment; the
	// official GFM suite and mdflow use align="...". goldmark GFM also
	// keeps leftover spaces from a hard-break line (goldmark CommonMark
	// does not). Canonicalising both sides keeps the fuzzer about parse
	// disagreements rather than renderer chrome.
	s = goldmarkAlignStyle.ReplaceAllString(s, `align="$1"`)
	s = spacesBeforeBR.ReplaceAllString(s, "<br>")
	return s
}

func renderGoldmarkOracle(md goldmark.Markdown, src string) (out string, panicked any, err error) {
	defer func() {
		panicked = recover()
	}()
	var buf bytes.Buffer
	err = md.Convert([]byte(src), &buf)
	return buf.String(), nil, err
}

func checkGoldmarkDiff(t *testing.T, src, mdflowHTML, goldmarkHTML string, approved map[string]goldmarkApprovedDiff, seen map[string]bool) {
	t.Helper()
	got := normalizedOracleHTML(mdflowHTML)
	want := normalizedOracleHTML(goldmarkHTML)
	entry, allow := approved[src]
	if got == want {
		if allow {
			t.Errorf("input matches goldmark; remove it from the approved-diff list\nmarkdown: %q\nreason: %s", src, entry.Reason)
		}
		return
	}
	if !allow {
		if goldmarkLowercaseHTMLDeclarationQuirk(src, got, want) {
			// goldmark quirk, not an mdflow parse bug. CommonMark HTML block
			// type 4 accepts any ASCII letter after <!; goldmark requires
			// uppercase and otherwise escapes the text into a paragraph.
			return
		}
		t.Errorf("diverged from goldmark without an approved-diff entry\nmarkdown: %q\nmdflow:   %q\ngoldmark: %q", src, got, want)
		return
	}
	if seen != nil {
		seen[src] = true
	}
}

func reportUnusedApprovedDiffs(t *testing.T, approved map[string]goldmarkApprovedDiff, seen map[string]bool) {
	t.Helper()
	for md, d := range approved {
		if !seen[md] {
			t.Errorf("approved-diff was not observed as a goldmark disagreement; remove it or fix the reason\nmarkdown: %q\nexample: %d (%s)\nreason: %s", md, d.Example, d.Section, d.Reason)
		}
	}
}

// comparableMarkdown applies CommonMark's mandatory U+0000 -> U+FFFD
// replacement so both parsers see the same preprocessed source. goldmark
// treats a raw NUL as a flanking-neutral character, so "*\x00*" becomes
// emphasis there and not after this replacement, where both sides agree
// U+FFFD is punctuation.
func comparableMarkdown(src string) string {
	if strings.IndexByte(src, 0) >= 0 {
		src = strings.ReplaceAll(src, "\x00", "\uFFFD")
	}
	// CommonMark treats CR, LF, and CRLF as line endings. goldmark leaves a
	// lone CR in the paragraph text and does not always split on CRLF
	// before block scanning, so both sides see LF-normalised source.
	if strings.IndexByte(src, '\r') >= 0 {
		src = strings.ReplaceAll(src, "\r\n", "\n")
		src = strings.ReplaceAll(src, "\r", "\n")
	}
	return src
}

// lowercaseHTMLDeclarationStart is a CommonMark HTML block type 4 opener
// whose letter is lowercase. goldmark only recognises type 4 when that
// letter is uppercase, so it escapes the line as paragraph text.
var lowercaseHTMLDeclarationStart = regexp.MustCompile(`(?m)^ {0,3}<![a-z]`)

func goldmarkLowercaseHTMLDeclarationQuirk(src, mdflowHTML, goldmarkHTML string) bool {
	return lowercaseHTMLDeclarationStart.MatchString(src) &&
		strings.Contains(mdflowHTML, "<!") &&
		strings.Contains(goldmarkHTML, "&lt;!")
}

func compareProfile(t *testing.T, src string, mdflowParser *mdflow.Parser, oracle goldmark.Markdown, approved map[string]goldmarkApprovedDiff, seen map[string]bool) {
	t.Helper()
	src = comparableMarkdown(src)
	out, panicked, err := renderGoldmarkOracle(oracle, src)
	if panicked != nil {
		t.Fatalf("goldmark panicked: %v\nmarkdown: %q", panicked, src)
	}
	if err != nil {
		t.Fatalf("goldmark: %v\nmarkdown: %q", err, src)
	}
	checkGoldmarkDiff(t, src, mdflowParser.HTML(src), out, approved, seen)
}

func fuzzCompareProfile(t *testing.T, src string, mdflowParser *mdflow.Parser, oracle goldmark.Markdown, approved map[string]goldmarkApprovedDiff) {
	t.Helper()
	if len(src) > maxFuzzInputBytes {
		return
	}
	// goldmark and mdflow disagree on how many U+FFFD replacements an
	// ill-formed UTF-8 sequence becomes. Official suites are valid UTF-8,
	// and that count is source preprocessing, not a Markdown parse diff.
	if !utf8.ValidString(src) {
		return
	}
	src = comparableMarkdown(src)
	out, panicked, err := renderGoldmarkOracle(oracle, src)
	if panicked != nil || err != nil {
		// goldmark rejected or panicked on this input; it is not a comparable oracle result.
		return
	}
	checkGoldmarkDiff(t, src, mdflowParser.HTML(src), out, approved, nil)
}

// TestGoldmarkCommonMarkDifferential compares mdflow's HTML with goldmark on
// every CommonMark 0.31.2 example after normalisation, plus a few extra seeds.
// New disagreements fail unless listed in testdata/goldmark-approved-diffs.json
// with a reason. An approved entry is a recorded deviation, not a fix.
func TestGoldmarkCommonMarkDifferential(t *testing.T) {
	approved := loadApprovedGoldmarkDiffs(t, commonMarkApprovedDiffsPath)
	seen := make(map[string]bool)
	for _, ex := range loadCommonMarkSpec(t) {
		compareProfile(t, ex.Markdown, mdflowCommonMarkOracle, goldmarkCommonMarkOracle, approved, seen)
	}
	for _, src := range interestingGoldmarkSeeds {
		compareProfile(t, src, mdflowCommonMarkOracle, goldmarkCommonMarkOracle, approved, seen)
	}
	for md := range approved {
		if seen[md] {
			continue
		}
		compareProfile(t, md, mdflowCommonMarkOracle, goldmarkCommonMarkOracle, approved, seen)
	}
	reportUnusedApprovedDiffs(t, approved, seen)
}

// TestGoldmarkGFMDifferential compares the four GFM syntax extensions with
// CommonMark 0.31.2 emphasis against goldmark's GFM extensions on every enabled
// official GFM 0.29 example, plus a few extra seeds. Known disagreements
// belong in testdata/goldmark-gfm-approved-diffs.json with a reason.
func TestGoldmarkGFMDifferential(t *testing.T) {
	approved := loadApprovedGoldmarkDiffs(t, gfmApprovedDiffsPath)
	seen := make(map[string]bool)
	for _, ex := range loadEnabledGFMSpec(t) {
		compareProfile(t, ex.Markdown, mdflowGFMOracle, goldmarkGFMOracle, approved, seen)
	}
	for _, src := range interestingGoldmarkSeeds {
		compareProfile(t, src, mdflowGFMOracle, goldmarkGFMOracle, approved, seen)
	}
	for md := range approved {
		if seen[md] {
			continue
		}
		compareProfile(t, md, mdflowGFMOracle, goldmarkGFMOracle, approved, seen)
	}
	reportUnusedApprovedDiffs(t, approved, seen)
}

// FuzzGoldmarkCommonMark feeds arbitrary input to the CommonMark trusted-HTML
// profile and goldmark's matching CommonMark oracle. Seed corpus entries run
// under ordinary go test; actual fuzzing requires -fuzz.
func FuzzGoldmarkCommonMark(f *testing.F) {
	for _, ex := range loadCommonMarkSpec(f) {
		f.Add(ex.Markdown)
	}
	for _, src := range interestingGoldmarkSeeds {
		f.Add(src)
	}
	approved := loadApprovedGoldmarkDiffs(f, commonMarkApprovedDiffsPath)
	for md := range approved {
		f.Add(md)
	}
	f.Fuzz(func(t *testing.T, src string) {
		fuzzCompareProfile(t, src, mdflowCommonMarkOracle, goldmarkCommonMarkOracle, approved)
	})
}

// FuzzGoldmarkGFM uses the same syntax and HTML profiles as
// TestGoldmarkGFMDifferential. Seed corpus entries run under ordinary go test.
func FuzzGoldmarkGFM(f *testing.F) {
	for _, ex := range loadEnabledGFMSpec(f) {
		f.Add(ex.Markdown)
	}
	for _, src := range interestingGoldmarkSeeds {
		f.Add(src)
	}
	approved := loadApprovedGoldmarkDiffs(f, gfmApprovedDiffsPath)
	for md := range approved {
		f.Add(md)
	}
	f.Fuzz(func(t *testing.T, src string) {
		fuzzCompareProfile(t, src, mdflowGFMOracle, goldmarkGFMOracle, approved)
	})
}
