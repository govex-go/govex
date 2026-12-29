package vex

import (
	"bytes"
	"errors"
	"fmt"
	"go/format"
	goparser "go/parser"
	"go/scanner"
	"go/token"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/govex-go/govex/internal/diag"
	"github.com/govex-go/govex/internal/modfile"
	"github.com/govex-go/govex/internal/parser"
)

const (
	RuntimeImportPath = "github.com/govex-go/govex/pkg/runtime"
	RouterImportPath  = "github.com/govex-go/govex/pkg/router"
)

// ScanCache shares read-only module and package scans across workers in one
// build or check. Start with a fresh zero value for each source snapshot.
type ScanCache struct {
	modules  sync.Map
	surfaces sync.Map
}

// Options configures Vex compilation behavior.
type Options struct {
	// Scans is optional. A nil cache keeps standalone compilations independent.
	Scans *ScanCache
	// ParsedFiles is the read-only source snapshot for a project build, keyed by file path.
	ParsedFiles map[string]*parser.File
	// PackageName overrides the `mod <name>` package declaration if non-empty.
	PackageName string
	// Format runs go/format on the generated Go source (default true when using DefaultOptions).
	Format bool
	// SourceFile is the path of the .gox file being compiled (for diagnostics and E030 checks).
	SourceFile string
	// SourceDir is the directory of the .gox file (used to resolve relative `.css` imports).
	SourceDir string
	// ModFile is the optional parsed `_mod.gox` / `_mods.gox` for resolving `from "..." use ...`.
	ModFile *modfile.ModFile
	// GenModule is the Go module path prefix for generated `.gox` packages (e.g. "__gox_internal__").
	GenModule string
	// GenPrefix is an optional sub-prefix under `gen/` (e.g. "__pkg__/vex_toast_a3f9c12b")
	// used to isolate third-party package modules from app modules.
	GenPrefix string
	// UserModule is the user's root `go.mod` module path (for resolving Go packages).
	UserModule string
	// ProjectDir is the root directory of the GoX project.
	ProjectDir string
}

// DefaultOptions returns the default Vex compiler options.
func DefaultOptions() Options {
	return Options{Format: true}
}

// Compile compiles a parsed .gox AST File into Go source code.
func Compile(file *parser.File, opts Options) ([]byte, error) {
	code, _, err := CompileWithLineMap(file, opts)
	return code, err
}

// CompileWithLineMap compiles a parsed .gox AST File into Go source code and a line map.
func CompileWithLineMap(file *parser.File, opts Options) ([]byte, *LineMap, error) {
	c := &compiler{
		file: file,
		opts: opts,
	}
	return c.compile(false)
}

// Check validates a parsed .gox file without producing formatted Go or a line map.
func Check(file *parser.File, opts Options) error {
	c := &compiler{file: file, opts: opts}
	_, _, err := c.compile(true)
	return err
}

// CompileSource parses and compiles .gox source code into Go source code.
func CompileSource(src string, opts Options) ([]byte, error) {
	astFile, err := parser.Parse(src)
	if err != nil {
		return nil, fmt.Errorf("vex parse: %w", err)
	}
	return Compile(astFile, opts)
}

func (opts Options) parseFile(srcPath string) (*parser.File, error) {
	if file := opts.ParsedFiles[srcPath]; file != nil {
		return file, nil
	}
	data, err := os.ReadFile(srcPath)
	if err != nil {
		return nil, fmt.Errorf("vex read %s: %w", srcPath, err)
	}
	file, err := parser.Parse(string(data))
	if err != nil {
		return nil, fmt.Errorf("vex parse %s: %w", srcPath, err)
	}
	return file, nil
}

// CompileFile reads a .gox file, compiles it with Vex, and writes `<name>_gox.go` into outDir/<pkg>/.
// Returns the path to the generated .go file.
func CompileFile(srcPath, outDir string, opts Options) (string, error) {
	targetPath, _, err := CompileFileWithLineMap(srcPath, outDir, opts)
	return targetPath, err
}

