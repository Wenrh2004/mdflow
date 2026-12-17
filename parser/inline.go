package parser

import (
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/Wenrh2004/mdflow/token"
)

// token.Inline parsing: a rule registry plus per-parse state.
//
//	InlineRules  trigger byte -> rules, plus a post-processing chain
//	InlineState   per-parse mutable state (source, cursor, item sequence)
//	InlineRule    one rule per construct (escape / code span / link / emphasis / ...)
//
// The algorithm is CommonMark's two passes: a linear scan producing settled
// tokens and pending delimiter runs, then a second pass (emphasisPost) that
// pairs `*`/`_` runs into <em>/<strong> using a delimiter stack.

// InlineRules is immutable once built and safe to share across goroutines.
//
// statePool recycles InlineState (including its scratch arrays), so a document
// with hundreds of leaf blocks shares a handful of buffers instead of
// allocating per block. fixedTriggers stops the scanner unconditionally.
// A [TriggerFinder] supplies the remaining candidate offsets on demand.
// blocksFastPath and bypass decide whether the entire leaf can skip parsing.
type InlineRules struct {
	rules            [256][]InlineRule // dense: indexed per input byte on the hot loop
	post             []inlinePost
	fixedTriggers    [256]bool
	finder           TriggerFinder
	blocksFastPath   [256]uint8
	bypass           []FastPathBypass
	emphasisFlanking EmphasisFlanking
	emphasisPolicy   EmphasisPolicy
	softBreakPolicy  SoftBreakPolicy
	statePool        sync.Pool
}

// Parse turns leaf-block text into a flat inline token stream.
func (p *InlineRules) Parse(src string) []token.Inline {
	out, _ := p.parseContext(src, 0)
	return out
}

// ParseContext is Parse with structural context supplied by the block phase.
// Fragment parsing should normally use Parse, whose context is empty.
func (p *InlineRules) ParseContext(src string, context token.InlineContext) []token.Inline {
	out, _ := p.parseContext(src, context)
	return out
}

// parse is Parse with a deterministic work count for delimiter and bracket
// processing. The public entry point is [InlineRules.ParseWork].
func (p *InlineRules) parse(src string) ([]token.Inline, int) {
	return p.parseContext(src, 0)
}

// ParseWork parses src and returns its inline tokens together with a
// deterministic work count for delimiters, brackets and rule scans. A rule
// in another module can check complexity independently of machine speed:
// feed a growing pathological input through a rule-enabled InlineRules and
// assert the count stays linear in input size. References are treated as
// sealed, so an undefined label resolves to literal text rather than pausing.
func (p *InlineRules) ParseWork(src string) ([]token.Inline, int) {
	return p.parse(src)
}

func (p *InlineRules) parseContext(src string, context token.InlineContext) ([]token.Inline, int) {
	refs := referenceResolver{sealed: true}
	out, cursor, work := p.startContext(nil, src, context, &refs, nil, false)
	if cursor == nil {
		return out, work
	}
	out, complete := cursor.Resume()
	if !complete {
		panic("mdflow/parser: sealed fragment left an unresolved reference")
	}
	return out, work
}

// startContext scans once until completion or the first reference whose
// definition is not known yet. Only the latter case allocates an inlineCursor;
// ordinary leaves retain the same pooled-state fast path as Parse.
func (p *InlineRules) startContext(
	dst []token.Inline,
	src string,
	context token.InlineContext,
	refs *referenceResolver,
	document *documentState,
	speculative bool,
) ([]token.Inline, *inlineCursor, int) {
	// Fast path: most prose contains no inline trigger byte at all. Emit a
	// single text token aliasing src (zero copy) and skip the item sequence,
	// delimiter pairing and flattening machinery entirely. Escaping remains the
	// renderer's job. Bytes owned only by a FastPathBypass rule do not force
	// this path; MightMatch does, when the leaf might actually match.
	if !p.hasTrigger(src) {
		src = strings.TrimRight(src, " \t")
		if src == "" {
			return nil, nil, 0
		}
		return append(dst[:0], token.Inline{Node: token.Text, Text: src}), nil, 0
	}

	s := p.acquireInlineState(src, context, refs, document)
	s.speculative = speculative
	if !runInlineState(s) {
		return nil, &inlineCursor{state: s}, s.work
	}
	out, work := finishInlineState(s, dst)
	return out, nil, work
}

