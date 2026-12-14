package container_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/Wenrh2004/mdflow"
	"github.com/Wenrh2004/mdflow/extension/container"
	"github.com/Wenrh2004/mdflow/token"
)

func parserWith(tags ...container.Spec) *mdflow.Parser {
	return mdflow.New(mdflow.WithExtensions(container.New(tags...)))
}

func TestDetailsBlockRendersBody(t *testing.T) {
	p := mdflow.New(mdflow.WithExtensions(container.Reasoning))
	const src = "<think>\n**secret** still markdown\n\nstill inside\n</think>\n\nafter\n"
	const want = "<details>\n<summary>think</summary>\n" +
		"<p><strong>secret</strong> still markdown</p>\n" +
		"<p>still inside</p>\n" +
		"</details>\n" +
		"<p>after</p>\n"
	if got := p.HTML(src); got != want {
		t.Fatalf("HTML\n got: %q\nwant: %q", got, want)
	}
}

func TestDetailsIsCaseInsensitiveAndDropsAttributes(t *testing.T) {
	p := mdflow.New(mdflow.WithExtensions(container.Reasoning))
	const src = "<THINK onclick=\"alert(1)\">\nx\n</Think>\n"
	got := p.HTML(src)
	if strings.Contains(got, "onclick") || strings.Contains(got, "&lt;think") || strings.Contains(got, "<think") {
		t.Fatalf("tag markup leaked: %q", got)
	}
	const want = "<details>\n<summary>think</summary>\n<p>x</p>\n</details>\n"
	if got != want {
		t.Fatalf("HTML\n got: %q\nwant: %q", got, want)
	}
}

func TestInlineDetails(t *testing.T) {
	p := mdflow.New(mdflow.WithExtensions(container.Reasoning))
	const src = "before <reasoning>a **b**</reasoning> after\n"
	const want = "<p>before <details><summary>reasoning</summary>a <strong>b</strong></details> after</p>\n"
	if got := p.HTML(src); got != want {
		t.Fatalf("HTML\n got: %q\nwant: %q", got, want)
	}
}

func TestStripDropsBody(t *testing.T) {
	p := parserWith(container.Spec{Name: "think", Policy: container.Strip})
	got := p.HTML("A <think>**secret**</think> B\n\n<think>\nsecret block\n</think>\n\nkept\n")
	if strings.Contains(got, "secret") || strings.Contains(got, "think") {
		t.Fatalf("stripped tag leaked: %q", got)
	}
	const want = "<p>A  B</p>\n<p>kept</p>\n"
	if got != want {
		t.Fatalf("HTML\n got: %q\nwant: %q", got, want)
	}
}

func TestEventsEmitTaggedNodesWithoutWrapper(t *testing.T) {
	tags := container.New(container.Spec{Name: "think", Policy: container.Events})
	p := mdflow.New(mdflow.WithExtensions(tags))
	const src = "<think>\nbody\n</think>\n\nbefore <think>inner</think> after\n"
	got := p.HTML(src)
	if strings.Contains(got, "<details") || strings.Contains(got, "&lt;think") || strings.Contains(got, "<think") {
		t.Fatalf("events policy wrote markup: %q", got)
	}
	const want = "<p>body</p>\n<p>before inner after</p>\n"
	if got != want {
		t.Fatalf("HTML\n got: %q\nwant: %q", got, want)
	}
	var blocks, inlines int
	for e := range p.Events(src) {
		if !tags.Is(e, "think") {
			continue
		}
		switch e.Node {
		case token.CustomContainer:
			blocks++
		case token.Custom:
			inlines++
		}
	}
	if blocks != 2 || inlines != 2 {
		t.Fatalf("events: %d container boundaries, %d inline boundaries", blocks, inlines)
	}
	if _, ok := tags.Tag("think"); !ok {
		t.Fatal("missing event tag")
	}
	if _, ok := tags.Tag("nope"); ok {
		t.Fatal("unknown name reported a tag")
	}
}

func TestLongerNameIsNotAPrefixMatch(t *testing.T) {
	p := mdflow.New(mdflow.WithExtensions(container.Reasoning))
	got := p.HTML("<thinking>\nx\n</thinking>\n")
	if strings.Contains(got, "<summary>think</summary>") || !strings.Contains(got, "&lt;thinking&gt;") {
		t.Fatalf("prefix matched or tag was not escaped: %q", got)
	}
}

