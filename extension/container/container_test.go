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

func TestAutolinkDoesNotOpenContainer(t *testing.T) {
	const src = "<think@example.com>\n\nAnswer.\n"
	const want = "<p><a href=\"mailto:think@example.com\">think@example.com</a></p>\n<p>Answer.</p>\n"
	for _, policy := range []container.Policy{container.Details, container.Strip, container.Events} {
		p := parserWith(container.Spec{Name: "think", Policy: policy})
		if got := p.HTML(src); got != want {
			t.Errorf("policy %d: got %q, want %q", policy, got, want)
		}
	}
}

func TestRepeatedConfigurationReusesTags(t *testing.T) {
	// A process can build more configurations than there are token.Tag values.
	// Reusing the same name must never consume a fresh global tag.
	spec := container.Spec{Name: "think", Policy: container.Details}
	for range 1 << 16 {
		container.New(spec)
	}
}

func TestBodyPositionsUseOriginalBytes(t *testing.T) {
	p := mdflow.New(mdflow.WithExtensions(container.Reasoning))
	const src = "> <think>\r\n> first\r\n>\r\n> second\r\n>\r\n> # A\x00B\r\n>\r\n> ```go\r\n> x\r\n> ```\r\n> </think>\r\n"
	var got []string
	for e := range p.EventsWithPositions(src) {
		if e.Type == mdflow.TextEvent || e.Type == mdflow.EnterEvent && mdflow.IsCodeBlock(e) {
			got = append(got, src[e.Source.Start:e.Source.End])
		}
	}
	want := []string{"first", "second", "A\x00B", "```go\r\n> x\r\n> ```", "x\r\n"}
	if !slices.Equal(got, want) {
		t.Errorf("source slices %q, want %q", got, want)
	}
}

func TestBlockTagsInsideFencesStayCode(t *testing.T) {
	p := mdflow.New(mdflow.WithExtensions(container.Reasoning))
	strip := parserWith(container.Spec{Name: "think", Policy: container.Strip})
	for _, src := range []string{
		"<think>\n```xml\n</think>\n```\nprivate\n</think>\n\nAnswer.\n",
		"<think>\n  ~~~~xml\n</think>\n  ~~~~~\nprivate\n</think>\n\nAnswer.\n",
	} {
		const want = "<details>\n<summary>think</summary>\n<pre><code class=\"language-xml\">&lt;/think&gt;\n</code></pre>\n<p>private</p>\n</details>\n<p>Answer.</p>\n"
		if got := p.HTML(src); got != want {
			t.Errorf("HTML(%q) = %q, want %q", src, got, want)
		}
		if got := strip.HTML(src); got != "<p>Answer.</p>\n" {
			t.Errorf("Strip(%q) = %q", src, got)
		}
	}
}

func TestInlineBoundariesFollowMarkdown(t *testing.T) {
	p := mdflow.New(mdflow.WithExtensions(container.Reasoning))
	strip := parserWith(container.Spec{Name: "think", Policy: container.Strip})
	for _, body := range []string{"`</think>`", "``<think>``", "\\</think>", "[link](/url \"</think>\")"} {
		src := "a <think>" + body + " private</think> b"
		if got := strip.HTML(src); got != "<p>a  b</p>\n" {
			t.Errorf("Strip(%q) = %q", src, got)
		}
		bodyHTML := strings.TrimSuffix(strings.TrimPrefix(mdflow.HTML(body), "<p>"), "</p>\n")
		want := "<p>a <details><summary>think</summary>" + bodyHTML + " private</details> b</p>\n"
		if got := p.HTML(src); got != want {
			t.Errorf("HTML(%q) = %q, want %q", src, got, want)
		}
	}
	const unclosed = "a <think>inline `</think>` after"
	if got, want := p.HTML(unclosed), mdflow.HTML(unclosed); got != want {
		t.Errorf("unclosed tag: got %q, want %q", got, want)
	}
}

func TestInlineContainersStayBalanced(t *testing.T) {
	p := mdflow.New(mdflow.WithExtensions(container.Reasoning))
	for _, src := range []string{
		"a <think>*foo</think> bar*",
		"a <think>foo <reasoning>test</think> bar</reasoning>",
		"a <think>inline `</think>` after",
		"before <think>[text](url) **bold**</think> after",
	} {
		var stack []mdflow.Event
		for e := range p.Events(src) {
			if e.Type == mdflow.EnterEvent && !e.IsAtomic() {
				stack = append(stack, e)
			} else if e.Type == mdflow.LeaveEvent {
				i := len(stack) - 1
				if i < 0 || e.Node != stack[i].Node || e.Tag != stack[i].Tag {
					t.Fatalf("mismatched leave for %q: %v %v, stack %+v", src, e.Node, e.Tag, stack)
				}
				stack = stack[:i]
			}
		}
		if len(stack) != 0 {
			t.Errorf("unclosed events for %q: %+v", src, stack)
		}
	}
}

