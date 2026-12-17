package parser

import (
	"strings"
	"unicode/utf8"

	"github.com/Wenrh2004/mdflow/internal/drive"
	"github.com/Wenrh2004/mdflow/token"
)

// Block-level parsing: a line-driven state machine split into "state + rules".
//
//	BlockState                per-parse mutable state: container stack, at most
//	                          one open leaf, and an event buffer
//	ContainerRule / LeafRule  registrable rules (see config.go)
//
// Every incoming line does three things (phase 1 of CommonMark's appendix A):
//
//	1. matchPrefix    match the existing container prefixes; close what fails
//	2. open           try to open new containers
//	3. classify       hand the remainder to the leaf rules (paragraph catches all)
//
// The entire state is small enough to draw on a napkin, and that is precisely
// what makes streaming work: a closed block is never re-parsed, so appending
// input only ever touches the top of the stack. Incremental cost is O(new lines),
// not O(document).

// container is one frame of the container stack.
type container struct {
	node       token.Node
	marker     byte
	ordered    bool
	loose      bool // List: a confirmed blank-separated item/block
	separated  bool // List: previous item ended after a pending blank
	hasChild   bool // ListItem or quote-style custom container: a direct block has begun
	quoteBlank bool // quote-style custom container: a blank ended the marker paragraph
	pending    bool // ListItem: a blank may separate the next direct block/item
	descendant bool // ListItem: trailing blank escaped a nested list
	start      int
	indent     int // visual columns consumed by a ListItem prefix
	parentList int // ListItem: stable stack index of its owning List
	openEvent  int // List, item or quote-style custom container: index of its held OpenBlock event
	tag        token.Tag
	quoted     bool
	fallback   string
}

type openLeafKind uint8

const (
	leafOrdinary openLeafKind = iota
	leafFencedCode
	leafIndentedCode
	leafDiscarded
)

// openLeaf is the currently open leaf block: a paragraph, a fenced block, or an
// accumulating custom leaf (a table, a math block) buffering lines until it
// closes.
type openLeaf struct {
	lines        []string
	scratch      any // opaque per-leaf state a finaliser reads back; written once at open
	info         string
	fenceLen     int
	fenceIndent  int
	node         token.Node
	tag          token.Tag // CustomLeaf discriminator, and the accumulator's own marker
	fenceChar    byte
	kind         openLeafKind
	literal      bool // content is verbatim (a code fence, a math block)
	pendingBlank int  // trailing blank lines held by an indented code block
	blankFrom    int  // shallowest list-item depth affected by pending blanks
	context      token.InlineContext
}

func (lf *openLeaf) reset(node token.Node, tag token.Tag) {
	if len(lf.lines) > 0 {
		clear(lf.lines)
		lf.lines = lf.lines[:0]
	}
	lf.resetKeepLines(node, tag)
}

func (lf *openLeaf) resetKeepLines(node token.Node, tag token.Tag) {
	// Guard pointer clears to avoid unnecessary write barriers when the slot
	// holds no scratch or info string from the previous leaf.
	if lf.scratch != nil {
		lf.scratch = nil
	}
	if lf.info != "" {
		lf.info = ""
	}
	lf.fenceLen = 0
	lf.fenceIndent = 0
	lf.node = node
	lf.tag = tag
	lf.fenceChar = 0
	lf.kind = leafOrdinary
	lf.literal = false
	lf.pendingBlank = 0
	lf.blankFrom = -1
	lf.context = 0
}

// BlockState is the block state machine's mutable state. Rules read and write
// the container stack through it and emit events.
type BlockState struct {
	rules *RuleSet
	stack []container
	// Exclusive stack ends of adjacent, prefix-free container runs.
	// Matching a line skips an entire run, regardless of nesting depth.
	delimitedEnds []int
	discarding    bool      // this isolated block parser cannot emit into the parent
	leaf          *openLeaf // points at leafStore while open, else nil
	leafStore     openLeaf  // the single leaf slot: at most one leaf is open at a
	// time, so the whole document reuses one, and its lines
	// backing array with it
	seq    int
	events []token.BlockEvent
	held   []token.BlockEvent // events awaiting list layout or a quoted container's first child

	holdingQuote      bool
	holdingLists      bool
	listDepth         int
	references        referenceResolver
	document          *documentState
	positions         *blockSource
	listDefinitions   map[int]drive.ListDefinition
	speculativeInline bool
	previewTail       *previewTail // only on a compact patch snapshot
}

