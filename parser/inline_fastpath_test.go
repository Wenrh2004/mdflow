package parser

import (
	"strings"
	"testing"

	"github.com/Wenrh2004/mdflow/token"
)

// bypassProbe's triggers are common prose bytes. They must not disable the
// no-markup fast path unless MightMatch says the leaf might match.
type bypassProbe struct{ matched int }

func (r *bypassProbe) Name() string     { return "bypass-probe" }
func (r *bypassProbe) Triggers() []byte { return []byte{'a', 'p', '.'} }
func (r *bypassProbe) MightMatch(src string) bool {
	return strings.Contains(src, "a@")
}
func (r *bypassProbe) Match(s *InlineState) bool {
	r.matched++
	if strings.HasPrefix(s.Src()[s.Pos():], "a@") {
		s.Emit(token.Inline{Node: token.Text, Text: "SEE"})
		s.Advance(len(s.Src()) - s.Pos())
		return true
	}
	return false
}

// underscoreProbe shares '_' with emphasis. Emphasis is not a bypass, so the
// byte must still disable the fast path. Match returns false so emphasis runs.
type underscoreProbe struct{ matched int }

func (r *underscoreProbe) Name() string           { return "underscore-probe" }
func (r *underscoreProbe) Triggers() []byte       { return []byte{'_'} }
func (r *underscoreProbe) MightMatch(string) bool { return false }
func (r *underscoreProbe) Match(*InlineState) bool {
	r.matched++
	return false
}

func TestFastPathBypassLeavesPlainProseAlone(t *testing.T) {
	probe := &bypassProbe{}
	shared := &underscoreProbe{}
	rules := New()
	rules.AddInlineRule(probe)
	rules.PrependInlineRule(shared)

	rules.Inline().Parse("plain prose.")
	if probe.matched != 0 || shared.matched != 0 {
		t.Fatalf("fast path called Match: prose=%d shared=%d", probe.matched, shared.matched)
	}

	out := rules.Inline().Parse("see a@b")
	if probe.matched == 0 || !hasText(out, "SEE") {
		t.Fatalf("candidate scan matched=%d tokens=%+v", probe.matched, out)
	}

	probe.matched = 0
	rules.Inline().Parse("*plain")
	if probe.matched == 0 {
		t.Fatal("an ordinary trigger did not scan bypass bytes")
	}

	shared.matched = 0
	rules.Inline().Parse("_")
	if shared.matched == 0 {
		t.Fatal("'_' is shared with emphasis, so the fast path must stay off")
	}
}

func TestFastPathBypassSurvivesClone(t *testing.T) {
	probe := &bypassProbe{}
	shared := &underscoreProbe{}
	rules := New()
	rules.AddInlineRule(probe)
	rules.PrependInlineRule(shared)
	cloned := rules.Clone()

	cloned.Inline().Parse("plain prose.")
	if probe.matched != 0 || shared.matched != 0 {
		t.Fatalf("cloned fast path called Match: prose=%d shared=%d", probe.matched, shared.matched)
	}
	out := cloned.Inline().Parse("a@b")
	if !hasText(out, "SEE") {
		t.Fatalf("cloned candidate scan = %+v", out)
	}
	shared.matched = 0
	cloned.Inline().Parse("_")
	if shared.matched == 0 {
		t.Fatal("cloned ruleset dropped the shared '_' trigger")
	}
}

func hasText(toks []token.Inline, want string) bool {
	for _, tok := range toks {
		if tok.Node == token.Text && strings.Contains(tok.Text, want) {
			return true
		}
	}
	return false
}