func TestInlineReferenceAcrossProvisional(t *testing.T) {
	p := mdflow.New(mdflow.WithExtensions(container.Reasoning))
	s := p.Stream()
	if got := s.Feed("A <think>[x][id] **b**</think>!\n\n"); got != "" {
		t.Fatalf("reference committed early: %q", got)
	}
	if label, blocked := s.Blocked(); !blocked || label != "id" {
		t.Fatalf("blocked on (%q, %v), want id", label, blocked)
	}
	const preview = "<p>A <details><summary>think</summary>[x][id] <strong>b</strong></details>!</p>\n"
	if got := s.Provisional(); got != preview {
		t.Errorf("preview = %q, want %q", got, preview)
	}
	const want = "<p>A <details><summary>think</summary><a href=\"/go\">x</a> <strong>b</strong></details>!</p>\n"
	if got := s.Feed("[id]: /go\n\n") + s.Finish(); got != want {
		t.Errorf("result = %q, want %q", got, want)
	}
}

func TestStripSkipsReferencesBeforeResolution(t *testing.T) {
	p := parserWith(container.Spec{Name: "think", Policy: container.Strip})
	s := p.Stream()
	const src = "A <think>[private]</think>[x][id]<think>hidden</think>!\n\n"
	s.Feed(src)
	if label, blocked := s.Blocked(); !blocked || label != "id" {
		t.Fatalf("blocked on (%q, %v), want id", label, blocked)
	}
	if got := s.Provisional(); got != "<p>A [x][id]!</p>\n" {
		t.Errorf("preview = %q", got)
	}
	if got := s.Feed("[id]: /go\n\n") + s.Finish(); got != "<p>A <a href=\"/go\">x</a>!</p>\n" {
		t.Errorf("result = %q", got)
	}
}

func TestNestedTagPositionsAndAnswers(t *testing.T) {
	p := mdflow.New(mdflow.WithExtensions(container.Reasoning))
	const src = "<think>\n<think>\n<think>\nA <reasoning>**b**</reasoning>.\n</think>\n</think>\n</think>\n\nAnswer.\n"
	var got []string
	for e := range p.EventsWithPositions(src) {
		if e.Type == mdflow.TextEvent || container.Reasoning.Is(e, "reasoning") {
			got = append(got, src[e.Source.Start:e.Source.End])
		}
	}
	want := []string{"A ", "<reasoning>", "b", "</reasoning>", ".", "Answer."}
	if !slices.Equal(got, want) {
		t.Errorf("source slices %q, want %q", got, want)
	}
	strip := parserWith(container.Spec{Name: "think", Policy: container.Strip})
	if got := strip.HTML(src); got != "<p>Answer.</p>\n" {
		t.Errorf("Strip = %q", got)
	}
	const inline = "A <think>one <think>two</think> end</think> Answer."
	if got := strip.HTML(inline); got != "<p>A  Answer.</p>\n" {
		t.Errorf("inline Strip = %q", got)
	}
}

func TestBlockDelimitersRespectNestedFences(t *testing.T) {
	strip := parserWith(container.Spec{Name: "think", Policy: container.Strip})
	details := parserWith(container.Spec{Name: "think", Policy: container.Details})
	for _, body := range []string{
		"- ~~~xml\n  </think>\n  ~~~\n",
		"- ```\n  </think>\n  ```\n",
		"> ```\n> </think>\n> ```\n",
		"- item\n\n  ~~~\n  </think>\n  ~~~\n",
	} {
		src := "<think>\n" + body + "private\n</think>\n\nAnswer.\n"
		if got := strip.HTML(src); got != "<p>Answer.</p>\n" {
			t.Errorf("stripped %q: %q", src, got)
		}
		want := "<details>\n<summary>think</summary>\n" + mdflow.HTML(body+"private\n") + "</details>\n<p>Answer.</p>\n"
		if got := details.HTML(src); got != want {
			t.Errorf("details %q: got %q want %q", src, got, want)
		}
		for _, p := range []*mdflow.Parser{details, strip} {
			ps := p.PatchStream()
			var ops []mdflow.Patch
			for i := range len(src) {
				ops = append(ops, ps.Feed(src[i:i+1])...)
				if got, want := mdflow.ApplyPatches(append(ops, ps.Provisional()...)), p.HTML(src[:i+1]); got != want {
					t.Fatalf("preview %q: got %q want %q", src[:i+1], got, want)
				}
			}
			if got, want := mdflow.ApplyPatches(append(ops, ps.Finish()...)), p.HTML(src); got != want {
				t.Fatalf("replay %q: got %q want %q", src, got, want)
			}
		}
	}
}