// acquireInlineState checks a state out of the pool. Scratch buffers keep their
// capacity. Every other field is set here, so residue from the previous leaf
// cannot survive — parsedTextStarts is keyed by token address and must not
// outlive the parse that created it.
func (p *InlineRules) acquireInlineState(src string, context token.InlineContext, refs *referenceResolver, document *documentState) *InlineState {
	s, _ := p.statePool.Get().(*InlineState)
	if s == nil {
		s = &InlineState{}
	}
	next := len(src)
	if p.finder != nil {
		next = -1
	}
	s.inlineScalars = inlineScalars{
		nextTrigger:   next,
		head:          noInlineIndex,
		tail:          noInlineIndex,
		delimiterHead: noInlineIndex,
		delimiterTail: noInlineIndex,
		bracketTop:    noInlineIndex,
		inactiveLinks: noInlineIndex,
		imageBangAt:   noInlineIndex,
		autolink:      autolinkScanCache{close: noInlineIndex},
		textFrom:      -1,
		context:       context,
	}
	s.src = src
	// Guard pointer writes to skip redundant GC write barriers on pooled states.
	if s.parser != p {
		s.parser = p
	}
	if len(s.items) > 0 {
		clear(s.items)
		s.items = s.items[:0]
	}
	s.delimiters = s.delimiters[:0]
	s.brackets = s.brackets[:0]
	s.bareLinkEnds = s.bareLinkEnds[:0]
	s.backticks.frontier = 0
	if len(s.backticks.byLength) > 0 {
		clear(s.backticks.byLength)
	}
	s.text = s.text[:0]
	if len(s.memos) > 0 {
		clear(s.memos)
		s.memos = s.memos[:0]
	}
	if s.refs != refs {
		s.refs = refs
	}
	if s.document != document {
		s.document = document
	}
	if s.positions != nil {
		s.positions = nil
	}
	if s.parsedTextStarts != nil {
		s.parsedTextStarts = nil
	}
	if s.pending != (pendingReference{}) {
		s.pending = pendingReference{}
	}
	if s.spanScan != nil {
		s.spanScan = nil
	}
	return s
}

// Keep the fixed-trigger check inlinable for dense markup. A stale candidate
// must be refreshed before rule dispatch so a hidden span can share the search.
func (s *InlineState) literalEnd() int {
	if s.pos <= s.nextTrigger && s.parser.fixedTriggers[s.src[s.pos]] {
		return s.pos
	}
	return s.scanLiteral()
}

func (s *InlineState) scanLiteral() int {
	if s.pos > s.nextTrigger {
		next, work := s.parser.finder.NextTrigger(s.src, s.pos)
		s.work += work
		s.nextTrigger = max(s.pos, min(next, len(s.src)))
	}
	fixed := &s.parser.fixedTriggers
	end := s.pos
	for end < s.nextTrigger && !fixed[s.src[end]] {
		end++
	}
	return end
}

func runInlineState(s *InlineState) bool {
	if s.waiting && !s.resumePending() {
		return false
	}
	rules := &s.parser.rules
	for s.pos < len(s.src) {
		if end := s.literalEnd(); end > s.pos {
			s.addSource(s.pos, end)
			s.pos = end
			continue
		}
		matched := false
		for _, r := range rules[s.src[s.pos]] {
			if r.Match(s) {
				matched = true
				break
			}
		}
		if s.waiting {
			return false
		}
		if !matched {
			s.addSource(s.pos, s.pos+1)
			s.pos++
		}
	}
	return true
}

// finishInlineState completes a scan, flattening its tokens into dst[:0] (a
// fresh slice when dst is nil).
func finishInlineState(s *InlineState, dst []token.Inline) ([]token.Inline, int) {
	s.trimTrailingWhitespace()
	s.flush()
	for _, pp := range s.parser.post {
		s.work += pp.process(s)
	}
	if p := s.positions; p != nil {
		p.flatten(s)
	}
	out := flattenItems(s, dst)
	if s.hasTextBoundary {
		out = slices.DeleteFunc(out, func(tok token.Inline) bool { return tok.Node == textBoundary })
	}
	work := s.work
	// Safe to recycle: `out`'s tokens and their strings do not alias s.items or
	// s.text (text was copied out by flush). A recursive call during the scan
	// took a different instance from the pool.
	releaseInlineState(s)
	return out, work
}

