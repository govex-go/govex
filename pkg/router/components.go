package router

import (
	"io"
	"strings"

	goxrt "github.com/newoxanamerym/GoVex/pkg/runtime"
)

// LinkProps configures a <router.Link> anchor component.
type LinkProps struct {
	To          string
	Class       string
	ActiveClass string
	Style       any
	ActiveStyle any
	Replace     bool
	Target      string
	// NoFocus opts this link's SPA navigation out of the client.js route
	// focus management (the new route title is still announced via the
	// aria-live region). Focus stays where the user left it instead of
	// moving to <main>/<h1>; use it when the destination manages focus
	// itself, e.g. by opening a dialog.
	NoFocus bool
	// Exact marks the link active only on its own path. By default a link also
	// stays active on subpaths, so "/projects" is active on "/projects/123".
	Exact bool
}

// NewLink renders an <a> element wired for SPA History API + WebSocket navigation when internal.
func NewLink(ctx *goxrt.Context, props LinkProps, children func(w io.Writer) error) goxrt.Component {
	return &linkComponent{
		ctx:      ctx,
		props:    props,
		children: children,
	}
}

type linkComponent struct {
	ctx      *goxrt.Context
	props    LinkProps
	children func(w io.Writer) error
}

func (l *linkComponent) Render(w io.Writer) error {
	href := l.props.To
	if href == "" {
		href = "/"
	}

	if _, err := io.WriteString(w, "<a"); err != nil {
		return err
	}
	if err := goxrt.WriteAttr(w, "href", href); err != nil {
		return err
	}

	isInternal := l.props.Target == "" && !isExternalOrHashHref(href)
	if isInternal {
		if err := goxrt.WriteAttr(w, "data-gox-link", "1"); err != nil {
			return err
		}
		if l.props.Replace {
			if err := goxrt.WriteAttr(w, "data-gox-replace", "1"); err != nil {
				return err
			}
		}
		if l.props.NoFocus {
			if err := goxrt.WriteAttr(w, "data-gox-no-focus", "1"); err != nil {
				return err
			}
		}
	}
	if l.props.Target != "" {
		if err := goxrt.WriteAttr(w, "target", l.props.Target); err != nil {
			return err
		}
	}

	active := false
	if isInternal && !strings.HasPrefix(strings.TrimSpace(href), "?") {
		nav := Use(l.ctx)
		if l.props.Exact {
			active = nav.IsExact(href)
		} else {
			active = nav.IsActive(href)
		}
	}
	if active {
		if err := goxrt.WriteAttr(w, "aria-current", "page"); err != nil {
			return err
		}
	}

	cls := l.props.Class
	if active && l.props.ActiveClass != "" {
		if cls != "" {
			cls += " " + l.props.ActiveClass
		} else {
			cls = l.props.ActiveClass
		}
	}
	st := l.props.Style
	if active && l.props.ActiveStyle != nil {
		st = l.props.ActiveStyle
	}
	if cls != "" || st != nil {
		if err := goxrt.WriteClassAndStyle(w, l.ctx, cls, st); err != nil {
			return err
		}
	}

	if _, err := io.WriteString(w, ">"); err != nil {
		return err
	}
	if l.children != nil {
		if err := l.children(w); err != nil {
			return err
		}
	}
	_, err := io.WriteString(w, "</a>")
	return err
}

func isExternalOrHashHref(href string) bool {
	trimmed := strings.TrimSpace(href)
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "//") || strings.HasPrefix(lower, "#") {
		return true
	}
	if colonIdx := strings.IndexByte(lower, ':'); colonIdx != -1 {
		if slashIdx := strings.IndexAny(lower, "/?#"); slashIdx == -1 || colonIdx < slashIdx {
			return true
		}
	}
	return false
}

// NewOutlet renders the next nested sub-layout or matched page component in the active layout chain.
func NewOutlet(ctx *goxrt.Context) goxrt.Component {
	return &outletComponent{ctx: ctx}
}

type outletComponent struct {
	ctx *goxrt.Context
}

func (o *outletComponent) Render(w io.Writer) error {
	return o.ctx.RenderOutlet(w)
}
