package bench

import (
	"bytes"
	"encoding/hex"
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
	// GFM strikethrough: one or two tildes, not three, and not across emphasis
	// that closes first. Kept here so the goldmark differential sees them.
	"~gone~\n",
	"~~Hi~~ Hello, ~there~ world!\n",
	"This will ~~~not~~~ strike.\n",
	"~~ foo ~~\n",
	"*a ~b* c~\n",
	"~a *b~ c*\n",
	"~a `b` c~\n",
	"~~foo ~~bar~~ baz~~\n",
	"~foo~~\n",
	"\\~~foo~~\n",
	// U+FFFD inside a raw HTML tag. goldmark's regexp reader stops there.
	"<A A=\"\n\uFFFD\">",
	// Empty list marker lazily continuing a blockquote paragraph.
	// CommonMark keeps it in the paragraph; goldmark opens a list.
	">0\n*",
	"> foo\n*",
	">0\nbar\n*",
	">0\n*\n*",
	">0\n2.",
	">>0\n*",
	">>00\n>*",
	">*0\n>*", ">~0\n>~",
	"0) >* \n\n   0",
	">0\\\n*",
	">0\n*\n>1",
	// Nested list marker whose padding is a tab. The tab's width depends on
	// the absolute column; goldmark measures it from a sliced line.
	"* 0)\t 0",
	"* * \t0\t0",
	"* 0)\t   0",
	"* 0)\t    0",
	// Opening fence whose info string is a single byte at EOF.
	"```0",
	"```0\t0\n```\n```0",
	"```0`\t0\n```0",
	"* ```0",
	"` \f `",
	`[\\0]:(`,
	"[0]:(\n=",
	"[0]:00\n\"\"[0]:0",
	"[0]:(0\n000",
	"[0]:\n0(000",
	"[0]:\n0\n''0",
	"[Foo BAr]:\n00\n''0[Foo BAr]",
	"[0]:\n0\n    ''0",
	"[000000\\0](0\x16)",
	"[foo]:\" \"\"\n[foo]",
	"[foo]:0\n'0'0[foo]",
	"[foo]:'0\n'0'0[foo]",
	"[foo]:%0\n'0'0[foo]",
	"[foo]:^\n[foo]",
	"[foo]:%0X \"\" \n[foo]",
	"~~~\f0",
	"0<!a>",
	"0<?>",
	"* <!A0 ",
	"<!a@0>",
	"<tABle\n\n><!a\n</ A0>",
	"0@-.-.-.-0",
	"<%@0>00000",
	"<0000000%@0>",
	"<0!'0@0>",
	"[Foo BAr]:<00'000>\n0[Foo BAr]",
	"<A0:\"\"\"\"%>",
	"<A0:\x7f>",
	"0@-.-.-.-A",
	"0@-.A",
	"0@0.0",
	"<A A=\"\n\x00\"/>",
	"<A A=\"\uFFFD\">\"",
	"0\n0-\n-0<A A=\"\n\x00 \n0\">",
	"<A A=\x10>",
	"<A A=\f>",
	"000<A000000 A000=000000000\x01>\n\n</ A000>",
	"<A A=\x02\x00\nA>",
	"<div\t0",
	"<div\f",
	"<stYle\f",
	"0\n<div\t>",
	"</td\t0",
	"<A\t>",
	"><A\t>",
	"><A>\t",
	"<A \t>",
	"><A>\n>0 ",
	"~~~0",
	" ```0",
	// One-cell pipeless delimiter, and the same shape as a lazy blockquote line.
	"0\n:-\n",
	"00\n0\n-:",
	"00\n0\n:-\n --",
	">0\n-- ",
	">0\n --",
	"> a | b\n--- | ---\n",
	// Space between "</" and the tag name is not a CommonMark closing tag.
	"</ A0>",
	"</A/>",
	"></ A0>",
	// Blank line after an empty nested item. The indented line stays in the parent.
	"* * \n\n    0",
	"0000\n* *\n\n\n  00",
	"* *\n\n  *\n\n  0",
	"* * \n\n\t0",
	"* \n    * *\n\n  0",
	"* *\n \n  0",
	"* *\t\n\n\t0",
	"*\t* \n\n\t0",
	"*\n  + 00",
	"* \n  + \n  * \t000",
	"* *\n    + 00",
	"* *\n    +\n00000\n-- ",
	// Lazy delimiter inside a list item stays item text.
	"* 0\n-- ",
	"* 0\n--\n```0",
	"* 0\n\n  0\n-- ",
	"* 0\n0\n-- ",
	"* 0\n --",
	" *  0\n   |-",
	"* 0\n:--",
	"- 0\n--- | ---",
	">0\n--\n",
	"* 0\n--\n",
	"*\n  0\n--\n0",
	"*\v*",
	"~\v~\n```0",
	"*\u0085*",
	"</pre>",
	"></pre>",
	"0000\n\n</pre>",
	"00000\n<pre/>",
	"</script>",
	"</style>",
	"0\n-\f",
	"0\n\f\f-",
	"0\n\f-\n~~~0",
	"0\n   -\f  ",
	"0\n \f  -",
	"-\f\n\f-",
	" \n\f-\n\f-",
	"   0\n -\v\n\n  0\n    -\n000\n  =00000\n   -  \n000",
	"--\n-\f\n--\n0",
	"00\n0\n-\f\n---",
	"0\n0\n\f-\n--- ",
	"0\n0\n:-\n---",
	"  0\n-\v\n  0\n- *\n\n  00000",
	"\f\n-\f",
	"0\n-\f\n=",
	"| a |\n| --- |\n=",
	"0\n:-\n=",
	"0\n-|-",
	"0\n-:|-:\n0",
	"0|\n-|-",
	"0||\n|-",
	"|\n-:",
	"\\\n-|-",
	"0\n-|-\n= ",
	"0\n---------|------- \n0\n=",
	"0\n-|-\n0\n= ",
	"\\\\\\\n0",
	"\\\\\\\n\\\\\\\n",
	"\\\n\\\\\\\n00000",
	"0\n    -\n0\n--",
	"00\n\t-\n0\n--",
	"0\n---00\uFFFD0000000000\n \t      -\n0000\n= ",
	">0\n--\n*",
	"  * *\n\n    0\n-- ",
	"*\n  0\n --",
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

// goldmarkFFFDRawHTMLQuirk reports a goldmark regexp-reader bug. Its RuneReader
// treats U+FFFD as EOF, so a raw HTML tag containing U+FFFD fails to match and
// is escaped. mdflow keeps the tag. Replacing U+FFFD with a letter makes the
// two outputs agree, and unescaping goldmark's HTML reproduces mdflow's.
func goldmarkFFFDRawHTMLQuirk(src, mdflowHTML, _ string, mdflowParser *mdflow.Parser, oracle goldmark.Markdown) bool {
	if !strings.ContainsRune(src, '\uFFFD') {
		return false
	}
	// Replacing U+FFFD with a letter must not change mdflow's structure: the
	// tag stays raw HTML, including a space goldmark would otherwise trim
	// once it has escaped the tag into paragraph text (`<A A="\n� \n0">`).
	replaced := strings.ReplaceAll(src, "\uFFFD", "x")
	mdFixed := normalizedOracleHTML(mdflowParser.HTML(replaced))
	if normalizedOracleHTML(strings.ReplaceAll(mdflowHTML, "\uFFFD", "x")) != mdFixed {
		return false
	}
	out, panicked, err := renderGoldmarkOracle(oracle, replaced)
	if panicked != nil || err != nil {
		return false
	}
	return normalizedOracleHTML(out) == mdFixed
}

// goldmarkEmptyListBlockquoteQuirk reports a goldmark lazy-continuation bug.
// listParser.Open skips "an empty list item cannot interrupt a paragraph"
// unless the paragraph's parent is the block being opened. When a blockquote
// fails to continue, goldmark retries the line on the document, the parent
// check fails, and an empty marker such as `*` or `2.` becomes a list outside
// the quote. CommonMark example 285 keeps that marker in the paragraph, and
// example 234 only leaves the quote for a real interrupter. The same parent
// check also lets an ordered marker whose start is not 1 (`2.`) escape the
// quote. Appending a letter with no padding makes the line not a list marker,
// so both parsers keep it as lazy text. A difference that survives that edit
// is not this bug.
func goldmarkEmptyListBlockquoteQuirk(src, _, goldmarkHTML string, mdflowParser *mdflow.Parser, oracle goldmark.Markdown) bool {
	if !strings.Contains(goldmarkHTML, "<li></li>") {
		return false
	}
	replaced, ok := rewriteLazyEmptyListMarkers(src)
	if !ok {
		return false
	}
	out, panicked, err := renderGoldmarkOracle(oracle, replaced)
	if panicked != nil || err != nil {
		return false
	}
	return normalizedOracleHTML(mdflowParser.HTML(replaced)) == normalizedOracleHTML(out)
}

// goldmarkQuoteHTMLNewlineQuirk reports that goldmark drops the newline at the
// end of an HTML block that is the last child of a container (`><A>\n>0 `,
// `* <!A0 `). cmark-gfm keeps the space and the newline (` \n</blockquote>`,
// ` \n</li>`). goldmark glues the closing tag onto that space.
func goldmarkQuoteHTMLNewlineQuirk(mdflowHTML, goldmarkHTML string) bool {
	if !strings.Contains(mdflowHTML, " \n</") {
		return false
	}
	return strings.ReplaceAll(mdflowHTML, " \n</", " </") == goldmarkHTML
}

// goldmarkQuoteDelimiterQuirk reports that goldmark emphasises across a
// blockquote newline when the marker is glued to the delimiter (`>*0\n>*`).
// The newline is whitespace, so the closer is not right-flanking. cmark-gfm
// and mdflow leave the asterisks literal. A space after `>` is optional and
// does not change mdflow; goldmark then stops pairing them.
func goldmarkQuoteDelimiterQuirk(src, mdflowHTML, goldmarkHTML string, mdflowParser *mdflow.Parser, oracle goldmark.Markdown) bool {
	if strings.Count(goldmarkHTML, "<em") <= strings.Count(mdflowHTML, "<em") &&
		strings.Count(goldmarkHTML, "<strong") <= strings.Count(mdflowHTML, "<strong") &&
		strings.Count(goldmarkHTML, "<del") <= strings.Count(mdflowHTML, "<del") {
		return false
	}
	lines := strings.Split(src, "\n")
	changed := false
	for i, line := range lines {
		if spaced, ok := spaceBareQuoteDelimiter(line); ok {
			lines[i] = spaced
			changed = true
		}
	}
	if !changed {
		return false
	}
	fixed := strings.Join(lines, "\n")
	if normalizedOracleHTML(mdflowParser.HTML(fixed)) != normalizedOracleHTML(mdflowHTML) {
		return false
	}
	return goldmarkMatches(fixed, mdflowParser, oracle)
}

func spaceBareQuoteDelimiter(line string) (string, bool) {
	i := 0
	for i < len(line) && line[i] == ' ' {
		i++
		if i > 3 {
			return "", false
		}
	}
	if i >= len(line) || line[i] != '>' {
		return "", false
	}
	for i < len(line) && line[i] == '>' {
		i++
		if i < len(line) && line[i] == ' ' {
			return "", false
		}
	}
	rest := strings.TrimRight(line[i:], " \t")
	if rest == "" || strings.Trim(rest, "*_~") != "" {
		return "", false
	}
	return line[:i] + " " + line[i:], true
}

func knownGoldmarkOracleQuirk(src, mdHTML, goldmarkHTML string, mdflowParser *mdflow.Parser, oracle goldmark.Markdown) bool {
	got := normalizedOracleHTML(mdHTML)
	want := normalizedOracleHTML(goldmarkHTML)
	if got == want {
		return false
	}
	return goldmarkQuoteHTMLNewlineQuirk(mdHTML, goldmarkHTML) ||
		goldmarkQuoteDelimiterQuirk(src, mdHTML, goldmarkHTML, mdflowParser, oracle) ||
		goldmarkFFFDRawHTMLQuirk(src, mdHTML, goldmarkHTML, mdflowParser, oracle) ||
		goldmarkEmptyListBlockquoteQuirk(src, got, want, mdflowParser, oracle) ||
		goldmarkListTabStopQuirk(src, mdHTML, mdflowParser, oracle) ||
		goldmarkEOFFenceInfoQuirk(src, mdHTML, mdflowParser, oracle) ||
		goldmarkLazyTableQuirk(src, got, want, mdflowParser, oracle) ||
		goldmarkSpacedCloseTagQuirk(src, got, want, mdflowParser, oracle) ||
		goldmarkEmptyItemBlankLineQuirk(src, mdflowParser, oracle) ||
		goldmarkEmptyItemNestingQuirk(src, mdflowParser, oracle) ||
		goldmarkNonWhitespaceControlQuirk(src, mdflowParser, oracle) ||
		goldmarkExcludedType7Quirk(src, mdHTML, goldmarkHTML, mdflowParser, oracle) ||
		goldmarkFormFeedDelimQuirk(src, mdHTML, mdflowParser, oracle) ||
		goldmarkSetextTableBodyQuirk(src, mdHTML, goldmarkHTML, mdflowParser, oracle) ||
		goldmarkDelimiterBeforeSetextQuirk(src, mdHTML, goldmarkHTML, mdflowParser, oracle) ||
		goldmarkHyphenThematicQuirk(src, mdHTML, goldmarkHTML, mdflowParser, oracle) ||
		goldmarkPaddedHeaderQuirk(src, got, want, mdflowParser, oracle) ||
		goldmarkWideHeaderQuirk(src, mdHTML, goldmarkHTML, mdflowParser, oracle) ||
		goldmarkLonePipeHeaderQuirk(src, mdHTML, goldmarkHTML, mdflowParser, oracle) ||
		goldmarkOddBackslashBreakQuirk(src, mdHTML, goldmarkHTML, mdflowParser, oracle) ||
		goldmarkIndentedDelimQuirk(src, got, want, mdflowParser, oracle) ||
		goldmarkStackedLazyQuirk(src, mdflowParser, oracle) ||
		goldmarkLowercaseDeclarationQuirk(src, mdHTML, goldmarkHTML, mdflowParser, oracle) ||
		goldmarkUnquotedAttrControlQuirk(src, mdHTML, goldmarkHTML, mdflowParser, oracle) ||
		goldmarkSlashType1Quirk(src, mdHTML, goldmarkHTML, mdflowParser, oracle) ||
		goldmarkUnbalancedRefQuirk(src, mdHTML, goldmarkHTML, mdflowParser, oracle) ||
		goldmarkTitleTrailingQuirk(src, mdHTML, goldmarkHTML, mdflowParser, oracle) ||
		goldmarkNextLineDestinationQuirk(src, mdHTML, mdflowParser, oracle) ||
		goldmarkControlDestinationQuirk(src, mdHTML, mdflowParser, oracle) ||
		goldmarkHTMLTagTabQuirk(src, mdHTML, goldmarkHTML, mdflowParser, oracle) ||
		goldmarkTabAfterTagQuirk(src, mdHTML, mdflowParser, oracle) ||
		goldmarkFormFeedTagQuirk(src, mdHTML, mdflowParser, oracle) ||
		goldmarkMailtoPercentQuirk(mdHTML, goldmarkHTML) ||
		goldmarkHyphenLabelQuirk(src, mdHTML, goldmarkHTML, mdflowParser, oracle) ||
		goldmarkDigitDomainQuirk(src, mdHTML, goldmarkHTML, mdflowParser, oracle) ||
		goldmarkSlashBeforeGTQuirk(src, mdHTML, goldmarkHTML, mdflowParser, oracle) ||
		goldmarkEmptyTitleQuirk(mdHTML, goldmarkHTML) ||
		goldmarkDanglingTitleQuirk(mdHTML, goldmarkHTML) ||
		goldmarkShortPIQuirk(src, mdHTML, goldmarkHTML, mdflowParser, oracle) ||
		goldmarkApostropheHrefQuirk(mdHTML, goldmarkHTML) ||
		goldmarkCaretHrefQuirk(mdHTML, goldmarkHTML)
}

// goldmarkApostropheHrefQuirk reports that goldmark leaves `'` raw inside a
// double-quoted href (`mailto:0!'0@0`, `<00'000>`). cmark-gfm and mdflow write
// `&#x27;`. The two attributes are the same URL.
func goldmarkApostropheHrefQuirk(mdflowHTML, goldmarkHTML string) bool {
	if !strings.Contains(mdflowHTML, "&#x27;") || !strings.Contains(mdflowHTML, "href=\"") {
		return false
	}
	return strings.ReplaceAll(mdflowHTML, "&#x27;", "'") == goldmarkHrefChrome(goldmarkHTML)
}

// goldmarkCaretHrefQuirk reports that goldmark and cmark-gfm percent-encode
// `^` in an href (`%5E`). mdflow follows the pulldown-cmark allowlist, which
// leaves `^` as a URL-safe byte. The two hrefs are the same destination.
func goldmarkCaretHrefQuirk(mdflowHTML, goldmarkHTML string) bool {
	if !strings.Contains(goldmarkHTML, "%5E") {
		return false
	}
	return strings.ReplaceAll(goldmarkHTML, "%5E", "^") == mdflowHTML
}

// Consume through the first separate terminator, if present. Its ?>
// may itself be the last two bytes of <?>, so replacing every <?>
// would change the instruction's closing boundary.
var shortPIOpener = regexp.MustCompile(`(?s)<\?>(.*?\?>)?`)

// Goldmark searches for ?> from the start of <? and lets the two
// delimiters share a question mark. CommonMark 0.31.2 §6.6 requires
// distinct delimiters. Without another closer, mdflow escapes the opener.
// With a later closer it retains the entire instruction as raw HTML.
// Disambiguating the opener must preserve mdflow's output except for the
// inserted x and bring the two renderers into agreement.
func goldmarkShortPIQuirk(src, mdflowHTML, goldmarkHTML string, mdflowParser *mdflow.Parser, oracle goldmark.Markdown) bool {
	if !strings.Contains(src, "<?>") || !strings.Contains(goldmarkHTML, "<?>") {
		return false
	}
	escaped := strings.Contains(mdflowHTML, "&lt;?")
	if !escaped {
		_, tail, found := strings.Cut(mdflowHTML, "<?>")
		if !found || !strings.Contains(tail, "?>") {
			return false
		}
	}
	fixed := shortPIOpener.ReplaceAllString(src, "<?x>$1")
	n := len(fixed) - len(src)
	rewritten := normalizedOracleHTML(mdflowParser.HTML(fixed))
	if !escaped && shortPIOpener.ReplaceAllString(normalizedOracleHTML(mdflowHTML), "<?x>$1") != rewritten {
		return false
	}
	if !htmlGainedX(normalizedOracleHTML(mdflowHTML), rewritten, n) {
		return false
	}
	out, panicked, err := renderGoldmarkOracle(oracle, fixed)
	if panicked != nil || err != nil {
		return false
	}
	return normalizedOracleHTML(out) == rewritten
}

// goldmarkEmptyTitleQuirk reports that goldmark emits title="" for an empty
// link title (`[foo]:" ""`). cmark-gfm and mdflow omit the empty attribute.
func goldmarkEmptyTitleQuirk(mdflowHTML, goldmarkHTML string) bool {
	if !strings.Contains(goldmarkHTML, ` title=""`) {
		return false
	}
	return goldmarkHrefChrome(goldmarkHTML) == mdflowHTML
}

// goldmarkDanglingTitle matches title="..." on a goldmark link.
var goldmarkDanglingTitle = regexp.MustCompile(` title="([^"]*)"`)

// goldmarkDanglingTitleQuirk reports that goldmark keeps a link title when
// non-space characters follow the closing quote (`[foo]:0\n'0'0[foo]`).
// CommonMark says no further character may occur, so the quote stays text
// and the link has no title. cmark-gfm 0.29.0.gfm.14 sets the title anyway.
func goldmarkDanglingTitleQuirk(mdflowHTML, goldmarkHTML string) bool {
	m := goldmarkDanglingTitle.FindStringSubmatch(goldmarkHTML)
	if m == nil {
		return false
	}
	title := m[1]
	if title != "" && !strings.Contains(mdflowHTML, "'"+title+"'") && !strings.Contains(mdflowHTML, "&quot;"+title+"&quot;") {
		return false
	}
	// goldmark can combine the dangling title with an href it encodes
	// differently (`%0` → `%250`, `'` → a raw quote). Fold those the same way
	// as the single-difference quirks, then compare.
	stripped := strings.ReplaceAll(goldmarkDanglingTitle.ReplaceAllString(goldmarkHTML, ""), "%25", "%")
	folded := strings.ReplaceAll(mdflowHTML, "&#x27;", "'")
	return stripped == folded
}

// goldmarkHrefChrome removes the two href differences goldmark introduces on
// the same link: an empty title="" attribute, and a '%' that was not already
// a %HH escape rewritten as %25 (`[foo]:%0X ""`).
func goldmarkHrefChrome(html string) string {
	html = strings.ReplaceAll(html, ` title=""`, "")
	return strings.ReplaceAll(html, "%25", "%")
}

// goldmarkSlashBeforeGT matches a closing tag with a slash before `>`
// (`</A/>`). CommonMark's tag ends at `>`, so the slash is text and the line
// is escaped. goldmark's HTML-block close pattern allows the slash and emits
// the raw tag. Inserting a letter before `>` makes both escape it, and
// mdflow's HTML gains exactly those letters.
var goldmarkSlashBeforeGT = regexp.MustCompile(`(?m)^[ ]{0,3}</[A-Za-z][A-Za-z0-9-]*/+>`)

func goldmarkSlashBeforeGTQuirk(src, mdflowHTML, goldmarkHTML string, mdflowParser *mdflow.Parser, oracle goldmark.Markdown) bool {
	if !goldmarkSlashBeforeGT.MatchString(src) || !strings.Contains(mdflowHTML, "&lt;/") || strings.Contains(goldmarkHTML, "&lt;/") {
		return false
	}
	n := 0
	fixed := goldmarkSlashBeforeGT.ReplaceAllStringFunc(src, func(m string) string {
		n++
		return m[:len(m)-1] + "x>"
	})
	rewritten := normalizedOracleHTML(mdflowParser.HTML(fixed))
	if !htmlGainedX(normalizedOracleHTML(mdflowHTML), rewritten, n) {
		return false
	}
	out, panicked, err := renderGoldmarkOracle(oracle, fixed)
	if panicked != nil || err != nil {
		return false
	}
	return normalizedOracleHTML(out) == rewritten
}

// goldmarkMailtoPercentQuirk reports that goldmark percent-encodes a '%'
// that is not already a %HH escape in an autolink href (`<%@0>` becomes
// mailto:%25@0, and `<A0:""""%>` becomes A0:%22%22%22%22%25). CommonMark's
// autolink URL keeps the address bytes, and cmark-gfm leaves the '%' in place.
func goldmarkMailtoPercentQuirk(mdflowHTML, goldmarkHTML string) bool {
	if !strings.Contains(goldmarkHTML, "%25") || !strings.Contains(mdflowHTML, "href=\"") {
		return false
	}
	return goldmarkHrefChrome(goldmarkHTML) == mdflowHTML
}

// goldmarkHyphenLabelQuirk reports that goldmark rejects an email whose first
// domain label is a hyphen (`0@-.A`). cmark-gfm accepts it when the dot is
// followed by an alphanumeric and the domain ends in a letter. Replacing that
// hyphen with a letter makes goldmark link, and mdflow's HTML changes only
// by that one character.
func goldmarkHyphenLabelQuirk(src, mdflowHTML, goldmarkHTML string, mdflowParser *mdflow.Parser, oracle goldmark.Markdown) bool {
	if !strings.Contains(mdflowHTML, "mailto:") || strings.Contains(goldmarkHTML, "mailto:") || !strings.Contains(src, "@-") {
		return false
	}
	fixed := strings.ReplaceAll(src, "@-", "@x")
	mdFixed := normalizedOracleHTML(mdflowParser.HTML(fixed))
	if normalizedOracleHTML(strings.ReplaceAll(mdflowHTML, "@-", "@x")) != mdFixed {
		return false
	}
	return goldmarkMatches(fixed, mdflowParser, oracle)
}

// goldmarkDigitFinalEmail is an @-address whose last byte is a digit.
// cmark-gfm requires that byte to be a letter, so `0@0.0` is not an autolink.
var goldmarkDigitFinalEmail = regexp.MustCompile(`@[^\s@]*[0-9](?:\s|$)`)

func goldmarkDigitDomainQuirk(src, mdflowHTML, goldmarkHTML string, mdflowParser *mdflow.Parser, oracle goldmark.Markdown) bool {
	if !strings.Contains(goldmarkHTML, "mailto:") || strings.Contains(mdflowHTML, "mailto:") || !goldmarkDigitFinalEmail.MatchString(src) {
		return false
	}
	fixed := strings.Replace(src, "@", " @", 1)
	if !htmlGainedByte(normalizedOracleHTML(mdflowHTML), normalizedOracleHTML(mdflowParser.HTML(fixed)), ' ') {
		return false
	}
	return goldmarkMatches(fixed, mdflowParser, oracle)
}

// goldmarkHTMLTagTab is a block-tag name followed by a tab (`<div\t0`,
// `<A \t>`). Spaces may sit between the name and the tab. CommonMark treats
// that tab as the whitespace that opens an HTML block. goldmark's type 6/7
// expressions only allow a space there, so it escapes the line or wraps it
// in a paragraph. A space is the same whitespace and does not change mdflow.
var goldmarkHTMLTagTab = regexp.MustCompile(`(?m)^([ ]{0,3}(?:>[ ]?)*)([ ]{0,3}</?[A-Za-z][A-Za-z0-9-]*[ ]*)\t`)

func goldmarkHTMLTagTabQuirk(src, mdflowHTML, _ string, mdflowParser *mdflow.Parser, oracle goldmark.Markdown) bool {
	if !goldmarkHTMLTagTab.MatchString(src) {
		return false
	}
	// goldmark escapes the line (`<div\t0`), wraps a lone tag (`<A\t>`), or
	// leaves it inside the paragraph it failed to interrupt (`0\n<div\t>`).
	// A space is the whitespace CommonMark already accepted.
	fixed := goldmarkHTMLTagTab.ReplaceAllString(src, "${1}${2} ")
	mdFixed := normalizedOracleHTML(mdflowParser.HTML(fixed))
	if normalizedOracleHTML(goldmarkHTMLTagTab.ReplaceAllString(mdflowHTML, "${1}${2} ")) != mdFixed {
		return false
	}
	out, panicked, err := renderGoldmarkOracle(oracle, fixed)
	if panicked != nil || err != nil {
		return false
	}
	return normalizedOracleHTML(out) == mdFixed
}

// goldmarkTabAfterTag is a complete tag followed by a tab (`<A>\t`, `><A>\t`).
// CommonMark allows tabs after a type 7 tag. goldmark does not, so the line
// stays a paragraph. A space is the same trailing whitespace.
var goldmarkTabAfterTag = regexp.MustCompile(`(?m)^([ ]{0,3}(?:>[ ]?)*</?[A-Za-z][^>\n]*>)\t`)

// goldmarkFormFeedTag is a type 6 tag followed by a form feed (`<div\f`).
// CommonMark whitespace includes U+000C, so the line is an HTML block.
// goldmark's type 6 expression does not treat form feed as whitespace and
// escapes the line. A space is the same whitespace.
var goldmarkFormFeedTag = regexp.MustCompile(`(?m)^([ ]{0,3}(?:>[ ]?)*)([ ]{0,3}</?[A-Za-z][A-Za-z0-9-]*)\f`)

func goldmarkFormFeedTagQuirk(src, mdflowHTML string, mdflowParser *mdflow.Parser, oracle goldmark.Markdown) bool {
	if !goldmarkFormFeedTag.MatchString(src) {
		return false
	}
	fixed := goldmarkFormFeedTag.ReplaceAllString(src, "${1}${2} ")
	mdFixed := normalizedOracleHTML(mdflowParser.HTML(fixed))
	if normalizedOracleHTML(goldmarkFormFeedTag.ReplaceAllString(mdflowHTML, "${1}${2} ")) != mdFixed {
		return false
	}
	return goldmarkMatches(fixed, mdflowParser, oracle)
}

func goldmarkTabAfterTagQuirk(src, mdflowHTML string, mdflowParser *mdflow.Parser, oracle goldmark.Markdown) bool {
	if !goldmarkTabAfterTag.MatchString(src) {
		return false
	}
	fixed := goldmarkTabAfterTag.ReplaceAllString(src, "${1} ")
	mdFixed := normalizedOracleHTML(mdflowParser.HTML(fixed))
	if normalizedOracleHTML(goldmarkTabAfterTag.ReplaceAllString(mdflowHTML, "${1} ")) != mdFixed {
		return false
	}
	return goldmarkMatches(fixed, mdflowParser, oracle)
}

// goldmarkUnbalancedRefQuirk reports that goldmark drops a line that looks
// like a link reference with an unclosed '(' destination (`[\\0]:(`, and
// `[0]:(0` before another line). CommonMark requires the parentheses to
// match, so the line stays an ordinary paragraph. Inserting a space before
// the colon keeps that paragraph, and mdflow's HTML gains exactly that space.
// goldmarkTitleThenJunk is a quoted title with a non-space byte still on the
// line (`""[0]:0`). CommonMark rejects that title, so the line stays a
// paragraph. goldmark still consumes it and emits nothing.
var goldmarkTitleThenJunk = regexp.MustCompile(`(?m)^[ ]{0,3}(?:\"(?:[^\"\\]|\\.)*\"|'(?:[^'\\]|\\.)*')\S`)

func goldmarkTitleTrailingQuirk(src, mdflowHTML, goldmarkHTML string, mdflowParser *mdflow.Parser, oracle goldmark.Markdown) bool {
	if !goldmarkTitleThenJunk.MatchString(src) || !strings.Contains(mdflowHTML, "<p") || strings.Contains(goldmarkHTML, "<p") {
		return false
	}
	n := 0
	fixed := goldmarkTitleThenJunk.ReplaceAllStringFunc(src, func(line string) string {
		n++
		i := 0
		for i < len(line) && line[i] == ' ' {
			i++
		}
		return line[:i] + "x" + line[i:]
	})
	rewritten := normalizedOracleHTML(mdflowParser.HTML(fixed))
	if !htmlGainedX(normalizedOracleHTML(mdflowHTML), rewritten, n) {
		return false
	}
	out, panicked, err := renderGoldmarkOracle(oracle, fixed)
	if panicked != nil || err != nil {
		return false
	}
	return normalizedOracleHTML(out) == rewritten
}

func goldmarkUnbalancedRefQuirk(src, mdflowHTML, goldmarkHTML string, mdflowParser *mdflow.Parser, oracle goldmark.Markdown) bool {
	if !strings.Contains(src, "]:") {
		return false
	}
	// Goldmark's raw HTML for this bug does not still contain the reference
	// marker: the line was dropped. A forged paragraph such as `<p>[a]:x</p>`
	// still shows `]:` and is not this difference.
	if strings.Contains(goldmarkHTML, "]:") {
		return false
	}
	// The following line may be a setext underline (`[0]:(\n=`), so mdflow
	// emits a heading rather than a paragraph. goldmark drops the line.
	if !strings.Contains(mdflowHTML, "<p>") && !strings.Contains(mdflowHTML, "<h1") && !strings.Contains(mdflowHTML, "<h2") {
		return false
	}
	// The '(' may be on the next line (`[0]:\n0(000`). One space before the
	// colon is enough to stop goldmark treating the line as a definition.
	fixed := strings.Replace(src, "]:", "] :", 1)
	if !goldmarkMatches(fixed, mdflowParser, oracle) {
		return false
	}
	return htmlGainedByte(normalizedOracleHTML(mdflowHTML), normalizedOracleHTML(mdflowParser.HTML(fixed)), ' ')
}

// goldmarkNextLineDestinationQuirk reports that goldmark does not take a link
// destination that sits on the line after the label when another line follows
// it (`[0]:\n0\n”0`). The definition is valid and produces no output.
// cmark-gfm and mdflow keep only the paragraph. A blank line after the
// destination makes goldmark accept the definition, and mdflow's HTML stays
// the same.
var bareRefLabel = regexp.MustCompile(`^[ ]{0,3}\[[^\]\n]+\]:[ \t]*$`)

func goldmarkNextLineDestinationQuirk(src, mdflowHTML string, mdflowParser *mdflow.Parser, oracle goldmark.Markdown) bool {
	lines := strings.Split(src, "\n")
	if len(lines) < 3 {
		return false
	}
	var out []string
	changed := false
	for i := 0; i < len(lines); i++ {
		out = append(out, lines[i])
		if changed || i+2 >= len(lines) || !bareRefLabel.MatchString(lines[i]) {
			continue
		}
		if strings.Trim(lines[i+1], " \t") == "" || strings.Trim(lines[i+2], " \t") == "" {
			continue
		}
		// Join the destination onto the label. A blank line would turn an
		// indented continuation (`    ''0`) into a code block.
		out[len(out)-1] = strings.TrimRight(lines[i], " \t") + " " + strings.TrimLeft(lines[i+1], " \t")
		i++
		changed = true
	}
	if !changed {
		return false
	}
	fixed := strings.Join(out, "\n")
	want := normalizedOracleHTML(mdflowHTML)
	if normalizedOracleHTML(mdflowParser.HTML(fixed)) != want {
		return false
	}
	rendered, panicked, err := renderGoldmarkOracle(oracle, fixed)
	if panicked != nil || err != nil {
		return false
	}
	got := normalizedOracleHTML(rendered)
	// The following line can also be a title goldmark accepts and mdflow
	// rejects (`''0[Foo BAr]`). Stripping that empty title is the same
	// normalisation goldmarkHrefChrome already applies.
	return got == want || goldmarkHrefChrome(got) == want
}

// goldmarkControlDestinationQuirk reports that goldmark accepts an ASCII
// control inside a parenthesized link destination and percent-encodes it
// (`[000000\0](0\x16)`). CommonMark excludes controls from that destination
// form, so mdflow leaves the text in place. Escaping the '(' keeps both
// sides literal, and mdflow's HTML does not change.
func goldmarkControlDestinationQuirk(src, mdflowHTML string, mdflowParser *mdflow.Parser, oracle goldmark.Markdown) bool {
	if !strings.Contains(src, "](") || !hasDestinationControl(src) {
		return false
	}
	fixed := strings.ReplaceAll(src, "](", "]\\(")
	if normalizedOracleHTML(mdflowParser.HTML(fixed)) != normalizedOracleHTML(mdflowHTML) {
		return false
	}
	return goldmarkMatches(fixed, mdflowParser, oracle)
}

func hasDestinationControl(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == 0x7f || (c < 0x20 && c != '\t' && c != '\n' && c != '\r' && c != '\f' && c != '\v') {
			return true
		}
	}
	return false
}