func releaseInlineState(s *InlineState) {
	parser := s.parser
	s.src = ""
	s.context = 0
	s.refs = nil
	s.document = nil
	if pos := s.positions; pos != nil {
		pos.reset()
		s.spareSource, s.positions = pos, nil
	}
	s.parsedTextStarts = nil
	s.speculative = false
	s.waiting = false
	s.sealLocal = false
	s.pending = pendingReference{}
	// The arena is pooled, but its finished tokens may point into a very large
	// leaf source. Clear the used entries before retaining the backing array so
	// a resolved reference suffix does not stay live solely through the pool.
	clear(s.items)
	s.items = s.items[:0]
	s.resetMemos()
	parser.statePool.Put(s)
}

// inlineCursor is a single-pass inline scan paused at an unresolved reference.
// Resume performs one cached-key lookup and continues in place when a matching
// definition appears or the document's definitions become sealed.
type inlineCursor struct {
	state *InlineState
}

// Resume advances the cursor. complete is false only while the same normalised
// reference key remains undefined and the document is still open.
func (c *inlineCursor) Resume() (tokens []token.Inline, complete bool) {
	if c == nil || c.state == nil {
		return nil, true
	}
	if c.state.positions != nil {
		if !runPositionedInline(c.state) {
			return nil, false
		}
	} else if !runInlineState(c.state) {
		return nil, false
	}
	tokens, _ = finishInlineState(c.state, nil)
	c.state = nil
	return tokens, true
}

// Release abandons a paused cursor and returns its scratch to the parser pool.
// It is safe to call after completion and more than once.
func (c *inlineCursor) Release() {
	if c == nil || c.state == nil {
		return
	}
	releaseInlineState(c.state)
	c.state = nil
}

// PendingLabel returns the normalised reference label this cursor is paused on,
// and whether it is paused at all. A streaming caller uses it to report what
// the committed stream is currently withholding output behind.
func (c *inlineCursor) PendingLabel() (label string, ok bool) {
	if c == nil || c.state == nil || !c.state.waiting {
		return "", false
	}
	return c.state.pending.key, true
}

// ForceLiteral resumes the cursor as if the document were already sealed: the
// pending reference — and any further undefined reference in the same leaf —
// becomes literal text, and the scan runs to completion. It does not seal the
// shared resolver, so forward definitions elsewhere in the document keep
// resolving. It is the streaming seal-undefined policy's resolution step, and
// like Resume it returns complete=true once finished.
func (c *inlineCursor) ForceLiteral() (tokens []token.Inline, complete bool) {
	if c == nil || c.state == nil {
		return nil, true
	}
	c.state.sealLocal = true
	return c.Resume()
}

// cloneFor snapshots a paused cursor against a cloned BlockState. It is used
// by Stream.Provisional so speculative definitions and memo frontiers never
// mutate the live incremental session.
func (c *inlineCursor) cloneFor(block *BlockState) *inlineCursor {
	if c == nil || c.state == nil {
		return nil
	}
	source := c.state
	cloned := *source
	cloned.spareSource = nil
	if source.positions != nil {
		cloned.positions = source.positions.clone()
	}
	cloned.items = append([]inlineItem(nil), source.items...)
	cloned.delimiters = append([]delimiter(nil), source.delimiters...)
	cloned.brackets = append([]bracket(nil), source.brackets...)
	cloned.text = append([]byte(nil), source.text...)
	cloned.parsedTextStarts = maps.Clone(source.parsedTextStarts)
	// Rebuild the lexical index only if the remaining input has overlapping links.
	cloned.bareLinkEnds = nil
	cloned.backticks = source.backticks.clone()
	cloned.memos = append([]inlineMemoSlot(nil), source.memos...)
	for i := range cloned.memos {
		cloned.memos[i].value = cloned.memos[i].value.CloneInlineMemo()
	}
	if block == nil {
		cloned.refs = nil
		cloned.document = nil
	} else {
		cloned.refs = &block.references
		cloned.document = block.document
	}
	return &inlineCursor{state: &cloned}
}

// IsTrigger reports whether b can start an inline rule. The rule may still
// decline after inspecting the rest of the input.
func (p *InlineRules) IsTrigger(b byte) bool { return len(p.rules[b]) != 0 }

// hasTrigger reports whether src must take the slow inline scanner.
// Ordinary trigger bytes do. A FastPathBypass rule's bytes do not, unless
// its MightMatch says the leaf might contain a match.
func (p *InlineRules) hasTrigger(src string) bool {
	tbl := &p.blocksFastPath
	i := 0
	for ; i+3 < len(src); i += 4 {
		if tbl[src[i]]|tbl[src[i+1]]|tbl[src[i+2]]|tbl[src[i+3]] != 0 {
			return true
		}
	}
	for ; i < len(src); i++ {
		if tbl[src[i]] != 0 {
			return true
		}
	}
	for _, rule := range p.bypass {
		if rule.MightMatch(src) {
			return true
		}
	}
	return false
}

