package parser

import (
	"github.com/Wenrh2004/mdflow/token"
)

// ---- rule interfaces (public, for extensions) ----

// Line is what a block rule sees of one source line: the text left once the
// open containers' prefixes (`> `, list indentation) are stripped, and the
// visual column that text starts at.
//
// Column matters because CommonMark expands tabs to stops every four columns
// counted from the start of the *source* line, not of the remainder: a tab
// after `> ` is worth two columns, not four. A rule that measures indentation
// must count from Column; one that does not can read Text alone.
type Line struct {
	Text   string // the remainder, container prefixes stripped, no line ending
	Column int    // zero-based visual column of Text[0] in the source line
}

// ContainerRule tries to open a container block at the current line.
//
// A container rule handles opening syntax. The parser handles continuation
// for built-in containers and those opened with [BlockState.PushQuotedContainer].
type ContainerRule interface {
	Name() string
	// Open tries to open a container; on success it returns the remainder of
	// the line — a suffix of line.Text — with the marker stripped.
	Open(s *BlockState, line Line) (rest string, ok bool)
}

// LeafRule tries to classify one line (container prefixes already stripped)
// as a leaf block.
type LeafRule interface {
	Name() string
	// Open returns true if it consumed the line.
	Open(s *BlockState, line Line) bool
}

// ParagraphInterruptor is an optional capability for block rules to state
// whether their syntax interrupts a paragraph. The block parser consults it
// when an open container prefix is missing: a non-interrupting line may still
// be a lazy continuation of the paragraph, while an interrupting line closes
// the old containers and starts a new block.
//
// Rules without this capability are treated as non-interrupting. An extension
// rule that can start after a missing container prefix must implement this
// interface; the parser will not speculatively call mutating Open as a probe.
//
// Implementations must be pure. Open remains the operation that mutates the
// parse state after the parser has committed to classifying the line.
type ParagraphInterruptor interface {
	InterruptsParagraph(line Line) bool
}

// InlineRule parses one inline construct.
type InlineRule interface {
	Name() string
	// Triggers returns the bytes that activate this rule (e.g. '`', '[', '*').
	// The scanner only attempts the rule when it sees one of them.
	Triggers() []byte
	// Match tries to parse at s.Pos(). On success it returns true and either
	// advances the scan or calls [InlineState.Suspend].
	Match(s *InlineState) bool
}

// SkippableInlineRule is an optional capability of an [InlineRule].
// CanSkipForBlocks reports whether omitting this rule when only block data
// is requested leaves the document and all observable side effects unchanged.
// A rule that updates document state, for example, must not opt in.
type SkippableInlineRule interface {
	CanSkipForBlocks() bool
}

// FastPathBypass is an optional capability for an inline rule whose trigger
// bytes occur throughout ordinary prose. Such a byte disables the no-markup
// fast path only if another rule triggers on it without FastPathBypass.
// See [TriggerFinder] for skipping bytes within a mixed leaf.
//
// MightMatch reports whether src might contain a match. The parser calls it
// only after the leaf has no ordinary trigger byte. It must not allocate, and
// it must not return false when Match would succeed anywhere in src. A true
// result only forces the slow scanner; false positives cost a scan, false
// negatives drop a real match.
type FastPathBypass interface {
	MightMatch(src string) bool
}

// TriggerFinder optionally identifies sparse starts of an [InlineRule].
// FixedTriggers is the subset of Triggers that always stops the scanner.
// NextTrigger returns a candidate byte offset at or after from (len(src)
// if none) and its work for [InlineRules.ParseWork]. It may also report
// fixed triggers. Together both methods must cover every possible match,
// suspension and necessary side effect.
// It must be safe for concurrent use, with linear total work as from
// advances past successive results. Match still decides whether to consume
// the input. Shared bytes and scans without this optimisation may call it
// at any registered trigger.
type TriggerFinder interface {
	FixedTriggers() []byte
	NextTrigger(src string, from int) (pos, work int)
}

