package guides

import (
	"strings"
	"testing"

	"github.com/govex-go/govex/docs"
)

func TestRender(t *testing.T) {
	for _, tc := range []struct{ name, src, want string }{
		{"escapes html", "a <script>x</script>", "<p>a &lt;script&gt;x&lt;/script&gt;</p>"},
		{"inline", "**b** *i* `a<b` [x](https://go.dev)", `<strong>b</strong> <em>i</em> <code>a&lt;b</code> <a href="https://go.dev">x</a>`},
		{"unsafe url", "[x](javascript:alert)", `<a href="#">x</a>`},
		{"guide link", "[r](routing.md#guards)", `<a href="/docs/routing#guards" data-gox-link="1">r</a>`},
		{"code link text", "[`a`](routing.md)", `data-gox-link="1"><code>a</code></a>`},
		{"nested list", "- a\n  - b\n- c", "<ul>\n<li>a\n<ul>\n<li>b</li>\n</ul>\n</li>\n<li>c</li>\n</ul>"},
		{"fence in item", "1. a\n   ```bash\n   ls\n   ```\n2. b", "<code>ls</code></pre></div>\n</li>\n<li>b</li>"},
		{"table pipe", "| a | b |\n| --- | --- |\n| `x|y` | z |", "<td><code>x|y</code></td><td>z</td>"},
		{"heading id", "## Set `up` & go", `<h2 id="set-up--go">`},
		{"unclosed", "a ** b ` c [d", "<p>a ** b ` c [d</p>"},
	} {
		if got := string(Render(tc.src).Body); !strings.Contains(got, tc.want) {
			t.Errorf("%s:\n got %s\nwant %s", tc.name, got, tc.want)
		}
	}
}

func TestGuideLinksResolve(t *testing.T) {
	ids := map[string]bool{}
	for _, g := range All() {
		ids["/docs/"+g.Slug] = true
		if len(g.Doc.Headings) == 0 {
			t.Errorf("%s has no headings", g.Slug)
		}
		for _, h := range g.Doc.Headings {
			ids["/docs/"+g.Slug+"#"+h.ID] = true
		}
	}
	for _, g := range All() {
		for _, part := range strings.Split(string(g.Doc.Body), `href="`)[1:] {
			href, _, _ := strings.Cut(part, `"`)
			if strings.HasPrefix(href, "#") {
				href = "/docs/" + g.Slug + href
			}
			if strings.HasPrefix(href, "/docs/") && !ids[href] {
				t.Errorf("%s links to missing %s", g.Slug, href)
			}
		}
	}
}

func TestEveryDocIsListed(t *testing.T) {
	files, err := docs.Files.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	listed := map[string]bool{}
	for _, g := range index {
		listed[g.Slug+".md"] = true
	}
	for _, f := range files {
		if !listed[f.Name()] {
			t.Errorf("docs/%s is not in the guide index", f.Name())
		}
	}
}

func TestGroups(t *testing.T) {
	seen, total := map[string]bool{}, 0
	for _, g := range Groups() {
		if g.Name == "" || seen[g.Name] {
			t.Errorf("group %q is empty or split in two", g.Name)
		}
		seen[g.Name] = true
		total += len(g.Guides)
	}
	if total != len(index) {
		t.Errorf("groups hold %d of %d guides", total, len(index))
	}
}

func TestFilter(t *testing.T) {
	if got := Filter("undo"); len(got) != 1 || got[0].Slug != "flow-state" {
		t.Errorf("filter undo: %d guides", len(got))
	}
	if len(Filter(" ")) != len(index) || len(Filter("zzz")) != 0 {
		t.Error("blank query must match all and nonsense none")
	}
}
