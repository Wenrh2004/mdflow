package mdflow

import (
	"context"
	"strings"
	"unicode/utf8"

	"github.com/Wenrh2004/mdflow/internal/drive"
	"github.com/Wenrh2004/mdflow/parser"
	"github.com/Wenrh2004/mdflow/renderer"
	"github.com/Wenrh2004/mdflow/renderer/html"
	"github.com/Wenrh2004/mdflow/token"
)

// renderRegions writes ordinary paragraphs and ATX headings straight into w
// when a contiguous stretch of text cannot open any other block. Lists,
// quotes, fences, indented code, HTML blocks, and anything a block rule might
// start are handed to the existing line-driven state machine, one stretch at
// a time. The machine is not replaced, and a line is never emitted until the
// following line has shown it is not a setext underline or another rewrite of
// the open paragraph.
//
// Regions that contain an inline construct, including '[', stay on the state
// machine. While that machine is holding an unresolved reference, later lines
// stay with it too: a closed block is not revisited, so a plain paragraph
// between a reference and its definition must not be written early.
//
// ok is false when this path does not apply and the caller should use the
// ordinary line loop. A non-nil error is a cancelled context; output written
// before the cancellation is left in place.
func (p *Parser) renderRegions(ctx context.Context, w renderer.Writer, src string) (ok bool, err error) {
	h, isHTML := p.cfg.Renderer.(*html.Renderer)
	if !isHTML || !h.AllowsDirectPlainBlocks() || !p.cfg.Rules.AllowsDirectRegions() {
		return false, nil
	}
	r := regionWriter{p: p, w: w, h: h, src: src, rules: p.cfg.Rules, ctx: ctx}
	defer r.release()
	if err := r.run(); err != nil {
		return true, err
	}
	r.close()
	return true, nil
}

// regionWriter walks one complete document. The block machine is borrowed only
// when a line is not a direct paragraph or heading, so a plain document never
// allocates one.
type regionWriter struct {
	p     *Parser
	w     renderer.Writer
	h     *html.Renderer
	src   string
	rules *parser.RuleSet
	ctx   context.Context

	lines int
	bp    drive.Block
	drv   documentDriver
	emit  documentEmitter
	ready bool
}

func (r *regionWriter) run() error {
	src := r.src
	pos := 0
	for pos < len(src) {
		if err := r.tick(); err != nil {
			return err
		}
		if !r.atRest() {
			line, next, ok := splitLine(src, pos)
			if !ok {
				break
			}
			r.feed(line)
			pos = next
			continue
		}
		line, next, ok := splitLine(src, pos)
		if !ok {
			break
		}
		if advanced, err := r.trySimple(line, next); err != nil {
			return err
		} else if advanced > pos {
			pos = advanced
			continue
		}
		if advanced, wrote, err := r.tryDirect(pos); err != nil {
			return err
		} else if wrote {
			pos = advanced
			continue
		}
		r.feed(line)
		pos = next
	}
	return nil
}

// trySimple handles the common document-level line: a blank, an unindented ATX
// heading, or a single-line paragraph whose next line is blank or absent.
// Anything that needs indentation, a multi-line paragraph, or a rewrite
// lookahead returns pos unchanged so the careful path can take the line.
func (r *regionWriter) trySimple(line string, next int) (int, error) {
	if line == "" {
		return next, nil
	}
	switch line[0] {
	case ' ', '\t':
		return 0, nil
	case '#':
		return r.trySimpleHeading(line, next)
	}
	if structural, _, _ := r.rules.RegionStart(line[0]); structural {
		return 0, nil
	}
	// One line of lookahead. A blank line or EOF closes the paragraph. Any
	// other following line might continue it or rewrite it, so leave it.
	skip, blank := blankAt(r.src, next)
	if !blank {
		return 0, nil
	}
	text, _ := trimParagraphLine(line)
	needsEscape, ok := r.rules.PlainLiteral(text)
	if !ok {
		return 0, nil
	}
	html.WritePlainParagraphOpen(r.w)
	writeLiteral(r.w, text, needsEscape)
	html.WritePlainParagraphClose(r.w)
	return skip, nil
}