func htmlGainedByte(prev, next string, extra byte) bool {
	if len(next) != len(prev)+1 {
		return false
	}
	j := 0
	found := false
	for i := 0; i < len(next); i++ {
		if j < len(prev) && next[i] == prev[j] {
			j++
			continue
		}
		if found || next[i] != extra {
			return false
		}
		found = true
	}
	return found && j == len(prev)
}

// goldmarkSlashType1 matches `<pre/`, `<script/` or `<style/` at the start of
// a line. CommonMark type 1 requires whitespace, `>` or end of line after the
// name, so `<pre/>` stays paragraph text. goldmark opens an HTML block.
var goldmarkSlashType1 = regexp.MustCompile(`(?im)^([ ]{0,3}<)(pre|script|style)/`)

func goldmarkSlashType1Quirk(src, mdflowHTML, _ string, mdflowParser *mdflow.Parser, oracle goldmark.Markdown) bool {
	if !goldmarkSlashType1.MatchString(src) {
		return false
	}
	if !htmlTagInsideParagraph(mdflowHTML, "<pre/") && !htmlTagInsideParagraph(mdflowHTML, "<script/") && !htmlTagInsideParagraph(mdflowHTML, "<style/") {
		return false
	}
	fixed := goldmarkSlashType1.ReplaceAllString(src, "${1}${2}x/")
	out, panicked, err := renderGoldmarkOracle(oracle, fixed)
	if panicked != nil || err != nil {
		return false
	}
	return normalizedOracleHTML(mdflowParser.HTML(fixed)) == normalizedOracleHTML(out)
}

