package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"

	"github.com/govex-go/govex/internal/cli"
	"github.com/govex-go/govex/internal/lsp"
	"github.com/govex-go/govex/internal/modfile"
	"github.com/govex-go/govex/internal/parser"
	"github.com/govex-go/govex/internal/vex"
)

// Version is set at build time via -ldflags "-X main.Version=...".
var Version = "dev"

func resolveVersion() string {
	modVersion := ""
	if info, ok := debug.ReadBuildInfo(); ok {
		modVersion = info.Main.Version
	}
	return resolveVersionFrom(Version, modVersion)
}

func resolveVersionFrom(ldflagsVersion, moduleVersion string) string {
	if ldflagsVersion != "" && ldflagsVersion != "dev" {
		return ldflagsVersion
	}
	if moduleVersion != "" && moduleVersion != "(devel)" {
		return moduleVersion
	}
	return "dev"
}

func main() {
	cli.SDKVersion = resolveVersion()
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	if len(args) == 0 {
		printUsage()
		return 1
	}

	if len(args) > 1 && hasHelpFlag(args[1:]) {
		if args[0] == "add" && len(args) > 2 && (args[1] == "cp" || args[1] == "copy") {
			if printCommandHelp("add cp") {
				return 0
			}
		}
		if printCommandHelp(args[0]) {
			return 0
		}
	}

	switch args[0] {
	case "init":
		if err := runInit(args[1:]); err != nil {
			cli.PrintBuildError("Init Error", err)
			return 1
		}
	case "fmt":
		if err := runFmt(args[1:]); err != nil {
			var needsFormatting *cli.NeedsFormattingError
			if errors.As(err, &needsFormatting) {
				fmt.Fprintln(os.Stderr, needsFormatting)
			} else {
				cli.PrintBuildError("Fmt Error", err)
			}
			return 1
		}

	case "dev":
		cfg, err := parseDevArgs(args[1:])
		if err != nil {
			fmt.Fprintf(os.Stderr, "govex dev error: %v\n", err)
			return 1
		}
		if err := cli.RunDev(cli.DevOptions{
			ProjectDir:    cfg.dir,
			Port:          cfg.port,
			ClientJS:      cfg.clientJS,
			AllowLocalExt: cfg.allowLocalExt,
			PreviewFile:   cfg.previewFile,
			DevTools:      cfg.devTools,
		}); err != nil {
			fmt.Fprintf(os.Stderr, "govex dev error: %v\n", err)
			return 1
		}

	case "check":
		if err := runCheck(args[1:]); err != nil {
			cli.PrintBuildError("Check Error", err)
			return 1
		}
	case "doctor":
		if err := runDoctor(args[1:]); err != nil {
			cli.PrintBuildError("Doctor Error", err)
			return 1
		}
	case "build":
		dir, outBin, port, clientJS, allowLocalExt, err := parseBuildArgs(args[1:])
		if err != nil {
			cli.PrintBuildError("Build Error", err)
			return 1
		}
		if err := runBuild(dir, outBin, port, clientJS, allowLocalExt); err != nil {
			cli.PrintBuildError("Build Error", err)
			return 1
		}

	case "export":
		if err := runExport(args[1:]); err != nil {
			cli.PrintBuildError("Export Error", err)
			return 1
		}

	case "add":
		if err := cli.RunAdd(args[1:]); err != nil {
			cli.PrintBuildError("Add Error", err)
			return 1
		}

	case "search":
		if err := cli.RunSearch(args[1:]); err != nil {
			cli.PrintBuildError("Search Error", err)
			return 1
		}

	case "remove", "pkg":
		if args[0] == "pkg" {
			if len(args) < 2 || args[1] != "rm" {
				fmt.Fprintln(os.Stderr, "usage: govex pkg rm <alias> [dir]")
				return 1
			}
			args = args[1:]
		}
		if err := cli.RunRemove(args[1:]); err != nil {
			cli.PrintBuildError("Remove Error", err)
			return 1
		}

	case "install":
		if err := cli.RunInstall(args[1:]); err != nil {
			cli.PrintBuildError("Install Error", err)
			return 1
		}

	case "lsp":
		if err := lsp.NewServer(os.Stdin, os.Stdout).Serve(); err != nil {
			fmt.Fprintf(os.Stderr, "govex lsp error: %v\n", err)
			return 1
		}

	case "parse":
		if len(args) < 2 {
			fmt.Fprintln(os.Stderr, "usage: govex parse <file.gox> [--json]")
			return 1
		}
		filePath := args[1]
		asJSON := len(args) > 2 && args[2] == "--json"
		if err := runParse(filePath, asJSON); err != nil {
			fmt.Fprintf(os.Stderr, "govex parse error: %v\n", err)
			return 1
		}
	case "compile":
		if len(args) < 2 {
			fmt.Fprintln(os.Stderr, "usage: govex compile <file.gox> [--out <dir>] [--stdout]")
			return 1
		}
		filePath := args[1]
		outDir := ".gox/gen"
		toStdout := false
		for i := 2; i < len(args); i++ {
			switch args[i] {
			case "--stdout":
				toStdout = true
			case "--out":
				if i+1 == len(args) || args[i+1] == "--stdout" || args[i+1] == "--out" {
					fmt.Fprintln(os.Stderr, "govex compile: --out requires a directory")
					return 1
				}
				i++
				outDir = args[i]
			}
		}
		if err := runCompile(filePath, outDir, toStdout); err != nil {
			fmt.Fprintf(os.Stderr, "vex compile error: %v\n", err)
			return 1
		}
	case "version", "-v", "--version":
		fmt.Printf("govex %s\n", resolveVersion())
	case "help", "-h", "--help":
		if len(args) > 1 && printCommandHelp(args[1]) {
			return 0
		}
		printUsage()
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n", args[0])
		printUsage()
		return 1
	}
	return 0
}