// InlineMemo is mutable rule scratch scoped to one inline parse.
//
// CloneInlineMemo must return a deeply independent copy: Stream.Provisional
// resumes a cloned inline cursor, and any slices, maps, or pointers shared with
// the live cursor would let a tentative parse corrupt later committed output.
// Requiring this method in Memo's initializer type makes clone support a
// compile-time part of every memo implementation rather than an optional
// runtime convention.
type InlineMemo interface {
	CloneInlineMemo() InlineMemo
}

type inlineScalars struct {
	pos           int
	nextTrigger   int // next sparse start, retained while awaiting a reference
	head          int
	tail          int
	delimiterHead int
	delimiterTail int
	bracketTop    int
	inactiveLinks int
	imageBangAt   int
	autolink      autolinkScanCache
	imageDepth    int
	work          int
	// Pending text is either one borrowed source span or an owned buffer.
	// A negative textFrom selects the buffer for transformed or disjoint text.
	textFrom, textEnd int
	context           token.InlineContext
	waiting           bool
	// sealLocal forces an unresolved reference in this one parse to fall back to
	// literal text, exactly as a sealed document would, without touching the
	// shared resolver. It is how the streaming seal-undefined policy resolves a
	// blocked cursor early while forward definitions elsewhere still work.
	sealLocal       bool
	hasTextBoundary bool
	speculative     bool
	strongOpens     uint8 // saturates at 2 to guard flattenNestedStrong
}

// InlineState is one inline parse's mutable state.
type InlineState struct {
	inlineScalars
	src          string
	parser       *InlineRules
	items        []inlineItem // append-only arena addressed by stable integer indices
	delimiters   []delimiter  // append-only delimiter-stack arena
	brackets     []bracket
	bareLinkEnds []int
	backticks    backtickScanCache
	text         []byte
	memos        []inlineMemoSlot
	refs         *referenceResolver
	document     *documentState
	positions    *inlineSource
	spareSource  *inlineSource // cleared scratch between positioned leaves
	// A text token returned by Parse can start after suppressed source syntax.
	// Its address identifies that split when a rule passes the slice to EmitAll.
	parsedTextStarts map[*token.Inline]bool
	pending          pendingReference
	spanScan         *spanScan // only set on an isolated scan of a hidden span
}

type inlineMemoSlot struct {
	value InlineMemo
	key   token.Tag
}

const noInlineIndex = -1

// Src returns the string being parsed.
func (s *InlineState) Src() string { return s.src }

// Pos returns the current scan offset.
func (s *InlineState) Pos() int { return s.pos }

// AtImageOpener reports whether Pos is at the '[' of an active image opener.
func (s *InlineState) AtImageOpener() bool { return s.imageBangAt == s.pos }

// IsInLinkLabel reports whether a link or image opener is on the bracket stack,
// including inactive link openers.
func (s *InlineState) IsInLinkLabel() bool { return s.bracketTop != noInlineIndex }

// Context reports structural facts supplied by the block phase for this leaf.
// It is empty for standalone fragment parsing and recursive extension parses.
func (s *InlineState) Context() token.InlineContext { return s.context }

// Speculative reports whether this leaf is being parsed for a speculative
// provisional snapshot.
func (s *InlineState) Speculative() bool { return s.speculative }

// Memo returns mutable scratch scoped to this inline parse. Rules use a private
// tag as the key and provide an initializer for the first access; passing a nil
// initializer reads without creating a slot. The value must implement
// InlineMemo, whose deep-clone contract keeps provisional and live cursors
// isolated. Values are discarded before the state returns to the pool, so
// neither source data nor rule state crosses a parse boundary.
func (s *InlineState) Memo(key token.Tag, init func() InlineMemo) InlineMemo {
	if key == token.NoTag {
		panic("mdflow/parser: inline memo key must be a private tag")
	}
	return s.memo(key, init)
}

// NoTag is reserved for the parser's own span stack. The public API above
// rejects it, so extensions cannot overwrite that state.
func (s *InlineState) memo(key token.Tag, init func() InlineMemo) InlineMemo {
	for i := range s.memos {
		if s.memos[i].key == key {
			return s.memos[i].value
		}
	}
	if init == nil {
		return nil
	}
	value := init()
	s.memos = append(s.memos, inlineMemoSlot{key: key, value: value})
	return value
}

