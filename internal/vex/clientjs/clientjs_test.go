package clientjs_test

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/newoxanamerym/GoVex/internal/parser"
	"github.com/newoxanamerym/GoVex/internal/vex"
	"github.com/newoxanamerym/GoVex/internal/vex/clientjs"
)

// project compiles testdata with Vex into a module of its own and translates it.
func project(t *testing.T) (dir string, pkgs []clientjs.Package) {
	t.Helper()
	root, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	dir = t.TempDir()
	write(t, filepath.Join(dir, "go.mod"), "module sample\n\ngo 1.22\n\nrequire github.com/newoxanamerym/GoVex v0.0.0\n\nreplace github.com/newoxanamerym/GoVex => "+filepath.ToSlash(root)+"\n")
	theme, err := os.ReadFile("testdata/theme/theme.go")
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, "theme", "theme.go"), string(theme))
	files, _ := filepath.Glob("testdata/*.gox")
	for _, f := range files {
		opts := vex.DefaultOptions()
		opts.UserModule = "sample"
		if _, err := vex.CompileFile(f, filepath.Join(dir, "gen"), opts); err != nil {
			t.Fatal(err)
		}
	}
	pkgs, err = clientjs.TranslateDir(dir, filepath.Join(dir, "gen"), env())
	if err != nil {
		t.Fatal(err)
	}
	return dir, pkgs
}

func env() []string { return append(os.Environ(), "GOWORK=off", "GOFLAGS=-mod=mod") }

// Each component in Server.gox is refused for the reason in its comment.
func TestRefusals(t *testing.T) {
	src, err := os.ReadFile("testdata/Server.gox")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{}
	for _, m := range regexp.MustCompile(`// want: (.+)\r?\ncomponent (\w+)`).FindAllStringSubmatch(string(src), -1) {
		want["new"+m[2]] = strings.TrimSpace(m[1])
	}
	_, pkgs := project(t)
	for _, p := range pkgs {
		for _, c := range p.Components {
			if p.Name != "server" {
				if len(c.Reasons) > 0 {
					t.Errorf("%s stays on the server: %s", c.Name, strings.Join(c.Reasons, "; "))
				}
				continue
			}
			if len(c.Reasons) == 0 || c.Reasons[0] != want[c.Name] {
				t.Errorf("%s: got reasons %q, want %q", c.Name, c.Reasons, want[c.Name])
			}
			delete(want, c.Name)
		}
	}
	for name := range want {
		t.Errorf("%s was not found", name)
	}
}

// A project can be reached through a link, as temporary directories are on macOS.
func TestTranslateThroughALink(t *testing.T) {
	dir, want := project(t)
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(dir, link); err != nil {
		t.Skipf("cannot make a link: %v", err)
	}
	for _, paths := range [][2]string{{link, dir}, {dir, link}} {
		got, err := clientjs.TranslateDir(paths[0], filepath.Join(paths[1], "gen"), env())
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != len(want) {
			t.Errorf("found %d packages through a link, want %d", len(got), len(want))
		}
	}
}

// Random sessions go through the Go component and the JavaScript one. Both must print
// the same HTML and CSS after every event.
func TestJavaScriptMatchesGo(t *testing.T) {
	node := findNode(t)
	dir, pkgs := project(t)
	replay(t, node, dir, pkgs, 400)
}

