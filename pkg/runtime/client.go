package runtime

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// Components that `govex build --client-js` translated to JavaScript. Generated code
// registers them, and client.js runs them in the browser.
var clientComponents struct {
	sync.RWMutex
	runtime string
	script  string // Built on first use
	names   map[reflect.Type]string
	js      map[string]string // Root components by hashed name
	childJS map[string]string // Child components by "pkg.Comp"
}

// RegisterClient is called by generated code. js is a JavaScript function that returns the
// same HTML as comp, runtime the helpers it needs, and styles the typed styles it uses.
func RegisterClient(comp Component, name, js, runtime string, styles ...any) {
	list := make([]clientStyle, len(styles))
	for i, s := range styles {
		list[i] = newClientStyle(s)
	}
	data, err := json.Marshal(list)
	if err != nil {
		panic(err) // Strings always encode
	}
	js = "{styles: " + string(data) + ", mount: " + strings.TrimSpace(js) + "}"

	c := &clientComponents
	c.Lock()
	defer c.Unlock()
	if c.names == nil {
		c.names, c.js, c.childJS = map[reflect.Type]string{}, map[string]string{}, map[string]string{}
	}
	// The hash keeps a tab that was open during an upgrade from running the old code for
	// a component that changed.
	sum := sha256.Sum256([]byte(runtime + js))
	hashed := name + "." + hex.EncodeToString(sum[:4])
	c.names[reflect.TypeOf(comp)], c.js[hashed], c.childJS[name] = hashed, js, js
	c.runtime, c.script = runtime, ""
}

// RegisterClientChild registers a translated component that takes props, so translated
// parent components can render it in the browser via ctx.RenderChild.
func RegisterClientChild(name, js, runtime string, styles ...any) {
	list := make([]clientStyle, len(styles))
	for i, s := range styles {
		list[i] = newClientStyle(s)
	}
	data, err := json.Marshal(list)
	if err != nil {
		panic(err)
	}
	js = "{styles: " + string(data) + ", mount: " + strings.TrimSpace(js) + "}"

	c := &clientComponents
	c.Lock()
	defer c.Unlock()
	if c.childJS == nil {
		c.childJS = map[string]string{}
	}
	c.childJS[name] = js
	c.runtime, c.script = runtime, ""
}

// ClientScript returns the script with every registered component, or "" without any.
func ClientScript() string {
	c := &clientComponents
	c.Lock()
	defer c.Unlock()
	if c.script == "" && (len(c.js) > 0 || len(c.childJS) > 0) {
		names := make([]string, 0, len(c.js))
		for name := range c.js {
			names = append(names, name)
		}
		sort.Strings(names)
		childNames := make([]string, 0, len(c.childJS))
		for name := range c.childJS {
			childNames = append(childNames, name)
		}
		sort.Strings(childNames)
		var b strings.Builder
		b.WriteString(c.runtime + "\nconst goxComponents = {};\nconst goxChildComponents = {};\n")
		for _, name := range names {
			b.WriteString("goxComponents[" + strconv.Quote(name) + "] = " + c.js[name] + ";\n")
		}
		for _, name := range childNames {
			b.WriteString("goxChildComponents[" + strconv.Quote(name) + "] = " + c.childJS[name] + ";\n")
		}
		c.script = b.String()
	}
	return c.script
}

// clientStyle is a typed style as $rt.classAndStyle in the JavaScript reads it.
type clientStyle struct {
	Class string      `json:"class,omitempty"`
	CSS   string      `json:"css,omitempty"`   // Inline
	Rules [][2]string `json:"rules,omitempty"` // Key and CSS, for RegisterStyle
}

func newClientStyle(v any) clientStyle {
	var s clientStyle
	if v == nil || isNilPtr(v) {
		return s
	}
	if a, ok := v.(AtRuleStyle); ok {
		keys, rules := a.CompileAtRules()
		for i := 0; i < len(keys) && i < len(rules); i++ {
			s.Rules = append(s.Rules, [2]string{keys[i], rules[i]})
		}
	}
	if r, ok := v.(RuleStyle); ok && r.HasRules() {
		if cls, css := r.CompileClass(); cls != "" {
			s.Class = cls
			s.Rules = append(s.Rules, [2]string{cls, css})
			return s
		}
	}
	s.CSS = fmt.Sprint(v)
	return s
}

func clientName(comp Component) string {
	c := &clientComponents
	c.RLock()
	defer c.RUnlock()
	return c.names[reflect.TypeOf(comp)]
}

// renderClientChild renders a component the browser can run, and names it on its first
// element. Its event IDs do not depend on the rest of the page, so as long as the browser
// runs it, the server has nothing to send for it.
func (c *Context) renderClientChild(w io.Writer, name, scope string, comp Component) error {
	id := scopeHash(scope)
	c.mu.Lock()
	prefix, seq := c.evtPrefix, c.evtSeq
	c.evtPrefix, c.evtSeq = id+"_", 0
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		c.evtPrefix, c.evtSeq = prefix, seq
		c.mu.Unlock()
	}()

	var buf bytes.Buffer
	err := c.Scoped(scope, comp).Render(&buf)
	html := buf.Bytes()
	if end := tagNameEnd(html); end > 0 && err == nil {
		if _, err := w.Write(html[:end]); err != nil {
			return err
		}
		if _, err := io.WriteString(w, ` data-gox-client="`+name+`" data-gox-client-id="`+id+`"`); err != nil {
			return err
		}
		html = html[end:]
	}
	if _, werr := w.Write(html); err == nil {
		err = werr
	}
	return err
}

// tagNameEnd returns where the name of the tag html starts with ends, or 0.
func tagNameEnd(html []byte) int {
	if len(html) < 2 || html[0] != '<' || (html[1]|0x20) < 'a' || (html[1]|0x20) > 'z' {
		return 0
	}
	return max(bytes.IndexAny(html, " />"), 0)
}