func (r *regionWriter) trySimpleHeading(line string, next int) (int, error) {
	_, _, blocked := r.rules.RegionStart('#')
	if blocked {
		return 0, nil
	}
	level, content, ok := simpleATX(line)
	if !ok {
		return 0, nil
	}
	needsEscape, plain := r.rules.PlainLiteral(content)
	if !plain {
		return 0, nil
	}
	r.h.WritePlainHeadingText(r.w, level, content, needsEscape)
	return next, nil
}

func writeLiteral(w renderer.Writer, text string, needsEscape bool) {
	if needsEscape {
		html.WriteEscaped(w, text)
		return
	}
	w.WriteString(text)
}

// simpleATX parses an ATX heading with no leading indentation. Lines that
// begin with spaces or tabs stay on the careful path.
func simpleATX(line string) (level int, content string, ok bool) {
	n := 0
	for n < len(line) && line[n] == '#' {
		n++
	}
	if n < 1 || n > 6 {
		return 0, "", false
	}
	if n < len(line) && line[n] != ' ' && line[n] != '\t' {
		return 0, "", false
	}
	content = strings.Trim(line[n:], " \t")
	if trimmed := strings.TrimRight(content, "#"); trimmed != content {
		if trimmed == "" {
			content = ""
		} else if strings.HasSuffix(trimmed, " ") || strings.HasSuffix(trimmed, "\t") {
			content = strings.TrimRight(trimmed, " \t")
		}
	}
	return n, content, true
}

// blankAt reports the position after a blank line at i, or i itself at EOF.
// A following line that contains any non-newline byte is not blank.
func blankAt(src string, i int) (int, bool) {
	if i >= len(src) {
		return i, true
	}
	switch src[i] {
	case '\n':
		return i + 1, true
	case '\r':
		if i+1 < len(src) && src[i+1] == '\n' {
			return i + 2, true
		}
		return i + 1, true
	default:
		return i, false
	}
}

func (r *regionWriter) tick() error {
	if r.ctx == nil {
		return nil
	}
	r.lines++
	if r.lines&(ctxCheckLines-1) != 0 {
		return nil
	}
	return r.ctx.Err()
}

// tryDirect consumes one blank, one plain ATX heading, or one plain paragraph
// starting at pos. wrote is false when the line has to go through the state
// machine; pos is then unchanged.
func (r *regionWriter) tryDirect(pos int) (next int, wrote bool, err error) {
	line, after, ok := splitLine(r.src, pos)
	if !ok {
		return pos, false, nil
	}
	kind, level, content := r.rules.ClassifyDocumentLine(line, false)
	switch kind {
	case parser.RegionBlank:
		return after, true, nil
	case parser.RegionATX:
		if !r.rules.PlainInline(content) {
			return pos, false, nil
		}
		r.h.WritePlainHeading(r.w, level, content)
		return after, true, nil
	case parser.RegionPlain:
		return r.tryParagraph(pos)
	default:
		return pos, false, nil
	}
}

// tryParagraph emits a paragraph only once the next line is known not to
// rewrite it. A setext underline or a table delimiter fails the whole
// paragraph so the state machine sees those lines in order.
func (r *regionWriter) tryParagraph(pos int) (int, bool, error) {
	end := pos
	lines := 0
	for {
		line, next, ok := splitLine(r.src, end)
		if !ok {
			break
		}
		if lines > 0 {
			if err := r.tick(); err != nil {
				return pos, false, err
			}
			// NUL and ill-formed UTF-8 are normalised before block rules run.
			// That line still belongs to this paragraph, so the whole paragraph
			// goes back to the state machine instead of being split.
			if strings.IndexByte(line, 0) >= 0 || !utf8.ValidString(line) {
				return pos, false, nil
			}
			kind, _, _ := r.rules.ClassifyDocumentLine(line, true)
			if kind == parser.RegionBlank {
				break
			}
			if kind != parser.RegionPlain {
				if r.rules.RewritesParagraph(line) {
					return pos, false, nil
				}
				break
			}
			if !r.rules.PreservesSoftBreaks() {
				return pos, false, nil
			}
		}
		if !directParagraphText(r.rules, line) {
			return pos, false, nil
		}
		lines++
		end = next
	}
	if lines == 0 {
		return pos, false, nil
	}
	r.writeParagraph(pos, end)
	return end, true, nil
}