func (s *InlineState) resetMemos() {
	for i := range s.memos {
		s.memos[i] = inlineMemoSlot{}
	}
	s.memos = s.memos[:0]
}

// Advance moves the scan offset forward by n bytes.
func (s *InlineState) Advance(n int) { s.pos += n }

// Suppress skips n source bytes without emitting them. Unlike Advance, it
// keeps adjacent text in separate tokens with disjoint source ranges.
func (s *InlineState) Suppress(n int) {
	s.flush()
	if s.tail != noInlineIndex && s.items[s.tail].tok.Node != textBoundary {
		s.appendItem(inlineItem{tok: token.Inline{Node: textBoundary}})
		s.hasTextBoundary = true
	}
	s.Advance(n)
}

// AddWork adds n to this parse's deterministic work count. A rule whose match
// scans more than a constant number of bytes should report that span, so its
// cost becomes visible to the complexity-regression seam ([InlineRules.ParseWork]).
// This is how an extension scanner is held to the same linearity standard the
// built-ins meet: n is a step or byte count, never wall-clock time.
func (s *InlineState) AddWork(n int) { s.work += n }

// AddText folds literal text into the pending text token.
func (s *InlineState) AddText(t string) {
	s.materializeText()
	s.text = append(s.text, t...)
}

// AddByte folds one literal byte into the pending text token.
func (s *InlineState) AddByte(b byte) {
	s.materializeText()
	s.text = append(s.text, b)
}

func (s *InlineState) materializeText() {
	if s.textFrom < 0 {
		return
	}
	s.text = append(s.text, s.src[s.textFrom:s.textEnd]...)
	s.textFrom = -1
}

func (s *InlineState) addSource(from, to int) {
	switch {
	case s.textFrom >= 0 && s.textEnd == from:
		s.textEnd = to
	case s.textFrom < 0 && len(s.text) == 0:
		s.textFrom, s.textEnd = from, to
	default:
		s.AddText(s.src[from:to])
	}
}

// Emit settles the pending text, then appends one finished token.
func (s *InlineState) Emit(tok token.Inline) {
	s.flush()
	s.observeSettledToken(tok)
	s.appendItem(inlineItem{tok: tok})
}

// EmitAll appends a run of finished tokens. Adjacent literal text coalesces.
// Slices returned by Parse preserve text boundaries at suppressed syntax.
func (s *InlineState) EmitAll(toks []token.Inline) {
	s.flush()
	for i, t := range toks {
		if s.parsedTextStarts[&toks[i]] {
			s.appendItem(inlineItem{tok: token.Inline{Node: textBoundary}})
			s.hasTextBoundary = true
		}
		s.observeSettledToken(t)
		s.appendItem(inlineItem{tok: t})
	}
}

// Parse recursively parses a substring with the same rule set.
// To preserve text boundaries at suppressed syntax, pass the returned slice
// directly to EmitAll. Do not copy or append the tokens into a new slice first.
func (s *InlineState) Parse(sub string) []token.Inline {
	var tokens []token.Inline
	if s.positions != nil {
		tokens = s.parsePositionedSub(sub)
	} else {
		tokens = s.parser.Parse(sub)
	}
	// The recursive parse has already coalesced contiguous text. Adjacent text
	// tokens in its result therefore mark an actual source boundary.
	for i := 1; i < len(tokens); i++ {
		if tokens[i-1].Node == token.Text && tokens[i].Node == token.Text {
			if s.parsedTextStarts == nil {
				s.parsedTextStarts = make(map[*token.Inline]bool)
			}
			s.parsedTextStarts[&tokens[i]] = true
		}
	}
	return tokens
}

func (s *InlineState) flush() {
	var text string
	if s.textFrom >= 0 {
		text = s.src[s.textFrom:s.textEnd]
	} else if len(s.text) != 0 {
		text = string(s.text)
	}
	if text != "" {
		s.appendItem(inlineItem{tok: token.Inline{Node: token.Text, Text: text}})
	}
	if p := s.positions; p != nil {
		p.flush(s, len(s.items)-1, len(text))
	}
	s.text = s.text[:0]
	s.textFrom = -1
}

