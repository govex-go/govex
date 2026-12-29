package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/govex-go/govex/internal/parser"
)

func TestFormatFilePreservesGoXSource(t *testing.T) {
	const input = `mod app

export component App() {
	state count = 0

	// Preserve this comment.
	label:="hello"
	if count==0 {
		label="ready"
	}

	show := func() {
		@js(window.alert($label))
	}

	return (
		<main>
			<!-- Preserve this comment too. -->
			<button onClick={show}>{label}</button>
		</main>
	)
}

export component Footer() {
	text:="footer"
	return <footer>{text}</footer>
}
`
	want := strings.NewReplacer(
		`label:="hello"`, `label := "hello"`,
		`count==0`, `count == 0`,
		`label="ready"`, `label = "ready"`,
		`text:="footer"`, `text := "footer"`,
		"\treturn", "    return",
		"\t\t<main>", "        <main>",
		"\t\t\t<!--", "            <!--",
		"\t\t\t<button", "            <button",
		"\t\t</main>", "        </main>",
		"\t)\n", "    )\n",
	).Replace(input)
	path := filepath.Join(t.TempDir(), "App.gox")
	if err := os.WriteFile(path, []byte(input), 0o644); err != nil {
		t.Fatal(err)
	}
	for pass := 1; pass <= 2; pass++ {
		if err := formatFile(path, false); err != nil {
			t.Fatalf("format pass %d: %v", pass, err)
		}
		got, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != want {
			t.Fatalf("format pass %d:\ngot:\n%s\nwant:\n%s", pass, got, want)
		}
		if _, err := parser.Parse(string(got)); err != nil {
			t.Fatalf("formatted source no longer parses: %v", err)
		}
	}
}

func TestFormatGoXIndentation(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{
			name: "_mod.gox",
			input: `// Project modules
  map {
 // The app.
root -> "./_app.gox"
    pages
 -> "./core/{pages}/"
  }
`,
			want: `// Project modules
map {
    // The app.
    root -> "./_app.gox"
    pages
        -> "./core/{pages}/"
}
`,
		},
		{
			name:  "_mods.gox",
			input: "map {\r\n root -> \"./Hello.gox\"\r\n }\r\n",
			want:  "map {\r\n    root -> \"./Hello.gox\"\r\n}\r\n",
		},
		{
			name: "_app.gox",
			input: `mod __app__

 app {
 title = "Name {with braces}"
head (
 <meta
  name="description"
content="a > b"
 />
    )
 }

  routes {
 layout Main
 "/projects" {
   // Route parameters are part of the quoted pattern.
"/{id}" -> Detail
   "/docs" {
 "/" -> Docs
    }
  }
_ -> NotFound
 }
`,
			want: `mod __app__

app {
    title = "Name {with braces}"
    head (
        <meta
            name="description"
            content="a > b"
        />
    )
}

routes {
    layout Main
    "/projects" {
        // Route parameters are part of the quoted pattern.
        "/{id}" -> Detail
        "/docs" {
            "/" -> Docs
        }
    }
    _ -> NotFound
}
`,
		},
		{
			name: "App.gox",
			input: `mod app

export component App() {
 return (
 <main>
 <!-- Keep this comment.
      And its contents. -->
 {/* Keep this JSX comment. */}
 <p>Hello <strong>GoVex</strong>! {name}</p>
 <ul>
 @go(
                for _, item := range items {
 <li>{item}</li>
                }
 )
 </ul>
 </main>
 )
}
`,
			want: `mod app

export component App() {
    return (
        <main>
            <!-- Keep this comment.
      And its contents. -->
            {/* Keep this JSX comment. */}
            <p>Hello <strong>GoVex</strong>! {name}</p>
            <ul>
                @go(
                for _, item := range items {
                        <li>{item}</li>
                }
                )
            </ul>
        </main>
    )
}
`,
		},
		{
			name: "EarlyReturn.gox",
			input: `mod app
component App() {
    if ready {
 return (
<button
disabled
// Keep } and < in this comment.
title="a > b"
>OK</button>
 )
    }
 return <main />
}
`,
			want: `mod app
component App() {
    if ready {
        return (
            <button
                disabled
                // Keep } and < in this comment.
                title="a > b"
            >OK</button>
        )
    }
    return <main />
}
`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := FormatGoX(tt.name, tt.input)
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Fatalf("formatted source:\ngot:\n%s\nwant:\n%s", got, tt.want)
			}
			again, err := FormatGoX(tt.name, got)
			if err != nil {
				t.Fatal(err)
			}
			if again != got {
				t.Fatalf("second pass changed source:\n%s", again)
			}
		})
	}
}

