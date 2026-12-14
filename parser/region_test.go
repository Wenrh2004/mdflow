package parser

import "testing"

type undeclaredBlockRule struct{}

func (undeclaredBlockRule) Name() string { return "undeclared" }
func (undeclaredBlockRule) Open(*BlockState, Line) bool {
	return false
}

func TestBuiltInRulesAllowDirectRegions(t *testing.T) {
	if !New().AllowsDirectRegions() {
		t.Fatal("built-in block rules declare start bytes")
	}
}

func TestUndeclaredBlockRuleDisablesDirectRegions(t *testing.T) {
	rules := New()
	rules.AddLeafRule(undeclaredBlockRule{})
	if rules.AllowsDirectRegions() {
		t.Fatal("a block rule that does not declare start bytes must disable direct regions")
	}
}

func TestDirectRegionClassifiesPlainAndStructures(t *testing.T) {
	rules := New()
	kind, level, content := rules.ClassifyDocumentLine("## Chapter", false)
	if kind != RegionATX || level != 2 || content != "Chapter" {
		t.Fatalf("atx: kind=%d level=%d content=%q", kind, level, content)
	}
	if kind, _, _ := rules.ClassifyDocumentLine("Plain prose.", false); kind != RegionPlain {
		t.Fatalf("prose kind=%d", kind)
	}
	if kind, _, _ := rules.ClassifyDocumentLine("- item", false); kind != RegionMachine {
		t.Fatalf("list kind=%d", kind)
	}
	if kind, _, _ := rules.ClassifyDocumentLine("> quote", false); kind != RegionMachine {
		t.Fatalf("quote kind=%d", kind)
	}
	if kind, _, _ := rules.ClassifyDocumentLine("```", false); kind != RegionMachine {
		t.Fatalf("fence kind=%d", kind)
	}
	if kind, _, _ := rules.ClassifyDocumentLine("    code", false); kind != RegionMachine {
		t.Fatalf("indented code kind=%d", kind)
	}
	if !rules.RewritesParagraph("===") {
		t.Fatal("setext underline must rewrite the open paragraph")
	}
	if rules.RewritesParagraph("- item") {
		t.Fatal("a list marker must not rewrite the open paragraph")
	}
	// "-not" continues a paragraph; it is not a list and not a setext underline.
	if kind, _, _ := rules.ClassifyDocumentLine("-not a list", true); kind != RegionPlain {
		t.Fatalf("paragraph continuation kind=%d", kind)
	}
}