func printUsage() {
	fmt.Println(`GoVex — Fullstack Go-First UI Framework (Compiler: Vex, Files: .gox)

Usage:
  govex init [dir] [--template app|minimal|flow|fullstack|ext] [--force] Scaffold a new GoVex starter project
  govex dev [dir] [--port 3000] [--client-js] [--allow-local-ext] [--preview <file.gox>] [--devtools] Start dev server with live reload & zero-downtime proxy
  govex check [dir] [--typecheck|-t] [--allow-local-ext] [--refresh-cache]
                                                   Check sources; optionally typecheck Go or refresh caches
  govex doctor [dir] [--preflight]                 Diagnose project setup or run first-run environment preflight
  govex build [dir] [-o <binary>] [--port 3000] [--client-js] [--allow-local-ext] Compile .gox files with Vex and build a single native binary
  govex export [dir] [--out dist] [--base /subpath] [--client-js] [--force] Export the app's pages as a static site (GitHub Pages, Netlify, ...)
  govex add <name|url[@version]> [--as <alias>] [dir] Install a GoVex package into .gox/pkg/ and record it in _mod.gox / _mod.lock
  govex add cp <source> [--out <dir>] [--as <alias>] [--force] [dir] Copy a .gox file or directory into your project and configure _mod.gox
  govex search [query]                             Search packages in the GoVex registry
  govex remove <alias> [dir]                      Remove a package and its unused dependencies
  govex pkg rm <alias> [dir]                      Alias for govex remove
  govex install [dir]                              Restore packages from _mod.lock into .gox/pkg/
  govex lsp                                        Start the GoVex Language Server (LSP over stdio)
  govex parse <file.gox> [--json]                  Parse a .gox file and inspect its AST & resolved imports
  govex compile <file.gox> [--out <dir>] [--stdout] Compile a .gox file to Go using Vex
  govex version                                    Print the GoVex CLI version
  govex fmt [dir] [--check]                          Format a .gox file or directory`)
}

func hasHelpFlag(args []string) bool {
	for _, a := range args {
		if a == "--" {
			return false
		}
		if a == "-h" || a == "--help" {
			return true
		}
	}
	return false
}