type previewTail struct {
	events int
	cursor any
}

func newBlockState(rules *RuleSet) *BlockState {
	return &BlockState{rules: rules, document: &documentState{}}
}

// Reset rewinds the state for reuse from a pool, keeping backing arrays while
// clearing every slot that could otherwise retain the consumed document.
func (s *BlockState) reset(rules *RuleSet) {
	s.rules = rules
	s.positions = nil
	s.listDefinitions = nil
	s.speculativeInline = false
	clear(s.stack)
	s.stack = s.stack[:0]
	s.delimitedEnds = s.delimitedEnds[:0]
	s.discarding = false
	s.leaf = nil
	s.leafStore.reset(0, token.NoTag)
	s.seq = 0
	clear(s.events)
	s.events = s.events[:0]
	clear(s.held)
	s.held = s.held[:0]
	s.holdingQuote = false
	s.holdingLists = false
	s.listDepth = 0
	s.references.reset()
	*s.document = documentState{}
}

// feedLine feeds one line (without its newline) and returns the block events it
// triggered.
//
// The returned slice reuses one backing array: the caller must consume it before
// the next feedLine/closeAll. Every driver in this package does exactly that,
// which buys us zero allocations per line.
func (s *BlockState) feedLine(raw string) []token.BlockEvent {
	line := newBlockLine(normalizeSourceLine(raw))
	if p := s.positions; p != nil {
		p.beginLine(raw, line.raw)
		p.rest = line
	}

	return s.feedBlockLine(line, len(raw))
}

// feedBlockLine accepts an already normalised line. Preserve its original
// column when a containing rule has consumed part of a tab stop.
func (s *BlockState) feedBlockLine(line blockLine, sourceBytes int) []token.BlockEvent {
	if len(s.events) > 0 {
		clear(s.events)
		s.events = s.events[:0]
	}
	s.references.input += int64(sourceBytes) + 1
	// A suppressed subtree still needs the block grammar (including fences
	// and list indentation), but its events and definitions stay isolated.
	if s.leaf != nil && s.leaf.kind == leafDiscarded {
		child := s.leaf.scratch.(*BlockState)
		rest, matched, _ := s.matchPrefix(line)
		if matched < len(s.stack) {
			if s.continuesParagraphLazily(rest, matched, child.leaf) {
				child.appendParagraphLine(rest.Text())
				return s.events
			}
			s.closeLeaf()
			s.closeContainersFrom(matched)
			s.continueLine(rest)
		} else {
			child.feedBlockLine(rest, len(rest.raw)-rest.off+int(rest.pad))
			if len(child.stack) == 0 {
				s.closeLeaf()
			}
		}
		return s.events
	}

	// Fenced code wins: while the container prefix still matches, the line is
	// either code or the closing fence.
	if s.leaf != nil && s.leaf.kind == leafFencedCode {
		rest, matched, _ := s.matchPrefix(line)
		if matched == len(s.stack) {
			if s.isClosingFence(rest) {
				s.CloseLeafIncludingLine()
			} else {
				text := stripIndentLine(rest, s.leaf.fenceIndent)
				s.leaf.lines = append(s.leaf.lines, text)
				if p := s.positions; p != nil {
					body := rest.consumeIndent(s.leaf.fenceIndent)
					p.appendLine(p.content(body, 0, len(text)))
				}
			}
			return s.events
		}
		s.closeLeaf()
		s.closeContainersFrom(matched)
		s.continueLine(rest)
		return s.events
	}

	// Indented code owns blank and sufficiently-indented continuation lines. A
	// non-matching line closes it and is classified once through the ordinary
	// block path below; no previously consumed input is revisited.
	if s.leaf != nil && s.leaf.kind == leafIndentedCode {
		rest, matched, blankFrom := s.matchPrefix(line)
		if matched < len(s.stack) {
			s.commitIndentedBlank()
			s.closeLeaf()
			s.closeContainersFrom(matched)
			s.continueLine(rest)
			return s.events
		}
		switch {
		case rest.blank():
			s.appendIndentedBlank(rest, blankFrom)
		case rest.leadingIndent() >= 4:
			s.appendIndentedLine(rest)
		default:
			s.commitIndentedBlank()
			s.closeLeaf()
			s.continueLine(rest)
		}
		return s.events
	}

	rest, matched, blankFrom := s.matchPrefix(line)
	if rest.blank() {
		s.noteBlankLine(blankFrom, matched)
		if top := s.top(); matched == len(s.stack) && top != nil && top.quoted && !top.hasChild {
			top.quoteBlank = true
		}
	}
	if matched < len(s.stack) {
		if s.continuesParagraphLazily(rest, matched, s.leaf) {
			if p := s.positions; p != nil {
				p.rest = rest
			}
			s.appendParagraphLine(rest.Text())
			return s.events
		}
		if c := &s.stack[matched]; c.quoted && !c.hasChild && !c.quoteBlank &&
			!rest.blank() && !s.lineInterruptsParagraph(rest) {
			s.continueLine(rest)
			return s.events
		}
		s.closeLeaf()
		s.closeContainersFrom(matched)
	}
	s.continueLine(rest)
	return s.events
}