// replay records sessions with a generated Go program and replays them in Node.
func replay(t *testing.T, node, dir string, pkgs []clientjs.Package, sessions int) {
	t.Helper()
	var imports, runs strings.Builder
	for i, p := range pkgs {
		used := false
		for _, c := range p.Components {
			if c.JS == "" || !strings.HasPrefix(c.Name, "New") {
				continue
			}
			used = true
			var styles []string
			for _, s := range c.Styles {
				styles = append(styles, "style("+s+")")
			}
			fmt.Fprintf(&runs, "\trecord(%q, func(ctx *goxrt.Context) goxrt.Component { return p%d.%s(ctx) }, []any{%s})\n", p.ImportPath+"."+c.Name, i, c.Name, strings.Join(styles, ", "))
		}
		if used {
			fmt.Fprintf(&imports, "\tp%d %q\n", i, p.ImportPath)
		}
	}
	for name, path := range map[string]string{"theme": "sample/theme", "styles": "github.com/newoxanamerym/GoVex/pkg/styles"} {
		if strings.Contains(runs.String(), "style("+name+".") {
			fmt.Fprintf(&imports, "\t%q\n", path)
		}
	}
	driver, err := os.ReadFile("testdata/driver.go.txt")
	if err != nil {
		t.Fatal(err)
	}
	src := strings.NewReplacer("/*IMPORTS*/", imports.String(), "/*RUNS*/", runs.String(), "/*SESSIONS*/", fmt.Sprint(sessions)).Replace(string(driver))
	write(t, filepath.Join(dir, "driver", "main.go"), src)
	js, err := os.ReadFile("testdata/replay.js")
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, "replay.js"), clientjs.JS(pkgs)+string(js))

	traces := filepath.Join(dir, "traces.jsonl")
	cmd := exec.Command("go", "run", "./driver", traces)
	cmd.Dir, cmd.Env = dir, env()
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("recording: %v\n%s", err, out)
	}
	out, err := exec.Command(node, filepath.Join(dir, "replay.js"), traces).CombinedOutput()
	if err != nil {
		t.Fatalf("replaying: %v\n%s", err, out)
	}
	var results []struct {
		Name                          string
		Sessions, Steps, Refused, Bad int
		Diff                          string
	}
	if err := json.Unmarshal(out, &results); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if len(results) == 0 {
		t.Fatal("no sessions were replayed")
	}
	for _, r := range results {
		t.Logf("%-24s %6d steps equal, %d of %d sessions handed to the server", r.Name, r.Steps, r.Refused, r.Sessions)
		if r.Bad > 0 {
			t.Errorf("%s: %d sessions differ, the first one at\n%s", r.Name, r.Bad, r.Diff)
		}
		if r.Steps < r.Sessions {
			t.Errorf("%s: only %d steps were compared", r.Name, r.Steps)
		}
	}
}

func TestStep4ServerFuncChildAndJS(t *testing.T) {
	dir := t.TempDir()
	write := func(rel, content string) {
		t.Helper()
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	repo, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	write("go.mod", fmt.Sprintf("module step4test\n\ngo 1.24\n\nrequire github.com/newoxanamerym/GoVex v0.0.0\nreplace github.com/newoxanamerym/GoVex => %s\n", repo))

	goxSrc := `mod app

var secretKey = "top-secret"

server func Echo(msg string) (string, error) {
	return secretKey + ":" + msg, nil
}

component Badge(label string) {
	return (<span>{label}</span>)
}

export component ClientPage() {
	state text = "hi"
	save := func() {
		res, err := Echo(text)
		if err == nil {
			text = res
		}
		@js(console.log($text))
	}
	return (<div><Badge label={text} /><button type="button" onClick={save}>{text}</button></div>)
}

export component Leaky() {
	return (<p>{secretKey}</p>)
}
`
	f, err := parser.Parse(goxSrc)
	if err != nil {
		t.Fatal(err)
	}
	goCode, err := vex.Compile(f, vex.Options{Format: true})
	if err != nil {
		t.Fatal(err)
	}
	write("app_gox.go", string(goCode))

	pkgs, err := clientjs.TranslateDir(dir, dir, append(os.Environ(), "GOWORK=off"))
	if err != nil {
		t.Fatalf("TranslateDir: %v", err)
	}
	if len(pkgs) != 1 {
		t.Fatalf("expected 1 package, got %d", len(pkgs))
	}

	byName := map[string]clientjs.Component{}
	for _, c := range pkgs[0].Components {
		byName[c.Name] = c
	}

	badge := byName["newBadge"]
	if badge.JS == "" || badge.Props != 1 {
		t.Fatalf("expected newBadge translated with Props=1, got Props=%d Reasons=%v", badge.Props, badge.Reasons)
	}

	page := byName["NewClientPage"]
	if page.JS == "" || len(page.Reasons) > 0 {
		t.Fatalf("expected NewClientPage translated cleanly, got Reasons=%v", page.Reasons)
	}
	for _, want := range []string{
		`async () =>`,
		`await ctx.CallServer("app.Echo"`,
		`ctx.ExecJS("console.log($text)"`,
		`ctx.RenderChild(w,`,
		`"step4test.Badge"`,
	} {
		if !strings.Contains(page.JS, want) {
			t.Errorf("expected %q in NewClientPage JS:\n%s", want, page.JS)
		}
	}

	leaky := byName["NewLeaky"]
	if leaky.JS != "" || len(leaky.Reasons) == 0 {
		t.Fatalf("expected NewLeaky capturing non-rendered package var to stay on server, got JS=%q Reasons=%v", leaky.JS, leaky.Reasons)
	}
}
