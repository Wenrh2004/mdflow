package mdflow

import (
	"context"
	"strings"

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
	if err := ctx.Err(); err != nil {
		return true, err
	}
	r := regionWriter{p: p, w: w, h: h, src: src, lfOnly: strings.IndexByte(src, '\r') < 0, rules: p.cfg.Rules, ctx: ctx}
	defer r.release()
	if err := r.run(); err != nil {
		return true, err
	}
	r.close()
	return true, ctx.Err()
}

// regionWriter walks one complete document. The block machine is borrowed only
// when a line is not a direct paragraph or heading, so a plain document never
// allocates one.
type regionWriter struct {
	p      *Parser
	w      renderer.Writer
	h      *html.Renderer
	src    string
	lfOnly bool
	rules  *parser.RuleSet
	ctx    context.Context

	lines int
	bp    drive.Block
	drv   documentDriver
	emit  documentEmitter
	ready bool
}

// Test for CR once per document. Most sources can use the faster single-byte
// search, and a bare CR never makes us rescan the remaining document for LF.
func (r *regionWriter) nextLine(start int) (string, int) {
	if !r.lfOnly {
		return drive.NextLine(r.src, start)
	}
	rest := r.src[start:]
	if i := strings.IndexByte(rest, '\n'); i >= 0 {
		return rest[:i], start + i + 1
	}
	return rest, len(r.src)
}

func (r *regionWriter) run() error {
	src := r.src
	pos := 0
	for pos < len(src) {
		if err := r.tick(); err != nil {
			return err
		}
		line, next := r.nextLine(pos)
		if r.atRest() {
			if end, err := r.tryDirect(pos, line, next); err != nil {
				return err
			} else if end > pos {
				pos = end
				continue
			}
		}
		r.feed(line)
		pos = next
	}
	return nil
}

// tryDirect only commits text whose block kind and inline contents are final.
// Only the common unindented single-line paragraph skips block classification.
// ATX syntax, extensions and unusual whitespace stay with the parser.
func (r *regionWriter) tryDirect(pos int, line string, next int) (int, error) {
	if line == "" {
		return next, nil
	}
	if b := line[0]; b > ' ' && b < 0x80 {
		if structural, _, _ := r.rules.RegionStart(b); !structural {
			if skip, blank := blankAt(r.src, next); blank {
				text := strings.TrimRight(line, " \t")
				escape, ok := r.rules.PlainLiteral(text)
				if !ok {
					return pos, nil
				}
				html.WritePlainParagraphOpen(r.w)
				writeLiteral(r.w, text, escape)
				html.WritePlainParagraphClose(r.w)
				return skip, nil
			}
		}
	}
	kind, level, content := r.rules.ClassifyDocumentLine(line, false)
	switch kind {
	case parser.RegionBlank:
		return next, nil
	case parser.RegionATX:
		if r.rules.PlainInline(content) {
			r.h.WritePlainHeading(r.w, level, content)
			return next, nil
		}
	case parser.RegionPlain:
		if directParagraphText(r.rules, line) {
			return r.tryParagraph(pos, next)
		}
	}
	return pos, nil
}

func writeLiteral(w renderer.Writer, text string, needsEscape bool) {
	if needsEscape {
		html.WriteEscaped(w, text)
		return
	}
	w.WriteString(text)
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
	r.lines++
	if r.lines&(ctxCheckLines-1) != 0 {
		return nil
	}
	return r.ctx.Err()
}

// Delay the first write through the last possible paragraph rewrite. Let
// the machine consume the whole stretch when a continuation is ambiguous.
func (r *regionWriter) tryParagraph(pos, end int) (int, error) {
	for end < len(r.src) {
		if err := r.tick(); err != nil {
			return pos, err
		}
		line, next := r.nextLine(end)
		kind, _, _ := r.rules.ClassifyDocumentLine(line, true)
		if kind == parser.RegionBlank || kind == parser.RegionATX {
			break
		}
		if kind != parser.RegionPlain || !r.rules.PreservesSoftBreaks() || !directParagraphText(r.rules, line) {
			return pos, nil
		}
		end = next
	}
	r.writeParagraph(pos, end)
	return end, nil
}

func (r *regionWriter) writeParagraph(start, end int) {
	html.WritePlainParagraphOpen(r.w)
	pos := start
	first := true
	hard := false
	for pos < end {
		line, next := r.nextLine(pos)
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
