package alert_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/Wenrh2004/mdflow"
	"github.com/Wenrh2004/mdflow/extension/alert"
)

const multiline = "> [!NOTE]\n> First line\n> continued line\n>\n> Second paragraph\n>\n> - one\n> - two\n>\n> ```go\n> x := 1\n> ```\n"

func TestAlertTypes(t *testing.T) {
	p := mdflow.New(mdflow.WithExtensions(alert.Alert))
	for _, tc := range []struct {
		marker string
		suffix string
		title  string
	}{
		{"[!NOTE]", "note", "Note"},
		{"[!TIP]", "tip", "Tip"},
		{"[!IMPORTANT]", "important", "Important"},
		{"[!WARNING]", "warning", "Warning"},
		{"[!CAUTION]", "caution", "Caution"},
		{"[!note]", "note", "Note"},
		{"[!Note]", "note", "Note"},
	} {
		t.Run(tc.marker, func(t *testing.T) {
			src := "> " + tc.marker + "\n> body\n"
			want := `<div class="markdown-alert markdown-alert-` + tc.suffix + `">` + "\n" +
				`<p class="markdown-alert-title">` + tc.title + "</p>\n<p>body</p>\n</div>\n"
			if got := p.HTML(src); got != want {
				t.Errorf("got %q, want %q", got, want)
			}
		})
	}
}

