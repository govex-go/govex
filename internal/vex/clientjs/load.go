package clientjs

import (
	"bytes"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// Package holds the components of one package of generated code.
type Package struct {
	Name       string // Such as ui
	ImportPath string
	Dir        string
	Components []Component
}

type listed struct {
	ImportPath, Dir, Name string
	GoFiles               []string
	ImportMap             map[string]string
}

// TranslateDir translates every component Vex generated below genDir. dir is where the
// go command runs, and env its environment (nil for the current one).
func TranslateDir(dir, genDir string, env []string) ([]Package, error) {
	listArgs := []string{"list", "-deps", "-json=ImportPath,Dir,Name,GoFiles,ImportMap"}
	switch base := filepath.Base(filepath.Clean(dir)); base {
	case ".gox", "_auto":
		// Scope to `.` and `./gen/...` so `.gox/pkg/...` (which may contain non-module
		// scripts or unreferenced Go files) is never walked by `go list ./...`.
		listArgs = append(listArgs, ".", "./gen/...")
	default:
		listArgs = append(listArgs, "./...")
		if relGen, relErr := filepath.Rel(filepath.Clean(dir), filepath.Clean(genDir)); relErr == nil {
			slashGen := filepath.ToSlash(relGen)
			if strings.HasPrefix(slashGen, ".") && slashGen != "." && !strings.HasPrefix(slashGen, "..") {
				listArgs = append(listArgs, "./"+slashGen+"/...")
			}
		}
	}
	cmd := exec.Command("go", listArgs...)
	cmd.Dir, cmd.Env = dir, env
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("go list: %w\n%s", err, strings.TrimSpace(stderr.String()))
	}
	im := &importer{fset: token.NewFileSet(), listed: map[string]*listed{}, done: map[string]*types.Package{"unsafe": types.Unsafe}}
	dec := json.NewDecoder(bytes.NewReader(out))
	for {
		p := &listed{}
		if err := dec.Decode(p); err == io.EOF {
			break
		} else if err != nil {
			return nil, fmt.Errorf("go list: %w", err)
		}
		im.listed[p.ImportPath] = p
	}

	genDir, err = filepath.Abs(genDir)
	if err != nil {
		return nil, err
	}
	genDir = realPath(genDir)
	var pkgs []Package
	for path, p := range im.listed {
		rel, err := filepath.Rel(genDir, realPath(p.Dir))
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			continue
		}
		info := &types.Info{
			Types:      map[ast.Expr]types.TypeAndValue{},
			Defs:       map[*ast.Ident]types.Object{},
			Uses:       map[*ast.Ident]types.Object{},
			Selections: map[*ast.SelectorExpr]*types.Selection{},
		}
		pkg, files, err := im.check(p, info)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		if comps := Translate(files, pkg, info); len(comps) > 0 {
			pkgs = append(pkgs, Package{Name: p.Name, ImportPath: path, Dir: p.Dir, Components: comps})
		}
	}
	sort.Slice(pkgs, func(i, j int) bool { return pkgs[i].ImportPath < pkgs[j].ImportPath })

	// Refuse any translated parent component whose child component stayed on the server.
	translated := map[string]bool{}
	for _, p := range pkgs {
		for _, c := range p.Components {
			if c.JS != "" {
				translated[Key(p.ImportPath, c.Name)] = true
			}
		}
	}
	changed := true
	for changed {
		changed = false
		for pi := range pkgs {
			for ci := range pkgs[pi].Components {
				c := &pkgs[pi].Components[ci]
				if c.JS == "" {
					continue
				}
				for _, childKey := range c.Children {
					if !translated[childKey] {
						c.Reasons = append(c.Reasons, "uses server-only child component "+childKey)
						c.JS = ""
						delete(translated, Key(pkgs[pi].ImportPath, c.Name))
						changed = true
						break
					}
				}
			}
		}
	}
	return pkgs, nil
}

// realPath follows links, because the go command and the caller may name the same
// directory differently. On macOS, for example, /var is a link to /private/var.
func realPath(dir string) string {
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		return real
	}
	return dir
}

// importer type checks dependencies from source. It only needs their declarations, so
// it skips function bodies and does not mind errors in them: a package written for a
// newer Go than this binary was built with still works.
type importer struct {
	fset   *token.FileSet
	listed map[string]*listed
	done   map[string]*types.Package
}

