package cjk_test

import (
	"slices"
	"testing"

	"github.com/Wenrh2004/mdflow"
	"github.com/Wenrh2004/mdflow/extension"
	"github.com/Wenrh2004/mdflow/extension/cjk"
	"github.com/Wenrh2004/mdflow/token"
)

func TestProfiles(t *testing.T) {
	const emphasis = "**注意：**这是重点\n"
	const wrap = "中\n文\n"
	for _, tt := range []struct {
		name     string
		exts     []extension.Extension
		emphasis string
		wrap     string
	}{
		{"default", nil, "<p>**注意：**这是重点</p>\n", "<p>中\n文</p>\n"},
		{"emphasis", []extension.Extension{cjk.Emphasis}, "<p><strong>注意：</strong>这是重点</p>\n", "<p>中\n文</p>\n"},
		{"soft break", []extension.Extension{cjk.SoftBreak}, "<p>**注意：**这是重点</p>\n", "<p>中文</p>\n"},
		{"friendly", []extension.Extension{cjk.Friendly}, "<p><strong>注意：</strong>这是重点</p>\n", "<p>中文</p>\n"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			p := mdflow.New()
			if len(tt.exts) != 0 {
				p = mdflow.New(mdflow.WithExtensions(tt.exts...))
			}
			checkHTML(t, p, emphasis, tt.emphasis)
			checkHTML(t, p, wrap, tt.wrap)
		})
	}
}

func checkHTML(t *testing.T, p *mdflow.Parser, src, want string) {
	t.Helper()
	if got := p.HTML(src); got != want {
		t.Errorf("HTML(%q) = %q, want %q", src, got, want)
	}
}

func TestEmphasis(t *testing.T) {
	p := mdflow.New(mdflow.WithExtensions(cjk.Emphasis))
	// Examples adapted from https://github.com/tats-u/markdown-cjk-friendly/tree/main/testcases.
	for _, tt := range []struct{ src, html string }{
		{"**真，**她", "<strong>真，</strong>她"},
		{"**真：**她", "<strong>真：</strong>她"},
		{"**真!**她", "<strong>真!</strong>她"},
		{"税込**¥10,000**で入手できます。", "税込<strong>¥10,000</strong>で入手できます。"},
		{"中**!**文", "中<strong>!</strong>文"},
		{"**“︁Git”︁**Hub", "<strong>“︁Git”︁</strong>Hub"},
		{"**[リンク](https://example.com)**も注意。", `<strong><a href="https://example.com">リンク</a></strong>も注意。`},
		{"先頭の**`コード`も注意。**", "先頭の<strong><code>コード</code>も注意。</strong>"},
		{"**末尾の`コード`**も注意。", "<strong>末尾の<code>コード</code></strong>も注意。"},
		{"**스크립트(script)**라고", "<strong>스크립트(script)</strong>라고"},
		{"ᅡ**(a)**", "ᅡ<strong>(a)</strong>"},
		{"**(k)**ᄏ", "<strong>(k)</strong>ᄏ"},
		{"𰻞𰻞**(ビャンビャン)**麺", "𰻞𰻞<strong>(ビャンビャン)</strong>麺"},
		{"「禰󠄀」の偏は示ではなく**礻**です。", "「禰󠄀」の偏は示ではなく<strong>礻</strong>です。"},
		{"葛󠄀**(こちらが正式表記)**城市", "葛󠄀<strong>(こちらが正式表記)</strong>城市"},
		{"大塚︀**(U+585A U+FE00)** 大塚**(U+FA10)**", "大塚︀<strong>(U+585A U+FE00)</strong> 大塚<strong>(U+FA10)</strong>"},
		{"〽︎**(庵点)**は、", "〽︎<strong>(庵点)</strong>は、"},
		{"__注意__：注意事項", "<strong>注意</strong>：注意事項"},
		{"注意：__注意事項__", "注意：<strong>注意事項</strong>"},
		{"正體字。︁_Traditional._", "正體字。︁<em>Traditional.</em>"},
		{"“︁Git”︁__Hub__", "“︁Git”︁<strong>Hub</strong>"},
		{"中__文__字", "中__文__字"},
		{"a_!中_a", "a_!中_a"},
	} {
		checkHTML(t, p, tt.src, "<p>"+tt.html+"</p>\n")
	}
	for _, char := range "〰〽🈂🈷㊗㊙" {
		checkHTML(t, p, "a**"+string(char)+"**a", "<p>a<strong>"+string(char)+"</strong>a</p>\n")
	}
	for _, src := range []string{
		"a**a«**a", "a**»a**a", "a**a∇**a", "a**∇a**a",
		"a**a𝜵**a", "a**𝜵a**a", "a**𐬻a**a", "a**a𐬻**a",
		"a**😀**a", "a**🈚**a",
	} {
		checkHTML(t, p, src, "<p>"+src+"</p>\n")
	}
}

func TestSoftBreak(t *testing.T) {
	p := mdflow.New(mdflow.WithExtensions(cjk.SoftBreak))
	for _, tt := range []struct{ src, html string }{
		{"中\n文\n", "中文"},
		{"中 \n文\n", "中文"},
		{"中\t\n文\n", "中文"},
		{"中\r\n文\n", "中文"},
		{"中\nEnglish\n", "中\nEnglish"},
		{"English\n中\n", "English\n中"},
		{"中  \n文\n", "中<br />\n文"},
		{"中\\\n文\n", "中<br />\n文"},
		{"中\n😀\n", "中\n😀"},
		{"😀\n中\n", "😀\n中"},
		{"A　\n文\n", "A　文"},
		{"葛󠄀\n文\n", "葛󠄀\n文"},
		{"大塚︀\n文\n", "大塚︀\n文"},
		{"&#20013;\n文\n", "中\n文"},
		{"![中\n文](/image)\n", `<img src="/image" alt="中文" />`},
	} {
		checkHTML(t, p, tt.src, "<p>"+tt.html+"</p>\n")
	}
}

func TestSoftBreakPositions(t *testing.T) {
	const src = "中\n文\n"
	p := mdflow.New(mdflow.WithExtensions(cjk.SoftBreak))
	var nodes []token.Node
	var ranges []mdflow.Range
	for e := range p.EventsWithPositions(src) {
		nodes = append(nodes, e.Node)
		ranges = append(ranges, e.Source)
		if e.Type == mdflow.TextEvent {
			r := e.Source
			if r.Start < 0 || r.End < r.Start || r.End > len(src) || src[r.Start:r.End] != e.Text {
				t.Errorf("text %q has incorrect source range %+v", e.Text, r)
			}
		}
	}
	wantNodes := []token.Node{token.Paragraph, token.Text, token.Text, token.Paragraph}
	wantRanges := []mdflow.Range{{Start: 0, End: 7}, {Start: 0, End: 3}, {Start: 4, End: 7}, {Start: 0, End: 7}}
	if !slices.Equal(nodes, wantNodes) || !slices.Equal(ranges, wantRanges) {
		t.Errorf("got nodes %v with ranges %v, want %v with %v", nodes, ranges, wantNodes, wantRanges)
	}
	if !slices.ContainsFunc(slices.Collect(mdflow.New().Events(src)), func(e mdflow.Event) bool {
		return e.Node == token.SoftBreak
	}) {
		t.Error("default Events lacks a SoftBreak")
	}
}