var commandHelpText = map[string]string{
	"init": `Usage: govex init [dir] [--template app|minimal|flow|fullstack|ext] [--force]

Scaffold a new GoVex starter project.

Flags:
  --template <name>   Template: app (default), minimal, flow, fullstack, ext
  --force             Overwrite existing files in target directory
  -h, --help          Show this help message`,
	"dev": `Usage: govex dev [dir] [--port 3000] [--client-js] [--allow-local-ext] [--preview <file.gox>] [--devtools]

Start the GoVex dev server with live reload and zero-downtime reverse proxy.

Flags:
  -p, --port <port>       Public dev proxy port (default: 3000)
  --client-js             Run components in the browser where possible, and list which ones
  --allow-local-ext       Allow relative local extension paths outside project root
  --preview <file.gox>    Preview a single .gox file inside a pkg { ... } extension repo
  --devtools              Show component renders and build times in the page
  -h, --help              Show this help message`,
	"check": `Usage: govex check [dir] [--typecheck|-t] [--allow-local-ext] [--refresh-cache]

Validate _mod.gox, .gox syntax, Vex compilation, and lint rules.
By default, skip Go typechecking and avoid writing generated sources.

Flags:
  --allow-local-ext       Allow relative local extension paths outside project root
  -t, --typecheck         Stage generated Go and check it and sibling Go packages without linking
  --refresh-cache         Regenerate .gox/_sdk, .gox/_govex, and purge lsp_shadow_v2
  -h, --help              Show this help message`,
	"doctor": `Usage: govex doctor [dir] [--preflight]

Diagnose local Go/GoVex environment and project configuration.

Flags:
  --preflight             Run strict first-run preflight checks (Go version, module, starter build)
  -h, --help              Show this help message`,
	"build": `Usage: govex build [dir] [-o <binary>] [--port 3000] [--client-js] [--allow-local-ext]

Compile .gox files with Vex and build a single native Go binary.

Flags:
  -o, --out <path>        Output binary path (resolved relative to current directory)
  -p, --port <port>       Default HTTP listen port baked into the binary (default: 3000)
  --client-js             Run components in the browser where possible, and list which ones
  --allow-local-ext       Allow relative local extension paths outside project root
  -h, --help              Show this help message`,
	"export": `Usage: govex export [dir] [--out dist] [--base /subpath] [--client-js] [--force]

Export the app's routes as a static site.

Flags:
  -o, --out <dir>         Output directory (default: dist)
  --base <path>           Base URL subpath (e.g. /my-repo)
  --client-js             Keep components that can run in the browser working on the static site
  --force                 Overwrite existing output directory
  -h, --help              Show this help message`,
	"add": `Usage:
  govex add <name|url[@version]> [--as <alias>] [--allow-insecure-http] [dir]
  govex add cp|copy <source> [--out <dir>] [--as <alias>] [--force] [--allow-insecure-http] [dir]

Install a GoVex extension (by registry short name or repository URL) into .gox/pkg/ and record it in _mod.gox / _mod.lock,
or use "govex add cp" ("govex add copy") to vendor a local or remote .gox file/folder directly into your project source tree.

Flags:
  --as <alias>            Override the _mod.gox alias name
  --out, -o <dir>         (cp/copy) Relative destination directory inside project root
  --force, -f             (cp/copy) Overwrite existing destination files
  --allow-insecure-http   Allow plain http:// archive URLs
  -h, --help              Show this help message`,
	"add cp": `Usage: govex add cp|copy <source> [--out <dir>] [--as <alias>] [--force] [--allow-insecure-http] [dir]

Copy a local or remote .gox file or component directory directly into [dir]/[--out],
align its top-level "mod <alias>" declaration, and configure _mod.gox (_mods.gox) automatically.

Examples:
  govex add cp ../other-app/core/ui/Modal.gox --out core/ui
  govex add copy ./shared/cards --out core/cards --as cards
  govex add cp vexui//components/feedback/Toaster.gox --out core/ui
  govex add cp github.com/org/kit//ui/dialogs@v0.2.0 --out core/dialogs

Flags:
  -o, --out <dir>         Relative destination directory inside project root
  --as <alias>            Override the _mod.gox alias name
  -f, --force             Overwrite existing destination files
  --allow-insecure-http   Allow plain http:// archive URLs
  -h, --help              Show this help message`,
	"search": `Usage: govex search [query]

Search packages in the GoVex package registry (govex-go/registry).

Flags:
  -h, --help              Show this help message`,
	"remove": `Usage: govex remove <alias> [dir]

Remove an installed GoVex package and prune unused dependencies.`,
	"pkg": `Usage: govex pkg rm <alias> [dir]

Manage installed GoVex packages (alias for govex remove).`,
	"install": `Usage: govex install [dir]

Restore locked GoVex packages from _mod.lock into .gox/pkg/.`,
	"lsp": `Usage: govex lsp

Start the GoVex Language Server (LSP over stdio).`,
	"parse": `Usage: govex parse <file.gox> [--json]

Parse a .gox file and inspect its AST and resolved imports.`,
	"compile": `Usage: govex compile <file.gox> [--out <dir>] [--stdout]

Compile a single .gox file to Go source using Vex.`,
	"fmt": `Usage: govex fmt [dir] [--check]

Format .gox files in place (or verify formatting with --check).`,
	"version": `Usage: govex version

Print the GoVex CLI version.`,
}

