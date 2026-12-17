package parser

import (
	"strings"
	"unicode/utf8"
)

// RegionLine is how one document-level line participates in a direct
// paragraph or ATX heading region.
type RegionLine uint8

const (
	// RegionPlain is paragraph text. Inside a paragraph it continues that
	// paragraph; at the start of a block it opens one.
	RegionPlain RegionLine = iota
	// RegionBlank separates paragraphs and produces no HTML of its own.
	RegionBlank
	// RegionATX is an ATX heading. Level and content are set.
	RegionATX
	// RegionMachine must be parsed by the line-driven block state machine.
	RegionMachine
)

// Compile rule declarations when building a rule set. Normal dispatch and region
// classification must not carry independent lists of the same markers.
type blockStartSet [4]uint64

func (set *blockStartSet) mayStart(indent int, first byte) bool {
	// Blank lines, indentation and non-ASCII padding need the rule's own
	// whitespace handling. Undeclared rules have every bit set.
	return first == 0 || indent >= 4 || set[first/64]&(uint64(1)<<(first%64)) != 0
}

type compiledInterruptor struct {
	start  blockStartSet
	block  blockParagraphInterruptor
	public ParagraphInterruptor
}

// regionIndex is the start-byte summary of every registered block rule.
type regionIndex struct {
	containers, leaves []blockStartSet
	interruptSet       blockStartSet
	interruptRules     []compiledInterruptor
	structural         [256]bool
	opaque             [256]bool
	rewrite            [256]bool
	rewriters          []ParagraphRewriter
	hashBlocked        bool
	anyByte            bool
}

func (idx *regionIndex) add(rule any) (set blockStartSet) {
	starter, ok := rule.(BlockStart)
	if !ok {
		idx.anyByte = true
		for i := range set {
			set[i] = ^uint64(0)
		}
		return set
	}
	_, isATX := rule.(atxHeadingRule)
	_, internal := rule.(blockParagraphInterruptor)
	_, interrupts := rule.(ParagraphInterruptor)
	rw, rewrites := rule.(ParagraphRewriter)
	if rewrites {
		idx.rewriters = append(idx.rewriters, rw)
	}
	for _, b := range starter.StartBytes() {
		set[b/64] |= uint64(1) << (b % 64)
		idx.structural[b] = true
		// An extension may implement only Open. Its starter is a possible
		// interruption even if it has no lazy-continuation predicate.
		if !internal && !interrupts && !rewrites {
			idx.opaque[b] = true
		}
		if b == '#' && !isATX {
			idx.hashBlocked = true
		}
		if rewrites {
			idx.rewrite[b] = true
		}
	}
	return set
}

func (idx *regionIndex) addInterruptor(rule any, set blockStartSet) {
	if b, ok := rule.(blockParagraphInterruptor); ok {
		idx.interruptRules = append(idx.interruptRules, compiledInterruptor{start: set, block: b})
	} else if p, ok := rule.(ParagraphInterruptor); ok {
		idx.interruptRules = append(idx.interruptRules, compiledInterruptor{start: set, public: p})
	} else {
		return
	}
	for i := range idx.interruptSet {
		idx.interruptSet[i] |= set[i]
	}
}

func (c *RuleSet) rebuildRegion() {
	idx := regionIndex{
		containers:     c.region.containers[:0],
		leaves:         c.region.leaves[:0],
		interruptRules: c.region.interruptRules[:0],
		rewriters:      c.region.rewriters[:0],
	}
	for _, rule := range c.containerRules {
		set := idx.add(rule)
		idx.containers = append(idx.containers, set)
		idx.addInterruptor(rule, set)
	}
	for _, rule := range c.leafRules {
		set := idx.add(rule)
		idx.leaves = append(idx.leaves, set)
		idx.addInterruptor(rule, set)
	}
	c.region = idx
}

// AllowsDirectRegions reports whether every block rule declared its start
// bytes. A rule that did not is treated as able to open on any byte, and
// direct paragraph or heading regions stay off so the rule is still offered
// every line.
func (c *RuleSet) AllowsDirectRegions() bool { return !c.region.anyByte }

// RegionStart reports how b participates in a direct region. structural is
// true when a registered block rule can open on b. rewrite is true when a
// following line starting with b might change the preceding paragraph.
// hashBlocked is true when some rule other than an ATX heading claims '#'.
func (c *RuleSet) RegionStart(b byte) (structural, rewrite, hashBlocked bool) {
	return c.region.structural[b], c.region.rewrite[b], c.region.hashBlocked
}

// PlainInline reports whether src has no inline construct, including a
// FastPathBypass rule that might match. The bytes can be written as literal
// text after HTML escaping.
func (c *RuleSet) PlainInline(src string) bool { return !c.inline.hasTrigger(src) }