func TestCodeDoesNotAdoptTags(t *testing.T) {
	p := mdflow.New(mdflow.WithExtensions(container.Reasoning))
	if got, want := p.HTML("`<think>`\n"), "<p><code>&lt;think&gt;</code></p>\n"; got != want {
		t.Fatalf("code span\n got: %q\nwant: %q", got, want)
	}
	const fence = "```\n<think>\n```\n"
	got := p.HTML(fence)
	if !strings.Contains(got, "<pre><code>") || !strings.Contains(got, "&lt;think&gt;") || strings.Contains(got, "<details") {
		t.Fatalf("fence adopted the tag: %q", got)
	}
}

func TestOptInLeavesTheDefaultProfileAlone(t *testing.T) {
	got := mdflow.New().HTML("<think>\nsecret\n</think>\n\nafter\n")
	if !strings.Contains(got, "&lt;think&gt;") || strings.Contains(got, "<details") {
		t.Fatalf("default profile handled a reasoning tag: %q", got)
	}
}

func TestUnclosedBlockDoesNotPrintTheMarker(t *testing.T) {
	p := mdflow.New(mdflow.WithExtensions(container.Reasoning))
	got := p.HTML("<think>\nsecret\nanswer\n")
	if strings.Contains(got, "&lt;think") || strings.Contains(got, "<think") {
		t.Fatalf("unclosed marker leaked: %q", got)
	}
	if !strings.Contains(got, "<details>") || !strings.Contains(got, "secret") || !strings.Contains(got, "answer") {
		t.Fatalf("body missing: %q", got)
	}
}

func TestSelfClosingBlock(t *testing.T) {
	p := mdflow.New(mdflow.WithExtensions(container.Reasoning))
	const want = "<details>\n<summary>think</summary>\n</details>\n"
	if got := p.HTML("<think/>\n"); got != want {
		t.Fatalf("HTML\n got: %q\nwant: %q", got, want)
	}
}

func TestNestedSameNameBlock(t *testing.T) {
	p := mdflow.New(mdflow.WithExtensions(container.Reasoning))
	const src = "<think>\nouter\n<think>\ninner\n</think>\nafter\n</think>\n"
	const want = "<details>\n<summary>think</summary>\n" +
		"<p>outer</p>\n" +
		"<details>\n<summary>think</summary>\n<p>inner</p>\n</details>\n" +
		"<p>after</p>\n" +
		"</details>\n"
	got := p.HTML(src)
	if got != want {
		t.Fatalf("HTML\n got: %q\nwant: %q", got, want)
	}
	if strings.Contains(got, "&lt;") {
		t.Fatalf("nested closer leaked: %q", got)
	}
}

func TestParagraphInterrupt(t *testing.T) {
	p := mdflow.New(mdflow.WithExtensions(container.Reasoning))
	got := p.HTML("hello\n<think>\nx\n</think>\n")
	if !strings.HasPrefix(got, "<p>hello</p>\n<details>") {
		t.Fatalf("tag did not interrupt the paragraph: %q", got)
	}
}

func TestManyUnclosedInlineTagsStayLinear(t *testing.T) {
	p := mdflow.New(mdflow.WithExtensions(container.Reasoning))
	src := strings.Repeat("<think>", 8000) + "tail\n"
	got := p.HTML(src)
	if !strings.Contains(got, "&lt;think&gt;") || !strings.Contains(got, "tail") {
		t.Fatalf("unclosed run was swallowed: %s", got[:min(120, len(got))])
	}
}

func TestTagAccessorIgnoresStrip(t *testing.T) {
	tags := container.New(container.Spec{Name: "think", Policy: container.Strip})
	if _, ok := tags.Tag("think"); ok {
		t.Fatal("strip policy exposed an event tag")
	}
	events := slices.Collect(mdflow.New(mdflow.WithExtensions(tags)).Events("<think>\nsecret\n</think>\n"))
	for _, e := range events {
		if e.Tag != token.NoTag && e.Node == token.CustomContainer {
			t.Fatalf("strip emitted a container: %+v", e)
		}
	}
}