// Tabs are trimmed but never count toward the two-space hard break.
func (s *InlineState) trimTrailingWhitespace() int {
	if s.textFrom >= 0 {
		n, spaces := trimInlineSpace(s.src[s.textFrom:s.textEnd])
		s.textEnd = s.textFrom + n
		return spaces
	}
	n, spaces := trimInlineSpace(s.text)
	s.text = s.text[:n]
	return spaces
}

func trimInlineSpace[T string | []byte](text T) (end, spaces int) {
	end = len(text)
	for end > 0 && text[end-1] == ' ' {
		end--
	}
	spaces = len(text) - end
	for end > 0 && (text[end-1] == ' ' || text[end-1] == '\t') {
		end--
	}
	return end, spaces
}

// addDelimiter records a pending emphasis run for the pairing pass.
//
// The literal fallback string is deliberately not materialised here: most runs
// are either consumed by a pair or are short, so only genuinely leftover runs
// materialise in flattenItems.
func (s *InlineState) addDelimiter(ch byte, n int, canOpen, canClose bool) {
	s.addDelimiterRun(ch, n, canOpen, canClose, token.NoTag, true)
}

// MarkDelimiter records the n-byte run at Pos as a delimiter that pairs into
// tag, using the same flanking rules and delimiter stack as emphasis. The run
// must be n copies of one byte. Any byte other than '_' is classified like
// '*'. A run that can neither open nor close is literal text.
//
// EmphasisFlanking is only consulted for '*' and '_', which is the set that
// callback is specified to see. An extended delimiter such as '~' uses the
// default flanking rules even when a hook is installed.
//
// speculativeClose reports whether an opener that is still unmatched at the
// end of a speculative parse may cover the remainder. Strikethrough sets it
// for `~~` and leaves a single `~` unset, so a half-typed subscript does not
// flash as <del>. A run that pairing only partly consumes also loses it, so
// `~~bold~` does not wrap the leftover tilde in a second <del>.
func (s *InlineState) MarkDelimiter(n int, tag token.Tag, speculativeClose bool) {
	ch := s.src[s.pos]
	var canOpen, canClose bool
	if flanking := s.parser.emphasisFlanking; flanking != nil && (ch == '*' || ch == '_') {
		canOpen, canClose = flanking(s.src, s.pos, n, ch)
	} else {
		canOpen, canClose = scanEmphasisFlanking(s.src, s.pos, n, ch, s.parser.emphasisPolicy)
	}
	if !canOpen && !canClose {
		s.addSource(s.pos, s.pos+n)
		s.pos += n
		return
	}
	s.addDelimiterRun(ch, n, canOpen, canClose, tag, speculativeClose)
	s.pos += n
}

func (s *InlineState) addDelimiterRun(ch byte, n int, canOpen, canClose bool, tag token.Tag, speculativeClose bool) {
	s.flush()
	item := s.appendItem(inlineItem{delimiterChar: ch, delimiterLen: n})
	index := len(s.delimiters)
	s.delimiters = append(s.delimiters, delimiter{
		item: item, prev: s.delimiterTail, next: noInlineIndex,
		char: ch, count: n, original: n, canOpen: canOpen, canClose: canClose,
		tag: tag, speculativeClose: speculativeClose,
	})
	if s.delimiterTail == noInlineIndex {
		s.delimiterHead = index
	} else {
		s.delimiters[s.delimiterTail].next = index
	}
	s.delimiterTail = index
}

// inlineItem is one stable-index node in an append-only arena. prev/next carry
// presentation order, allowing emphasis nodes to be inserted without moving
// any item or repeatedly rebuilding the token slice.
type inlineItem struct {
	tok           token.Inline
	prev          int
	next          int
	delimiterLen  int
	delimiterChar byte
	removed       bool
}

// delimiter is one stable entry in the emphasis delimiter stack. original is
// retained after partial consumption because CommonMark's rule of three is
// defined in terms of the runs the delimiters came from. A non-zero tag pairs
// into custom open/close tokens instead of emphasis or strong.
type delimiter struct {
	item              int
	prev, next        int
	count, original   int
	char              byte
	canOpen, canClose bool
	speculativeClose  bool
	removed           bool
	tag               token.Tag
}

// bracket is a potential link or image opener. inactiveLinks is an ordinal
// high-water mark for ordinary links only: image openers stay usable when a
// link appears in their description.
type bracket struct {
	item            int
	delimiterBottom int
	prev            int
	sourceStart     int
	image           bool
	closed          bool
}

type pendingReference struct {
	key          string
	kind         string
	bracketIndex int
	after        int
	extension    bool
}

