package ai_test

import (
	"strings"
	"testing"

	"github.com/Wenrh2004/mdflow"
	"github.com/Wenrh2004/mdflow/ai"
	"github.com/Wenrh2004/mdflow/extension/citation"
	"github.com/Wenrh2004/mdflow/extension/container"
)

// The corpus starts with short excerpts from public inference logs and
// response payloads. Their sources are next to the fixtures. The remaining
// synthetic samples exercise combinations absent from those excerpts.
// DeepSeek-R1 and Qwen3 wrap reasoning in <think>. OpenAI browsing and file
// search emit 【index†source】. Perplexity-style answers use numeric [n]
// markers. A <reasoning> block covers the other tag the profile renders.

func TestGoldenCorpus(t *testing.T) {
	p := ai.New()
	for _, tc := range corpus {
		t.Run(tc.name, func(t *testing.T) {
			got := p.HTML(tc.src)
			if got != tc.want {
				t.Fatalf("HTML\n got: %q\nwant: %q", got, tc.want)
			}
			for _, bad := range []string{
				"<think", "</think", "<reasoning", "</reasoning",
				"&lt;think", "&lt;reasoning", "【", "】", "†",
				"<script", "javascript:", "<img src=\"https:",
			} {
				if strings.Contains(strings.ToLower(got), strings.ToLower(bad)) {
					t.Errorf("leaked %q", bad)
				}
			}
			if streamed := feed(p.Stream(), tc.src); streamed != got {
				t.Errorf("strict stream\n got: %q\nwant: %q", streamed, got)
			}
			if streamed := feed(ai.Stream(p), tc.src); streamed != got {
				t.Errorf("sealed stream\n got: %q\nwant: %q", streamed, got)
			}
		})
	}
}

func TestProfileStillEscapesOrdinaryHTML(t *testing.T) {
	got := ai.New().HTML("<div onclick=\"alert(1)\">\n\nx\n")
	if strings.Contains(got, "<div") || !strings.Contains(got, "&lt;div") {
		t.Fatalf("ordinary HTML was not escaped: %q", got)
	}
}

func TestSealPresetCommitsUndefinedShortcuts(t *testing.T) {
	p := ai.New()
	const src = "[foo]\n\nLater.\n\n"
	s := ai.Stream(p)
	early := s.Feed(src)
	if !strings.Contains(early, "<p>[foo]</p>") {
		t.Fatalf("seal preset did not commit the shortcut: %q", early)
	}
	strict := p.Stream()
	if got := strict.Feed(src); got != "" {
		t.Fatalf("strict stream committed the shortcut before Finish: %q", got)
	}
	// A numeric marker is a citation, so a strict stream does not wait on it.
	cited := p.Stream()
	earlyCite := cited.Feed("See [1].\n\nLater.\n\n")
	if _, ok := cited.Blocked(); ok {
		t.Fatal("numeric citation paused a strict stream")
	}
	if !strings.Contains(earlyCite, `data-index="1"`) {
		t.Fatalf("citation was not committed before Finish: %q", earlyCite)
	}
	if !citation.IsCitation(findCitation(p, "See [1].\n")) {
		t.Fatal("profile did not emit a citation event")
	}
}

func TestReasoningEventsStayAddressable(t *testing.T) {
	p := ai.New()
	const src = "<think>\nhidden\n</think>\n"
	var saw bool
	for e := range p.Events(src) {
		if container.Reasoning.Is(e, "think") {
			saw = true
		}
	}
	if !saw {
		t.Fatal("reasoning block was not a tagged container")
	}
}

func findCitation(p *mdflow.Parser, src string) mdflow.Event {
	for e := range p.Events(src) {
		if citation.IsCitation(e) {
			return e
		}
	}
	return mdflow.Event{}
}

func feed(s *mdflow.Stream, src string) string {
	var b strings.Builder
	for len(src) > 0 {
		n := min(3, len(src))
		_, _ = b.WriteString(s.Feed(src[:n]))
		_ = s.Provisional()
		src = src[n:]
	}
	_, _ = b.WriteString(s.Finish())
	return b.String()
}