// BlockStart is an optional capability for a block rule. StartBytes returns
// the bytes that can begin the rule's opening line after at most three columns
// of indentation. A rule that does not implement BlockStart may begin on any
// byte, so a direct paragraph or heading region will not skip past it.
//
// An empty slice means the rule never begins on a content byte. Blank lines
// and indented code are recognised from indentation, not from a marker byte.
type BlockStart interface {
	StartBytes() []byte
}

// ParagraphRewriter is an optional capability for a block rule whose opening
// line can change the meaning of the preceding paragraph. Setext underlines
// and table delimiter rows do. MightRewriteParagraph must be pure, and it must
// not return false when the rule would consume that paragraph.
type ParagraphRewriter interface {
	MightRewriteParagraph(line Line) bool
}

// EmphasisFlanking decides whether a delimiter run can open or close emphasis.
// The run occupies src[start:start+length] in bytes, and delimiter is '*' or '_'.
// A nil hook uses the flanking rules for the selected emphasis policy.
type EmphasisFlanking func(src string, start, length int, delimiter byte) (canOpen, canClose bool)

// EmphasisPolicy selects the default flanking rules and how paired emphasis is
// represented in the inline stream.
type EmphasisPolicy int

const (
	// EmphasisPolicyCommonMark0312 uses CommonMark 0.31.2 flanking and preserves
	// nested strong emphasis. It is the default.
	EmphasisPolicyCommonMark0312 EmphasisPolicy = iota
	// EmphasisPolicyGFM029 uses CommonMark 0.29 flanking and removes strong
	// wrappers whose direct parent is strong.
	EmphasisPolicyGFM029
)

// SoftBreakPolicy reports whether the soft line break at src[start:end] should
// be kept as a SoftBreak token. The byte offsets refer to the inline source,
// which still includes any trailing spaces and tabs trimmed from the text.
// A nil hook keeps every soft break. Hard breaks bypass the policy.
type SoftBreakPolicy func(src string, start, end int) bool

// inlinePost is whole-sequence inline post-processing (emphasis pairing).
type inlinePost interface {
	process(state *InlineState) int
}

// ---- RuleSet ----

// RuleSet holds one complete rule set. It is used immutably: once built it is
// shared read-only, including across goroutines. Rules themselves are
// stateless; all per-parse mutable state lives in BlockState / InlineState.
type RuleSet struct {
	containerRules []ContainerRule
	leafRules      []LeafRule
	paragraph      LeafRule // fallback leaf rule, always tried last
	inline         *InlineRules
	canSkipInlines bool
	// continuations let a rule own the lines of a multi-line leaf it opened
	// (a table's body rows, a math block's contents) before the rule loop runs.
	continuations []Continuation
	// finalisers turn a multi-event accumulating leaf into block events when it
	// closes. Keyed by the leaf's tag, so the core state machine can close a
	// table (or anything shaped like one) without knowing what a table is.
	finalisers          map[token.Tag]finalise
	previews            map[token.Tag]blockPreview
	patchKinds          map[token.Tag]string
	documentClosers     []func(s *BlockState)
	provisionalPrepares []func(s *BlockState)
	// region is rebuilt on every block-rule registration. After the set is
	// shared it is read-only.
	region regionIndex
}

// Continuation claims the current line for an already-open multi-line leaf.
// It returns true when it consumed the line.
type Continuation func(s *BlockState, line Line) bool

// finalise is the stored, type-erased finaliser. Its scratch is boxed as any so
// one map can hold finalisers over different scratch types; [AddFinalise] is the
// only way to install one and unboxes back to the caller's type, so an extension
// author never writes the any or the assertion themselves.
type finalise func(s *BlockState, lines []string, scratch any)

type blockPreview func([]string, any, any, bool, func(token.BlockEvent)) (int, any)