// Suspend pauses the scan until the definition appears or the parse is sealed.
// Call it only when the definition is missing and [Definitions.Sealed] is false.
// Match must return true without emitting or advancing past the trigger. The
// same rule is tried again at that position on resume.
func (s *InlineState) Suspend(kind, key string) {
	s.pending = pendingReference{kind: kind, key: key, extension: true}
	s.waiting = true
}

func (s *InlineState) resumePending() bool {
	pending := s.pending
	if !pending.extension {
		return s.resumePendingReference()
	}
	if _, ok := s.document.lookup(pending.kind, pending.key); !ok && !s.definitionsView().Sealed() {
		return false
	}
	s.waiting = false
	s.pending = pendingReference{}
	return true
}

func (s *InlineState) observeSettledToken(tok token.Inline) {
	switch tok.Node {
	case token.Image:
		if tok.Close {
			s.imageDepth--
		} else {
			s.imageDepth++
		}
	case token.Link:
		if !tok.Close && s.imageDepth == 0 && s.bracketTop != noInlineIndex {
			s.inactiveLinks = max(s.inactiveLinks, s.bracketTop)
		}
	case token.Strong:
		if !tok.Close && s.strongOpens < 2 {
			s.strongOpens++
		}
	}
}

func (s *InlineState) appendItem(item inlineItem) int {
	index := len(s.items)
	item.prev, item.next = s.tail, noInlineIndex
	s.items = append(s.items, item)
	if s.tail == noInlineIndex {
		s.head = index
	} else {
		s.items[s.tail].next = index
	}
	s.tail = index
	return index
}

func (s *InlineState) insertAfter(at int, tok token.Inline) int {
	next := s.items[at].next
	index := len(s.items)
	s.items = append(s.items, inlineItem{tok: tok, prev: at, next: next})
	s.items[at].next = index
	if next == noInlineIndex {
		s.tail = index
	} else {
		s.items[next].prev = index
	}
	return index
}

func (s *InlineState) insertBefore(at int, tok token.Inline) int {
	prev := s.items[at].prev
	index := len(s.items)
	s.items = append(s.items, inlineItem{tok: tok, prev: prev, next: at})
	s.items[at].prev = index
	if prev == noInlineIndex {
		s.head = index
	} else {
		s.items[prev].next = index
	}
	return index
}

func (s *InlineState) removeItem(index int) {
	item := &s.items[index]
	if item.removed {
		return
	}
	if item.prev == noInlineIndex {
		s.head = item.next
	} else {
		s.items[item.prev].next = item.next
	}
	if item.next == noInlineIndex {
		s.tail = item.prev
	} else {
		s.items[item.next].prev = item.prev
	}
	item.removed = true
}

func (s *InlineState) addBracket(item int, image bool) {
	index := len(s.brackets)
	s.brackets = append(s.brackets, bracket{
		item: item, delimiterBottom: s.delimiterTail, prev: s.bracketTop,
		sourceStart: s.pos + 1, image: image,
	})
	s.bracketTop = index
	s.work++
}

// textBoundary keeps text on either side of suppressed source syntax separate
// during coalescing. It never becomes an event.
const textBoundary token.Node = 255

func flattenItems(s *InlineState, dst []token.Inline) []token.Inline {
	out := dst[:0]
	if cap(out) < len(s.items) {
		out = make([]token.Inline, 0, len(s.items))
	}
	for index := s.head; index != noInlineIndex; index = s.items[index].next {
		item := &s.items[index]
		if item.removed {
			continue
		}
		if item.delimiterChar != 0 {
			if item.delimiterLen > 0 {
				out = append(out, token.Inline{
					Node: token.Text,
					Text: delimiterText(item.delimiterChar, item.delimiterLen),
				})
			}
			continue
		}
		out = append(out, item.tok)
	}
	return mergeAdjacentText(out)
}

func mergeAdjacentText(in []token.Inline) []token.Inline {
	first := -1
	for i := 1; i < len(in); i++ {
		if in[i-1].Node == token.Text && in[i].Node == token.Text {
			first = i - 1
			break
		}
	}
	if first < 0 {
		return in
	}
	out := in[:first]
	for i := first; i < len(in); {
		if in[i].Node != token.Text {
			out = append(out, in[i])
			i++
			continue
		}

		end, size := i+1, len(in[i].Text)
		for end < len(in) && in[end].Node == token.Text {
			size += len(in[end].Text)
			end++
		}
		if end == i+1 {
			out = append(out, in[i])
			i = end
			continue
		}

		var merged strings.Builder
		merged.Grow(size)
		for part := i; part < end; part++ {
			merged.WriteString(in[part].Text)
		}
		tok := in[i]
		tok.Text = merged.String()
		out = append(out, tok)
		i = end
	}
	return out
}