func TestFormatGoXImports(t *testing.T) {
	const wrapped = "{\n    Alert,\n    Badge,\n    Button,\n    Card,\n    Input,\n    Toaster,\n}"
	const long = "{ Toaster, Card, Alert, Input, Badge, Button }"
	const unchanged = "mod app\n\n" +
		"from \"ui\" use {}\n" +
		"from \"ui\" use { Card }\n" +
		"from \"ui\" use {\n  Alert,\n  Badge\n}\n" +
		"from \"ui\" use ui\n" +
		"from \"ui\" use Card as Panel\n" +
		"from \"ui\" export *\n" +
		"from \"css\" use \"app.css\"\n" +
		"from \"css\" use { \"z.css\", \"a.css\", \"b.css\", \"c.css\", \"d.css\", \"e.css\" }\n" +
		"from \"css\" export { \"z.css\", \"a.css\" }\n" +
		"from \"ui\" use { Toaster, Card, // keep },\n Alert, Input, Badge, Button }\n" +
		"from \"ui\" export { Toaster, /* }, */ Card, Alert, Input, Badge, Button }\n" +
		"// from \"ui\" use { Toaster, Card, Alert, Input, Badge, Button }\n" +
		"var text = \"from \\\"ui\\\" use { Toaster, Card, Alert, Input, Badge, Button }\"\n"
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{
			name:  "five symbols",
			input: "mod app\nfrom \"ui\" use { Input, Card, Alert, Badge, Button }\n",
			want:  "mod app\nfrom \"ui\" use { Alert, Badge, Button, Card, Input }\n",
		},
		{
			name:  "six symbols",
			input: "mod app\nfrom \"vexui\" use " + long + " // keep\n",
			want:  "mod app\nfrom \"vexui\" use " + wrapped + " // keep\n",
		},
		{
			name:  "export",
			input: "mod app\nfrom \"vexui\" export " + long + "\n",
			want:  "mod app\nfrom \"vexui\" export " + wrapped + "\n",
		},
		{
			name:  "aliases and duplicates",
			input: "mod app\nfrom \"ui/{x}\" /* { */ use { Zebra as Alpha, Badge as Tag, Badge, Badge as Tag, }\nfrom \"ui\" export { Zebra as Alpha, Card }\n",
			want:  "mod app\nfrom \"ui/{x}\" /* { */ use { Badge, Badge as Tag, Badge as Tag, Zebra as Alpha }\nfrom \"ui\" export { Card, Zebra as Alpha }\n",
		},
		{
			name:  "long list with aliases",
			input: "mod app\nfrom \"ui\" use { F, E as Echo, D, C, B, A, A }\n",
			want:  "mod app\nfrom \"ui\" use {\n    A,\n    A,\n    B,\n    C,\n    D,\n    E as Echo,\n    F,\n}\n",
		},
		{
			name:  "CRLF",
			input: "mod app\r\nfrom \"vexui\" use " + long + "\r\n",
			want:  "mod app\r\nfrom \"vexui\" use " + strings.ReplaceAll(wrapped, "\n", "\r\n") + "\r\n",
		},
		{
			name:  "CRLF at end of file",
			input: "mod app\r\nfrom \"vexui\" use " + long,
			want:  "mod app\r\nfrom \"vexui\" use " + strings.ReplaceAll(wrapped, "\n", "\r\n"),
		},
		{
			name:  "preserved lists",
			input: unchanged,
			want:  unchanged,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := FormatGoX("App.gox", tt.input)
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Fatalf("formatted source:\ngot:\n%s\nwant:\n%s", got, tt.want)
			}
			if _, err := parser.Parse(got); err != nil {
				t.Fatalf("formatted source no longer parses: %v", err)
			}
			again, err := FormatGoX("App.gox", got)
			if err != nil {
				t.Fatal(err)
			}
			if again != got {
				t.Fatalf("second pass changed source:\n%s", again)
			}
		})
	}

	path := filepath.Join(t.TempDir(), "App.gox")
	input := "mod app\nfrom \"ui\" use { F, E, D, C, B, A\n"
	if err := os.WriteFile(path, []byte(input), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := formatFile(path, false); err == nil {
		t.Fatal("expected an error for an unterminated import list")
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != input {
		t.Fatalf("failed formatting changed source:\n%s", got)
	}
}
