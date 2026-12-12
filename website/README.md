# GoVex website

The GoVex home page, docs and live examples. It is a GoVex app that uses only the Go standard library.

## Run it

```bash
go run ./cmd/govex dev website --port 6550
```

Before opening a pull request:

```bash
go run ./cmd/govex check website
go test ./internal/cli -run TestWebsite
```

`govex build website -o dist/website` writes a single binary. `go run ./scripts/export_pages` runs
`govex export website --out dist/pages --base /GoVex`, which starts that binary, follows every internal link from the home
page and writes the static copy for GitHub Pages. The examples need a server, so the
static copy says so instead of pretending to work.

## Where things are

| Path | What it holds |
| --- | --- |
| `_app.gox` | Page head and routes |
| `core/pages`, `core/layouts`, `core/components` | Pages, the header and footer, and shared components |
| `core/theme/styles.go` | Page layout as typed styles |
| `core/demos` | The examples. Each page shows the file it is running |
| `core/play` | The plain Go behind the examples, with tests |
| `core/catalog` | Titles, summaries and source files of the examples |
| `core/guides` | The Markdown renderer and copies of `docs/*.md` |
| `core/code` | The syntax highlighter |
| `public/site.css` | Colours, fonts, controls, prose and the look of the examples |
| `public/site.js` | Theme, copy buttons and the message log |

## Add an example

1. Write `core/demos/YourExample.gox`. Put ordinary Go in `core/play` and test it there.
2. Mount it in `core/demos/Stage.gox`.
3. Add an entry to `core/catalog/catalog.go`. It needs the name of an icon in `public/icons`.

## Change a guide

Edit the file in `docs/`, then copy it over. A test fails while the two differ.

```bash
cp docs/*.md website/core/guides/content/
```

## Credits

Line icons are from [Lucide](https://lucide.dev) (ISC) and the GitHub mark is from Simple Icons (CC0). The Red Hat fonts are
under the SIL Open Font License, included in `public/fonts`.