func (r *regionWriter) writeParagraph(start, end int) {
	html.WritePlainParagraphOpen(r.w)
	pos := start
	first := true
	hard := false
	for pos < end {
		line, next, _ := splitLine(r.src, pos)
		text, spaces := trimParagraphLine(line)
		if !first {
			if hard {
				r.h.WriteHardBreak(r.w)
			} else {
				r.w.WriteByte('\n')
			}
		}
		html.WriteEscaped(r.w, text)
		hard = spaces >= 2
		first = false
		pos = next
	}
	html.WritePlainParagraphClose(r.w)
}

func (r *regionWriter) atRest() bool {
	if !r.ready {
		return true
	}
	if r.drv.hasSuffix() {
		return false
	}
	return r.bp.AtDocumentRest()
}

func (r *regionWriter) feed(line string) {
	r.ensure()
	r.drv.FeedLine(line, r.emit)
}

func (r *regionWriter) close() {
	if !r.ready {
		return
	}
	r.drv.Close(r.emit)
}

func (r *regionWriter) ensure() {
	if r.ready {
		return
	}
	r.bp = r.p.borrow()
	r.drv = newBatchDriver(r.bp, r.src)
	// Capture the parser and writer, not the region walker, so the walker
	// itself can stay on the stack for a plain document.
	p, w := r.p, r.w
	r.emit = func(ev token.BlockEvent, inlines []token.Inline) bool {
		p.writeDocumentEvent(w, ev, inlines)
		return true
	}
	r.ready = true
}

func (r *regionWriter) release() {
	if !r.ready {
		return
	}
	r.drv.Release()
	r.p.release(r.bp)
}

// directParagraphText reports whether line's paragraph content has no inline
// construct. Leading indentation is not content.
func directParagraphText(rules *parser.RuleSet, line string) bool {
	return rules.PlainInline(trimLeftSpaceTab(line))
}

// trimParagraphLine strips the indentation and trailing space or tab the
// inline phase would remove. spaces is the run of ASCII spaces at the very
// end, which is what makes a hard break; a trailing tab counts as zero.
func trimParagraphLine(line string) (text string, spaces int) {
	line = trimLeftSpaceTab(line)
	i := len(line)
	for i > 0 && line[i-1] == ' ' {
		spaces++
		i--
	}
	for i > 0 {
		c := line[i-1]
		if c != ' ' && c != '\t' {
			break
		}
		i--
	}
	return line[:i], spaces
}

func trimLeftSpaceTab(s string) string {
	i := 0
	for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
		i++
	}
	return s[i:]
}

// splitLine matches drive.EachLine: the earliest LF or CR ends the line, and a
// CR immediately followed by LF is one ending. A CR earlier in the span is its
// own ending and must not be swallowed into the line that follows.
func splitLine(src string, i int) (line string, next int, ok bool) {
	if i >= len(src) {
		return "", i, false
	}
	rest := src[i:]
	nl := strings.IndexByte(rest, '\n')
	if nl >= 0 {
		if cr := strings.IndexByte(rest[:nl], '\r'); cr >= 0 && cr != nl-1 {
			return rest[:cr], i + cr + 1, true
		}
		if nl > 0 && rest[nl-1] == '\r' {
			return rest[:nl-1], i + nl + 1, true
		}
		return rest[:nl], i + nl + 1, true
	}
	if cr := strings.IndexByte(rest, '\r'); cr >= 0 {
		return rest[:cr], i + cr + 1, true
	}
	return rest, len(src), true
}