var corpus = []struct {
	name, src, want string
}{
	// Assistant reply from Ollama's deepseek-r1:32b chat endpoint.
	// https://github.com/songquanpeng/one-api/issues/2227
	{
		name: "published DeepSeek-R1 zh",
		src:  "<think>\n\n</think>\n\n您好！",
		want: "<details>\n<summary>think</summary>\n</details>\n<p>您好！</p>\n",
	},
	// Qwen3 inference log, reply to “who are you? /no_think”.
	// https://github.com/modelscope/ms-swift/blob/main/docs/source_en/BestPractices/Qwen3-Best-Practice.md
	{
		name: "published Qwen3 en",
		src:  "<think>\n\n</think>\n\nI am Qwen, a large language model developed by Alibaba Cloud.",
		want: "<details>\n<summary>think</summary>\n</details>\n<p>I am Qwen, a large language model developed by Alibaba Cloud.</p>\n",
	},
	// One list item from the direct Sonar Pro response.
	// https://github.com/vercel/ai/issues/9164
	{
		name: "published Sonar Pro en",
		src:  "  - This marked his second Roland Garros title and fifth Grand Slam overall[5].",
		want: "<ul>\n<li>This marked his second Roland Garros title and fifth Grand Slam overall<sup class=\"citation\" data-index=\"5\">5</sup>.</li>\n</ul>\n",
	},
	// Last sentence in the file_search message's text.value.
	// https://github.com/OpenGPTs-platform/HexAmerous/issues/20
	{
		name: "published Assistants file citation en",
		src:  "This example assumes that the \"code_interpreter\" is an enabled tool for the assistant【4:0†source】.",
		want: "<p>This example assumes that the &quot;code_interpreter&quot; is an enabled tool for the assistant<sup class=\"citation\" data-index=\"4:0\" data-source=\"source\">4:0</sup>.</p>\n",
	},
	{
		name: "DeepSeek-R1 zh",
		src: "" +
			"<think>\n" +
			"先比较 \\(a+b\\) 与 $a+b$。\n" +
			"</think>\n" +
			"\n" +
			"中文\n" +
			"换行\n" +
			"\n" +
			"[^1]: 补充\n" +
			"\n" +
			"见 [2]，【3†论文】，以及注[^1]。\n" +
			"\n" +
			"https://example.com/paper\n",
		want: "<details>\n<summary>think</summary>\n" +
			"<p>先比较 <code class=\"language-math\">a+b</code> 与 <code class=\"language-math\">a+b</code>。</p>\n" +
			"</details>\n" +
			"<p>中文换行</p>\n" +
			"<p>见 <sup class=\"citation\" data-index=\"2\">2</sup>，<sup class=\"citation\" data-index=\"3\" data-source=\"论文\">3</sup>，以及注<sup><a href=\"#user-content-fn-1\" id=\"user-content-fnref-1\" data-footnote-ref=\"\" aria-describedby=\"footnote-label\">1</a></sup>。</p>\n" +
			"<p><a href=\"https://example.com/paper\">https://example.com/paper</a></p>\n" +
			"<section data-footnotes=\"\" class=\"footnotes\"><h2 id=\"footnote-label\" class=\"sr-only\">Footnotes</h2>\n" +
			"<ol>\n<li id=\"user-content-fn-1\">\n" +
			"<p>补充 <a href=\"#user-content-fnref-1\" data-footnote-backref=\"\" class=\"data-footnote-backref\" aria-label=\"Back to content\">↩</a></p>\n" +
			"</li>\n</ol>\n</section>\n",
	},
	{
		name: "Reasoning tag en",
		src: "" +
			"<reasoning>\n" +
			"The bound is \\[\n" +
			"x + y\n" +
			"\\].\n" +
			"</reasoning>\n" +
			"\n" +
			"See [1] and do not click [here](javascript:alert(1)).\n" +
			"\n" +
			"![secret](https://attacker.example/x.png)\n" +
			"\n" +
			"![local](pic.png)\n",
		want: "<details>\n<summary>reasoning</summary>\n" +
			"<p>The bound is <code class=\"language-math\">\nx + y\n</code>.</p>\n" +
			"</details>\n" +
			"<p>See <sup class=\"citation\" data-index=\"1\">1</sup> and do not click <a href=\"\">here</a>.</p>\n" +
			"<p>secret</p>\n" +
			"<p><img src=\"pic.png\" alt=\"local\" /></p>\n",
	},
	{
		name: "Qwen3 zh",
		src: "" +
			"<think>\n" +
			"列表即可。\n" +
			"</think>\n" +
			"\n" +
			"- [x] 已完成 ~~草稿~~\n" +
			"- [ ] 待办\n" +
			"\n" +
			"| 项 | 值 |\n" +
			"| --- | --- |\n" +
			"| a | 1 |\n" +
			"\n" +
			"**注意：**这是重点\n",
		want: "<details>\n<summary>think</summary>\n" +
			"<p>列表即可。</p>\n" +
			"</details>\n" +
			"<ul>\n" +
			"<li><input type=\"checkbox\" checked disabled /> 已完成 <del>草稿</del></li>\n" +
			"<li><input type=\"checkbox\" disabled /> 待办</li>\n" +
			"</ul>\n" +
			"<table>\n<thead>\n<tr>\n<th>项</th>\n<th>值</th>\n</tr>\n</thead>\n" +
			"<tbody>\n<tr>\n<td>a</td>\n<td>1</td>\n</tr>\n</tbody>\n</table>\n" +
			"<p><strong>注意：</strong>这是重点</p>\n",
	},
	{
		name: "OpenAI citations en",
		src: "" +
			"The population grew 【1†Census 2020】 and then stabilised 【4:0†report.pdf】.\n" +
			"\n" +
			"A numeric marker [12] agrees.\n",
		want: "<p>The population grew <sup class=\"citation\" data-index=\"1\" data-source=\"Census 2020\">1</sup> and then stabilised <sup class=\"citation\" data-index=\"4:0\" data-source=\"report.pdf\">4:0</sup>.</p>\n" +
			"<p>A numeric marker <sup class=\"citation\" data-index=\"12\">12</sup> agrees.</p>\n",
	},
	{
		name: "Perplexity-style en",
		src: "" +
			"[^src]: the survey\n" +
			"\n" +
			"Results [1, 2] are summarised in https://example.com/a.\n" +
			"\n" +
			"See[^src].\n",
		want: "<p>Results <sup class=\"citation\" data-index=\"1, 2\">1, 2</sup> are summarised in <a href=\"https://example.com/a\">https://example.com/a</a>.</p>\n" +
			"<p>See<sup><a href=\"#user-content-fn-src\" id=\"user-content-fnref-src\" data-footnote-ref=\"\" aria-describedby=\"footnote-label\">1</a></sup>.</p>\n" +
			"<section data-footnotes=\"\" class=\"footnotes\"><h2 id=\"footnote-label\" class=\"sr-only\">Footnotes</h2>\n" +
			"<ol>\n<li id=\"user-content-fn-src\">\n" +
			"<p>the survey <a href=\"#user-content-fnref-src\" data-footnote-backref=\"\" class=\"data-footnote-backref\" aria-label=\"Back to content\">↩</a></p>\n" +
			"</li>\n</ol>\n</section>\n",
	},
	{
		name: "Gemini-style math en",
		src: "" +
			"# Gemini\n" +
			"\n" +
			"A mixed line 中文 $x^2$ and \\(y\\).\n" +
			"\n" +
			"https://example.com/gemini\n",
		want: "<h1>Gemini</h1>\n" +
			"<p>A mixed line 中文 <code class=\"language-math\">x^2</code> and <code class=\"language-math\">y</code>.</p>\n" +
			"<p><a href=\"https://example.com/gemini\">https://example.com/gemini</a></p>\n",
	},
}
