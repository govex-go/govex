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
			got, err := formatGoX(tt.name, tt.input)
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Fatalf("formatted source:\ngot:\n%s\nwant:\n%s", got, tt.want)
			}
			again, err := formatGoX(tt.name, got)
			if err != nil {
				t.Fatal(err)
			}
			if again != got {
				t.Fatalf("second pass changed source:\n%s", again)
			}
		})
	}
}