func printCommandHelp(cmd string) bool {
	txt, ok := commandHelpText[cmd]
	if !ok {
		return false
	}
	fmt.Println(txt)
	return true
}
func runFmt(args []string) error {
	dir := "."
	hasDir := false
	check := false

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--check":
			check = true
		case strings.HasPrefix(arg, "-"):
			return fmt.Errorf("unknown fmt option %q", arg)
		case hasDir:
			return fmt.Errorf("usage: govex fmt [path] [--check]")
		default:
			dir = arg
			hasDir = true
		}

	}

	err := cli.Fmt(cli.FmtOptions{
		Dir:   dir,
		Check: check,
	})

	if err != nil {
		return err
	}

	if !check {
		fmt.Println("    govex formatted")
	}

	return nil

}

func runInit(args []string) error {
	dir := "."
	hasDir := false
	tmpl := ""
	force := false

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--force" || arg == "-f":
			force = true
		case arg == "--template" || arg == "-t":
			if i+1 >= len(args) || strings.HasPrefix(args[i+1], "-") {
				return fmt.Errorf("usage: govex init [dir] [--template app|minimal|flow|fullstack|ext] [--force]")
			}
			i++
			tmpl = args[i]
		case strings.HasPrefix(arg, "--template="):
			tmpl = strings.TrimPrefix(arg, "--template=")
			if strings.TrimSpace(tmpl) == "" {
				return fmt.Errorf("usage: govex init [dir] [--template app|minimal|flow|fullstack|ext] [--force]")
			}
		case strings.HasPrefix(arg, "-t="):
			tmpl = strings.TrimPrefix(arg, "-t=")
			if strings.TrimSpace(tmpl) == "" {
				return fmt.Errorf("usage: govex init [dir] [--template app|minimal|flow|fullstack|ext] [--force]")
			}
		case strings.HasPrefix(arg, "-"):
			return fmt.Errorf("unknown flag %q\nusage: govex init [dir] [--template app|minimal|flow|fullstack] [--force]", arg)
		default:
			if hasDir {
				return fmt.Errorf("unexpected extra argument %q\nusage: govex init [dir] [--template app|minimal|flow|fullstack] [--force]", arg)
			}
			dir = arg
			hasDir = true
		}
	}

	res, err := cli.InitProject(cli.InitOptions{
		Dir:      dir,
		Template: tmpl,
		Force:    force,
	})
	if err != nil {
		return err
	}

	fmt.Printf("  %s %s %s\n",
		cli.BoldGreen("✓ Initialized"),
		cli.Bold(res.Dir),
		cli.Dim(fmt.Sprintf("(template: %s, module: %s)", res.Template, res.Module)))
	for _, rel := range res.Files {
		fmt.Printf("    %s %s\n", cli.Green("+"), rel)
	}
	fmt.Println()
	if dir != "." {
		fmt.Printf("  Next steps:\n    cd %s\n    govex dev\n", dir)
	} else {
		fmt.Println("  Next steps:\n    govex dev")
	}
	fmt.Println("    govex check\n    govex build")
	return nil
}

type devArgsConfig struct {
	dir           string
	port          int
	clientJS      bool
	allowLocalExt bool
	previewFile   string
	devTools      bool
}