// PlainLiteral reports whether src is plain inline text that can be copied
// into HTML. needsEscape is true when src contains '>' or '"', the only
// CommonMark HTML escapes that are not themselves inline triggers. NUL and
// ill-formed UTF-8 are not literal: the block normaliser rewrites them.
func (c *RuleSet) PlainLiteral(src string) (needsEscape, ok bool) {
	if !directSourceLine(src) || c.inline.hasTrigger(src) {
		return false, false
	}
	return strings.IndexByte(src, '>') >= 0 || strings.IndexByte(src, '"') >= 0, true
}

// PreservesSoftBreaks reports whether a newline inside a paragraph is always
// a soft break. A soft-break policy can delete that newline, so a multi-line
// paragraph then stays on the state machine.
func (c *RuleSet) PreservesSoftBreaks() bool { return c.inline.softBreakPolicy == nil }

// ClassifyDocumentLine reports how line participates in a direct region.
// inParagraph is true when a direct paragraph is already open. For RegionATX,
// level and content are the heading's. The line is at document level: no
// container prefix has been stripped.
func (c *RuleSet) ClassifyDocumentLine(line string, inParagraph bool) (kind RegionLine, level int, content string) {
	if !directSourceLine(line) {
		return RegionMachine, 0, ""
	}
	bl := newBlockLine(line)
	rest, indent, first := bl.leadRest()
	if rest.off >= len(rest.raw) {
		return RegionBlank, 0, ""
	}
	// Indented code cannot interrupt a paragraph. At the start of a block,
	// four columns of indentation are a code block.
	if first == 0 || (!inParagraph && indent >= 4) {
		return RegionMachine, 0, ""
	}
	if c.region.anyByte {
		return RegionMachine, 0, ""
	}
	if first == '#' && !c.region.hashBlocked {
		if indent <= 3 {
			if lvl, text, ok := parseATXHeadingText(rest.Text()); ok {
				return RegionATX, lvl, text
			}
		}
		return RegionPlain, 0, ""
	}
	if c.region.structural[first] {
		// A marker byte is not always that block: "-not" continues a paragraph,
		// while "- item" interrupts it. Rewriters (setext, tables) are not
		// paragraph text either.
		if inParagraph && !c.region.opaque[first] && !c.lineInterruptsLead(bl, indent, first) && !c.mightRewriteLead(bl, first) {
			return RegionPlain, 0, ""
		}
		return RegionMachine, 0, ""
	}
	return RegionPlain, 0, ""
}

// RewritesParagraph reports whether line would change the meaning of an open
// paragraph. The caller keeps one line of lookahead and, on true, hands the
// paragraph and this line to the state machine.
func (c *RuleSet) RewritesParagraph(line string) bool {
	if !directSourceLine(line) {
		return false
	}
	bl := newBlockLine(line)
	_, first := bl.lead()
	return c.mightRewriteLead(bl, first)
}

func (c *RuleSet) lineInterrupts(line blockLine) bool {
	indent, first := line.lead()
	return c.lineInterruptsLead(line, indent, first)
}

func (c *RuleSet) lineInterruptsLead(line blockLine, indent int, first byte) bool {
	if !c.region.interruptSet.mayStart(indent, first) {
		return false
	}
	var pub Line
	havePub := false
	for i := range c.region.interruptRules {
		it := &c.region.interruptRules[i]
		if !it.start.mayStart(indent, first) {
			continue
		}
		if it.block != nil {
			if it.block.interruptsParagraphBlockLine(line) {
				return true
			}
		} else {
			if !havePub {
				pub = line.public()
				havePub = true
			}
			if it.public.InterruptsParagraph(pub) {
				return true
			}
		}
	}
	return false
}

func (c *RuleSet) mightRewriteLead(line blockLine, first byte) bool {
	if first != 0 && !c.region.rewrite[first] {
		return false
	}
	if len(c.region.rewriters) == 0 {
		return false
	}
	pub := line.public()
	for _, rw := range c.region.rewriters {
		if rw.MightRewriteParagraph(pub) {
			return true
		}
	}
	return false
}

// directSourceLine reports whether line can be copied into HTML without the
// block normaliser. NUL and ill-formed UTF-8 change bytes, so those lines stay
// on the state machine.
func directSourceLine(line string) bool {
	return strings.IndexByte(line, 0) < 0 && utf8.ValidString(line)
}

var (
	_ BlockStart        = blockquoteRule{}
	_ BlockStart        = listRule{}
	_ BlockStart        = blankRule{}
	_ BlockStart        = setextHeadingRule{}
	_ BlockStart        = thematicBreakRule{}
	_ BlockStart        = atxHeadingRule{}
	_ BlockStart        = fenceRule{}
	_ BlockStart        = indentedCodeRule{}
	_ ParagraphRewriter = setextHeadingRule{}
)