func htmlTagInsideParagraph(html, tag string) bool {
	lower := strings.ToLower(html)
	i := strings.Index(lower, strings.ToLower(tag))
	if i < 0 {
		return false
	}
	return strings.LastIndex(lower[:i], "<p>") > strings.LastIndex(lower[:i], "</p>")
}

// goldmarkUnquotedAttrControl matches a byte goldmark rejects in an unquoted
// attribute value. Its pattern is [^\"'=<>`\x00-\x20]. CommonMark 0.31 only
// excludes spaces, tabs, line endings, quotes, '=', '<', '>' and '`', so
// U+0010 and form feed in `<A A=\x10>` and `<A A=\f>` are still HTML tags.
// cmark-gfm 0.29 treats form feed as space and escapes it; the spec does not.
var goldmarkUnquotedAttrControl = regexp.MustCompile(`[\x01-\x08\x0b\x0c\x0e-\x1f]`)

func goldmarkUnquotedAttrControlQuirk(src, mdflowHTML, goldmarkHTML string, mdflowParser *mdflow.Parser, oracle goldmark.Markdown) bool {
	if !goldmarkUnquotedAttrControl.MatchString(src) || !strings.Contains(goldmarkHTML, "&lt;") || !strings.Contains(mdflowHTML, "<") {
		return false
	}
	// U+FFFD in the same attribute trips goldmark's regexp reader as well
	// (`<A A=\x02�`). Replace both before asking goldmark again.
	fixed := strings.ReplaceAll(goldmarkUnquotedAttrControl.ReplaceAllString(src, "x"), "\uFFFD", "x")
	mdFixed := normalizedOracleHTML(mdflowParser.HTML(fixed))
	folded := strings.ReplaceAll(goldmarkUnquotedAttrControl.ReplaceAllString(mdflowHTML, "x"), "\uFFFD", "x")
	if normalizedOracleHTML(folded) != mdFixed {
		return false
	}
	out, panicked, err := renderGoldmarkOracle(oracle, fixed)
	if panicked != nil || err != nil {
		return false
	}
	if normalizedOracleHTML(out) == mdFixed {
		return true
	}
	// The same document can also have a spaced closing tag (`</ A000>`).
	// goldmark treats that as raw HTML. Dropping the space is the rewrite
	// goldmarkSpacedCloseTagQuirk uses, on top of the control replacement.
	if !goldmarkSpacedCloseTagStart.MatchString(fixed) {
		return false
	}
	fixed = goldmarkSpacedCloseTagSpace.ReplaceAllString(fixed, "${1}</")
	out, panicked, err = renderGoldmarkOracle(oracle, fixed)
	if panicked != nil || err != nil {
		return false
	}
	return normalizedOracleHTML(mdflowParser.HTML(fixed)) == normalizedOracleHTML(out)
}

// goldmarkLowerDeclLetter is `<!` plus a lowercase ASCII letter. CommonMark
// declarations accept any ASCII letter. goldmark's inline scanner and its
// type-4 block regexp accept only A-Z. It then either escapes the text or,
// with autolink enabled, reads `<!a@0>` as a mailto link.
var goldmarkLowerDeclLetter = regexp.MustCompile(`<![a-z]`)