// CompileFileWithLineMap compiles a .gox file to `<name>_gox.go` and returns its path and line map.
func CompileFileWithLineMap(srcPath, outDir string, opts Options) (string, *LineMap, error) {
	astFile, err := opts.parseFile(srcPath)
	if err != nil {
		return "", nil, err
	}

	if opts.SourceFile == "" {
		opts.SourceFile = srcPath
	}
	if opts.SourceDir == "" {
		opts.SourceDir = filepath.Dir(srcPath)
	}
	pkgName := opts.PackageName
	if pkgName == "" {
		pkgName = EffectiveModuleName(srcPath, astFile.Module, opts.ModFile)
		opts.PackageName = pkgName
	}

	outBytes, lineMap, err := CompileWithLineMap(astFile, opts)
	if err != nil {
		return "", nil, fmt.Errorf("vex compile %s: %w", srcPath, err)
	}

	base := strings.TrimSuffix(filepath.Base(srcPath), filepath.Ext(srcPath))
	// Strip leading underscore in generated Go filenames (e.g. `_app.gox` -> `app_gox.go`)
	// because Go treats `*_test.go` specially and `_` prefixes are unnecessary in gen/.
	base = strings.TrimLeft(base, "_")
	if base == "" {
		base = "app"
	}
	targetDir := filepath.Join(outDir, filepath.FromSlash(opts.GenPrefix), pkgName)
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		return "", nil, fmt.Errorf("vex mkdir %s: %w", targetDir, err)
	}

	targetPath := filepath.Join(targetDir, strings.ToLower(base)+"_gox.go")
	if matchesGeneratedOutput(targetPath, outBytes) {
		return targetPath, lineMap, nil
	}
	if err := os.WriteFile(targetPath, outBytes, 0o644); err != nil {
		return "", nil, fmt.Errorf("vex write %s: %w", targetPath, err)
	}
	return targetPath, lineMap, nil
}

func matchesGeneratedOutput(path string, content []byte) bool {
	size := int64(len(content))
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() != size {
		return false
	}

	file, err := os.Open(path)
	if err != nil {
		return false
	}
	defer file.Close()

	// Read one extra byte to reject a file that grew after the size check.
	existing, err := io.ReadAll(io.LimitReader(file, size+1))
	return err == nil && bytes.Equal(existing, content)
}

// GeneratedHeader identifies files owned by the Vex compiler.
const GeneratedHeader = "// Code generated by Vex (GoVex compiler). DO NOT EDIT.\n"

type compiler struct {
	file              *parser.File
	opts              Options
	buf               bytes.Buffer
	usesFmt           bool
	usesIO            bool
	usesRuntime       bool
	usesRouter        bool
	usesServer        bool
	usesStrconv       bool
	usesStrings       bool
	usesMath          bool
	routerImportAlias string
	evtCounter        int
	childCounter      int
	funcParams        map[string]bool
	stringFuncParams  map[string]bool
	intentFuncs       map[string]string
	intentComponent   string
	actionFactories   map[string]map[string]intentAction
	flowActions       map[string]map[string]intentAction
	stateNames        map[string]bool
	boolStates        map[string]bool
	numericStates     map[string]string // bound state name -> "int" | "int64" | "float64"
	childrenParams    map[string]bool   // component params typed as runtime.Children / func(io.Writer) error
	resolvedImports   []resolvedGoxImport
	namedGoxAliases   map[string]bool // Go aliases added by `from "..." use { ... }`; pruned when unreferenced
	resolvedCSSFiles  []string
	inTextareaBind    bool
	compSymbols       map[string]string            // Named JSX Tag -> Go ctor call, e.g. "Header" -> "ui.NewHeader"
	compParams        map[string][]parser.Param    // Named JSX Tag / local component -> declared Go params
	routeSymbols      map[string]string            // Named Route -> Go builder func, e.g. "AdminRoutes" -> "admin.AdminRoutes"
	nsModules         map[string]*scannedGoxModule // Namespace alias -> scanned module info (for `<ui.Header />`)
	nsEncapSurfaces   map[string]*packageSurface   // Namespace alias -> encapsulated package surface
	reexportedComps   map[string]exportedSymbol    // Package entry collision tracking for exported components
	reexportedRoutes  map[string]exportedSymbol    // Package entry collision tracking for exported routes
	lineSpans         [][]LineSpan
}