// releaseEvents declares that the caller has finished consuming the batch most
// recently returned by feedLine or closeAll. It clears payload references while
// retaining the backing array for reuse; the returned batch must not be read
// after this call. Higher-level document drivers call it immediately after
// their synchronous consumer returns.
func (s *BlockState) releaseEvents() {
	if len(s.events) > 0 {
		clear(s.events)
		s.events = s.events[:0]
	}
}

// normalizeSourceLine applies CommonMark's mandatory U+0000 replacement and
// gives Go's byte-oriented string APIs a deterministic invalid-UTF-8 policy.
// strings.Map decodes one invalid unit at a time, so adjacent invalid bytes each
// become U+FFFD. The overwhelmingly common clean path returns raw unchanged.
func normalizeSourceLine(raw string) string {
	if strings.IndexByte(raw, 0) < 0 && utf8.ValidString(raw) {
		return raw
	}
	return strings.Map(func(r rune) rune {
		if r == 0 {
			return utf8.RuneError
		}
		return r
	}, raw)
}

// closeAll closes every open block at end of input and returns the final events.
func (s *BlockState) closeAll() []token.BlockEvent {
	if len(s.events) > 0 {
		clear(s.events)
		s.events = s.events[:0]
	}
	s.closeLeaf()
	s.closeContainersFrom(0)
	return s.events
}

// sealReferences declares that no later definition can appear. Document
// drivers call it only after closeAll has closed the final paragraph and
// registered every definition it contains.
func (s *BlockState) sealReferences() {
	s.references.seal()
	if s.document != nil {
		s.document.sealed = true
	}
}

func (s *BlockState) trailingEvents() []token.BlockEvent {
	s.releaseEvents()
	if p := s.positions; p != nil {
		p.synthetic = true
	}
	for _, closeDocument := range s.rules.documentClosers {
		closeDocument(s)
	}
	return s.events
}

// heldCount reports how many held events a streaming consumer can cache by
// position. An unresolved quoted container's open may turn into a blockquote
// in the snapshot, so it belongs to the volatile tail.
func (s *BlockState) heldCount() int {
	if s.holdingQuote {
		return s.top().openEvent
	}
	return len(s.held)
}

// referenceFingerprint versions provisional rendering with an order-independent
// hash of link reference definitions and registered extension kinds and keys.
func (s *BlockState) referenceFingerprint() uint64 {
	var sum uint64
	for label, def := range s.references.definitions {
		h := fnvHash(fnvHash(fnvHash(fnvOffset, label), def.destination), def.title)
		sum += h // summation is commutative, so map iteration order does not matter
	}
	if s.document != nil {
		for kind, entries := range s.document.definitions {
			h := fnvHash(fnvOffset, kind)
			for key := range entries {
				sum += fnvHash(h, key)
			}
		}
	}
	return sum
}

const (
	fnvOffset = 14695981039346656037
	fnvPrime  = 1099511628211
)