func parseDevArgs(args []string) (devArgsConfig, error) {
	cfg := devArgsConfig{dir: ".", port: 3000}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--client-js":
			cfg.clientJS = true
		case arg == "--devtools":
			cfg.devTools = true
		case arg == "--allow-local-ext":
			cfg.allowLocalExt = true
		case arg == "--preview":
			if i+1 >= len(args) {
				return devArgsConfig{}, fmt.Errorf("missing .gox file path for --preview")
			}
			i++
			cfg.previewFile = args[i]
		case strings.HasPrefix(arg, "--preview="):
			val := strings.TrimPrefix(arg, "--preview=")
			if strings.TrimSpace(val) == "" {
				return devArgsConfig{}, fmt.Errorf("missing .gox file path for --preview")
			}
			cfg.previewFile = val
		case arg == "--port" || arg == "-p":
			if i+1 >= len(args) {
				return devArgsConfig{}, fmt.Errorf("missing value for %s", arg)
			}
			p, convErr := strconv.Atoi(args[i+1])
			if convErr != nil || p <= 0 || p > 65535 {
				return devArgsConfig{}, fmt.Errorf("invalid port %q", args[i+1])
			}
			cfg.port = p
			i++
		case strings.HasPrefix(arg, "--port=") || strings.HasPrefix(arg, "-p="):
			val := strings.SplitN(arg, "=", 2)[1]
			p, convErr := strconv.Atoi(val)
			if convErr != nil || p <= 0 || p > 65535 {
				return devArgsConfig{}, fmt.Errorf("invalid port %q", val)
			}
			cfg.port = p
		case strings.HasPrefix(arg, "-"):
			return devArgsConfig{}, fmt.Errorf("unknown flag %q", arg)
		default:
			if cfg.dir == "." {
				cfg.dir = arg
			}
		}
	}
	return cfg, nil
}

func runCheck(args []string) error {
	const usage = "usage: govex check [dir] [--typecheck|-t] [--allow-local-ext] [--refresh-cache]"
	var refreshCache, typecheck bool
	dir := "."
	hasDir := false
	allowLocalExt := false
	for _, arg := range args {
		switch {
		case arg == "--typecheck", arg == "-t":
			typecheck = true
		case arg == "--refresh-cache":
			refreshCache = true
		case arg == "--allow-local-ext":
			allowLocalExt = true
		case strings.HasPrefix(arg, "-"), hasDir:
			return fmt.Errorf(usage)
		default:
			dir = arg
			hasDir = true
		}
	}
	b, err := cli.NewBuilder(dir)
	if err != nil {
		return err
	}
	b.AllowLocalExt = allowLocalExt
	checked, err := b.Check()
	if err == nil && refreshCache {
		err = b.RefreshCache()
	}
	if err == nil && typecheck {
		err = b.Typecheck()
	}
	if err == nil {
		fmt.Printf("Checked %d .gox file(s)\n", checked)
	}
	return err
}

func runDoctor(args []string) error {
	dir := "."
	hasDir := false
	preflight := false
	for _, arg := range args {
		switch {
		case arg == "--preflight":
			preflight = true
		case strings.HasPrefix(arg, "-"), hasDir:
			return fmt.Errorf("usage: govex doctor [dir] [--preflight]")
		default:
			dir = arg
			hasDir = true
		}
	}
	var code int
	if preflight {
		code = cli.DoctorPreflight(dir)
	} else {
		code = cli.Doctor(dir)
	}
	if code != 0 {
		return fmt.Errorf("doctor checks failed with exit code %d", code)
	}
	return nil
}

const exportUsage = "usage: govex export [dir] [--out dist] [--base /subpath] [--client-js] [--force]"

func runExport(args []string) error {
	opts, err := parseExportArgs(args)
	if err != nil {
		return err
	}
	_, err = cli.Export(opts)
	return err
}