func goldmarkLowercaseDeclarationQuirk(src, mdflowHTML, goldmarkHTML string, mdflowParser *mdflow.Parser, oracle goldmark.Markdown) bool {
	if !goldmarkLowerDeclLetter.MatchString(src) || !strings.Contains(mdflowHTML, "<!") {
		return false
	}
	if !strings.Contains(goldmarkHTML, "&lt;!") && !strings.Contains(goldmarkHTML, "mailto:") {
		return false
	}
	fixed := goldmarkLowerDeclLetter.ReplaceAllStringFunc(src, strings.ToUpper)
	if normalizedOracleHTML(goldmarkLowerDeclLetter.ReplaceAllStringFunc(mdflowHTML, strings.ToUpper)) != normalizedOracleHTML(mdflowParser.HTML(fixed)) {
		return false
	}
	out, panicked, err := renderGoldmarkOracle(oracle, fixed)
	if panicked != nil || err != nil {
		return false
	}
	if normalizedOracleHTML(out) == normalizedOracleHTML(mdflowParser.HTML(fixed)) {
		return true
	}
	// A spaced closing tag can follow the declaration (`><!a\n</ A0>`).
	// Dropping that space is the goldmarkSpacedCloseTagQuirk rewrite.
	if !goldmarkSpacedCloseTagStart.MatchString(fixed) {
		return false
	}
	fixed = goldmarkSpacedCloseTagSpace.ReplaceAllString(fixed, "${1}</")
	out, panicked, err = renderGoldmarkOracle(oracle, fixed)
	if panicked != nil || err != nil {
		return false
	}
	return normalizedOracleHTML(mdflowParser.HTML(fixed)) == normalizedOracleHTML(out)
}

// goldmarkStackedLazyQuirk reports a document that trips more than one
// goldmark lazy-continuation bug at once, such as `>0\n--\n*`: the hyphen
// line becomes a table and the empty marker becomes a list. Each rewrite is
// the same one the single-bug quirks use. The result is accepted only when
// applying every rewrite that matches makes the two parsers agree.
func goldmarkStackedLazyQuirk(src string, mdflowParser *mdflow.Parser, oracle goldmark.Markdown) bool {
	fixed := src
	changed := false
	if rewritten, ok := breakLazyTableDelimiters(fixed); ok {
		fixed = rewritten
		changed = true
	}
	if rewritten, ok := rewriteLazyEmptyListMarkers(fixed); ok {
		fixed = rewritten
		changed = true
	}
	if !changed || fixed == src {
		return false
	}
	out, panicked, err := renderGoldmarkOracle(oracle, fixed)
	if panicked != nil || err != nil {
		return false
	}
	return normalizedOracleHTML(mdflowParser.HTML(fixed)) == normalizedOracleHTML(out)
}

// goldmarkIndentedDelimQuirk reports that goldmark strips three spaces from a
// paragraph line before the table check. A four-space line such as `    -`
// then looks like a one-space delimiter (and the trailing newline keeps it
// from being "only hyphens"). CommonMark cannot interrupt the paragraph with
// indented code, so the line stays text; cmark and mdflow agree. Appending a
// letter removes the delimiter shape. Both parsers then agree, and the
// original mdflow output is not a table.
func goldmarkIndentedDelimQuirk(src, mdflowHTML, goldmarkHTML string, mdflowParser *mdflow.Parser, oracle goldmark.Markdown) bool {
	if strings.Contains(mdflowHTML, "<table>") || !strings.Contains(goldmarkHTML, "<table>") {
		return false
	}
	fixed, ok := breakIndentedDelimiters(src)
	if !ok {
		return false
	}
	out, panicked, err := renderGoldmarkOracle(oracle, fixed)
	if panicked != nil || err != nil {
		return false
	}
	return normalizedOracleHTML(mdflowParser.HTML(fixed)) == normalizedOracleHTML(out)
}

func breakIndentedDelimiters(src string) (string, bool) {
	lines := strings.Split(src, "\n")
	changed := false
	for i, line := range lines {
		if !indentedDelimLine(line) {
			continue
		}
		lines[i] = line + "x"
		changed = true
	}
	if !changed {
		return src, false
	}
	return strings.Join(lines, "\n"), true
}

func indentedDelimLine(line string) bool {
	// Indent is measured in tab stops. A space then a tab is already four
	// columns (` \t      -`), the same as four spaces or a leading tab.
	col := 0
	i := 0
	for i < len(line) {
		switch line[i] {
		case ' ':
			col++
			i++
		case '\t':
			col += 4 - col%4
			i++
		default:
			goto body
		}
	}
	return false
body:
	if col < 4 {
		return false
	}
	rest := line[i:]
	if rest == "" {
		return false
	}
	sawDash := false
	for i := 0; i < len(rest); i++ {
		switch rest[i] {
		case '-':
			sawDash = true
		case ' ', '\t', '|', ':':
		default:
			return false
		}
	}
	return sawDash
}

// goldmarkOddBackslashBreakQuirk reports that goldmark only recognises a
// backslash hard break when the backslash is not itself preceded by a
// backslash. An odd run of three or more (`\\\n`) is still a hard break after
// the pairs are escaped; cmark and mdflow emit `<br>`. Rewriting the last
// three backslashes to an escaped backslash plus a two-space break leaves
// mdflow's HTML unchanged and makes goldmark agree.
func goldmarkOddBackslashBreakQuirk(src, mdflowHTML, goldmarkHTML string, mdflowParser *mdflow.Parser, oracle goldmark.Markdown) bool {
	// A one-backslash break can already be shared (`\\\n\\\\\\\n`). mdflow then
	// has one more `<br>` than goldmark, from the longer odd run.
	if strings.Count(mdflowHTML, "<br") <= strings.Count(goldmarkHTML, "<br") {
		return false
	}
	fixed, ok := rewriteOddBackslashBreaks(src)
	if !ok {
		return false
	}
	want := normalizedOracleHTML(mdflowHTML)
	if normalizedOracleHTML(mdflowParser.HTML(fixed)) != want {
		return false
	}
	out, panicked, err := renderGoldmarkOracle(oracle, fixed)
	if panicked != nil || err != nil {
		return false
	}
	return normalizedOracleHTML(out) == want
}

func rewriteOddBackslashBreaks(src string) (string, bool) {
	lines := strings.Split(src, "\n")
	if len(lines) < 2 {
		return src, false
	}
	changed := false
	for i := 0; i < len(lines)-1; i++ {
		// A backslash ends a paragraph rather than breaking the line when
		// every following line is blank (`\\\n\\\n`).
		restBlank := true
		for _, later := range lines[i+1:] {
			if strings.Trim(later, " \t") != "" {
				restBlank = false
				break
			}
		}
		if restBlank {
			continue
		}
		line := lines[i]
		n := 0
		for n < len(line) && line[len(line)-1-n] == '\\' {
			n++
		}
		if n >= 3 && n%2 == 1 {
			lines[i] = line[:len(line)-3] + "\\\\  "
			changed = true
		}
	}
	if !changed {
		return src, false
	}
	return strings.Join(lines, "\n"), true
}

// goldmarkPaddedHeaderQuirk reports that goldmark pads a short header row out
// to the delimiter's column count. cmark-gfm and mdflow leave `0\n-|-` as a
// paragraph because the row widths differ. Appending the missing cells makes
// both parsers emit the same table. The original mdflow output has no table.
// goldmarkLonePipeHeaderQuirk reports that goldmark tables a header line that
// is only one pipe (`|\n-:`). cmark-gfm and mdflow leave that as a paragraph;
// `||` is the empty cell. Appending a letter to the delimiter removes the
// table shape, and mdflow's HTML gains exactly those letters.
func goldmarkLonePipeHeaderQuirk(src, mdflowHTML, goldmarkHTML string, mdflowParser *mdflow.Parser, oracle goldmark.Markdown) bool {
	if strings.Contains(mdflowHTML, "<table>") || !strings.Contains(goldmarkHTML, "<table>") {
		return false
	}
	lines := strings.Split(src, "\n")
	n := 0
	for i := 1; i < len(lines); i++ {
		if strings.Trim(lines[i-1], " \t") != "|" || !isGoldmarkTableDelimLine(lines[i]) {
			continue
		}
		lines[i] += "x"
		n++
	}
	if n == 0 {
		return false
	}
	fixed := strings.Join(lines, "\n")
	rewritten := normalizedOracleHTML(mdflowParser.HTML(fixed))
	if !htmlGainedX(normalizedOracleHTML(mdflowHTML), rewritten, n) {
		return false
	}
	out, panicked, err := renderGoldmarkOracle(oracle, fixed)
	if panicked != nil || err != nil {
		return false
	}
	return normalizedOracleHTML(out) == rewritten
}

// goldmarkWideHeaderQuirk reports that goldmark still builds a table when the
// header has more cells than the delimiter (`0||\n|-`). cmark-gfm and mdflow
// leave the widths unmatched and keep a paragraph. A trailing letter stops
// goldmark's delimiter, and mdflow's HTML gains exactly that letter.
func goldmarkWideHeaderQuirk(src, mdflowHTML, goldmarkHTML string, mdflowParser *mdflow.Parser, oracle goldmark.Markdown) bool {
	if strings.Contains(mdflowHTML, "<table>") || !strings.Contains(goldmarkHTML, "<table>") {
		return false
	}
	lines := strings.Split(src, "\n")
	n := 0
	for i := 1; i < len(lines); i++ {
		if lineIsBlank(lines[i-1]) || isListItemLine(lines[i-1]) {
			continue
		}
		if _, ok := blockquoteLineRemainder(lines[i-1]); ok {
			continue
		}
		if !isGoldmarkTableDelimLine(lines[i]) || pipeCells(lines[i-1]) <= pipeCells(lines[i]) {
			continue
		}
		lines[i] += "x"
		n++
	}
	if n == 0 {
		return false
	}
	fixed := strings.Join(lines, "\n")
	rewritten := normalizedOracleHTML(mdflowParser.HTML(fixed))
	if !htmlGainedX(normalizedOracleHTML(mdflowHTML), rewritten, n) {
		return false
	}
	out, panicked, err := renderGoldmarkOracle(oracle, fixed)
	if panicked != nil || err != nil {
		return false
	}
	return normalizedOracleHTML(out) == rewritten
}

func goldmarkPaddedHeaderQuirk(src, mdflowHTML, goldmarkHTML string, mdflowParser *mdflow.Parser, oracle goldmark.Markdown) bool {
	if strings.Contains(mdflowHTML, "<table>") || !strings.Contains(goldmarkHTML, "<table>") {
		return false
	}
	if rewritten, ok := padShortTableHeaders(src); ok {
		mdFixed := mdflowParser.HTML(rewritten)
		if strings.Contains(mdFixed, "<table>") {
			out, panicked, err := renderGoldmarkOracle(oracle, rewritten)
			if panicked == nil && err == nil && normalizedOracleHTML(mdFixed) == normalizedOracleHTML(out) {
				return true
			}
		}
	}
	// Padding can still disagree on alignment (`0\n-:|-:\n0`: goldmark leaves
	// the empty body cell unaligned). cmark-gfm keeps the original paragraph.
	// Breaking the delimiter does too, and mdflow's HTML gains only the letter.
	broken, n := breakShortHeaderDelimiters(src)
	if n == 0 {
		return false
	}
	rewrittenHTML := normalizedOracleHTML(mdflowParser.HTML(broken))
	if !htmlGainedX(normalizedOracleHTML(mdflowHTML), rewrittenHTML, n) {
		return false
	}
	out, panicked, err := renderGoldmarkOracle(oracle, broken)
	if panicked != nil || err != nil {
		return false
	}
	return normalizedOracleHTML(out) == rewrittenHTML
}

func breakShortHeaderDelimiters(src string) (string, int) {
	lines := strings.Split(src, "\n")
	n := 0
	for i := 1; i < len(lines); i++ {
		if lineIsBlank(lines[i-1]) || isListItemLine(lines[i-1]) {
			continue
		}
		if _, ok := blockquoteLineRemainder(lines[i-1]); ok {
			continue
		}
		if !isGoldmarkTableDelimLine(lines[i]) || pipeCells(lines[i]) <= pipeCells(lines[i-1]) {
			continue
		}
		lines[i] += "x"
		n++
	}
	if n == 0 {
		return src, 0
	}
	return strings.Join(lines, "\n"), n
}

