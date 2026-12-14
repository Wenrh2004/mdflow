package mdflow

import (
	"iter"

	"github.com/Wenrh2004/mdflow/token"
)

// CodeBlock is one fenced or indented code block, in document order.
//
// Language is the first word of the info string — the same word the HTML
// renderer puts in class="language-…". Info is the whole info string. Meta is
// the remainder after that word, which is mdast's meta field. An indented
// code block has all three empty. Body is the literal code, including its
// trailing newline when the block has one.
//
// Source is the byte range of the whole block in the original input, markers
// included. An unclosed final fence is still returned; the body runs through
// the end of the document, which is how CommonMark closes it.
type CodeBlock struct {
	Language string
	Info     string
	Meta     string
	Body     string
	Source   Range
}

// CodeBlocks returns every code block in src. Ranging over it drives the
// parser; breaking out of the range stops immediately.
func (p *Parser) CodeBlocks(src string) iter.Seq[CodeBlock] {
	return codeBlocks(p.EventsWithPositions(src))
}

func codeBlocks(seq iter.Seq[Event]) iter.Seq[CodeBlock] {
	return func(yield func(CodeBlock) bool) {
		var cur *CodeBlock
		for e := range seq {
			switch {
			case e.Type == EnterEvent && e.Node == token.CodeBlock:
				lang, meta := splitInfo(e.Info)
				cur = &CodeBlock{
					Language: lang,
					Info:     e.Info,
					Meta:     meta,
					Source:   e.Source,
				}
			case cur != nil && e.Type == TextEvent:
				cur.Body += e.Text
			case e.Type == LeaveEvent && cur != nil && e.Node == token.CodeBlock:
				if !yield(*cur) {
					return
				}
				cur = nil
			}
		}
		// A consumer that stops the parser, or a stream cut off before the
		// closing fence, still yields the block that was open.
		if cur != nil {
			yield(*cur)
		}
	}
}