func parseExportArgs(args []string) (cli.ExportOptions, error) {
	opts := cli.ExportOptions{ProjectDir: ".", OutDir: "dist"}
	hasDir := false
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--out" || arg == "-o" || arg == "--base":
			if i+1 >= len(args) || strings.HasPrefix(args[i+1], "-") {
				return opts, fmt.Errorf("%s requires a value\n%s", arg, exportUsage)
			}
			i++
			if arg == "--base" {
				opts.BasePath = args[i]
			} else {
				opts.OutDir = args[i]
			}
		case strings.HasPrefix(arg, "--out="):
			opts.OutDir = strings.TrimPrefix(arg, "--out=")
		case strings.HasPrefix(arg, "-o="):
			opts.OutDir = strings.TrimPrefix(arg, "-o=")
		case strings.HasPrefix(arg, "--base="):
			opts.BasePath = strings.TrimPrefix(arg, "--base=")
		case arg == "--client-js":
			opts.ClientJS = true
		case arg == "--force":
			opts.Force = true
		case strings.HasPrefix(arg, "-"):
			return opts, fmt.Errorf("unknown flag %q\n%s", arg, exportUsage)
		default:
			if hasDir {
				return opts, fmt.Errorf("unexpected extra argument %q\n%s", arg, exportUsage)
			}
			opts.ProjectDir = arg
			hasDir = true
		}
	}
	if strings.TrimSpace(opts.OutDir) == "" {
		return opts, fmt.Errorf("--out requires a directory\n%s", exportUsage)
	}
	return opts, nil
}

func parseBuildArgs(args []string) (dir, outBin string, port int, clientJS, allowLocalExt bool, err error) {
	dir = "."
	port = 3000
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "-o" || arg == "--out":
			if i+1 >= len(args) {
				return "", "", 0, false, false, fmt.Errorf("%s requires an output binary path", arg)
			}
			i++
			outBin = args[i]
		case arg == "-p" || arg == "--port":
			if i+1 >= len(args) {
				return "", "", 0, false, false, fmt.Errorf("%s requires a port number (1-65535)", arg)
			}
			i++
			p, convErr := strconv.Atoi(args[i])
			if convErr != nil || p < 1 || p > 65535 {
				return "", "", 0, false, false, fmt.Errorf("invalid port %q: must be between 1 and 65535", args[i])
			}
			port = p
		case strings.HasPrefix(arg, "--port="):
			raw := strings.TrimPrefix(arg, "--port=")
			p, convErr := strconv.Atoi(raw)
			if convErr != nil || p < 1 || p > 65535 {
				return "", "", 0, false, false, fmt.Errorf("invalid port %q: must be between 1 and 65535", raw)
			}
			port = p
		case strings.HasPrefix(arg, "-p="):
			raw := strings.TrimPrefix(arg, "-p=")
			p, convErr := strconv.Atoi(raw)
			if convErr != nil || p < 1 || p > 65535 {
				return "", "", 0, false, false, fmt.Errorf("invalid port %q: must be between 1 and 65535", raw)
			}
			port = p
		case arg == "--client-js":
			clientJS = true
		case arg == "--allow-local-ext":
			allowLocalExt = true
		case strings.HasPrefix(arg, "-"):
			return "", "", 0, false, false, fmt.Errorf("unknown build flag %q", arg)
		default:
			if dir == "." {
				dir = arg
			}
		}
	}
	return dir, outBin, port, clientJS, allowLocalExt, nil
}

func runBuild(dir, outBin string, port int, clientJS, allowLocalExt bool) error {
	b, err := cli.NewBuilder(dir)
	if err != nil {
		return err
	}
	b.ClientJS = clientJS
	b.AllowLocalExt = allowLocalExt
	if port > 0 {
		b.DefaultPort = port
	}
	if outBin == "" {
		name := filepath.Base(b.ProjectDir)
		if runtime.GOOS == "windows" {
			name += ".exe"
		}
		outBin = filepath.Join("dist", name)
	} else if !filepath.IsAbs(outBin) {
		if absOut, absErr := filepath.Abs(outBin); absErr == nil {
			outBin = absOut
		}
	}
	stats, err := b.Build(outBin, false)
	if err != nil {
		return err
	}
	info, _ := os.Stat(stats.OutputPath)
	sizeMB := float64(0)
	if info != nil {
		sizeMB = float64(info.Size()) / (1024 * 1024)
	}
	fmt.Printf("  %s %s %s\n",
		cli.BoldGreen("✓ Built"),
		cli.Bold(stats.OutputPath),
		cli.Dim(fmt.Sprintf("(%.2f MB) — Vex: %d file(s) in %dms, Go: %dms",
			sizeMB, stats.GoxCompiled, stats.VexTime.Milliseconds(), stats.GoBuildTime.Milliseconds())))
	if clientJS {
		cli.PrintClientJS(os.Stdout, stats.Client)
	}
	return nil
}