// padShortTableHeaders appends cells to a line that precedes a wider
// delimiter row. The cell text is a letter so TrimSpace does not drop the
// pipe as an optional closer (`0|` trims back to one cell; `0|x` does not).
func padShortTableHeaders(src string) (string, bool) {
	lines := strings.Split(src, "\n")
	changed := false
	for i := 1; i < len(lines); i++ {
		if lineIsBlank(lines[i-1]) || isListItemLine(lines[i-1]) {
			continue
		}
		if _, ok := blockquoteLineRemainder(lines[i-1]); ok {
			continue
		}
		if !isGoldmarkTableDelimLine(lines[i]) {
			continue
		}
		headerCells := pipeCells(lines[i-1])
		delimCells := pipeCells(lines[i])
		if delimCells <= headerCells {
			continue
		}
		need := delimCells - headerCells
		header := strings.TrimSpace(lines[i-1])
		// A trailing pipe is an optional closer, so pipeCells does not count
		// the empty cell (`0|` is one cell). The pipe is still in the source,
		// so the first added cell is text, not another pipe (`0|x`).
		pad := strings.Repeat("|x", need)
		if strings.HasSuffix(header, "|") && !strings.HasSuffix(header, "\\|") {
			pad = "x" + strings.Repeat("|x", need-1)
		}
		// A trailing odd backslash would escape the pipe (`\` + `|x`).
		if endsWithOddBackslash(lines[i-1]) {
			pad = "x" + pad
		}
		lines[i-1] += pad
		changed = true
	}
	if !changed {
		return src, false
	}
	return strings.Join(lines, "\n"), true
}

func endsWithOddBackslash(s string) bool {
	n := 0
	for i := len(s) - 1; i >= 0 && s[i] == '\\'; i-- {
		n++
	}
	return n%2 == 1
}

func pipeCells(row string) int {
	row = strings.TrimSpace(row)
	row = strings.TrimPrefix(row, "|")
	if strings.HasSuffix(row, "|") && !strings.HasSuffix(row, "\\|") {
		row = row[:len(row)-1]
	}
	n := 1
	for i := 0; i < len(row); i++ {
		if row[i] == '\\' {
			i++
			continue
		}
		if row[i] == '|' {
			n++
		}
	}
	return n
}

// goldmarkFormFeedDelimQuirk reports that goldmark's table delimiter scanner
// does not treat U+000C as whitespace. CommonMark whitespace includes form
// feed, and cmark-gfm's table_marker accepts it, so `0\n-\f` is a one-cell
// table. A plain space would also make that line a setext underline, which
// mdflow prefers over a table, so a form feed that is only keeping the line
// off the setext path is rewritten to a pipe. Both parsers then emit the
// same table mdflow already emitted. Any other form feed becomes a space.
// A rewrite that changes mdflow's HTML is not this bug.
func goldmarkFormFeedDelimQuirk(src, mdflowHTML string, mdflowParser *mdflow.Parser, oracle goldmark.Markdown) bool {
	if (!strings.Contains(src, "\f") && !strings.Contains(src, "\v")) || !strings.Contains(mdflowHTML, "<table>") {
		return false
	}
	lines := strings.Split(src, "\n")
	seenContent := false
	armed := false
	for i, line := range lines {
		// A line of only spaces is blank. ` \n\f-\n\f-` is a header of `\f-`
		// and a delimiter, not content followed by two delimiter lines.
		if strings.Trim(line, " \t") == "" {
			seenContent = false
			armed = false
			continue
		}
		// The header can itself look like a delimiter (`-\f\n\f-`). Only the
		// first form-feed delimiter line after some content is padding; a
		// later one is cell text, which cmark-gfm keeps.
		if formFeedDelimLine(line) && seenContent && !armed {
			armed = true
			spaced := spaceDelimPadding(line)
			if setextUnderline(spaced) || leadingSpaceWidth(spaced) > 3 {
				// Spaces in place of the form feed or vertical tab are a
				// setext underline, or they push the indent to four
				// (` \f  -`). A leading pipe keeps one delimiter cell.
				// Those bytes are padding, so dropping them does not add a
				// column.
				lines[i] = "|" + stripDelimPadding(line)
				continue
			}
			lines[i] = spaced
			continue
		}
		if !armed {
			seenContent = true
		}
	}
	fixed := strings.Join(lines, "\n")
	want := normalizedOracleHTML(mdflowHTML)
	// The same document can end in a one-byte fence info (`~~~\f` is not
	// this; `~~~0` at EOF is). goldmark drops that info. A space before it
	// does not change the table.
	if withSpace, ok := spaceBeforeEOFFenceInfo(fixed); ok && normalizedOracleHTML(mdflowParser.HTML(withSpace)) == want {
		fixed = withSpace
	}
	if normalizedOracleHTML(mdflowParser.HTML(fixed)) != want {
		return false
	}
	out, panicked, err := renderGoldmarkOracle(oracle, fixed)
	if panicked != nil || err != nil {
		return false
	}
	if normalizedOracleHTML(out) == want {
		return true
	}
	// The form feed was delimiter whitespace. A following setext-shaped body
	// row still falls out of goldmark's table; accept that only when breaking
	// those rows makes both parsers agree.
	if goldmarkSetextTableBodyQuirk(fixed, mdflowParser.HTML(fixed), out, mdflowParser, oracle) {
		return true
	}
	// `---` after the table is a thematic break. goldmark instead uses it as
	// the setext underline of a paragraph the table split off (`00\n0\n-\f\n---`).
	// Three asterisks are still a thematic break and are not a setext underline.
	if agreeHyphenThematic(fixed, want, mdflowParser, oracle) {
		return true
	}
	// A four-space delimiter can sit in the same document (`    -`).
	// Appending a letter is the rewrite goldmarkIndentedDelimQuirk uses.
	if indented, ok := breakIndentedDelimiters(fixed); ok && goldmarkMatches(indented, mdflowParser, oracle) {
		return true
	}
	// The same document can also trip goldmark's empty-item blank line
	// (`  0\n-\v\n  0\n- *\n\n  00000`). Dropping that blank must not change
	// the table mdflow already emitted.
	return mdflowAgreesAfterEmptyItem(fixed, mdflowParser, oracle)
}

// goldmarkHyphenThematicQuirk reports that goldmark uses `---` as a setext
// underline of a paragraph a table split off (`0\n0\n:-\n---`). cmark-gfm and
// mdflow emit a thematic break. The same number of asterisks is still a
// thematic break and is not a setext underline, and mdflow's HTML is unchanged.
func goldmarkHyphenThematicQuirk(src, mdflowHTML, goldmarkHTML string, mdflowParser *mdflow.Parser, oracle goldmark.Markdown) bool {
	if !strings.Contains(mdflowHTML, "<hr") {
		return false
	}
	if !strings.Contains(goldmarkHTML, "<h1") && !strings.Contains(goldmarkHTML, "<h2") {
		return false
	}
	return agreeHyphenThematic(src, normalizedOracleHTML(mdflowHTML), mdflowParser, oracle)
}

func agreeHyphenThematic(src, want string, mdflowParser *mdflow.Parser, oracle goldmark.Markdown) bool {
	lines := strings.Split(src, "\n")
	changed := false
	for i, line := range lines {
		if hyphenThematicLine(line) {
			lines[i] = strings.Repeat("*", strings.Count(line, "-"))
			changed = true
		}
	}
	if !changed {
		return false
	}
	fixed := strings.Join(lines, "\n")
	if normalizedOracleHTML(mdflowParser.HTML(fixed)) != want {
		return false
	}
	out, panicked, err := renderGoldmarkOracle(oracle, fixed)
	if panicked != nil || err != nil {
		return false
	}
	return normalizedOracleHTML(out) == want
}

// hyphenThematicLine is a thematic break made of at least three hyphens,
// with only trailing spaces or tabs (`--- `). It is also a setext underline,
// which is the shape goldmark prefers.
func hyphenThematicLine(line string) bool {
	n := 0
	i := 0
	for i < len(line) && line[i] == '-' {
		n++
		i++
	}
	if n < 3 {
		return false
	}
	for i < len(line) {
		if line[i] != ' ' && line[i] != '\t' {
			return false
		}
		i++
	}
	return true
}

func spaceDelimPadding(line string) string {
	return strings.NewReplacer("\f", " ", "\v", " ").Replace(line)
}

func stripDelimPadding(line string) string {
	return strings.NewReplacer("\f", "", "\v", "").Replace(line)
}

// mdflowAgreesAfterEmptyItem drops the blank line after an empty marker.
// Both parsers must then agree. The blank is what puts the following line in
// its own paragraph, so the HTML is not identical to the original; agreement
// is the same test goldmarkEmptyItemBlankLineQuirk uses.
func mdflowAgreesAfterEmptyItem(src string, mdflowParser *mdflow.Parser, oracle goldmark.Markdown) bool {
	fixed, ok := dropEmptyItemBlanks(src)
	if !ok {
		return false
	}
	if lazy, ok := breakLazyTableDelimiters(fixed); ok {
		fixed = lazy
	}
	out, panicked, err := renderGoldmarkOracle(oracle, fixed)
	if panicked != nil || err != nil {
		return false
	}
	return normalizedOracleHTML(mdflowParser.HTML(fixed)) == normalizedOracleHTML(out)
}

// formFeedDelimLine reports a delimiter row whose only non-marker bytes are
// spaces, tabs, vertical tabs, or form feeds.
func formFeedDelimLine(line string) bool {
	if (!strings.Contains(line, "\f") && !strings.Contains(line, "\v")) || !strings.Contains(line, "-") {
		return false
	}
	for i := 0; i < len(line); i++ {
		switch line[i] {
		case ' ', '\t', '\v', '\f', '-', '|', ':':
		default:
			return false
		}
	}
	return true
}

// leadingSpaceWidth is the space/tab indent, stopping at the first other byte.
func leadingSpaceWidth(line string) int {
	col := 0
	for i := 0; i < len(line); i++ {
		switch line[i] {
		case ' ':
			col++
		case '\t':
			col += 4 - col%4
		default:
			return col
		}
	}
	return col
}

// setextUnderline reports a CommonMark setext underline: at most three leading
// spaces, then one or more `-` or `=`, then only spaces and tabs.
func setextUnderline(line string) bool {
	i := 0
	for i < len(line) && line[i] == ' ' {
		i++
	}
	if i > 3 || i >= len(line) {
		return false
	}
	ch := line[i]
	if ch != '-' && ch != '=' {
		return false
	}
	n := 0
	for i < len(line) && line[i] == ch {
		n++
		i++
	}
	for i < len(line) {
		if line[i] != ' ' && line[i] != '\t' {
			return false
		}
		i++
	}
	return n >= 1
}

// goldmarkDelimiterBeforeSetextQuirk reports that goldmark's table transformer
// consumes a paragraph before setext can. `0\n-|-\n= ` is a heading in
// CommonMark and cmark-gfm. goldmark emits the table and leaves `=` behind.
// Appending a letter to the delimiter keeps the heading, and the rewritten
// HTML differs from mdflow's original by exactly those letters.
func goldmarkDelimiterBeforeSetextQuirk(src, mdflowHTML, goldmarkHTML string, mdflowParser *mdflow.Parser, oracle goldmark.Markdown) bool {
	if !strings.Contains(goldmarkHTML, "<table>") || strings.Contains(mdflowHTML, "<table>") {
		return false
	}
	if !strings.Contains(mdflowHTML, "<h1") && !strings.Contains(mdflowHTML, "<h2") {
		return false
	}
	lines := strings.Split(src, "\n")
	n := 0
	for i := 1; i < len(lines); i++ {
		if !setextUnderline(lines[i]) {
			continue
		}
		// The delimiter may sit in the middle of the paragraph
		// (`0\n-|-\n0\n= `), not only on the line above the underline.
		for j := i - 1; j >= 0 && lines[j] != ""; j-- {
			if setextUnderline(lines[j]) || !isGoldmarkTableDelimLine(lines[j]) {
				continue
			}
			// A trailing space is dropped when the line is paragraph text
			// (`---------|------- `). Keep the added letter attached.
			lines[j] = strings.TrimRight(lines[j], " \t") + "x"
			n++
		}
	}
	if n == 0 {
		return false
	}
	fixed := strings.Join(lines, "\n")
	rewritten := normalizedOracleHTML(mdflowParser.HTML(fixed))
	if !htmlGainedX(normalizedOracleHTML(mdflowHTML), rewritten, n) {
		return false
	}
	out, panicked, err := renderGoldmarkOracle(oracle, fixed)
	if panicked != nil || err != nil {
		return false
	}
	return normalizedOracleHTML(out) == rewritten
}

// htmlGainedX reports that next is prev with exactly n extra 'x' bytes.
func htmlGainedX(prev, next string, n int) bool {
	if n < 1 || len(next) != len(prev)+n {
		return false
	}
	j := 0
	extra := 0
	for i := 0; i < len(next); i++ {
		if j < len(prev) && next[i] == prev[j] {
			j++
			continue
		}
		if next[i] != 'x' {
			return false
		}
		extra++
	}
	return j == len(prev) && extra == n
}

