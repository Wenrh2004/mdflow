package mdflow_test

import (
	"strings"
	"testing"

	"github.com/Wenrh2004/mdflow"
	internalrawhtml "github.com/Wenrh2004/mdflow/internal/rawhtml"
)

func TestMarkdownRoundTripSpec(t *testing.T) {
	examples := loadSpecExamples(t)
	profiles := []struct {
		name string
		p    *mdflow.Parser
	}{
		{"default", mdflow.New()},
		{"unsafe", mdflow.New(mdflow.WithExtensions(internalrawhtml.UnsafeHTML))},
	}
	for _, profile := range profiles {
		t.Run(profile.name, func(t *testing.T) {
			failed := 0
			for _, e := range examples {
				want := profile.p.HTML(e.Markdown)
				got := profile.p.HTML(profile.p.Markdown(e.Markdown))
				if got == want {
					continue
				}
				failed++
				if failed <= 12 {
					t.Errorf("example %d (%s)\nsrc:\n%s\nmd:\n%s\n got: %q\nwant: %q",
						e.Example, e.Section, e.Markdown, profile.p.Markdown(e.Markdown), got, want)
				}
			}
			if failed > 12 {
				t.Errorf("%d more examples failed", failed-12)
			}
		})
	}
}

func TestMarkdownRepairsShiftedHeadings(t *testing.T) {
	p := mdflow.New().Transform(mdflow.ShiftHeadings(1))
	src := "# Title\n\nbody\n"
	if got, want := mdflow.HTML(p.Markdown(src)), p.HTML(src); got != want {
		t.Fatalf("shifted round trip\nmd: %q\n got: %q\nwant: %q", p.Markdown(src), got, want)
	}
	if !strings.Contains(p.Markdown(src), "## Title") {
		t.Fatalf("Markdown = %q, want a shifted heading", p.Markdown(src))
	}
}
