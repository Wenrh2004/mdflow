package ai_test

import (
	"strings"
	"testing"

	"github.com/Wenrh2004/mdflow/ai"
	"github.com/Wenrh2004/mdflow/extension/citation"
	"github.com/Wenrh2004/mdflow/extension/container"
	"github.com/Wenrh2004/mdflow/parser"
)

func TestReasoningCannotCaptureFollowingCitation(t *testing.T) {
	const src = "A <think>output starts with [</think> Answer [1].\n\n"
	const want = "<p>A <details><summary>think</summary>output starts with [</details> Answer <sup class=\"citation\" data-index=\"1\">1</sup>.</p>\n"
	p := ai.New()
	s := p.Stream()
	got := s.Feed(src)
	if label, blocked := s.Blocked(); blocked {
		t.Errorf("citation blocked on %q", label)
	}
	if got != want || s.Finish() != "" || p.HTML(src) != want {
		t.Errorf("Feed = %q, HTML = %q, want %q", got, p.HTML(src), want)
	}
}

func TestStripReusesCitationLookahead(t *testing.T) {
	r := parser.New()
	citation.Syntax(r)
	container.New(container.Spec{Name: "think", Policy: container.Strip}).Rules(r)
	for _, n := range []int{64, 256, 1024} {
		src := strings.Repeat("<think>【1†</think>", n) + "answer"
		got, work := r.Inline().ParseWork(src)
		if len(got) != 1 || got[0].Text != "answer" {
			t.Fatalf("unexpected output: %v", got)
		}
		if work > 5*len(src) {
			t.Fatalf("work %d for %d bytes: hidden citations rescanned the suffix", work, len(src))
		}
	}
}