// goldmarkSetextTableBodyQuirk reports that goldmark closes a table when the
// next body row is a setext underline. cmark-gfm and mdflow keep the row as a
// cell (`| a |\n| --- |\n=`). Appending a letter makes the row ordinary text,
// and both parsers then put it in the table. The original mdflow HTML must
// already contain each of those cells, and goldmark must have left at least
// one of them outside the table as a paragraph or heading.
func goldmarkSetextTableBodyQuirk(src, mdflowHTML, goldmarkHTML string, mdflowParser *mdflow.Parser, oracle goldmark.Markdown) bool {
	if !strings.Contains(mdflowHTML, "<td") {
		return false
	}
	rewritten, cells, ok := breakSetextTableBodies(src)
	if !ok {
		return false
	}
	mdNorm := normalizedOracleHTML(mdflowHTML)
	gmNorm := normalizedOracleHTML(goldmarkHTML)
	// The row is outside the table when its text is a paragraph or heading,
	// or when it was consumed as the setext underline and does not appear at
	// all (`00\n0\n:-\n --` leaves `<h2>00</h2>`).
	outside := 0
	for _, cell := range cells {
		needle := ">" + cell + "<"
		if !strings.Contains(mdNorm, needle) {
			return false
		}
		// The header can repeat the body text (`--\n-\f\n--`). goldmark then
		// still has one copy in `<th>`, so a missing `<td>` shows up as a
		// lower count, or as a paragraph/heading.
		if strings.Count(gmNorm, needle) < strings.Count(mdNorm, needle) ||
			strings.Contains(gmNorm, "<p>"+cell+"</p>") ||
			strings.Contains(gmNorm, "<h1>"+cell+"</h1>") ||
			strings.Contains(gmNorm, "<h2>"+cell+"</h2>") {
			outside++
		}
	}
	if outside == 0 {
		return false
	}
	out, panicked, err := renderGoldmarkOracle(oracle, rewritten)
	if panicked != nil || err != nil {
		return false
	}
	return normalizedOracleHTML(mdflowParser.HTML(rewritten)) == normalizedOracleHTML(out)
}

func breakSetextTableBodies(src string) (string, []string, bool) {
	lines := strings.Split(src, "\n")
	inTable := false
	var cells []string
	changed := false
	for i, line := range lines {
		if lineIsBlank(line) {
			inTable = false
			continue
		}
		// A setext-shaped body row is also a delimiter (` --`). Once a table
		// is open it is a body row goldmark drops, not a new delimiter.
		if inTable && setextUnderline(line) {
			cells = append(cells, strings.TrimSpace(line))
			lines[i] = line + "x"
			changed = true
			continue
		}
		if isGoldmarkTableDelimLine(line) {
			inTable = true
		}
	}
	if !changed {
		return src, nil, false
	}
	return strings.Join(lines, "\n"), cells, true
}

// goldmarkExcludedType7Close is a complete closing tag whose name goldmark
// refuses to treat as HTML block type 7. CommonMark still emits the raw block.
// A blockquote marker may precede the tag (`></pre>`).
var goldmarkExcludedType7Close = regexp.MustCompile(`(?m)^([ ]{0,3}(?:>[ ]?)*)(?:</(?:pre|script|style)>)`)

// goldmarkExcludedType7Quirk reports that bug. Rewriting the name to div,
// which both sides accept as a block, makes the outputs agree.
func goldmarkExcludedType7Quirk(src, mdflowHTML, goldmarkHTML string, mdflowParser *mdflow.Parser, oracle goldmark.Markdown) bool {
	if !goldmarkExcludedType7Close.MatchString(src) || !strings.Contains(goldmarkHTML, "<p>") {
		return false
	}
	fixed := goldmarkExcludedType7Close.ReplaceAllString(src, "${1}</div>")
	if fixed == src {
		return false
	}
	out, panicked, err := renderGoldmarkOracle(oracle, fixed)
	if panicked != nil || err != nil {
		return false
	}
	mdFixed := normalizedOracleHTML(mdflowParser.HTML(fixed))
	if mdFixed != normalizedOracleHTML(out) {
		return false
	}
	// The closing tag itself is raw HTML in mdflow. A paragraph before it
	// (`0000\n\n</pre>`) does not change that.
	return strings.Contains(mdflowHTML, "</pre>") || strings.Contains(mdflowHTML, "</script>") || strings.Contains(mdflowHTML, "</style>")
}

// goldmarkNonWhitespaceControlQuirk reports a goldmark whitespace bug.
// CommonMark whitespace is Unicode Zs plus U+0009, U+000A, U+000C and U+000D.
// goldmark's unicode.IsSpace also treats U+000B (vertical tab) and U+0085
// (NEL) as whitespace, so `*\v*` is not emphasis there. cmark-gfm and mdflow
// emphasise it. Replacing those two controls with a letter makes both parsers
// agree; any other difference remains.
func goldmarkNonWhitespaceControlQuirk(src string, mdflowParser *mdflow.Parser, oracle goldmark.Markdown) bool {
	if !strings.ContainsAny(src, "\v\u0085") {
		return false
	}
	fixed := strings.NewReplacer("\v", "x", "\u0085", "x").Replace(src)
	if goldmarkMatches(fixed, mdflowParser, oracle) {
		return true
	}
	// The same input can also end in a one-byte fence info (`~\v~\n```0`).
	// Spacing that info does not change mdflow, and goldmark then keeps it.
	spaced := fixed
	if withSpace, ok := spaceBeforeEOFFenceInfo(fixed); ok {
		spaced = withSpace
	}
	if withSpaces, ok := spaceFenceInfoTabs(spaced); ok {
		spaced = withSpaces
	}
	if spaced == fixed {
		return false
	}
	if normalizedOracleHTML(mdflowParser.HTML(spaced)) != normalizedOracleHTML(mdflowParser.HTML(fixed)) {
		return false
	}
	return goldmarkMatches(spaced, mdflowParser, oracle)
}

// goldmarkEmptyItemNestingQuirk reports a goldmark list bug. An empty item
// (`*\n  + 00`) should contain the indented list that follows; cmark-gfm nests
// it, and so does mdflow. goldmark closes the empty item and starts a sibling
// list. Giving the empty item content makes both parsers agree.
func goldmarkEmptyItemNestingQuirk(src string, mdflowParser *mdflow.Parser, oracle goldmark.Markdown) bool {
	fixed, ok := fillEmptyListMarkerLines(src)
	if !ok {
		return false
	}
	if goldmarkMatches(fixed, mdflowParser, oracle) {
		return true
	}
	// Filling the markers lets a following column-0 block become lazy
	// continuation (`* *\n    +\n00000\n-- `). A blank line keeps that block
	// outside the list, which is where the empty items left it.
	if separated, ok := blankBeforeColumn0(fixed); ok && goldmarkMatches(separated, mdflowParser, oracle) {
		return true
	}
	// The nested item can also use a tab for its code indent (`* \n  + \n  * \t000`).
	// goldmark measures that tab from the sliced marker, not the absolute column.
	if !strings.Contains(src, "\t") {
		return false
	}
	expanded := expandCommonMarkTabs(fixed)
	if goldmarkMatches(expanded, mdflowParser, oracle) {
		return true
	}
	separated, ok := blankBeforeColumn0(expanded)
	return ok && goldmarkMatches(separated, mdflowParser, oracle)
}

func goldmarkMatches(src string, mdflowParser *mdflow.Parser, oracle goldmark.Markdown) bool {
	out, panicked, err := renderGoldmarkOracle(oracle, src)
	if panicked != nil || err != nil {
		return false
	}
	return normalizedOracleHTML(mdflowParser.HTML(src)) == normalizedOracleHTML(out)
}

// fillEmptyListMarkerLines turns a line that is only an empty list marker
// into a one-word item. Nested markers on the same line are left alone.
// onlyListMarkers is a line of two or more markers and nothing else. The
// last one is an empty item (`* *`), which goldmark will not nest under.
// A run of hyphens has no space between markers, so it stays a thematic break.
var onlyListMarkers = regexp.MustCompile(`^[ \t]*(?:[*+-]|[0-9]{1,9}[.)])[ \t]+(?:(?:[*+-]|[0-9]{1,9}[.)])[ \t]*)+$`)

func fillEmptyListMarkerLines(src string) (string, bool) {
	lines := strings.Split(src, "\n")
	changed := false
	listOpen := false
	for i, line := range lines {
		// A nested marker may be indented past three spaces (`    +`).
		// A four-space line that does not follow a list is a code block.
		if isEmptyListMarkerLine(line) || onlyListMarkers.MatchString(line) || (listOpen && deepEmptyMarker(line)) {
			lines[i] = strings.TrimRight(line, " \t") + " x"
			changed = true
			listOpen = true
			continue
		}
		if item, _ := classifyListMarkerLine(line); item {
			listOpen = true
			continue
		}
		if strings.Trim(line, " \t") == "" {
			continue
		}
		if line[0] != ' ' && line[0] != '\t' {
			listOpen = false
		}
	}
	if !changed {
		return src, false
	}
	return strings.Join(lines, "\n"), true
}

func deepEmptyMarker(line string) bool {
	i := 0
	for i < len(line) && (line[i] == ' ' || line[i] == '\t') {
		i++
	}
	if i == 0 || i >= len(line) {
		return false
	}
	switch line[i] {
	case '-', '*', '+':
		i++
	default:
		start := i
		for i < len(line) && line[i] >= '0' && line[i] <= '9' && i-start < 9 {
			i++
		}
		if i == start || i >= len(line) || (line[i] != '.' && line[i] != ')') {
			return false
		}
		i++
	}
	for i < len(line) {
		if line[i] != ' ' && line[i] != '\t' {
			return false
		}
		i++
	}
	return true
}

// blankBeforeColumn0 inserts a blank line before column-0 text that follows
// an indented line, so the text is not a lazy continuation of the item above.
func blankBeforeColumn0(src string) (string, bool) {
	lines := strings.Split(src, "\n")
	var out []string
	changed := false
	for i, line := range lines {
		if i > 0 && line != "" && line[0] != ' ' && line[0] != '\t' {
			prev := lines[i-1]
			if prev != "" && (prev[0] == ' ' || prev[0] == '\t') {
				out = append(out, "")
				changed = true
			}
		}
		out = append(out, line)
	}
	if !changed {
		return src, false
	}
	return strings.Join(out, "\n"), true
}

// emptyItemThenBlank is an empty list marker (or a line whose final marker is
// empty) followed by a blank line and an indented line. cmark-gfm keeps that
// indented line in the parent item. goldmark closes the ancestor lists.
// Indent may exceed three spaces: a nested marker such as `    * *` is still
// an empty item. The following indented line stays in the parent item.
// One or more blank lines. goldmark closes the list after two (`* *\n\n\n  00`).
var emptyItemThenBlank = regexp.MustCompile(`(?m)^((?:[ \t]*(?:[*+-]|[0-9]{1,9}[.)])[ \t]*)+)\n(?:[ \t]*\n)+([ \t])`)

// dropEmptyItemBlanks repeats the replacement. A blank after the line the
// first pass reveals (`* *\n\n  *\n\n  0`) is not a match until that line
// sits at the start of the next search.
func dropEmptyItemBlanks(src string) (string, bool) {
	cur := src
	for {
		next := emptyItemThenBlank.ReplaceAllString(cur, "${1}\n${2}")
		if next == cur {
			return cur, cur != src
		}
		cur = next
	}
}

// goldmarkEmptyItemBlankLineQuirk reports that goldmark bug. Dropping the
// blank line makes both parsers agree; a difference that survives is reported.
func goldmarkEmptyItemBlankLineQuirk(src string, mdflowParser *mdflow.Parser, oracle goldmark.Markdown) bool {
	fixed, ok := dropEmptyItemBlanks(src)
	if !ok {
		return false
	}
	// The indented line can continue with a lazy delimiter (`  * *\n\n    0\n-- `).
	// goldmark tables that after the blank line is gone. Breaking the delimiter
	// is the same rewrite goldmarkLazyTableQuirk uses.
	if lazy, ok := breakLazyTableDelimiters(fixed); ok {
		fixed = lazy
	}
	out, panicked, err := renderGoldmarkOracle(oracle, fixed)
	if panicked != nil || err != nil {
		return false
	}
	return normalizedOracleHTML(mdflowParser.HTML(fixed)) == normalizedOracleHTML(out)
}

// goldmarkSpacedCloseTagStart matches a closing tag with whitespace between
// "</" and the tag name. CommonMark's tag name starts immediately after "</".
// A blockquote marker may sit in front of the tag (`></ A0>`). The tag name
// still has to be the first content on the line.
var goldmarkSpacedCloseTagStart = regexp.MustCompile(`(?m)^[ ]{0,3}(?:>[ ]?)*</[ ]+[A-Za-z]`)

var goldmarkSpacedCloseTagSpace = regexp.MustCompile(`(?m)^([ ]{0,3}(?:>[ ]?)*)</[ ]+`)

// goldmarkSpacedCloseTagQuirk reports a goldmark HTML-block bug. Its type 6
// and type 7 expressions allow spaces in `(?:/[ ]*)`, so `</ A0>` is raw HTML.
// CommonMark escapes it. Deleting those spaces leaves a real closing tag, and
// both parsers then agree. The original mdflow output stays escaped.
func goldmarkSpacedCloseTagQuirk(src, mdflowHTML, _ string, mdflowParser *mdflow.Parser, oracle goldmark.Markdown) bool {
	if !goldmarkSpacedCloseTagStart.MatchString(src) || !strings.Contains(mdflowHTML, "&lt;") {
		return false
	}
	fixed := goldmarkSpacedCloseTagSpace.ReplaceAllString(src, "${1}</")
	if fixed == src {
		return false
	}
	out, panicked, err := renderGoldmarkOracle(oracle, fixed)
	if panicked != nil || err != nil {
		return false
	}
	return normalizedOracleHTML(mdflowParser.HTML(fixed)) == normalizedOracleHTML(out)
}