// New builds a RuleSet with the built-in CommonMark 0.31.2 rules registered,
// including indented code, reference definitions and reference links/images.
// Raw HTML is intentionally absent: it is implemented through the public
// extension seam and composed by mdflow.New so this parser layer stays
// HTML-blind.
//
// GFM and Memos-flavoured syntax is also absent. In particular, task lists are
// owned entirely by the GFM extension rather than the core rule set.
func New() *RuleSet {
	c := &RuleSet{
		paragraph:  paragraphRule{},
		inline:     &InlineRules{},
		finalisers: make(map[token.Tag]finalise),
	}

	// Containers: blockquote, list.
	c.AddContainerRule(blockquoteRule{})
	c.AddContainerRule(listRule{})

	// Leaves, in priority order. setext must precede thematicBreak so that
	// `---` under a paragraph reads as <h2>, not <hr>.
	c.AddLeafRule(blankRule{})
	c.AddLeafRule(setextHeadingRule{})
	c.AddLeafRule(thematicBreakRule{})
	c.AddLeafRule(atxHeadingRule{})
	c.AddLeafRule(fenceRule{})
	c.AddLeafRule(indentedCodeRule{})

	// Inline rules. Within one trigger byte, registration order is priority.
	c.AddInlineRule(escapeRule{})
	c.AddInlineRule(entityRule{})
	c.AddInlineRule(codeSpanRule{})
	c.AddInlineRule(hardBreakRule{})
	c.AddInlineRule(softBreakRule{})
	c.AddInlineRule(imageRule{})
	c.AddInlineRule(linkRule{})
	c.AddInlineRule(linkCloseRule{})
	c.AddInlineRule(autolinkRule{})
	c.AddInlineRule(emphasisRule{})
	c.inline.post = []inlinePost{emphasisPost{}}
	// All built-in inline rules only produce inline tokens. Extensions
	// must opt in individually before a block consumer can skip them.
	c.canSkipInlines = true

	return c
}

// Clone deep-copies everything an extension could mutate, so a derived parser
// can register rules without the original seeing them. Rule values themselves
// are stateless and shared.
func (c *RuleSet) Clone() *RuleSet {
	out := &RuleSet{
		containerRules:      append([]ContainerRule(nil), c.containerRules...),
		leafRules:           append([]LeafRule(nil), c.leafRules...),
		paragraph:           c.paragraph,
		canSkipInlines:      c.canSkipInlines,
		continuations:       append([]Continuation(nil), c.continuations...),
		finalisers:          make(map[token.Tag]finalise, len(c.finalisers)),
		documentClosers:     append([]func(*BlockState){}, c.documentClosers...),
		provisionalPrepares: append([]func(*BlockState){}, c.provisionalPrepares...),
		inline: &InlineRules{
			post:             append([]inlinePost(nil), c.inline.post...),
			fixedTriggers:    c.inline.fixedTriggers,
			finder:           c.inline.finder,
			blocksFastPath:   c.inline.blocksFastPath,
			bypass:           append([]FastPathBypass(nil), c.inline.bypass...),
			emphasisFlanking: c.inline.emphasisFlanking,
			emphasisPolicy:   c.inline.emphasisPolicy,
			softBreakPolicy:  c.inline.softBreakPolicy,
		},
	}
	for k, v := range c.finalisers {
		out.finalisers[k] = v
	}
	for k, v := range c.previews {
		out.setPreview(k, v)
	}
	for k, v := range c.patchKinds {
		out.SetPatchKind(k, v)
	}
	for k, v := range c.inline.rules {
		if v != nil {
			out.inline.rules[k] = append([]InlineRule(nil), v...)
		}
	}
	out.rebuildRegion()
	return out
}

// AddContainerRule registers a container rule.
func (c *RuleSet) AddContainerRule(r ContainerRule) {
	c.containerRules = append(c.containerRules, r)
	c.rebuildRegion()
}