func (c *compiler) compile(checkOnly bool) ([]byte, *LineMap, error) {
	pkgName := c.file.Module
	if c.opts.PackageName != "" {
		pkgName = c.opts.PackageName
	}
	if pkgName == "__route__" {
		pkgName = EffectiveModuleName(c.opts.SourceFile, pkgName, c.opts.ModFile)
	}

	c.compSymbols = make(map[string]string)
	c.compParams = make(map[string][]parser.Param)
	c.routeSymbols = make(map[string]string)
	c.nsModules = make(map[string]*scannedGoxModule)
	c.nsEncapSurfaces = make(map[string]*packageSurface)
	c.namedGoxAliases = make(map[string]bool)
	if err := c.validateAndResolveImports(); err != nil {
		return nil, nil, err
	}

	// Validate top-level Go declarations (type, const, var, func) before code generation
	if err := c.validateTopLevelGoDecls(); err != nil {
		return nil, nil, err
	}

	serverFuncs, err := c.validateAndCollectServerFuncs()
	if err != nil {
		return nil, nil, err
	}
	if len(serverFuncs) > 0 {
		c.usesFmt = true
		c.usesRuntime = true
	}

	// Render components and routes into a body buffer first so we know which stdlib imports are needed (e.g. fmt, strconv).
	var body bytes.Buffer
	if c.file.App != nil {
		c.buf.Reset()
		if err := c.emitAppConfig(c.file.App); err != nil {
			return nil, nil, err
		}
		body.Write(c.buf.Bytes())
		body.WriteByte('\n')
	}

	for _, rb := range c.file.Routes {
		c.buf.Reset()
		if err := c.emitRouteBlock(rb); err != nil {
			return nil, nil, err
		}
		body.Write(c.buf.Bytes())
		body.WriteByte('\n')
	}

	c.actionFactories = c.localIntentActions()
	for _, comp := range c.file.Components {
		c.buf.Reset()
		c.evtCounter = 0
		c.childCounter = 0
		c.boolStates = make(map[string]bool)
		c.numericStates = make(map[string]string)
		if err := c.emitComponent(comp); err != nil {
			return nil, nil, err
		}
		body.Write(c.buf.Bytes())
		body.WriteByte('\n')
	}
	c.buf.Reset()

	// Emit file header & imports
	c.buf.WriteString(GeneratedHeader + "\n")
	fmt.Fprintf(&c.buf, "package %s\n\n", pkgName)

	c.dropUnusedNamedImports(body.String(), serverFuncs)
	c.emitImports()
	for _, decl := range c.file.GoDecls {
		c.beginLine(&c.buf, decl.Line, decl.Line+strings.Count(decl.Code, "\n"))
		c.buf.WriteString(decl.Code)
		c.endLine(&c.buf, decl.Line)
		c.buf.WriteString("\n\n")
	}
	c.emitServerFuncs(pkgName, serverFuncs)
	c.buf.Write(body.Bytes())

	raw := c.buf.Bytes()
	if checkOnly {
		// Match go/format's syntax check for a complete Go file. The CLI
		// discards the output, so it doesn't need sorted imports or printing.
		_, err := goparser.ParseFile(token.NewFileSet(), "", raw, goparser.ParseComments|goparser.SkipObjectResolution)
		if err != nil {
			return nil, nil, generatedGoError(raw, err)
		}
		return nil, nil, nil
	}
	if !c.opts.Format {
		clean, lineMap := extractLineMap(raw, c.lineSpans)
		return clean, lineMap, nil
	}

	formatted, err := format.Source(raw)
	if err != nil {
		cleanRaw, _ := extractLineMap(raw, c.lineSpans)
		return cleanRaw, nil, generatedGoError(raw, err)
	}
	clean, lineMap := extractLineMap(formatted, c.lineSpans)
	return clean, lineMap, nil
}

func generatedGoError(raw []byte, err error) error {
	return fmt.Errorf("vex format generated Go: %w%s", err, sourceLine(raw, err))
}

// sourceLine quotes the line of generated code a syntax error points at.
func sourceLine(src []byte, err error) string {
	var list scanner.ErrorList
	if !errors.As(err, &list) || len(list) == 0 {
		return ""
	}
	lines := strings.Split(string(src), "\n")
	if n := list[0].Pos.Line; n >= 1 && n <= len(lines) {
		return "\n  in: " + strings.TrimSpace(lines[n-1])
	}
	return ""
}

func (c *compiler) validateTopLevelGoDecls() error {
	if len(c.file.GoDecls) == 0 {
		return nil
	}
	var errs diag.List
	fset := token.NewFileSet()
	for _, decl := range c.file.GoDecls {
		src := "package _\n" + decl.Code + "\n"
		if _, err := goparser.ParseFile(fset, "", src, 0); err != nil {
			if el, ok := err.(scanner.ErrorList); ok {
				for _, e := range el {
					mappedLine := decl.Line + e.Pos.Line - 2
					if mappedLine < decl.Line {
						mappedLine = decl.Line
					}
					errs = append(errs, diag.Diagnostic{
						File:     c.diagFile(),
						Line:     mappedLine,
						Col:      e.Pos.Column,
						Code:     "E005",
						Severity: diag.Error,
						Message:  e.Msg,
					})
				}
			} else {
				errs = append(errs, diag.Diagnostic{
					File:     c.diagFile(),
					Line:     decl.Line,
					Code:     "E005",
					Severity: diag.Error,
					Message:  err.Error(),
				})
			}
		}
	}
	if errs.HasErrors() {
		return errs
	}
	return nil
}

func (c *compiler) diagFile() string {
	if c.opts.SourceFile != "" {
		return filepath.Base(c.opts.SourceFile)
	}
	return c.file.Module + ".gox"
}
