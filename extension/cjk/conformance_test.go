package cjk_test

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/Wenrh2004/mdflow"
	"github.com/Wenrh2004/mdflow/extension/cjk"
	internalrawhtml "github.com/Wenrh2004/mdflow/internal/rawhtml"
)

func TestCommonMarkConformance(t *testing.T) {
	raw, err := os.ReadFile("../../testdata/spec.json")
	if err != nil {
		t.Fatal(err)
	}
	var examples []struct {
		Markdown string `json:"markdown"`
		HTML     string `json:"html"`
		Example  int    `json:"example"`
		Section  string `json:"section"`
	}
	if err := json.Unmarshal(raw, &examples); err != nil {
		t.Fatal(err)
	}
	if len(examples) != 652 {
		t.Fatalf("pinned CommonMark suite has %d examples, want 652", len(examples))
	}

	p := mdflow.New(mdflow.WithExtensions(internalrawhtml.UnsafeHTML, cjk.Friendly))
	for _, e := range examples {
		if got := p.HTML(e.Markdown); got != e.HTML {
			t.Errorf("example %d (%s)\nmarkdown: %q\n got: %q\nwant: %q", e.Example, e.Section, e.Markdown, got, e.HTML)
		}
	}
}