// PrependContainerRule registers a container rule ahead of all existing ones.
func (c *RuleSet) PrependContainerRule(r ContainerRule) {
	c.containerRules = append([]ContainerRule{r}, c.containerRules...)
	c.rebuildRegion()
}

// AddLeafRule registers a leaf rule ahead of the paragraph fallback.
func (c *RuleSet) AddLeafRule(r LeafRule) {
	c.leafRules = append(c.leafRules, r)
	c.rebuildRegion()
}

// PrependLeafRule registers a leaf rule ahead of all existing ones, for syntax
// that must be considered before a more permissive rule swallows the line.
func (c *RuleSet) PrependLeafRule(r LeafRule) {
	c.leafRules = append([]LeafRule{r}, c.leafRules...)
	c.rebuildRegion()
}

// AddInlineRule registers an inline rule under each of its trigger bytes.
//
// Order matters within a trigger: the first rule that matches wins, which is
// how `~~strike~~` beats `~sub~` and `<url>` beats `<tag>`.
func (c *RuleSet) AddInlineRule(r InlineRule) { c.registerInlineRule(r, false) }

// PrependInlineRule registers an inline rule ahead of the rules already sharing
// a trigger byte — `[[ref]]` has to be tried before `[text](url)`.
func (c *RuleSet) PrependInlineRule(r InlineRule) { c.registerInlineRule(r, true) }

// registerInlineRule records r under each trigger byte. A FastPathBypass rule
// does not disable the no-markup fast path; every other rule does, for its
// own trigger bytes. A byte shared with a non-bypass rule still blocks it.
func (c *RuleSet) registerInlineRule(r InlineRule, prepend bool) {
	if c.canSkipInlines {
		rule, ok := r.(SkippableInlineRule)
		c.canSkipInlines = ok && rule.CanSkipForBlocks()
	}
	triggers := r.Triggers()
	fixed := triggers
	// Keep a single moving candidate per scan. Additional finders use
	// normal dispatch so one rule cannot repeat another's suffix search.
	if finder, ok := r.(TriggerFinder); ok && c.inline.finder == nil {
		c.inline.finder = finder
		fixed = finder.FixedTriggers()
	}
	for _, t := range fixed {
		c.inline.fixedTriggers[t] = true
	}
	if probe, ok := r.(FastPathBypass); ok {
		c.inline.bypass = append(c.inline.bypass, probe)
	} else {
		for _, t := range triggers {
			c.inline.blocksFastPath[t] = true
		}
	}
	for _, t := range triggers {
		if prepend {
			c.inline.rules[t] = append([]InlineRule{r}, c.inline.rules[t]...)
		} else {
			c.inline.rules[t] = append(c.inline.rules[t], r)
		}
	}
}

// SetEmphasisFlanking installs fn during construction of the rule set.
// The hook must be safe for concurrent use once the rule set is shared.
func (c *RuleSet) SetEmphasisFlanking(fn EmphasisFlanking) { c.inline.emphasisFlanking = fn }

// SetEmphasisPolicy selects the emphasis policy during construction of the rule
// set. Like other construction hooks, it must be called before sharing the set.
func (c *RuleSet) SetEmphasisPolicy(policy EmphasisPolicy) { c.inline.emphasisPolicy = policy }

// SetSoftBreakPolicy installs fn during construction of the rule set.
// The hook must be safe for concurrent use once the rule set is shared.
func (c *RuleSet) SetSoftBreakPolicy(fn SoftBreakPolicy) { c.inline.softBreakPolicy = fn }

// AddContinuation registers a handler that can claim lines for a multi-line
// leaf. Handlers are tried in registration order before the leaf rules run.
func (c *RuleSet) AddContinuation(fn Continuation) { c.continuations = append(c.continuations, fn) }