// goldmarkLazyTableQuirk reports goldmark turning a lazy continuation into a
// table. mdflow keeps CommonMark lazy continuation, so a delimiter-shaped
// line inside a blockquote stays paragraph text (see
// TestGFMKeepsCommonMarkLazyContinuation). goldmark's table transformer runs
// on that paragraph and emits a table. Appending a letter to those lines
// makes them not delimiters; both parsers then agree. A table both sides
// already share is left alone.
func goldmarkLazyTableQuirk(src, mdflowHTML, goldmarkHTML string, mdflowParser *mdflow.Parser, oracle goldmark.Markdown) bool {
	if !strings.Contains(goldmarkHTML, "<table>") || strings.Contains(mdflowHTML, "<table>") {
		return false
	}
	rewritten, ok := breakLazyTableDelimiters(src)
	// The same document can also drop a one-byte fence info at EOF (`* 0\n--\n```0`).
	if spaced, ok2 := spaceBeforeEOFFenceInfo(rewritten); ok2 {
		rewritten = spaced
		ok = true
	}
	if spaced, ok2 := spaceFenceInfoTabs(rewritten); ok2 {
		rewritten = spaced
		ok = true
	}
	if !ok {
		return false
	}
	out, panicked, err := renderGoldmarkOracle(oracle, rewritten)
	if panicked != nil || err != nil {
		return false
	}
	return normalizedOracleHTML(mdflowParser.HTML(rewritten)) == normalizedOracleHTML(out)
}

// breakLazyTableDelimiters appends a letter to a delimiter-shaped line that
// lazily continues a blockquote paragraph. That is the line goldmark promotes
// to a table and mdflow keeps as text.
func breakLazyTableDelimiters(src string) (string, bool) {
	lines := strings.Split(src, "\n")
	// inContainer stays set from a blockquote or list item until a blank line.
	// A delimiter that does not reach the list item's content column is lazy
	// text for cmark-gfm and mdflow (`* 0\n --`, and a column-0 line after a
	// quote). goldmark's table transformer turns that paragraph into a table,
	// including when the header is an indented line (`*\n  0\n--\n0`) and when
	// the delimiter is only hyphens (goldmark's line buffer includes the
	// newline, so allSep is false). A delimiter indented to the content column
	// is a real nested block and is not rewritten.
	inContainer := false
	listCol := 0
	// A blank line does not end a list. It does mean the next column-0 line is
	// not lazy text (`* 0\n\n--` is a paragraph after the list). An indented
	// line after the blank resumes the item, so a later column-0 delimiter is
	// lazy again (`* 0\n\n  0\n--`).
	afterBlank := false
	changed := false
	for i, line := range lines {
		if lineIsBlank(line) {
			afterBlank = true
			continue
		}
		if _, ok := blockquoteLineRemainder(line); ok {
			inContainer = true
			listCol = 0
			afterBlank = false
			continue
		}
		if isListItemLine(line) {
			inContainer = true
			listCol = listContentColumn(line)
			afterBlank = false
			continue
		}
		delim := isGoldmarkTableDelimLine(line) || onlyHyphenLine(line)
		indent := leadingSpaces(line)
		if inContainer && indent > 0 && !delim {
			afterBlank = false
		}
		if !inContainer || !delim || afterBlank || strings.HasPrefix(line, "\t") {
			// A column-0 line that is not a delimiter is still lazy list text
			// (`* 0\n0\n--`). Only a blank line, tracked above, ends that run.
			continue
		}
		// listCol == 0 means the open container is a blockquote: any delimiter
		// without a '>' is lazy text, even with a leading space (`>0\n --`).
		if indent == 0 || listCol == 0 || (listCol > 0 && indent < listCol) {
			lines[i] = line + "x"
			changed = true
		}
	}
	if !changed {
		return src, false
	}
	return strings.Join(lines, "\n"), true
}

// isGoldmarkTableDelimLine matches goldmark's isTableDelim: indentation of at
// most three spaces, only spaces, tabs, hyphens, pipes and colons, at least
// one hyphen, and not a line of nothing but hyphens.
func leadingSpaces(line string) int {
	n := 0
	for n < len(line) && line[n] == ' ' {
		n++
	}
	return n
}

// listContentColumn is the column where a list item's contents begin, after
// the marker and its optional following space or tab.
func listContentColumn(line string) int {
	i := 0
	for i < len(line) && line[i] == ' ' {
		i++
	}
	if i < len(line) && (line[i] == '*' || line[i] == '+' || line[i] == '-') {
		i++
	} else {
		start := i
		for i < len(line) && line[i] >= '0' && line[i] <= '9' {
			i++
		}
		if i == start || i >= len(line) || (line[i] != '.' && line[i] != ')') {
			return i
		}
		i++
	}
	// An empty marker (`*`) still has the one padding column the next block
	// must reach. `*\n  0\n --` keeps the hyphen line as item text.
	if i >= len(line) {
		return i + 1
	}
	if line[i] != ' ' && line[i] != '\t' {
		return i
	}
	// One padding space is part of the marker. Further spaces belong to the
	// first content character, and that character's column is the indent
	// later lines must reach (` *  0` starts at column 4, not 3).
	j := i + 1
	for j < len(line) && line[j] == ' ' {
		j++
	}
	if j < len(line) && line[j] != '\t' {
		return j
	}
	return i + 1
}

func onlyHyphenLine(line string) bool {
	if line == "" {
		return false
	}
	for i := 0; i < len(line); i++ {
		if line[i] != '-' {
			return false
		}
	}
	return true
}

func isListItemLine(line string) bool {
	item, _ := classifyListMarkerLine(line)
	return item
}

func isGoldmarkTableDelimLine(line string) bool {
	col := 0
	for col < len(line) && line[col] == ' ' {
		col++
		if col > 3 {
			return false
		}
	}
	if col < len(line) && line[col] == '\t' {
		return false
	}
	sawDash := false
	onlyDash := line != ""
	for i := 0; i < len(line); i++ {
		switch line[i] {
		case '-':
			sawDash = true
		case ' ', '\t', '|', ':':
			onlyDash = false
		default:
			return false
		}
	}
	return sawDash && !onlyDash
}

// goldmarkEOFFenceInfoQuirk reports a goldmark fence-info bug. Open reads an
// info string only when the byte after the fence run is not the final byte of
// the line (`i < len(line)-1`). A one-byte info string at EOF, with no newline,
// is dropped, so ```0 renders without language-0. CommonMark still has that
// info string. Inserting the optional space before it does not change mdflow
// (the info is trimmed) and makes goldmark keep it. Any other difference
// remains.
func goldmarkEOFFenceInfoQuirk(src, mdflowHTML string, mdflowParser *mdflow.Parser, oracle goldmark.Markdown) bool {
	spaced := src
	if withSpace, ok := spaceBeforeEOFFenceInfo(src); ok {
		spaced = withSpace
	}
	// goldmark keeps a tab inside the language class (` ```0\t0` becomes
	// language-0<tab>0). The class is the first word, and a tab ends it.
	if withSpaces, ok := spaceFenceInfoTabs(spaced); ok {
		spaced = withSpaces
	}
	if spaced == src {
		return false
	}
	if normalizedOracleHTML(mdflowHTML) != normalizedOracleHTML(mdflowParser.HTML(spaced)) {
		return false
	}
	out, panicked, err := renderGoldmarkOracle(oracle, spaced)
	if panicked != nil || err != nil {
		return false
	}
	return normalizedOracleHTML(out) == normalizedOracleHTML(mdflowHTML)
}

// spaceFenceInfoTabs replaces tabs in a fence info string with spaces. The
// info's first word, which becomes the language class, is unchanged.
func spaceFenceInfoTabs(src string) (string, bool) {
	lines := strings.Split(src, "\n")
	changed := false
	for i, line := range lines {
		rest, ok := fenceInfoRest(line)
		if !ok || !strings.Contains(rest, "\t") {
			continue
		}
		lines[i] = line[:len(line)-len(rest)] + strings.ReplaceAll(rest, "\t", " ")
		changed = true
	}
	if !changed {
		return src, false
	}
	return strings.Join(lines, "\n"), true
}

func fenceInfoRest(line string) (string, bool) {
	i := 0
	for i < len(line) && line[i] == ' ' {
		i++
		if i > 3 {
			return "", false
		}
	}
	if i >= len(line) {
		return "", false
	}
	ch := line[i]
	if ch != '`' && ch != '~' {
		return "", false
	}
	n := i
	for n < len(line) && line[n] == ch {
		n++
	}
	if n-i < 3 || n == len(line) {
		return "", false
	}
	rest := line[n:]
	// A fence character in the remainder means this is not an info string
	// (` ```0`\t0` is a paragraph, not a fence whose info contains a tab).
	if strings.ContainsRune(rest, rune(ch)) {
		return "", false
	}
	return rest, true
}

// spaceBeforeEOFFenceInfo inserts a space between an opening fence and a
// one-byte info string that ends the input. That is the shape goldmark drops.
// The fence may follow a list marker (`* ```0`), not only sit at column 0.
func spaceBeforeEOFFenceInfo(src string) (string, bool) {
	if src == "" || strings.HasSuffix(src, "\n") {
		return src, false
	}
	lineStart := strings.LastIndexByte(src, '\n') + 1
	line := src[lineStart:]
	for i := 0; i < len(line); i++ {
		ch := line[i]
		if ch != '`' && ch != '~' {
			continue
		}
		n := i
		for n < len(line) && line[n] == ch {
			n++
		}
		// Exactly one info byte, glued to the fence, and not a backtick inside a
		// backtick fence (that would not be an info string).
		if n-i >= 3 && n == len(line)-1 && line[n] != ' ' && line[n] != '\t' && !(ch == '`' && line[n] == '`') {
			return src[:lineStart] + line[:n] + " " + line[n:], true
		}
		if n > i {
			i = n - 1
		}
	}
	return src, false
}

// goldmarkListTabStopQuirk reports a goldmark tab-stop bug in nested lists.
// After a parent marker is consumed, goldmark measures the next tab from the
// byte index of the sliced remainder, not from the absolute column. A tab that
// is wider than four columns of padding must become an indented code block
// (CommonMark list item rule 2). The difference is accepted only when mdflow's
// HTML for the tab source already matches the same source with tabs expanded
// to spaces, and goldmark agrees with that expanded source. A real mdflow tab
// bug fails that check and is still reported.
func goldmarkListTabStopQuirk(src, mdflowHTML string, mdflowParser *mdflow.Parser, oracle goldmark.Markdown) bool {
	if !strings.Contains(src, "\t") {
		return false
	}
	expanded := expandCommonMarkTabs(src)
	if expanded == src {
		return false
	}
	mdExpanded := normalizedOracleHTML(mdflowParser.HTML(expanded))
	out, panicked, err := renderGoldmarkOracle(oracle, expanded)
	if panicked != nil || err != nil {
		return false
	}
	if normalizedOracleHTML(out) != mdExpanded {
		return false
	}
	// A later tab can be literal code or text (`* * \t0\t0`). Block structure
	// must already match the space expansion; only tab-versus-space text may differ.
	return tabStopSkeleton(normalizedOracleHTML(mdflowHTML)) == tabStopSkeleton(mdExpanded)
}

// tabStopSkeleton keeps tags and non-space text. Tabs and spaces are the part
// a tab-stop rewrite is allowed to change.
func tabStopSkeleton(s string) string {
	var b strings.Builder
	inTag := false
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '<':
			inTag = true
			b.WriteByte('<')
		case '>':
			inTag = false
			b.WriteByte('>')
		case ' ', '\t':
			if inTag {
				b.WriteByte(s[i])
			}
		default:
			b.WriteByte(s[i])
		}
	}
	return b.String()
}

// expandCommonMarkTabs replaces tabs with spaces at four-column stops, one
// column per rune, resetting at each line ending. Block structure defined by
// those stops is unchanged; a tab that was literal content becomes spaces.
func expandCommonMarkTabs(src string) string {
	var b strings.Builder
	b.Grow(len(src))
	col := 0
	for _, r := range src {
		switch r {
		case '\n':
			b.WriteByte('\n')
			col = 0
		case '\t':
			n := 4 - col%4
			for range n {
				b.WriteByte(' ')
			}
			col += n
		default:
			b.WriteRune(r)
			col++
		}
	}
	return b.String()
}

// rewriteLazyEmptyListMarkers neuters an empty list marker that is a lazy
// continuation of a blockquote paragraph. Those markers are the ones goldmark
// pulls out of the quote. The replacement is not itself a list marker.
func rewriteLazyEmptyListMarkers(src string) (string, bool) {
	lines := strings.Split(src, "\n")
	paragraph := false
	quoteDepth := 0
	changed := false
	for i, line := range lines {
		if lineIsBlank(line) {
			paragraph = false
			continue
		}
		if rest, ok := blockquoteLineRemainder(line); ok {
			// `>>00\n>*` drops a quote marker. The remainder `*` would be
			// paragraph text if the marker were still there, because an empty
			// item cannot interrupt. goldmark closes the inner quote instead.
			// A non-empty marker (`>* item`) really does interrupt.
			depth := blockquoteMarkerCount(line)
			if paragraph && depth < quoteDepth && isEmptyListMarkerLine(rest) {
				lines[i] = strings.TrimRight(line, " \t") + "x"
				changed = true
				rest += "x"
			}
			quoteDepth = depth
			paragraph = !lineIsBlank(rest)
			continue
		}
		if !paragraph {
			continue
		}
		if isEmptyListMarkerLine(line) {
			// No space before the letter: "*x" and "2.x" are not list markers.
			lines[i] = strings.TrimRight(line, " \t") + "x"
			changed = true
			continue
		}
		if closesBlockquoteParagraph(line) {
			paragraph = false
		}
	}
	if !changed {
		return src, false
	}
	return strings.Join(lines, "\n"), true
}

