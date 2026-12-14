package all_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/Wenrh2004/mdflow"
	"github.com/Wenrh2004/mdflow/all"
)

func TestChunkBreadcrumbsKeepDocumentFragments(t *testing.T) {
	const src = "# Footnote Label\n\n> ## A\n\n## A\n\ncontent\n"
	p := all.New(mdflow.WithHeadingIDs())
	heads := p.Headings(src)
	if len(heads) != 3 || heads[0].ID != "heading-footnote-label" || heads[2].ID != "a-1" {
		t.Fatalf("unexpected headings: %+v", heads)
	}
	chunks := p.ChunksContext(context.Background(), src, 0, nil)
	for range 2 {
		var last mdflow.Chunk
		for ch := range chunks {
			last = ch
		}
		if want := []mdflow.Heading{heads[0], heads[2]}; !slices.Equal(last.Breadcrumb, want) {
			t.Fatalf("breadcrumb = %+v, want %+v", last.Breadcrumb, want)
		}
		if !strings.Contains(mdflow.TOC(last.Breadcrumb), `href="#a-1"`) {
			t.Fatal("breadcrumb links to the first heading")
		}
	}
}