// AddDocumentCloser registers a hook that can emit trailing events after the
// document is sealed and all earlier inlines have finished. Hooks run in
// registration order.
func (c *RuleSet) AddDocumentCloser(fn func(s *BlockState)) {
	c.documentClosers = append(c.documentClosers, fn)
}

// AddProvisionalPrepare registers a hook for speculative provisional snapshots.
// Hooks run in registration order after the pending line is fed and before the
// snapshot's blocks close.
func (c *RuleSet) AddProvisionalPrepare(fn func(s *BlockState)) {
	c.provisionalPrepares = append(c.provisionalPrepares, fn)
}

// AddFinalise registers the finaliser for an accumulating leaf tag. fn runs when
// a leaf opened with that tag closes, receiving the buffered lines and the
// scratch — already typed as S — that [StartAccumulator] stowed, and turns them
// into block events with [BlockState.Emit].
//
// The generic signature is the whole point: the scratch a rule writes and the
// scratch a finaliser reads are one type, checked at compile time, with the
// any-boxing that lets one registry hold finalisers over different scratch types
// confined to this function. Registering the same tag twice replaces the
// earlier finaliser.
func AddFinalise[S any](c *RuleSet, tag token.Tag, fn func(s *BlockState, lines []string, scratch S)) {
	c.finalisers[tag] = func(s *BlockState, lines []string, scratch any) {
		var zero S
		if scratch != nil {
			zero, _ = scratch.(S)
		}
		fn(s, lines, zero)
	}
}

// AddPreview registers an incremental view of an accumulator's final event
// sequence. It runs only for patch streams. The hook reads unconsumed lines and
// immutable scratch, starting from a zero cursor. It returns the number of
// lines consumed and a new cursor, without changing the old cursor or lines.
// Events go to yield, never to BlockState.Emit. Each call emits the next
// event prefix in finalisation order. With final set it emits the remainder,
// including container closes. A previewable continuation must be able to run
// on a snapshot whose already-previewed lines have been removed.
func AddPreview[S, C any](c *RuleSet, tag token.Tag, fn func([]string, S, C, bool, func(token.BlockEvent)) (int, C)) {
	c.setPreview(tag, func(lines []string, scratch, cursor any, final bool, yield func(token.BlockEvent)) (int, any) {
		s, _ := scratch.(S)
		state, _ := cursor.(C)
		consumed, next := fn(lines, s, state, final, yield)
		return consumed, next
	})
}

func (c *RuleSet) setPreview(tag token.Tag, fn blockPreview) {
	if c.previews == nil {
		c.previews = make(map[token.Tag]blockPreview)
	}
	c.previews[tag] = fn
}

// SetPatchKind gives an extension tag a kind defined by mdflow's patch protocol.
// Unregistered tags use the custom kind.
func (c *RuleSet) SetPatchKind(tag token.Tag, kind string) {
	if c.patchKinds == nil {
		c.patchKinds = make(map[token.Tag]string)
	}
	c.patchKinds[tag] = kind
}

// PatchKind returns the protocol kind registered for tag, or an empty string.
func (c *RuleSet) PatchKind(tag token.Tag) string { return c.patchKinds[tag] }

// ParseInline parses a leaf block's text into inline tokens.
//
// A leaf marked Literal holds verbatim text — a code fence, a math block, an
// embed target — and returns nil. That flag is what lets a custom leaf declare
// which it is: a table cell holds markdown and is parsed, a math block does not
// and is left alone, and this package needs to know nothing else about either.
func (c *RuleSet) ParseInline(leaf token.Leaf) []token.Inline {
	if leaf.Literal || leaf.Content == "" {
		return nil
	}
	switch leaf.Node {
	case token.Heading, token.Paragraph, token.CustomLeaf:
		return c.inline.ParseContext(leaf.Content, leaf.Context)
	}
	return nil
}

// Inline exposes the inline parser, for callers parsing a fragment rather than
// a whole leaf.
func (c *RuleSet) Inline() *InlineRules { return c.inline }