type importerFor struct {
	*importer
	importMap map[string]string
}

func (im importerFor) Import(path string) (*types.Package, error) {
	if mapped, ok := im.importMap[path]; ok {
		path = mapped
	}
	if p := im.done[path]; p != nil {
		return p, nil
	}
	l := im.listed[path]
	if l == nil {
		return nil, fmt.Errorf("package %s not found", path)
	}
	p, _, err := im.check(l, nil)
	im.done[path] = p
	return p, err
}

func (im *importer) check(l *listed, info *types.Info) (*types.Package, []*ast.File, error) {
	var files []*ast.File
	for _, name := range l.GoFiles {
		f, err := parser.ParseFile(im.fset, filepath.Join(l.Dir, name), nil, parser.SkipObjectResolution|parser.ParseComments)
		if f == nil {
			return nil, nil, err
		}
		files = append(files, f)
	}
	var firstErr error
	conf := types.Config{
		Importer:         importerFor{im, l.ImportMap},
		IgnoreFuncBodies: info == nil,
		FakeImportC:      true,
		Error: func(err error) {
			if firstErr == nil {
				firstErr = err
			}
		},
	}
	pkg, _ := conf.Check(l.ImportPath, im.fset, files, info)
	if info == nil {
		firstErr = nil
	}
	return pkg, files, firstErr
}

// RunsInBrowser reports whether client.js can run the component. The server sends the
// values of its parameters, so they must be plain values.
func (c Component) RunsInBrowser() bool { return c.JS != "" && (c.Props == 0 || c.PlainProps) }

// Key returns the name client.js knows a component by: the import path of its package,
// a dot and the name of its constructor without New, such as example.com/app/ui.Button.
// The import path, not the package name, keeps two packages that share a name apart.
func Key(importPath, ctor string) string {
	return importPath + "." + strings.TrimPrefix(strings.TrimPrefix(ctor, "New"), "new")
}

// Register returns a Go file that belongs to p's package and registers c, so that the
// browser runs it. Every component gets its own file, because the same import name can
// mean different packages in two .gox files. header is the first line.
func Register(p Package, c Component, header string) string {
	imports := []string{"\tgoxrt \"github.com/newoxanamerym/GoVex/pkg/runtime\"\n"}
	for name, path := range c.Imports {
		if name != "goxrt" {
			imports = append(imports, fmt.Sprintf("\t%s %q\n", name, path))
		}
	}
	sort.Strings(imports)
	compKey := Key(p.ImportPath, c.Name)
	if c.Props > 0 && !c.PlainProps {
		args := []string{strconv.Quote(compKey), strconv.Quote(c.JS), strconv.Quote(Runtime)}
		return fmt.Sprintf("%s\npackage %s\n\nimport (\n%s)\n\nfunc init() {\n\tgoxrt.RegisterClientChild(%s)\n}\n",
			header, p.Name, strings.Join(imports, ""), strings.Join(append(args, c.Styles...), ",\n\t\t"))
	}
	args := []string{"(*" + c.Type + ")(nil)", strconv.Quote(compKey), strconv.Quote(c.JS), strconv.Quote(Runtime)}
	register := "RegisterClient"
	if c.Props > 0 {
		register = "RegisterClientProps"
	}
	return fmt.Sprintf("%s\npackage %s\n\nimport (\n%s)\n\nfunc init() {\n\tgoxrt.%s(%s)\n}\n",
		header, p.Name, strings.Join(imports, ""), register, strings.Join(append(args, c.Styles...), ",\n\t\t"))
}

// JS returns one script with the runtime and every translated component of pkgs. It
// defines goxComponents, a map from "importpath.Constructor" to the function.
func JS(pkgs []Package) string {
	var b, index strings.Builder
	b.WriteString(Runtime)
	for i, p := range pkgs {
		for _, c := range p.Components {
			if c.JS == "" {
				continue
			}
			name := fmt.Sprintf("%s$%d", c.Name, i)
			b.WriteString(strings.Replace(c.JS, "function "+c.Name+"(", "function "+name+"(", 1))
			fmt.Fprintf(&index, "  %q: %s,\n", p.ImportPath+"."+c.Name, name)
		}
	}
	b.WriteString("const goxComponents = {\n" + index.String() + "};\n")
	return b.String()
}
