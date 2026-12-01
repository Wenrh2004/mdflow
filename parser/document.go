package parser

import (
	"maps"

	"github.com/Wenrh2004/mdflow/token"
)

// Definitions is a read view of document-level definitions.
type Definitions interface {
	// Lookup returns the value stored under kind and key, if present.
	Lookup(kind, key string) (value any, ok bool)
	// Sealed reports whether no later definition can appear.
	Sealed() bool
}

// DocumentMemo is mutable rule state scoped to one document. CloneDocumentMemo
// must return a deeply independent copy for provisional snapshots.
type DocumentMemo interface {
	CloneDocumentMemo() DocumentMemo
}

type documentState struct {
	definitions map[string]map[string]any
	memos       map[token.Tag]DocumentMemo
	sealed      bool
}

func (d *documentState) clone() documentState {
	out := documentState{sealed: d.sealed}
	if len(d.definitions) != 0 {
		out.definitions = make(map[string]map[string]any, len(d.definitions))
		for kind, entries := range d.definitions {
			out.definitions[kind] = maps.Clone(entries)
		}
	}
	if len(d.memos) != 0 {
		out.memos = make(map[token.Tag]DocumentMemo, len(d.memos))
		for key, memo := range d.memos {
			out.memos[key] = memo.CloneDocumentMemo()
		}
	}
	return out
}

func (d *documentState) memo(key token.Tag, init func() DocumentMemo) DocumentMemo {
	if key == token.NoTag {
		panic("mdflow/parser: document memo key must be a private tag")
	}
	if d != nil {
		if value, ok := d.memos[key]; ok {
			return value
		}
	}
	if init == nil {
		return nil
	}
	value := init()
	if d != nil {
		if d.memos == nil {
			d.memos = make(map[token.Tag]DocumentMemo)
		}
		d.memos[key] = value
	}
	return value
}

func (d *documentState) lookup(kind, key string) (value any, ok bool) {
	if d != nil {
		value, ok = d.definitions[kind][key]
	}
	return value, ok
}

// Define records a first-wins document-level definition under kind and key.
// Values must be treated as immutable after Define. It returns false for a
// sealed document, an empty key, or a kind and key already defined.
func (s *BlockState) Define(kind, key string, value any) bool {
	d := s.document
	if d == nil || d.sealed || key == "" {
		return false
	}
	entries := d.definitions[kind]
	if _, ok := entries[key]; ok {
		return false
	}
	if entries == nil {
		if d.definitions == nil {
			d.definitions = make(map[string]map[string]any)
		}
		entries = make(map[string]any)
		d.definitions[kind] = entries
	}
	entries[key] = value
	return true
}

// Lookup returns the value stored under kind and key, if present.
func (s *BlockState) Lookup(kind, key string) (value any, ok bool) {
	return s.document.lookup(kind, key)
}

// Memo returns mutable document state associated with a private tag. A nil
// initializer reads the slot without creating it.
func (s *BlockState) Memo(key token.Tag, init func() DocumentMemo) DocumentMemo {
	return s.document.memo(key, init)
}

type definitionsView struct {
	document  *documentState
	sealLocal bool
}

func (v definitionsView) Lookup(kind, key string) (value any, ok bool) {
	return v.document.lookup(kind, key)
}

func (v definitionsView) Sealed() bool {
	return v.sealLocal || v.document == nil || v.document.sealed
}

// Definitions returns the enclosing document's definition view. Standalone
// inline fragments have an empty, sealed view. A cursor committed early by the
// streaming seal policy also sees a sealed view.
func (s *InlineState) Definitions() Definitions { return s.definitionsView() }

func (s *InlineState) definitionsView() definitionsView {
	return definitionsView{document: s.document, sealLocal: s.sealLocal}
}

// DocumentMemo returns mutable document state associated with a private tag.
// A nil initializer reads without creating a slot. In a standalone inline
// fragment, each initializer call creates a throwaway value.
func (s *InlineState) DocumentMemo(key token.Tag, init func() DocumentMemo) DocumentMemo {
	return s.document.memo(key, init)
}

// ParseFragment parses src as a nested document fragment with this rule set.
// Link reference lookup uses a sealed copy of this document's definitions, so
// [refs] inside the fragment resolve, but the fragment cannot register new
// document-level link or extension definitions and does not run document closers.
func (s *BlockState) ParseFragment(src string) []token.BlockEvent {
	child := BlockState{rules: s.rules}
	s.references.cloneInto(&child.references)
	child.references.seal()
	var events []token.BlockEvent
	eachLine(src, func(line string) bool {
		events = append(events, child.feedLine(line)...)
		return true
	})
	return append(events, child.closeAll()...)
}