func TestAlertBlockSyntax(t *testing.T) {
	p := mdflow.New(mdflow.WithExtensions(alert.Alert))
	const noteOpen = "<div class=\"markdown-alert markdown-alert-note\">\n<p class=\"markdown-alert-title\">Note</p>\n"
	const quoteOpen = "<blockquote>\n"
	const quoteClose = "</blockquote>\n"
	for _, tc := range []struct {
		name string
		src  string
		want string
	}{
		{"multiline", multiline, noteOpen + "<p>First line\ncontinued line</p>\n<p>Second paragraph</p>\n" +
			"<ul>\n<li>one</li>\n<li>two</li>\n</ul>\n<pre><code class=\"language-go\">x := 1\n</code></pre>\n</div>\n"},
		{"ordinary quote", "> just a quote\n", quoteOpen + "<p>just a quote</p>\n" + quoteClose},
		{"indented marker", ">     [!NOTE]\n> body\n", quoteOpen + "<pre><code>[!NOTE]\n</code></pre>\n<p>body</p>\n" + quoteClose},
		{"tab-indented marker", ">\t   [!NOTE]\n> body\n", quoteOpen + "<pre><code> [!NOTE]\n</code></pre>\n<p>body</p>\n" + quoteClose},
		{"blank before outside", "> [!NOTE]\n>\noutside\n", quoteOpen + "<p>[!NOTE]</p>\n" + quoteClose + "<p>outside</p>\n"},
		{"outside after alert", "> [!NOTE]\n> body\n>\noutside\n", noteOpen + "<p>body</p>\n</div>\n<p>outside</p>\n"},
		{"blank before quoted body", "> [!NOTE]\n>\n> still body\n", noteOpen + "<p>still body</p>\n</div>\n"},
		{"zero extra spaces", "> [!NOTE]\n> body\n", noteOpen + "<p>body</p>\n</div>\n"},
		{"one extra space", ">  [!NOTE]\n> body\n", noteOpen + "<p>body</p>\n</div>\n"},
		{"two extra spaces", ">   [!NOTE]\n> body\n", noteOpen + "<p>body</p>\n</div>\n"},
		{"three extra spaces", ">    [!NOTE]\n> body\n", noteOpen + "<p>body</p>\n</div>\n"},
		{"trailing spaces", "> [!NOTE]  \n> body\n", noteOpen + "<p>body</p>\n</div>\n"},
		{"unknown type", "> [!FOO]\n> body\n", quoteOpen + "<p>[!FOO]\nbody</p>\n" + quoteClose},
		{"extra type", "> [!DANGER]\n> body\n", quoteOpen + "<p>[!DANGER]\nbody</p>\n" + quoteClose},
		{"plural", "> [!NOTES]\n> body\n", quoteOpen + "<p>[!NOTES]\nbody</p>\n" + quoteClose},
		{"space in marker", "> [! NOTE]\n> body\n", quoteOpen + "<p>[! NOTE]\nbody</p>\n" + quoteClose},
		{"same-line title", "> [!NOTE] title\n> body\n", quoteOpen + "<p>[!NOTE] title\nbody</p>\n" + quoteClose},
		{"lone marker", "> [!NOTE]", quoteOpen + "<p>[!NOTE]</p>\n" + quoteClose},
		{"blank body", "> [!Note]\n>\n", quoteOpen + "<p>[!Note]</p>\n" + quoteClose},
		{"inside list", "- > [!NOTE]\n  > body\n", "<ul>\n<li>\n" + quoteOpen + "<p>[!NOTE]\nbody</p>\n" + quoteClose + "</li>\n</ul>\n"},
		{"inside quote", "> > [!NOTE]\n> > body\n", quoteOpen + quoteOpen + "<p>[!NOTE]\nbody</p>\n" + quoteClose + quoteClose},
		{"inside alert", "> [!NOTE]\n> > [!TIP]\n> > body\n", noteOpen + quoteOpen + "<p>[!TIP]\nbody</p>\n" + quoteClose + "</div>\n"},
		{"lazy first line", "> [!NOTE]\nfirst\n> second\n", noteOpen + "<p>first\nsecond</p>\n</div>\n"},
		{"interrupting line", "> [!NOTE]\n# Outside\n", quoteOpen + "<p>[!NOTE]</p>\n" + quoteClose + "<h1>Outside</h1>\n"},
		{"interrupts paragraph", "Before\n>[!NOTE]\n> body\n", "<p>Before</p>\n" + noteOpen + "<p>body</p>\n</div>\n"},
		{"surrounding whitespace", "  >\t [!NOTE]\t \n  > body\n", noteOpen + "<p>body</p>\n</div>\n"},
		{"escaped bracket", "> \\[!NOTE]\n> body\n", quoteOpen + "<p>[!NOTE]\nbody</p>\n" + quoteClose},
		{"entity bracket", "> &#91;!NOTE]\n> body\n", quoteOpen + "<p>[!NOTE]\nbody</p>\n" + quoteClose},
		{"triple quote", ">>> [!NOTE]\n> body\n", quoteOpen + quoteOpen + quoteOpen + "<p>[!NOTE]\nbody</p>\n" + quoteClose + quoteClose + quoteClose},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := p.HTML(tc.src); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestIsAlert(t *testing.T) {
	p := mdflow.New(mdflow.WithExtensions(alert.Alert))
	src := "> [!NOTE]\n> body\n\n> [!TIP]\n"
	var events []mdflow.EventType
	for e := range p.Events(src) {
		if alert.IsAlert(e) {
			events = append(events, e.Type)
		}
	}
	if want := []mdflow.EventType{mdflow.EnterEvent, mdflow.LeaveEvent}; !slices.Equal(events, want) {
		t.Errorf("IsAlert matched %v, want %v", events, want)
	}
}

func TestAlertStream(t *testing.T) {
	p := mdflow.New(mdflow.WithExtensions(alert.Alert))
	for _, tc := range []struct {
		name   string
		chunks []string
	}{
		{"marker only", []string{"> [!NOTE]\n"}},
		{"body arrives", []string{"> [!NO", "TE]\n", "> bo", "dy\n", "\n", "outside"}},
		{"lazy body arrives", []string{"> [!NOTE]\n", "first", "\n", "> continued\n"}},
		{"outside after quoted blank", []string{"> [!NOTE]\n", ">", "\n", "outside", "\n"}},
		{"quoted body after quoted blank", []string{"> [!NOTE]\n", ">\n", "> still", " body\n"}},
		{"list body arrives", []string{"> [!NOTE]\n", "> - first\n", ">\n", "> - second\n", "\n"}},
		{"multiline", strings.SplitAfter(multiline, "\n")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := p.Stream()
			var committed, fed strings.Builder
			for i, chunk := range tc.chunks {
				fed.WriteString(chunk)
				committed.WriteString(s.Feed(chunk))
				if fed.String() == "> [!NOTE]\n" && committed.Len() != 0 {
					t.Fatalf("marker alone committed %q", committed.String())
				}
				prov := s.Provisional()
				if again := s.Provisional(); again != prov {
					t.Fatalf("step %d: repeated Provisional returned %q, want %q", i, again, prov)
				}
				if got, want := committed.String()+prov, p.HTML(fed.String()); got != want {
					t.Fatalf("step %d after %q: got %q, want %q", i, chunk, got, want)
				}
			}
			committed.WriteString(s.Finish())
			if got, want := committed.String(), p.HTML(fed.String()); got != want {
				t.Fatalf("final: got %q, want %q", got, want)
			}
		})
	}
}