// fnvHash extends an FNV-1a hash with s and a trailing separator so that
// concatenation boundaries cannot collide (e.g. "ab"+"c" vs "a"+"bc").
func fnvHash(h uint64, s string) uint64 {
	for i := 0; i < len(s); i++ {
		h = (h ^ uint64(s[i])) * fnvPrime
	}
	return (h ^ 0xff) * fnvPrime
}

// startInline parses one closed leaf against this document's definitions. It
// returns a cursor only when the scan reaches a syntactically valid reference
// whose first definition may still appear later in the document.
func (s *BlockState) startInline(leaf token.Leaf) ([]token.Inline, *inlineCursor) {
	return s.appendInline(nil, leaf)
}

// appendInline is startInline that flattens the tokens into
// dst[:0], growing it only when it is too small, in the manner of
// strconv.AppendInt. A caller that consumes each leaf's tokens before parsing
// the next — a renderer, which is every render path — reuses one buffer for
// the whole document instead of allocating per leaf.
func (s *BlockState) appendInline(dst []token.Inline, leaf token.Leaf) ([]token.Inline, *inlineCursor) {
	if leaf.Literal || leaf.Content == "" {
		return nil, nil
	}
	switch leaf.Node {
	case token.Heading, token.Paragraph, token.CustomLeaf:
		tokens, cursor, _ := s.rules.inline.startContext(dst, leaf.Content, leaf.Context, &s.references, s.document, s.speculativeInline)
		return tokens, cursor
	default:
		return nil, nil
	}
}

// Total reports how many events have been emitted so far.
func (s *BlockState) total() int { return s.seq }

// atDocumentRest reports whether the next line is a new top-level block.
func (s *BlockState) atDocumentRest() bool {
	return len(s.stack) == 0 && s.leaf == nil && len(s.held) == 0 && !s.holdingLists && !s.holdingQuote
}

// ---- the three phases ----

// matchPrefix walks the container stack bottom-up, stripping matched prefixes.
func (s *BlockState) matchPrefix(line blockLine) (rest blockLine, matched, blankFrom int) {
	rest = line
	blankFrom = -1
	if line.blank() {
		blankFrom = 0
	}
	for i, group := 0, 0; i < len(s.stack); i++ {
		if s.stack[i].delimited() {
			matched = s.delimitedEnds[group]
			group++
			i = matched - 1
			continue
		}
		r, ok := continueContainer(&s.stack[i], rest)
		if !ok {
			return rest, i, blankFrom
		}
		rest = r
		if p := s.positions; p != nil && (s.stack[i].node == token.Blockquote || s.stack[i].quoted) {
			p.stack[i].End = p.line.stop
		}
		matched = i + 1
		if blankFrom < 0 && rest.blank() {
			blankFrom = matched
		}
	}
	return rest, matched, blankFrom
}

// continuesParagraphLazily reports whether a line whose container prefixes did
// not all match still belongs to the open paragraph. CommonMark permits that
// omission only for non-blank paragraph continuation text; a line that can
// start an interrupting block closes the unmatched containers instead.
func (s *BlockState) continuesParagraphLazily(line blockLine, matched int, leaf *openLeaf) bool {
	if leaf == nil || leaf.node != token.Paragraph || line.blank() {
		return false
	}
	// Once a list container matched but its current item did not, any valid
	// marker begins the next item (or a differently-delimited list). The usual
	// start-at-1 paragraph-interruption restriction no longer applies because
	// the missing ListItem prefix has already ended that item.
	if matched > 0 && matched < len(s.stack) &&
		s.stack[matched-1].node == token.List && s.stack[matched].node == token.ListItem {
		if _, ok := parseListMarkerLine(line); ok {
			return false
		}
	}
	return !s.lineInterruptsParagraph(line)
}

// lineInterruptsParagraph reports whether any registered container or leaf
// rule would start an interrupting block on line. It is pure: it never calls
// Open.
func (s *BlockState) lineInterruptsParagraph(line blockLine) bool {
	return s.rules.lineInterrupts(line)
}

// blockParagraphInterruptor is the built-ins' spelling of ParagraphInterruptor
// on the internal blockLine, which carries a partly consumed tab as well as the
// column; it saves them materialising a Line per probe.
type blockParagraphInterruptor interface {
	interruptsParagraphBlockLine(blockLine) bool
}