func TestStripIsolatesDocumentState(t *testing.T) {
	p := parserWith(container.Spec{Name: "think", Policy: container.Strip})
	src := "<think>\n[id]: /hidden\n\n<think>\nhello\n</think>\n</think>\n\n[id]\n"
	if got := p.HTML(src); got != "<p>[id]</p>\n" {
		t.Error(got)
	}
}

func BenchmarkNestedContainers(b *testing.B) {
	p := mdflow.New(mdflow.WithExtensions(container.Reasoning))
	for _, row := range []struct {
		name string
		n    int
	}{{"64", 64}, {"128", 128}, {"256", 256}} {
		src := strings.Repeat("<think>\n", row.n) + "inner\n" + strings.Repeat("</think>\n", row.n)
		b.Run(row.name+"/HTML", func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				_ = p.HTML(src)
			}
		})
		b.Run(row.name+"/Positions", func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				for range p.EventsWithPositions(src) {
				}
			}
		})
	}
}

func TestDelimitedBlockOwnership(t *testing.T) {
	strip := parserWith(container.Spec{Name: "think", Policy: container.Strip})
	p := mdflow.New(mdflow.WithExtensions(container.Reasoning))
	for _, body := range []string{"<br>", "<div>note</div>", "<script>\n</think>\n</script>"} {
		src := "<think>\n" + body + "\n</think>\n\nAnswer.\n"
		if got := strip.HTML(src); got != "<p>Answer.</p>\n" {
			t.Errorf("%q: strip = %q", src, got)
		}
		want := "<details>\n<summary>think</summary>\n" + mdflow.HTML(body+"\n") + "</details>\n<p>Answer.</p>\n"
		if got := p.HTML(src); got != want {
			t.Errorf("%q: details = %q want %q", src, got, want)
		}
	}
	for _, prefix := range []string{"> ", "- ", "1. "} {
		pad := strings.NewReplacer("- ", "  ", "1. ", "   ").Replace(prefix)
		src := prefix + "<think>\n" + pad + "\t~~~\n" + pad + "</think>\n" + pad + "\t~~~\n" + pad + "private\n" + pad + "</think>\n\nAnswer.\n"
		if got := strip.HTML(src); strings.Contains(got, "private") || !strings.HasSuffix(got, "<p>Answer.</p>\n") {
			t.Errorf("%q: strip = %q", src, got)
		}
	}
	src := "- <think>\n  first\n\n  second\n  </think>\n- item\n"
	if got := p.HTML(src); !strings.Contains(got, "<li>item</li>") {
		t.Errorf("inner blank loosened parent: %q", got)
	}
}

func TestStripSharesLazyContinuationRules(t *testing.T) {
	p := parserWith(container.Spec{Name: "think", Policy: container.Strip})
	for _, src := range []string{
		"> <think>\n> first\nprivate\n> </think>\n\nAnswer\n",
		"- <think>\n  first\nprivate\n  </think>\n\nAnswer\n",
		"1. <think>\n   first\nprivate\n   </think>\n\nAnswer\n",
	} {
		got := p.HTML(src)
		if strings.Contains(got, "private") || strings.Contains(got, "think") || !strings.HasSuffix(got, "<p>Answer</p>\n") {
			t.Errorf("%q: got %q", src, got)
		}
	}
	for _, tc := range []struct{ body, answer, want string }{
		{"first", "# Answer", "<h1>Answer</h1>\n"},
		{"first\n", "Answer", "<p>Answer</p>\n"},
		{"~~~", "Answer", "<p>Answer</p>\n"},
	} {
		src := "> <think>\n> " + tc.body + "\n" + tc.answer + "\n"
		if got := p.HTML(src); !strings.HasSuffix(got, tc.want) {
			t.Errorf("%q: got %q", src, got)
		}
	}
}