func runCompile(filePath, outDir string, toStdout bool) error {
	opts := buildCompileOptions(filePath)
	if toStdout {
		data, err := os.ReadFile(filePath)
		if err != nil {
			return err
		}
		out, err := vex.CompileSource(string(data), opts)
		if err != nil {
			return err
		}
		fmt.Print(string(out))
		return nil
	}

	target, err := vex.CompileFile(filePath, outDir, opts)
	if err != nil {
		return err
	}
	fmt.Printf("Vex compiled %s -> %s\n", filePath, target)
	return nil
}

func buildCompileOptions(filePath string) vex.Options {
	absFile, err := filepath.Abs(filePath)
	if err != nil {
		absFile = filePath
	}
	opts := vex.DefaultOptions()
	opts.SourceFile = absFile
	opts.SourceDir = filepath.Dir(absFile)

	if mf := findModFile(opts.SourceDir); mf != nil {
		opts.ModFile = mf
		opts.ProjectDir = mf.RootDir
		opts.UserModule = parseRootModuleName(filepath.Join(mf.RootDir, "go.mod"))
		opts.GenModule = "__gox_internal__"
		if opts.UserModule != "" {
			if _, err := os.Stat(filepath.Join(mf.RootDir, "main.go")); err == nil {
				opts.GenModule = opts.UserModule
			}
		}
	}
	return opts
}

func parseRootModuleName(goModPath string) string {
	data, err := os.ReadFile(goModPath)
	if err != nil {
		return ""
	}
	for _, rawLine := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(rawLine)
		if strings.HasPrefix(line, "module ") {
			return strings.TrimSpace(strings.TrimPrefix(line, "module "))
		}
	}
	return ""
}

func runParse(filePath string, asJSON bool) error {
	data, err := os.ReadFile(filePath)
	if err != nil {
		return err
	}

	astFile, err := parser.Parse(string(data))
	if err != nil {
		return err
	}

	if asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(astFile)
	}

	// Try to locate _mod.gox walking up from filePath
	mf := findModFile(filepath.Dir(filePath))

	fmt.Printf("Module: %s\n", astFile.Module)
	if len(astFile.GoxImports) > 0 {
		fmt.Println("GoX Imports:")
		for _, imp := range astFile.GoxImports {
			resolved := ""
			if mf != nil {
				if p, err := mf.Resolve(imp.From); err == nil {
					resolved = " -> " + p
				} else {
					resolved = " -> (unresolved: " + err.Error() + ")"
				}
			}
			fmt.Printf("  from %q use %v%s\n", imp.From, imp.Items, resolved)
		}
	}
	if len(astFile.GoImports) > 0 {
		fmt.Println("Go Imports:")
		for _, imp := range astFile.GoImports {
			fmt.Printf("  %q\n", imp.Path)
		}
	}
	fmt.Printf("Components (%d):\n", len(astFile.Components))
	for _, c := range astFile.Components {
		fmt.Printf("  - %s (exported=%v, params=%d, states=%d, earlyReturns=%d, @js=%d)\n",
			c.Name, c.Exported, len(c.Params), len(c.States), len(c.EarlyReturns), len(c.JSCalls))
		for _, st := range c.States {
			fmt.Printf("      state %s = %s\n", st.Name, st.Init)
		}
		for _, js := range c.JSCalls {
			fmt.Printf("      @js#%d (return=%v, type=%q, clientOnly=%v, vars=%v): %s\n",
				js.ID, js.HasReturn, js.ReturnType, js.InlineClient, js.InjectedVars, js.Code)
		}
	}
	return nil
}

func findModFile(startDir string) *modfile.ModFile {
	dir, err := filepath.Abs(startDir)
	if err != nil {
		return nil
	}
	for {
		if mf, err := modfile.Load(dir); err == nil {
			return mf
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return nil
		}
		dir = parent
	}
}
