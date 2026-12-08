package table

import (
	"slices"
	"testing"

	"github.com/Wenrh2004/mdflow"
	"github.com/Wenrh2004/mdflow/token"
)

func TestTableSourcePositions(t *testing.T) {
	p := mdflow.New(mdflow.WithExtensions(Table))
	src := "> [ref]: /url\r\n> | x | x |\r\n> | - | - |\r>   | `a\\|b` |\n\nafter"
	var table, rows, cells, content []string
	var stack []mdflow.Event
	events := slices.Collect(p.EventsWithPositions(src))
	for i, e := range events {
		r := e.Source
		if r.Start < 0 || r.End < r.Start || r.End > len(src) {
			t.Fatalf("invalid range: %+v", e)
		}
		if len(stack) > 0 {
			parent := stack[len(stack)-1]
			if r.Start < parent.Source.Start || r.End > parent.Source.End {
				t.Fatalf("%+v escapes parent %+v", e, parent)
			}
		}
		if e.IsBlock() && e.Type == mdflow.EnterEvent {
			stack = append(stack, e)
		}
		if e.IsBlock() && e.Type == mdflow.LeaveEvent {
			open := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if open.Source != r || open.Tag != e.Tag || open.Node != e.Node {
				t.Fatalf("%+v does not close %+v", e, open)
			}
		}
		written := src[r.Start:r.End]
		switch {
		case e.Tag == tableTag:
			table = append(table, written)
		case e.Tag == tableRowTag && e.Type == mdflow.EnterEvent:
			rows = append(rows, written)
		case e.Tag == tableCellTag && e.Type == mdflow.EnterEvent:
			cells = append(cells, written)
		case e.Node == token.CodeSpan:
			content = append(content, written)
		}
		events[i].Source = mdflow.Range{}
	}
	whole := "| x | x |\r\n> | - | - |\r>   | `a\\|b` |"
	if !slices.Equal(table, []string{whole, whole}) ||
		!slices.Equal(rows, []string{"| x | x |", "| `a\\|b` |"}) ||
		!slices.Equal(cells, []string{"x", "x", "`a\\|b`", ""}) ||
		!slices.Equal(content, []string{"`a\\|b`"}) {
		t.Fatalf("table %q, rows %q, cells %q, code %q", table, rows, cells, content)
	}
	if !slices.Equal(events, slices.Collect(p.Events(src))) {
		t.Fatal("table event stream changed with positions enabled")
	}
}

func TestTablePositionsNBSPAndPipeless(t *testing.T) {
	p := mdflow.New(mdflow.WithExtensions(Table))
	for _, src := range []string{
		"\u00a0a\n:-\n",
		"a\n:-\n",
		" \u00a0a | b\n:- | --\n",
		"|\u00a0x | y |\n| --- | --- |\n",
		"x | \u00a0y\n--- | ---\n",
		"a\f | b\n--- | ---\n",
	} {
		positioned := slices.Collect(p.EventsWithPositions(src))
		plain := slices.Collect(p.Events(src))
		if len(positioned) != len(plain) {
			t.Fatalf("EventsWithPositions(%q) has %d events, Events has %d", src, len(positioned), len(plain))
		}
		for i, e := range positioned {
			r := e.Source
			if r.Start < 0 || r.End < r.Start || r.End > len(src) {
				t.Fatalf("EventsWithPositions(%q) event %d out of bounds: %+v", src, i, e)
			}
			e.Source = mdflow.Range{}
			positioned[i] = e
		}
		if !slices.Equal(positioned, plain) {
			t.Fatalf("EventsWithPositions(%q) changed the event stream", src)
		}
	}
}