func lineIsBlank(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] != ' ' && s[i] != '\t' && s[i] != '\r' {
			return false
		}
	}
	return true
}

// blockquoteLineRemainder reports the text after a leading blockquote marker.
// Nested markers are peeled once each, and one following space or tab is the
// optional marker padding, matching CommonMark's blockquote prefix.
func blockquoteMarkerCount(line string) int {
	i := 0
	for i < len(line) && line[i] == ' ' {
		i++
		if i > 3 {
			return 0
		}
	}
	n := 0
	for i < len(line) && line[i] == '>' {
		n++
		i++
		if i < len(line) && (line[i] == ' ' || line[i] == '\t') {
			i++
		}
	}
	return n
}

func blockquoteLineRemainder(line string) (string, bool) {
	i := 0
	for i < len(line) && line[i] == ' ' {
		i++
		if i > 3 {
			return "", false
		}
	}
	if i >= len(line) || line[i] != '>' {
		return "", false
	}
	for i < len(line) && line[i] == '>' {
		i++
		if i < len(line) && (line[i] == ' ' || line[i] == '\t') {
			i++
		}
	}
	return line[i:], true
}

func isEmptyListMarkerLine(line string) bool {
	_, empty := classifyListMarkerLine(line)
	return empty
}

func classifyListMarkerLine(line string) (item, empty bool) {
	i := 0
	for i < len(line) && line[i] == ' ' {
		i++
		if i > 3 {
			return false, false
		}
	}
	if i >= len(line) {
		return false, false
	}
	switch line[i] {
	case '-', '*', '+':
		i++
	default:
		start := i
		for i < len(line) && line[i] >= '0' && line[i] <= '9' && i-start < 9 {
			i++
		}
		if i == start || i >= len(line) || (line[i] != '.' && line[i] != ')') {
			return false, false
		}
		i++
	}
	j := i
	for j < len(line) && (line[j] == ' ' || line[j] == '\t') {
		j++
	}
	if j == i && j != len(line) {
		return false, false
	}
	return true, j == len(line)
}

func closesBlockquoteParagraph(line string) bool {
	i := 0
	for i < len(line) && line[i] == ' ' {
		i++
		if i > 3 {
			return false
		}
	}
	rest := line[i:]
	if rest == "" {
		return false
	}
	if rest[0] == '#' {
		n := 0
		for n < len(rest) && rest[n] == '#' {
			n++
		}
		if n >= 1 && n <= 6 && (n == len(rest) || rest[n] == ' ' || rest[n] == '\t') {
			return true
		}
	}
	if strings.HasPrefix(rest, "```") || strings.HasPrefix(rest, "~~~") {
		return true
	}
	if isThematicOrSetext(rest) {
		return true
	}
	item, empty := classifyListMarkerLine(line)
	return item && !empty
}

func isThematicOrSetext(rest string) bool {
	if rest == "" {
		return false
	}
	ch := rest[0]
	if ch != '=' && ch != '-' && ch != '*' && ch != '_' {
		return false
	}
	n := 0
	for i := 0; i < len(rest); i++ {
		c := rest[i]
		if c == ' ' || c == '\t' {
			continue
		}
		if c != ch {
			return false
		}
		n++
	}
	if ch == '=' {
		return n >= 1
	}
	return n >= 3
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
	mdHTML := mdflowParser.HTML(src)
	if knownGoldmarkOracleQuirk(src, mdHTML, out, mdflowParser, oracle) {
		return
	}
	checkGoldmarkDiff(t, src, mdHTML, out, approved, seen)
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
	mdHTML := mdflowParser.HTML(src)
	if knownGoldmarkOracleQuirk(src, mdHTML, out, mdflowParser, oracle) {
		return
	}
	checkGoldmarkDiff(t, src, mdHTML, out, approved, nil)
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

// ClusterFuzzLite crash-abb644a3c9401cd8d57aa2ea7380c8ee881e7f2e, after the
// harness replaces NUL with U+FFFD. The raw fuzzer bytes are a go-fuzz-headers
// string; this is the markdown checkGoldmarkDiff actually compared.
const gfmStrikethroughCrashHex = "efbfbd4006efbfbd7e0106efbfbd045befbfbd71efbfbdefbfbd06efbfbd0fefbfbd10efbfbd6060296060efbfbd29efbfbd40060f7e010660efbfbd255b5d0f5b"

func TestGoldmarkUnbalancedRefQuirkUsesRawHTML(t *testing.T) {
	data, err := os.ReadFile("testdata/goldmark-gfm-unbalanced-ref.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []goldmarkApprovedDiff
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) == 0 {
		t.Fatal("unbalanced-ref fixture is empty")
	}
	approved := loadApprovedGoldmarkDiffs(t, gfmApprovedDiffsPath)
	for _, tc := range cases {
		fuzzCompareProfile(t, tc.Markdown, mdflowGFMOracle, goldmarkGFMOracle, approved)
		md := mdflowGFMOracle.HTML(tc.Markdown)
		gm, panicked, err := renderGoldmarkOracle(goldmarkGFMOracle, tc.Markdown)
		if panicked != nil || err != nil {
			t.Fatal(panicked, err)
		}
		if strings.Contains(gm, "]:") {
			t.Errorf("fixture %q: goldmark raw HTML still contains the reference marker: %q", tc.Markdown, gm)
		}
		if !goldmarkUnbalancedRefQuirk(tc.Markdown, md, gm, mdflowGFMOracle, goldmarkGFMOracle) {
			t.Errorf("fixture %q was not recognised\nmdflow %q\ngoldmark %q", tc.Markdown, md, gm)
		}
	}
	const forged = "<p>[a]:x</p>"
	if goldmarkUnbalancedRefQuirk("[a]:x", forged, forged, mdflowGFMOracle, goldmarkGFMOracle) {
		t.Fatal("forged <p>[a]:x</p> approved goldmarkUnbalancedRefQuirk")
	}
}

func TestGoldmarkEmptyListBlockquoteQuirk(t *testing.T) {
	approved := loadApprovedGoldmarkDiffs(t, commonMarkApprovedDiffsPath)
	for _, src := range []string{
		">0\n*",
		"> foo\n*",
		">0\nbar\n*",
		">0\n*\n*",
		">0\n2.",
		">>0\n*",
		">>00\n>*",
		">*0\n>*", ">~0\n>~",
		"0) >* \n\n   0",
		">0\\\n*",
		">0\n*\n>1",
		">0\n\n*",
		"foo\n*\n",
	} {
		fuzzCompareProfile(t, src, mdflowCommonMarkOracle, goldmarkCommonMarkOracle, approved)
		fuzzCompareProfile(t, src, mdflowGFMOracle, goldmarkGFMOracle, approved)
	}
	if goldmarkEmptyListBlockquoteQuirk("foo", "<p>a</p>", "<p>b</p>", mdflowCommonMarkOracle, goldmarkCommonMarkOracle) {
		t.Fatal("empty-list quirk matched a difference that is not an empty list")
	}
	for _, src := range []string{"* 0)\t 0", "* * \t0\t0", "* ```0", "* 0)\t   0", "* 0)\t    0", "```0", "```0\t0\n```\n```0", "```0`\t0\n```0", "~~~\f0", "0<!a>", "0<?>", "* <!A0 ", "<!a@0>", "<tABle\n\n><!a\n</ A0>", `[\\0]:(`, "[0]:(\n=", "[0]:00\n\"\"[0]:0", "[0]:(0\n000", "[0]:\n0(000", "[0]:\n0\n''0", "[Foo BAr]:\n00\n''0[Foo BAr]", "[0]:\n0\n    ''0", "[000000\\0](0\x16)", "[foo]:\" \"\"\n[foo]", "[foo]:0\n'0'0[foo]", "[foo]:'0\n'0'0[foo]", "[foo]:^\n[foo]", "[foo]:%0X \"\" \n[foo]", "0@-.-.-.-0", "<%@0>00000", "<0000000%@0>", "<0!'0@0>", "[Foo BAr]:<00'000>\n0[Foo BAr]", "<A0:\"\"\"\"%>", "<A0:\x7f>", "0@-.-.-.-A", "0@-.A", "0@0.0", "<A A=\"\n\x00\"/>", "<A A=\"\uFFFD\">\"", "0\n0-\n-0<A A=\"\n\x00 \n0\">", "<A A=\x10>", "<A A=\f>", "000<A000000 A000=000000000\x01>\n\n</ A000>", "<A A=\x02\x00\nA>", "<div\t0", "<div\f", "0\n<div\t>", "</td\t0", "<A\t>", "><A\t>", "><A>\t", "<A \t>", "><A>\n>0 ", "~~~0", " ```0", "0\n:-\n", "00\n0\n-:", "00\n0\n:-\n --", ">0\n-- ", ">0\n --", "> a | b\n--- | ---\n", "</ A0>", "</A/>", "></ A0>", "* * \n\n    0", "0000\n* *\n\n\n  00", "* *\n\n  *\n\n  0", "* * \n\n\t0", "* \n    * *\n\n  0", "* *\n \n  0", "* *\t\n\n\t0", "*\t* \n\n\t0", "*\n  + 00", "* \n  + \n  * \t000", "* *\n    + 00", "* *\n    +\n00000\n-- ", "* 0\n-- ", "* 0\n--\n```0", "* 0\n\n  0\n-- ", "* 0\n0\n-- ", "* 0\n --", " *  0\n   |-", "* 0\n:--", "- 0\n--- | ---", ">0\n--\n", "* 0\n--\n", "*\n  0\n--\n0", "*\v*", "~\v~\n```0", "*\u0085*", "</pre>", "<stYle\f", "></pre>", "0000\n\n</pre>", "00000\n<pre/>", "</script>", "</style>", "0\n-\f", "0\n\f\f-", "0\n\f-\n~~~0", "0\n   -\f  ", "0\n \f  -", "-\f\n\f-", " \n\f-\n\f-", "   0\n -\v\n\n  0\n    -\n000\n  =00000\n   -  \n000", "--\n-\f\n--\n0", "00\n0\n-\f\n---", "0\n0\n\f-\n--- ", "0\n0\n:-\n---", "  0\n-\v\n  0\n- *\n\n  00000", "\f\n-\f", "0\n-\f\n=", "| a |\n| --- |\n=", "0\n:-\n=", "0\n-|-", "0\n-:|-:\n0", "0|\n-|-", "0||\n|-", "|\n-:", "\\\n-|-", "0\n-|-\n= ", "0\n---------|------- \n0\n=", "0\n-|-\n0\n= ", "\\\\\\\n0", "\\\\\\\n\\\\\\\n", "\\\n\\\\\\\n00000", "0\n    -\n0\n--", "00\n\t-\n0\n--", "0\n---00\uFFFD0000000000\n \t      -\n0000\n= ", ">0\n--\n*", "  * *\n\n    0\n-- ", "*\n  0\n --"} {
		fuzzCompareProfile(t, src, mdflowCommonMarkOracle, goldmarkCommonMarkOracle, approved)
		fuzzCompareProfile(t, src, mdflowGFMOracle, goldmarkGFMOracle, approved)
	}
	if goldmarkListTabStopQuirk("foo", "<p>a</p>", mdflowCommonMarkOracle, goldmarkCommonMarkOracle) {
		t.Fatal("tab quirk matched a source with no tab")
	}
}

func TestGoldmarkGFMStrikethroughCrash(t *testing.T) {
	raw, err := hex.DecodeString(gfmStrikethroughCrashHex)
	if err != nil {
		t.Fatal(err)
	}
	approved := loadApprovedGoldmarkDiffs(t, gfmApprovedDiffsPath)
	fuzzCompareProfile(t, string(raw), mdflowGFMOracle, goldmarkGFMOracle, approved)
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

// The opening '?' cannot double as the closing '?' of a processing
// instruction. The next distinct terminator closes the raw inline.
func TestGoldmarkShortProcessingInstruction(t *testing.T) {
	const src = "a <?>*x*?>"
	approved := loadApprovedGoldmarkDiffs(t, gfmApprovedDiffsPath)
	fuzzCompareProfile(t, src, mdflowGFMOracle, goldmarkGFMOracle, approved)
	// Minimal ClusterFuzzLite inputs from #46 and #52. In the latter
	// the second <?> supplies the real closer of the first instruction.
	fuzzCompareProfile(t, "a <?><!--x<?>", mdflowGFMOracle, goldmarkGFMOracle, approved)
	fuzzCompareProfile(t, "a <?>*x*<?> *y*", mdflowGFMOracle, goldmarkGFMOracle, approved)
	if goldmarkShortPIQuirk(src, "<p>a <?>bad?></p>", "<p>a <?><em>x</em>?&gt;</p>", mdflowGFMOracle, goldmarkGFMOracle) {
		t.Fatal("accepted a difference unrelated to the terminator")
	}
}