// continueContainer decides whether an open container continues on this line.
func continueContainer(c *container, line blockLine) (blockLine, bool) {
	switch {
	case c.node == token.Blockquote || c.quoted:
		return stripBlockquoteMarkerLine(line)
	case c.node == token.List:
		return line, true // the list container itself consumes no prefix
	case c.node == token.ListItem:
		if line.blank() {
			return line, c.hasChild
		}
		if line.leadingIndent() < c.indent {
			return line, false
		}
		rest := line.consumeIndent(c.indent)
		return rest, true
	}
	return line, true
}

// continueLine runs phases two and three: open as many containers as possible,
// then classify the remainder as a leaf.
func (s *BlockState) continueLine(rest blockLine) {
	if p := s.positions; p != nil {
		p.rest = rest
	}
	// A multi-line leaf that owns its own terminator (a table's body rows, a
	// math block's contents) claims the line before any rule gets a say. The
	// handlers come from RuleSet, so the core loop needs no knowledge of them.
	if s.leaf != nil && len(s.rules.continuations) > 0 {
		pub := rest.public()
		for _, fn := range s.rules.continuations {
			if fn(s, pub) {
				return
			}
		}
	}

	// Every container opened below re-asks whether the remainder is a thematic
	// break. Rescanning the remainder each time is quadratic in nesting depth
	// (`- - - … x`), so the suffix that could still qualify is found once per
	// raw line and every earlier remainder is rejected without a scan.
	raw := rest.raw
	tbFrom := thematicSuffixStart(raw)
	var indent int
	var first byte
	haveLead := false
	for {
		haveLead = false
		if rest.raw != raw {
			raw = rest.raw
			tbFrom = thematicSuffixStart(raw)
		}
		if rest.blank() || (rest.off >= tbFrom && isThematicBreakBlockLine(rest)) {
			break // a thematic break outranks a list marker
		}
		opened := false
		// A list with no current item can only accept another list marker.
		// Close it before other container rules consider the line at its parent.
		if top := s.top(); top != nil && top.node == token.List {
			if _, ok := parseListMarkerLine(rest); !ok {
				s.closeContainersFrom(len(s.stack) - 1)
			}
		}
		indent, first = rest.lead()
		haveLead = true
		for i, cr := range s.rules.containerRules {
			if !s.rules.region.containers[i].mayStart(indent, first) {
				continue
			}
			if r, ok := openContainerRule(cr, s, rest); ok {
				rest = r
				if p := s.positions; p != nil {
					p.rest = rest
				}
				opened = true
				break
			}
		}
		if !opened {
			break
		}
	}

	// Dangling list: a List on top means the current item already closed.
	if top := s.top(); top != nil && top.node == token.List && !rest.blank() {
		s.closeLeaf()
		s.closeContainersFrom(len(s.stack) - 1)
	}

	if !haveLead {
		indent, first = rest.lead()
	}
	for i, lr := range s.rules.leafRules {
		if s.rules.region.leaves[i].mayStart(indent, first) && openLeafRule(lr, s, rest) {
			return
		}
	}
	openLeafRule(s.rules.paragraph, s, rest)
}

var (
	blockquoteStartBytes = []byte{'>'}
	listStartBytes       = []byte("-*+0123456789")
	setextStartBytes     = []byte{'=', '-'}
	thematicStartBytes   = []byte{'-', '*', '_'}
	atxStartBytes        = []byte{'#'}
	fenceStartBytes      = []byte{'`', '~'}
)

func (blockquoteRule) StartBytes() []byte    { return blockquoteStartBytes }
func (listRule) StartBytes() []byte          { return listStartBytes }
func (blankRule) StartBytes() []byte         { return nil }
func (setextHeadingRule) StartBytes() []byte { return setextStartBytes }
func (thematicBreakRule) StartBytes() []byte { return thematicStartBytes }
func (atxHeadingRule) StartBytes() []byte    { return atxStartBytes }
func (fenceRule) StartBytes() []byte         { return fenceStartBytes }
func (indentedCodeRule) StartBytes() []byte  { return nil }
