package runtime

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"math"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"
)

// Generated code registers client components and flow intents here for client.js.
var clientComponents struct {
	sync.RWMutex
	runtime string
	script  string // Built on first use
	names   map[reflect.Type]string
	props   map[reflect.Type]bool // Components whose constructor takes parameters
	js      map[string]string     // Root components by hashed name
	childJS map[string]string     // Child components by "importpath.Comp"
	intents map[string]string     // Pure flow intent functions by content hash
}

// RegisterClient is called by generated code. js is a JavaScript function that returns the
// same HTML as comp, runtime the helpers it needs, and styles the typed styles it uses.
func RegisterClient(comp Component, name, js, runtime string, styles ...any) {
	registerClient(comp, false, name, js, runtime, styles)
}

// RegisterClientProps is RegisterClient for a component whose constructor takes parameters.
// It runs in the browser where generated code renders it with RenderChildProps.
func RegisterClientProps(comp Component, name, js, runtime string, styles ...any) {
	registerClient(comp, true, name, js, runtime, styles)
}

func registerClient(comp Component, props bool, name, js, runtime string, styles []any) {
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
	if c.props == nil {
		c.props = map[reflect.Type]bool{}
	}
	c.props[reflect.TypeOf(comp)] = props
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

// ClientScript returns the registered client components and flow intents, or an empty string.
func ClientScript() string {
	c := &clientComponents
	c.Lock()
	defer c.Unlock()
	if c.script == "" && (len(c.js) > 0 || len(c.childJS) > 0 || len(c.intents) > 0) {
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
		if len(c.intents) > 0 {
			ids := make([]string, 0, len(c.intents))
			for id := range c.intents {
				ids = append(ids, id)
			}
			sort.Strings(ids)
			fmt.Fprintf(&b, "const goxIntentBits = %d;\nconst goxIntents = Object.create(null);\n", strconv.IntSize)
			for _, id := range ids {
				fmt.Fprintf(&b, "goxIntents[%q] = %s;\n", id, c.intents[id])
			}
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

// clientName returns the name comp runs under in the browser, and whether its constructor
// takes parameters.
func clientName(comp Component) (string, bool) {
	c := &clientComponents
	c.RLock()
	defer c.RUnlock()
	t := reflect.TypeOf(comp)
	return c.names[t], c.props[t]
}

// maxSafe is the largest whole number JavaScript holds exactly.
const maxSafe = 1<<53 - 1

// clientProps encodes the values passed to a constructor for client.js. It reports false
// for a value that the browser would not read back as the same value.
func clientProps(vals []any) (string, bool) {
	out := make([]any, len(vals))
	for i, v := range vals {
		r := reflect.ValueOf(v)
		switch r.Kind() {
		case reflect.Bool:
			out[i] = r.Bool()
		case reflect.String:
			if !utf8.ValidString(r.String()) {
				return "", false
			}
			out[i] = r.String()
		case reflect.Int, reflect.Int64:
			if n := r.Int(); n > maxSafe || n < -maxSafe {
				return "", false
			}
			out[i] = r.Int()
		case reflect.Float64:
			f := r.Float()
			if math.IsInf(f, 0) || math.IsNaN(f) || (f == 0 && math.Signbit(f)) {
				return "", false
			}
			out[i] = f
		default:
			return "", false
		}
	}
	// The attribute is escaped when it is written, so the JSON needs no HTML escaping.
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(out); err != nil {
		return "", false
	}
	return strings.TrimSuffix(b.String(), "\n"), true
}

// renderClientChild renders a component the browser can run, and names it on its first
// element. Its event IDs do not depend on the rest of the page, so as long as the browser
// runs it, the server has nothing to send for it.
func (c *Context) renderClientChild(w io.Writer, name, scope string, comp Component, props string) error {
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
	out := buf.Bytes()
	if end := tagNameEnd(out); end > 0 && err == nil {
		if _, err := w.Write(out[:end]); err != nil {
			return err
		}
		if _, err := io.WriteString(w, ` data-gox-client="`+name+`" data-gox-client-id="`+id+`"`); err != nil {
			return err
		}
		if props != "" {
			if _, err := io.WriteString(w, ` data-gox-client-props="`+html.EscapeString(props)+`"`); err != nil {
				return err
			}
		}
		out = out[end:]
	}
	if _, werr := w.Write(out); err == nil {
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
