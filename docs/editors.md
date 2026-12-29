# Editor Setup for GoX

The GoVex CLI includes a language server for `.gox` files. These examples
start it with `govex lsp` over standard input and output. They configure
language-server features (completion, hover, go-to-definition,
diagnostics, formatting, and quick fixes), not GoX syntax highlighting.

`govex lsp` advertises `documentFormattingProvider` and formats `.gox`,
`_mod.gox`, and `_mods.gox` buffers with the same pipeline as `govex fmt`.
If the buffer has a parse error, formatting returns no edits. The VS Code
extension enables format-on-save for the `gox` and `gox-mod` languages;
you can override `editor.formatOnSave` in your own settings. Other LSP
clients can request `textDocument/formatting` or format on save using the
same server.

Quick fixes are LSP code actions on Vex diagnostics: `W033` offers to turn a
stale `name := expr` or `var name [type] = expr` into `derived name [type] = expr`,
and `E031` offers to add `export` to the component or `routes` block in the
file that declares it.

[Install the GoVex CLI](getting-started.md#installation) and make sure
`govex` is on your editor's `PATH`. For Go-aware completion, hover, and
navigation inside Go expressions, also install `gopls` and make it available
to GoVex:

```sh
go install golang.org/x/tools/gopls@latest
```

Open a `.gox` file in a GoVex project to try the integration. Inside a component,
type `ctx.` to complete methods such as `Update` and `Viewport`, or hover over
`ctx` to see its type. The editor recognizes the implicit runtime context
without an extra component parameter or import.

## Neovim 0.11+

Add this to `init.lua`. It uses Neovim's built-in LSP client and does not
require a plugin:

```lua
vim.filetype.add({ extension = { gox = "gox" } })

vim.lsp.config("govex", {
  cmd = { "govex", "lsp" },
  filetypes = { "gox" },
  root_markers = { "_mod.gox", "_mods.gox", "_app.gox", "main.go" },
})

vim.lsp.enable("govex")
```

Open a `.gox` file and run `:checkhealth vim.lsp` to check that the client
attached. If it did not, check `:set filetype?` (it should show `gox`) and
`:echo executable('govex')` (it should show `1`).

## Helix

Add this to your Helix `languages.toml` (typically
`~/.config/helix/languages.toml` on Linux and macOS, or
`%AppData%\helix\languages.toml` on Windows):

```toml
[language-server.govex]
command = "govex"
args = ["lsp"]

[[language]]
name = "gox"
scope = "source.gox"
language-id = "gox"
file-types = ["gox"]
roots = ["_mod.gox", "_mods.gox", "_app.gox", "main.go"]
language-servers = ["govex"]
```

Restart Helix and run `hx --health gox` to check that it finds `govex`. This
example does not install a tree-sitter grammar; that is separate from LSP.

## Emacs 29+ (Eglot)

Add this to `init.el`. The small derived mode lets Eglot use GoVex only
for `.gox` buffers, without replacing the language server for `.go` files:

```elisp
(define-derived-mode gox-mode prog-mode "GoX"
  "Major mode for GoX files.")

(add-to-list 'auto-mode-alist '("\\.gox\\'" . gox-mode))

(with-eval-after-load 'eglot
  (add-to-list 'eglot-server-programs '(gox-mode . ("govex" "lsp"))))
```

After loading the configuration, open a `.gox` file and run `M-x eglot`.
For automatic startup in GoX buffers, add
`(add-hook 'gox-mode-hook #'eglot-ensure)`.

## Suppressing Diagnostics (`@govex-ignore`)

To ignore editor diagnostics on a specific line (similar to `// @ts-ignore`), place a `// @govex-ignore` (or `// @gox-ignore`) comment on the line above, or inline at the end of the line. Inside JSX markup, `{/* @govex-ignore */}` and `<!-- @govex-ignore -->` are also supported.

```go
// @govex-ignore
msg := fmt.Sprintf("hi %s", name)

// @govex-ignore W033
copy := count + 1
```

You can optionally list one or more diagnostic codes (such as `W033` or `E034`) after `@govex-ignore` to suppress only those codes on the target line.
