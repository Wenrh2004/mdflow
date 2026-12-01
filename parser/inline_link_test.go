package parser

import (
	"slices"
	"testing"

	"github.com/Wenrh2004/mdflow/token"
)

type linkLabelProbe struct {
	seen []bool
}

func (*linkLabelProbe) Name() string     { return "link_label_probe" }
func (*linkLabelProbe) Triggers() []byte { return []byte{'@'} }
func (r *linkLabelProbe) Match(s *InlineState) bool {
	r.seen = append(r.seen, s.IsInLinkLabel())
	return false
}

func TestIsInLinkLabel(t *testing.T) {
	rules := New()
	probe := new(linkLabelProbe)
	rules.AddInlineRule(probe)

	const src = "@ [@] @ ![@] @ [[inner](url) @] @"
	rules.Inline().Parse(src)
	if want := []bool{false, true, false, true, false, true, false}; !slices.Equal(probe.seen, want) {
		t.Errorf("IsInLinkLabel at each @ in %q: got %v, want %v", src, probe.seen, want)
	}
}

func TestPointyLinkDestinationRejectsLineEndingAndEscapedClose(t *testing.T) {
	rules := New().Inline()
	for _, src := range []string{
		"[link](<foo\nbar>)",
		"[link](<foo\\>)",
	} {
		for _, inline := range rules.Parse(src) {
			if inline.Node == token.Link {
				t.Fatalf("Parse(%q) unexpectedly produced link token %#v", src, inline)
			}
		}
	}
}