const asciiBytes = "" +
	"\x00\x01\x02\x03\x04\x05\x06\x07\x08\x09\x0a\x0b\x0c\x0d\x0e\x0f" +
	"\x10\x11\x12\x13\x14\x15\x16\x17\x18\x19\x1a\x1b\x1c\x1d\x1e\x1f" +
	" !\"#$%&'()*+,-./0123456789:;<=>?" +
	"@ABCDEFGHIJKLMNOPQRSTUVWXYZ[\\]^_" +
	"`abcdefghijklmnopqrstuvwxyz{|}~\x7f" +
	"\x80\x81\x82\x83\x84\x85\x86\x87\x88\x89\x8a\x8b\x8c\x8d\x8e\x8f" +
	"\x90\x91\x92\x93\x94\x95\x96\x97\x98\x99\x9a\x9b\x9c\x9d\x9e\x9f" +
	"\xa0\xa1\xa2\xa3\xa4\xa5\xa6\xa7\xa8\xa9\xaa\xab\xac\xad\xae\xaf" +
	"\xb0\xb1\xb2\xb3\xb4\xb5\xb6\xb7\xb8\xb9\xba\xbb\xbc\xbd\xbe\xbf" +
	"\xc0\xc1\xc2\xc3\xc4\xc5\xc6\xc7\xc8\xc9\xca\xcb\xcc\xcd\xce\xcf" +
	"\xd0\xd1\xd2\xd3\xd4\xd5\xd6\xd7\xd8\xd9\xda\xdb\xdc\xdd\xde\xdf" +
	"\xe0\xe1\xe2\xe3\xe4\xe5\xe6\xe7\xe8\xe9\xea\xeb\xec\xed\xee\xef" +
	"\xf0\xf1\xf2\xf3\xf4\xf5\xf6\xf7\xf8\xf9\xfa\xfb\xfc\xfd\xfe\xff"

func delimiterText(c byte, n int) string {
	if n == 1 {
		return asciiBytes[int(c) : int(c)+1]
	}
	if n <= 8 {
		switch c {
		case '*':
			return "********"[:n]
		case '_':
			return "________"[:n]
		case '~':
			return "~~~~~~~~"[:n]
		}
	}
	return strings.Repeat(asciiBytes[int(c):int(c)+1], n)
}

const (
	asciiPunctBit uint8 = 1 << 0
	asciiSpaceBit uint8 = 1 << 1
)

// asciiCharClass classifies ASCII bytes for CommonMark emphasis flanking and
// backslash escapes without calling unicode.Is* or strings.IndexByte.
var asciiCharClass = [256]uint8{
	'\t': asciiSpaceBit,
	'\n': asciiSpaceBit,
	'\f': asciiSpaceBit,
	'\r': asciiSpaceBit,
	' ':  asciiSpaceBit,

	'!':  asciiPunctBit,
	'"':  asciiPunctBit,
	'#':  asciiPunctBit,
	'$':  asciiPunctBit,
	'%':  asciiPunctBit,
	'&':  asciiPunctBit,
	'\'': asciiPunctBit,
	'(':  asciiPunctBit,
	')':  asciiPunctBit,
	'*':  asciiPunctBit,
	'+':  asciiPunctBit,
	',':  asciiPunctBit,
	'-':  asciiPunctBit,
	'.':  asciiPunctBit,
	'/':  asciiPunctBit,
	':':  asciiPunctBit,
	';':  asciiPunctBit,
	'<':  asciiPunctBit,
	'=':  asciiPunctBit,
	'>':  asciiPunctBit,
	'?':  asciiPunctBit,
	'@':  asciiPunctBit,
	'[':  asciiPunctBit,
	'\\': asciiPunctBit,
	']':  asciiPunctBit,
	'^':  asciiPunctBit,
	'_':  asciiPunctBit,
	'`':  asciiPunctBit,
	'{':  asciiPunctBit,
	'|':  asciiPunctBit,
	'}':  asciiPunctBit,
	'~':  asciiPunctBit,
}

func isASCIIPunct(c byte) bool {
	return asciiCharClass[c]&asciiPunctBit != 0
}
