package autolink_test

import (
	"runtime"
	"strings"
	"testing"

	"github.com/Wenrh2004/mdflow"
	"github.com/Wenrh2004/mdflow/extension/autolink"
	"github.com/Wenrh2004/mdflow/parser"
	"github.com/Wenrh2004/mdflow/token"
)

func TestOfficialGFMAutolinkExamples(t *testing.T) {
	p := mdflow.New(mdflow.WithExtensions(autolink.Autolink))
	// Official GFM 0.29 Autolinks (extension) examples 621–631, from
	// cmark-gfm 0.29.0.gfm.13 test/spec.txt.
	cases := []struct {
		name string
		in   string
		want string
	}{
		{
			"621 www",
			"www.commonmark.org\n",
			"<p><a href=\"http://www.commonmark.org\">www.commonmark.org</a></p>\n",
		},
		{
			"622 www with path",
			"Visit www.commonmark.org/help for more information.\n",
			"<p>Visit <a href=\"http://www.commonmark.org/help\">www.commonmark.org/help</a> for more information.</p>\n",
		},
		{
			"623 trailing punctuation",
			"Visit www.commonmark.org.\n\nVisit www.commonmark.org/a.b.\n",
			"<p>Visit <a href=\"http://www.commonmark.org\">www.commonmark.org</a>.</p>\n<p>Visit <a href=\"http://www.commonmark.org/a.b\">www.commonmark.org/a.b</a>.</p>\n",
		},
		{
			"624 parentheses",
			"www.google.com/search?q=Markup+(business)\n\nwww.google.com/search?q=Markup+(business)))\n\n(www.google.com/search?q=Markup+(business))\n\n(www.google.com/search?q=Markup+(business)\n",
			"<p><a href=\"http://www.google.com/search?q=Markup+(business)\">www.google.com/search?q=Markup+(business)</a></p>\n<p><a href=\"http://www.google.com/search?q=Markup+(business)\">www.google.com/search?q=Markup+(business)</a>))</p>\n<p>(<a href=\"http://www.google.com/search?q=Markup+(business)\">www.google.com/search?q=Markup+(business)</a>)</p>\n<p>(<a href=\"http://www.google.com/search?q=Markup+(business)\">www.google.com/search?q=Markup+(business)</a></p>\n",
		},
		{
			"625 interior parentheses",
			"www.google.com/search?q=(business))+ok\n",
			"<p><a href=\"http://www.google.com/search?q=(business))+ok\">www.google.com/search?q=(business))+ok</a></p>\n",
		},
		{
			"626 entity reference",
			"www.google.com/search?q=commonmark&hl=en\n\nwww.google.com/search?q=commonmark&hl;\n",
			"<p><a href=\"http://www.google.com/search?q=commonmark&amp;hl=en\">www.google.com/search?q=commonmark&amp;hl=en</a></p>\n<p><a href=\"http://www.google.com/search?q=commonmark\">www.google.com/search?q=commonmark</a>&amp;hl;</p>\n",
		},
		{
			"627 angle ends autolink",
			"www.commonmark.org/he<lp\n",
			"<p><a href=\"http://www.commonmark.org/he\">www.commonmark.org/he</a>&lt;lp</p>\n",
		},
		{
			"628 http https ftp",
			"http://commonmark.org\n\n(Visit https://encrypted.google.com/search?q=Markup+(business))\n\nAnonymous FTP is available at ftp://foo.bar.baz.\n",
			"<p><a href=\"http://commonmark.org\">http://commonmark.org</a></p>\n<p>(Visit <a href=\"https://encrypted.google.com/search?q=Markup+(business)\">https://encrypted.google.com/search?q=Markup+(business)</a>)</p>\n<p>Anonymous FTP is available at <a href=\"ftp://foo.bar.baz\">ftp://foo.bar.baz</a>.</p>\n",
		},
		{
			"629 email",
			"foo@bar.baz\n",
			"<p><a href=\"mailto:foo@bar.baz\">foo@bar.baz</a></p>\n",
		},
		{
			"domain ending in a digit is not an email",
			"0@-.-.-.-0\n",
			"<p>0@-.-.-.-0</p>\n",
		},
		{
			"dot followed by a hyphen is not an email",
			"0@-.-.-.-A\n",
			"<p>0@-.-.-.-A</p>\n",
		},
		{
			"first domain label may start with a hyphen",
			"user@-foo.com\n",
			"<p><a href=\"mailto:user@-foo.com\">user@-foo.com</a></p>\n",
		},
		{
			"630 plus after at is invalid",
			"hello@mail+xyz.example isn't valid, but hello+xyz@mail.example is.\n",
			"<p>hello@mail+xyz.example isn't valid, but <a href=\"mailto:hello+xyz@mail.example\">hello+xyz@mail.example</a> is.</p>\n",
		},
		{
			"631 trailing period hyphen underscore",
			"a.b-c_d@a.b\n\na.b-c_d@a.b.\n\na.b-c_d@a.b-\n\na.b-c_d@a.b_\n",
			"<p><a href=\"mailto:a.b-c_d@a.b\">a.b-c_d@a.b</a></p>\n<p><a href=\"mailto:a.b-c_d@a.b\">a.b-c_d@a.b</a>.</p>\n<p>a.b-c_d@a.b-</p>\n<p>a.b-c_d@a.b_</p>\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := p.HTML(tc.in); got != tc.want {
				t.Fatalf("HTML(%q)\n got: %q\nwant: %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestAutolinkSpecRestrictions(t *testing.T) {
	p := mdflow.New(mdflow.WithExtensions(autolink.Autolink))
	cases := []struct {
		name string
		in   string
		want string
	}{
		{
			"www requires a start boundary",
			"xwww.commonmark.org\n",
			"<p>xwww.commonmark.org</p>\n",
		},
		{
			"underscore in last domain segment is not a www autolink",
			"www.xxx.yyy._zzz\n",
			"<p>www.xxx.yyy._zzz</p>\n",
		},
		{
			"underscore earlier than the last two segments is allowed",
			"www._xxx.yyy.zzz\n",
			"<p><a href=\"http://www._xxx.yyy.zzz\">www._xxx.yyy.zzz</a></p>\n",
		},
		{
			"angle-bracket CommonMark autolink still wins",
			"<https://go.dev>\n",
			"<p><a href=\"https://go.dev\">https://go.dev</a></p>\n",
		},
		{
			"angle-bracket email autolink still wins",
			"<foo@bar.baz>\n",
			"<p><a href=\"mailto:foo@bar.baz\">foo@bar.baz</a></p>\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := p.HTML(tc.in); got != tc.want {
				t.Fatalf("HTML(%q)\n got: %q\nwant: %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestEmailAutolinkLiteralsAndLinkLabels(t *testing.T) {
	p := mdflow.New(mdflow.WithExtensions(autolink.Autolink))
	const (
		explicit = `[foo@bar.baz](https://example.com)`
		link     = `<a href="https://example.com">foo@bar.baz</a>`
		mailto   = `<a href="mailto:foo@bar.baz">foo@bar.baz</a>`
	)
	cases := []struct {
		name, in, body string
	}{
		{"explicit", explicit, link},
		{"explicit with phrase", `[contact me at foo@bar.baz](https://example.com)`, `<a href="https://example.com">contact me at foo@bar.baz</a>`},
		{"relative destination", `[foo@bar.baz](url)`, `<a href="url">foo@bar.baz</a>`},
		{"emphasised label", `[*foo@bar.baz*](https://example.com)`, `<a href="https://example.com"><em>foo@bar.baz</em></a>`},
		{"full reference", "[foo@bar.baz][x]\n\n[x]: https://example.com", link},
		{"full reference with phrase", "[see foo@bar.baz][x]\n\n[x]: https://example.com", `<a href="https://example.com">see foo@bar.baz</a>`},
		{"defined shortcut", "[foo@bar.baz]: https://example.com\n\n[foo@bar.baz]", link},
		{"defined collapsed reference", "[foo@bar.baz][]\n\n[foo@bar.baz]: https://example.com", link},
		{"undefined full reference", `[foo@bar.baz][x]`, `[foo@bar.baz][x]`},
		{"undefined shortcut", `[foo@bar.baz]`, `[foo@bar.baz]`},
		{"undefined shortcut with phrase", `[see foo@bar.baz]`, `[see foo@bar.baz]`},
		{"undefined shortcut followed by text", `[foo@bar.baz] hello`, `[foo@bar.baz] hello`},
		{"undefined collapsed reference", `[foo@bar.baz][]`, `[foo@bar.baz][]`},
		{"unclosed label", `[not closed foo@bar.baz`, `[not closed foo@bar.baz`},
		{"nested explicit link", `[outer ` + explicit + `]`, `[outer ` + link + `]`},
		{"email after nested explicit link", `[outer ` + explicit + ` also a@b.c]`, `[outer ` + link + ` also a@b.c]`},
		{"after closing bracket without space", `]foo@bar.baz`, `]foo@bar.baz`},
		{"after closed label with space", `[x] foo@bar.baz`, `[x] ` + mailto},
		{"bare email", `foo@bar.baz`, mailto},
		{"email between punctuation", `Contact: foo@bar.baz.`, `Contact: ` + mailto + `.`},
		{"image", `![foo@bar.baz](https://example.com)`, `<img src="https://example.com" alt="foo@bar.baz" />`},
		{"image with phrase", `![contact me at foo@bar.baz](https://example.com)`, `<img src="https://example.com" alt="contact me at foo@bar.baz" />`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got, want := p.HTML(tc.in), "<p>"+tc.body+"</p>\n"; got != want {
				t.Errorf("HTML(%q)\n got: %q\nwant: %q", tc.in, got, want)
			}
		})
	}
	t.Run("default CommonMark", func(t *testing.T) {
		if got, want := mdflow.New().HTML(explicit), "<p>"+link+"</p>\n"; got != want {
			t.Errorf("HTML(%q)\n got: %q\nwant: %q", explicit, got, want)
		}
	})
}

func TestSlowPathWithoutAtDoesNotAllocateEmailMemo(t *testing.T) {
	with := parser.New()
	autolink.Syntax(with)
	without := parser.New()
	// '*' is a real emphasis trigger, so both parses take the slow scanner.
	// The leaf has no '@', so the email memo must not be allocated.
	const src = "* plain prose without an address."
	// sync.Pool drops cached states at random under the race detector, so a
	// single AllocsPerRun average moves. The minimum over repeated parses is
	// stable. Even a pool hit would expose an allocation per email probe.
	for i := 0; i < 32; i++ {
		autolinkTokenSink = with.Inline().Parse(src)
		if len(autolinkTokenSink) == 0 {
			t.Fatal("parse produced no tokens")
		}
		autolinkTokenSink = without.Inline().Parse(src)
	}
	minExtra := ^uint64(0)
	for trial := 0; trial < 40; trial++ {
		withMallocs := mallocs(func() { autolinkTokenSink = with.Inline().Parse(src) })
		withoutMallocs := mallocs(func() { autolinkTokenSink = without.Inline().Parse(src) })
		extra := uint64(0)
		if withMallocs > withoutMallocs {
			extra = withMallocs - withoutMallocs
		}
		if extra < minExtra {
			minExtra = extra
		}
	}
	t.Logf("min extra mallocs with autolink and no '@': %d", minExtra)
	if minExtra > 0 {
		t.Fatalf("autolink allocated %d extra time(s) on a leaf that cannot contain an email", minExtra)
	}
	if len(autolinkTokenSink) == 0 {
		t.Fatal("parse produced no tokens")
	}
}

var autolinkTokenSink []token.Inline

func mallocs(f func()) uint64 {
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	before := m.Mallocs
	f()
	runtime.ReadMemStats(&m)
	return m.Mallocs - before
}

func TestLetterRunWithoutAtUsesFastPath(t *testing.T) {
	rules := parser.New()
	autolink.Syntax(rules)
	_, work := rules.Inline().ParseWork("Plain prose, with commas and digits 123.")
	if work != 0 {
		t.Fatalf("work = %d, want 0 on the no-markup fast path", work)
	}
}

func TestAutolinkInsideUnmarkedProse(t *testing.T) {
	p := mdflow.New(mdflow.WithExtensions(autolink.Autolink))
	core := mdflow.New()
	plain := "Plain prose, with commas, periods, and the digits 123. Nothing to link.\n"
	if got, want := p.HTML(plain), core.HTML(plain); got != want {
		t.Fatalf("plain prose\n got: %q\nwant: %q", got, want)
	}
	cases := []struct{ in, want string }{
		{
			"Mail user.name+tag@example.com today.\n",
			"<p>Mail <a href=\"mailto:user.name+tag@example.com\">user.name+tag@example.com</a> today.</p>\n",
		},
		{
			"Read https://example.com/docs and also WWW is not a link.\n",
			"<p>Read <a href=\"https://example.com/docs\">https://example.com/docs</a> and also WWW is not a link.</p>\n",
		},
		{
			"See www.example.com/a for notes.\n",
			"<p>See <a href=\"http://www.example.com/a\">www.example.com/a</a> for notes.</p>\n",
		},
		{
			"Anonymous FTP is at FTP://files.example.com/pub.\n",
			"<p>Anonymous FTP is at <a href=\"FTP://files.example.com/pub\">FTP://files.example.com/pub</a>.</p>\n",
		},
	}
	for _, tc := range cases {
		if got := p.HTML(tc.in); got != tc.want {
			t.Errorf("HTML(%q)\n got: %q\nwant: %q", tc.in, got, tc.want)
		}
	}
}

func TestEmailScanStaysLinear(t *testing.T) {
	rules := parser.New()
	autolink.Syntax(rules)
	inline := rules.Inline()

	var base int
	for _, scale := range []int{1, 2, 4} {
		// '*' is an ordinary emphasis trigger, so the leaf stays on the slow
		// scanner. The letter run has no '@'.
		src := "* " + strings.Repeat("a", 8192*scale)
		_, work := inline.ParseWork(src)
		if work <= 0 {
			t.Fatalf("scale %d: no work reported", scale)
		}
		if work > 16*len(src) {
			t.Fatalf("scale %d: %d work units for %d bytes is not linear", scale, work, len(src))
		}
		if scale == 1 {
			base = work
			continue
		}
		if work > base*scale+128 {
			t.Fatalf("scale %d: work grew from %d to %d — super-linear scan", scale, base, work)
		}
	}
}

func TestAutolinkCandidateWork(t *testing.T) {
	rules := parser.New()
	autolink.Syntax(rules)
	for _, n := range []int{128, 512, 2048} {
		for _, tc := range []struct{ input, dest string }{
			{strings.Repeat("abc ", n) + "a+b@host.co", "mailto:a+b@host.co"},
			{strings.Repeat("a", n) + "@invalid user@ok.co", "mailto:user@ok.co"},
			{strings.Repeat("a_", n) + "@end.io", "mailto:" + strings.Repeat("a_", n) + "@end.io"},
			{strings.Repeat("www.a_", n) + " www.good.org", "http://www.good.org"},
		} {
			out, work := rules.Inline().ParseWork(tc.input)
			var links []string
			for _, tok := range out {
				if tok.Node == token.Link && !tok.Close {
					links = append(links, tok.Dest)
				}
			}
			if len(links) != 1 || links[0] != tc.dest {
				t.Fatalf("n=%d: unexpected destinations %q", n, links)
			}
			if work > 16*len(tc.input) {
				t.Fatalf("work=%d for %d bytes", work, len(tc.input))
			}
		}
	}
}

func TestMinimalAutolinksAndNearMisses(t *testing.T) {
	p := mdflow.New(mdflow.WithExtensions(autolink.Autolink))
	rules := parser.New()
	autolink.Syntax(rules)
	inline := rules.Inline()

	cases := []struct {
		name     string
		in       string
		want     string
		fastZero bool
	}{
		{"min email", "a@b.c", `<a href="mailto:a@b.c">a@b.c</a>`, false},
		{"min www", "www.a.b", `<a href="http://www.a.b">www.a.b</a>`, false},
		{"min ftp", "ftp://a.b", `<a href="ftp://a.b">ftp://a.b</a>`, false},
		{"min http", "http://a.b", `<a href="http://a.b">http://a.b</a>`, false},
		{"min https", "https://a.b", `<a href="https://a.b">https://a.b</a>`, false},
		{"near-miss email", "a@b", "a@b", true},
		{"near-miss www", "www.a", "www.a", true},
		{"near-miss ftp", "ftp://a", "ftp://a", true},
		{"sentence ending in dot", "Hello world.", "Hello world.", true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got, want := p.HTML(tc.in+"\n"), "<p>"+tc.want+"</p>\n"; got != want {
				t.Errorf("unmarked HTML(%q)\n got: %q\nwant: %q", tc.in, got, want)
			}
			marked := "*marked* " + tc.in
			if got, want := p.HTML(marked+"\n"), "<p><em>marked</em> "+tc.want+"</p>\n"; got != want {
				t.Errorf("marked HTML(%q)\n got: %q\nwant: %q", marked, got, want)
			}
			if tc.fastZero {
				if _, work := inline.ParseWork(tc.in); work != 0 {
					t.Errorf("unmarked ParseWork(%q) = %d, want 0", tc.in, work)
				}
			}
		})
	}
}

func TestAutolinkDispatchAndMightMatchBounds(t *testing.T) {
	p := mdflow.New(mdflow.WithExtensions(autolink.Autolink))
	rules := parser.New()
	autolink.Syntax(rules)
	inline := rules.Inline()

	cases := []struct {
		name     string
		in       string
		want     string
		fastZero bool
	}{
		{"email starting with w", "www.x@example.com", `<a href="mailto:www.x@example.com">www.x@example.com</a>`, false},
		{"email starting with h", "http@example.com", `<a href="mailto:http@example.com">http@example.com</a>`, false},
		{"email starting with H", "HTTP@example.com", `<a href="mailto:HTTP@example.com">HTTP@example.com</a>`, false},
		{"email starting with f", "ftp@example.com", `<a href="mailto:ftp@example.com">ftp@example.com</a>`, false},
		{"email starting with F", "FTP@example.com", `<a href="mailto:FTP@example.com">FTP@example.com</a>`, false},
		{"uppercase WWW is not a link", "WWW.example.com", "WWW.example.com", true},
		{"colon before https url", "a:b https://example.com", `a:b <a href="https://example.com">https://example.com</a>`, false},
		{"colon before ftp url", "foo:bar ftp://a.b", `foo:bar <a href="ftp://a.b">ftp://a.b</a>`, false},
		{"multiple colons without scheme", "a:b:c:d.e", "a:b:c:d.e", true},
		{"trailing www dot", "abcwww.", "abcwww.", true},
		{"www without second domain label", "xxwww.a", "xxwww.a", true},
		{"underscore in penultimate domain segment", "www.a_b.c", "www.a_b.c", false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got, want := p.HTML(tc.in+"\n"), "<p>"+tc.want+"</p>\n"; got != want {
				t.Errorf("HTML(%q)\n got: %q\nwant: %q", tc.in, got, want)
			}
			marked := "*marked* " + tc.in
			if got, want := p.HTML(marked+"\n"), "<p><em>marked</em> "+tc.want+"</p>\n"; got != want {
				t.Errorf("marked HTML(%q)\n got: %q\nwant: %q", marked, got, want)
			}
			if tc.fastZero {
				if _, work := inline.ParseWork(tc.in); work != 0 {
					t.Errorf("unmarked ParseWork(%q) = %d, want 0", tc.in, work)
				}
			}
		})
	}
}
