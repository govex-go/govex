# Styling and Responsive Design

GoVex provides four styling mechanisms, led by `govex/styles` — a typed, pure-Go styling system that compiles responsive breakpoints, pseudo-states, dark mode, and CSS container queries into native CSS with **zero JavaScript overhead**.

---

## Styling Approaches

1. **Typed Go styles (`import "govex/styles"`)**: Compose reusable, type-checked `styles.Style` structs directly in Go.
2. **Scoped CSS blocks (`@style(...)`)**: Embed plain CSS inside any `.gox` component or file header.
3. **External stylesheets (`from "css" use "app.css"`)**: Load `.css` files declared via `_mod.gox` aliases.
4. **Standard HTML `class="..."`**: Use any external or utility CSS class names normally.

> [!TIP]
> **Modularize styles as apps grow:** Keeping large `styles.Style{...}` definitions or long CSS blocks inside every `.gox` component quickly hurts readability. Prefer placing shared design tokens and `styles.Style` definitions in a dedicated Go package (`core/theme/`, scaffolded with `styles.go` — which you can split across multiple files like `tokens.go`, `home.style.go`, `cards.style.go`) or importing external stylesheets via `from "css" use "app.css"`. See [Sharing Styles Across Components](#sharing-styles-across-gox-components-via-a-go-package) below.

---

## Responsive by Design (`govex/styles`)

When a `styles.Style` contains only static declarations, GoVex writes a plain inline `style="..."` attribute.

When a style defines any responsive rule, interactive state, dark-mode override, or container query (`HasRules() == true`), Vex and `pkg/runtime` automatically:

1. Compile all rules deterministically into a hashed class (`gx-<8-hex-chars>`) using SHA-256 (`CompileClass()`).
2. Emit `class="... gx-xxxxxxxx"` (merging cleanly with any existing `class` attribute and omitting inline `style` so CSS cascade overrides work cleanly).
3. Register the deduplicated stylesheet rules once per render pass and inject them into `<style id="gox-dynamic-styles">` during SSR and WebSocket DOM patches.

### Typed Style Fields

Use the fields below for CSS declarations. Each accepts a string, and `Style.CSS()` skips empty values. The same fields work in nested styles and keyframe steps. `Merge` keeps the original value unless the override supplies a non-empty string.

| Group | Fields |
| --- | --- |
| Layout | `Display`, `FlexDirection`, `JustifyContent`, `AlignItems`, `FlexWrap`, `Gap`, `Flex`, `FlexGrow`, `FlexShrink`, `AlignSelf`, `JustifySelf` |
| Grid | `GridCols`, `GridTemplateColumns`, `GridTemplateRows`, `GridColumn`, `GridRow`, `GridAutoFlow`, `Order` |
| Size | `Width`, `Height`, `MinWidth`, `MaxWidth`, `MinHeight`, `MaxHeight` |
| Position | `Position`, `Inset`, `Top`, `Right`, `Bottom`, `Left`, `ZIndex` |
| Box model | `Overflow`, `OverflowX`, `OverflowY`, `BoxSizing`, `ObjectFit`, `AspectRatio` |
| Margins | `Margin`, `MarginTop`, `MarginRight`, `MarginBottom`, `MarginLeft`, `ScrollMarginTop` |
| Padding | `Padding`, `PaddingTop`, `PaddingRight`, `PaddingBottom`, `PaddingLeft` |
| Borders | `Border`, `BorderTop`, `BorderRight`, `BorderBottom`, `BorderLeft`, `BorderColor`, `BorderCollapse`, `Radius` |
| Color and effects | `Bg`, `BackgroundImage`, `BackgroundRepeat`, `BackgroundSize`, `BackgroundPosition`, `BackgroundClip`, `WebkitBackgroundClip`, `WebkitTextFillColor`, `Color`, `Shadow`, `BackdropFilter`, `Filter`, `MixBlendMode`, `Isolation`, `Opacity`, `ClipPath`, `MaskImage`, `WebkitMaskImage` |
| SVG | `StrokeDasharray`, `StrokeDashoffset` |
| Interaction | `Content`, `Cursor`, `PointerEvents`, `Visibility`, `UserSelect`, `Resize`, `Appearance`, `AccentColor`, `ListStyle` |
| Outline | `Outline`, `OutlineColor`, `OutlineOffset` |
| Motion | `Transform`, `TransformOrigin`, `TransformStyle`, `Perspective`, `BackfaceVisibility`, `Transition`, `TransitionBehavior`, `ViewTransitionName`, `ViewTransitionClass`, `Animation`, `AnimationTimeline`, `AnimationRange`, `ScrollTimeline`, `ScrollTimelineName`, `ScrollTimelineAxis`, `ViewTimeline`, `ViewTimelineName`, `ViewTimelineAxis`, `ViewTimelineInset`, `TimelineScope`, `OffsetPath`, `OffsetDistance`, `OffsetRotate`, `OffsetAnchor`, `WillChange` |
| Scroll | `ScrollbarWidth`, `ScrollbarColor`, `ScrollbarGutter`, `OverscrollBehavior`, `ScrollBehavior`, `InterpolateSize` |
| Font | `FontFamily`, `FontSize`, `FontWeight`, `FontStyle`, `FontVariantNumeric` |
| Text | `TextAlign`, `TextDecoration`, `TextDecorationColor`, `TextUnderlineOffset`, `TextTransform`, `TextShadow`, `LineHeight`, `LetterSpacing`, `VerticalAlign` |
| Wrapping | `WhiteSpace`, `TextOverflow`, `OverflowWrap`, `WordBreak` |
| Containers | `ContainerType`, `ContainerName` |

| Campo Go | CSS |
| --- | --- |
| `Order` | `order` |
| `BackgroundImage` | `background-image` |
| `BackgroundRepeat` | `background-repeat` |
| `TransitionBehavior` | `transition-behavior` |
| `ViewTransitionName` | `view-transition-name` |
| `ViewTransitionClass` | `view-transition-class` |
| `ScrollbarWidth` | `scrollbar-width` |
| `ScrollbarColor` | `scrollbar-color` |
| `ScrollbarGutter` | `scrollbar-gutter` |
| `OverscrollBehavior` | `overscroll-behavior` |
| `ScrollBehavior` | `scroll-behavior` |
| `InterpolateSize` | `interpolate-size` |

Most field names map directly to CSS in kebab case, such as `MixBlendMode` → `mix-blend-mode` and `TextShadow` → `text-shadow`. The short names `Bg`, `Radius` and `Shadow` set `background`, `border-radius` and `box-shadow`. Both `GridCols` and `GridTemplateColumns` set `grid-template-columns`. If both are present, `GridTemplateColumns` wins.

`Style.CSS()` writes typed fields in a fixed order: `Inset` comes before `Top`/`Right`/`Bottom`/`Left`, so a side set together with `Inset` overrides that side. `Extra` entries are written last, so an `Extra` key with the same property name still wins.

```go
stickyHeader := styles.Style{
    Position:  "sticky",
    Top:       "0",
    ZIndex:    "10",
    BoxSizing: "border-box",
    Overflow:  "hidden",
    Md:        &styles.Style{Position: "static"},
    Hover:     &styles.Style{Transform: "translateY(-1px)"},
}
```

### Breakpoints, States, Dark Mode, and Container Queries

| Field | Generated CSS Target |
| --- | --- |
| `Sm *Style` | `@media (min-width: 640px) { .gx-... { ... } }` |
| `Md *Style` | `@media (min-width: 768px) { .gx-... { ... } }` |
| `Lg *Style` | `@media (min-width: 1024px) { .gx-... { ... } }` |
| `Xl *Style` | `@media (min-width: 1280px) { .gx-... { ... } }` |
| `BelowSm *Style` | `@media (max-width: 639px) { .gx-... { ... } }` |
| `BelowMd *Style` | `@media (max-width: 767px) { .gx-... { ... } }` |
| `BelowLg *Style` | `@media (max-width: 1023px) { .gx-... { ... } }` |
| `BelowXl *Style` | `@media (max-width: 1279px) { .gx-... { ... } }` |
| `Hover *Style` | `.gx-...:hover { ... }` |
| `Focus *Style` | `.gx-...:focus { ... }` |
| `FocusVisible *Style` | `.gx-...:focus-visible { ... }` |
| `Active *Style` | `.gx-...:active { ... }` |
| `Disabled *Style` | `.gx-...:disabled { ... }` |
| `Rules map[string]*Style` | Scoped selectors such as `.gx-...::after`, or ancestor selectors using `&` such as `#gox-root[data-gox-state="reconnecting"] &` |
| `Dark *Style` | `body.dark .gx-... { ... }` |
| `Themes map[string]*Style` | `[data-theme="<name>"] .gx-... { ... }` |
| `ThemeDefs []Theme` | Global `:root { ... }` / `[data-theme="<name>"] { ... }` variable palettes (deduplicated once per render pass) |
| `ReducedMotion *Style` | `@media (prefers-reduced-motion: reduce) { .gx-... { ... } }` |
| `MotionSafe *Style` | `@media (prefers-reduced-motion: no-preference) { .gx-... { ... } }` |
| `ForcedColors *Style` | `@media (forced-colors: active) { .gx-... { ... } }` |
| `Starting *Style` | `@starting-style { .gx-... { ... } }` (CSS entry transitions) |
| `Exit *Style` | `.gx-...[data-gox-leaving], [data-gox-leaving] .gx-... { ... }` (exit animations before WebSocket DOM removal) |
| `Property *CSSProperty` | One named `@property` rule |
| `Properties []CSSProperty` | `@property --<name> { ... }` (deduplicated once per render pass) |
| `Keyframe *Keyframes` | One named `@keyframes` rule |
| `Keyframes []Keyframes` | `@keyframes <name> { ... }` (deduplicated once per render pass) |
| `Container map[string]*Style` | `@container (min-width: ...) { .gx-... { ... } }` |
| `Supports map[string]*Style` | `@supports (...) { .gx-... { ... } }` |

Use `Md` for mobile-first layouts (768px and up) or `BelowMd` for desktop-first layouts (up to 767px). For example, `styles.Style{Display: "flex", BelowMd: &styles.Style{FlexDirection: "column"}}` stacks items on small screens. Each `Below*` rule stops one CSS pixel before its matching minimum. When several `Below*` rules match, the narrowest is emitted last.

Nested style blocks (`Dark`, `Themes`, `Sm`/`Md`/`Lg`/`Xl`, `BelowSm`/`BelowMd`/`BelowLg`/`BelowXl`, `Container`, `Supports`, `Rules`, `Hover`/`Focus`/..., `Starting`, `Exit`) can be stacked up to **12 levels deep**.

### Example

```go
cardContainer := styles.ContainerBox("card")

gridStyle := styles.AutoGrid("240px", styles.Px(16)).Merge(styles.Style{
    Padding: styles.Px(12),
    Md:      &styles.Style{Padding: styles.Px(24)},
    Lg:      &styles.Style{Padding: styles.Px(32)},
    Hover:   &styles.Style{Shadow: "0 10px 24px rgba(0, 0, 0, 0.08)"},
    Dark:    &styles.Style{Bg: styles.Colors.Gray900, Color: styles.Colors.White},
    Container: map[string]*styles.Style{
        "card 480px": {FlexDirection: "row"},
    },
})

headlineStyle := styles.Style{
    FontSize: styles.Fluid("1.5rem", "3vw", "2.75rem"),
}

layoutStyle := styles.Stack(styles.Px(16)) // column on mobile, row from md (768px)
```

---

## Built-in Helpers Reference

- **Layout helpers**:
  - `AutoGrid(minColWidth, gap string) Style` — generates `grid-template-columns: repeat(auto-fit, minmax(minColWidth, 1fr))`.
  - `Stack(gap string, fromBreakpoint ...string) Style` — vertical flex column by default, switching to row at `"sm"`, `"md"` (default), `"lg"`, or `"xl"`.
  - `Row(gap string) Style` — wrapping horizontal flex container.
  - `Col(gap string) Style` — vertical flex container.
  - `ContainerBox(name ...string) Style` — sets `container-type: inline-size` (and optional `container-name`).
  - `MaxW(v string) Style` — sets `MaxWidth`.
- **Borders and effects**:
  - `BorderTop(v string) Style` and `BorderBottom(v string) Style` set one side, e.g. `styles.BorderBottom(styles.Border(1, "#ddd"))`.
  - `Glass(background, blur string) Style` pairs a translucent background with a backdrop blur, e.g. `styles.Glass("#ffffff80", "12px")`.
  - `TextGlow(blur, color string) Style` sets a centered text shadow, e.g. `styles.TextGlow("0.5rem", "cyan")`.
- **Fluid & unit helpers**:
  - `Fluid(min, preferred, max string) string` — `clamp(min, preferred, max)`.
  - `Px(n int)`, `Rem(n float64)`, `Pct(n float64)`.
  - `EdgeAll(v string)`, `EdgeXY(vertical, horizontal string)`, `Border(widthPx int, color string)`.
- **Composition & conditional classes**:
  - `base.Merge(override Style) Style` — copy-with composition that recursively merges sub-styles (including both min- and max-width breakpoints, `Hover`, `Focus`, `Active`, `Dark`, `Container`, and `Extra`).
  - `Cx(classes ...string) string` — joins non-empty CSS class names cleanly (skipping blanks).
  - `If(cond bool, cls string) string` — returns `cls` when `cond` is true, `""` otherwise (e.g. `class={styles.Cx("seg-btn", styles.If(active, "active"))}`).
- **Palette**: `styles.Colors` (`White`, `Black`, `Gray50`–`Gray900`, `Blue500`, `Blue600`, `Green600`, `Red600`).
- **Animations & accessibility**:
  - `DefineKeyframes(name string, steps map[string]Style) Keyframes`: defines a named `@keyframes` rule whose step selectors (`"from"`, `"to"`, `"0%"`, `"50%"`, `"100%"`) are sorted deterministically.
  - `ReducedMotionNone() *Style`: returns `&Style{Extra: map[string]string{"animation": "none !important", "transition": "none !important"}}` for `Style.ReducedMotion`.
- **Escape hatch**: `Extra map[string]string` accepts any standard CSS property name/value pair not covered by a typed field.

---

## Animations (`@keyframes`) and Reduced Motion

For one animation, pass a pointer to the rule in `Keyframe`. The runtime emits each named rule once per render pass.

```go
var RiseKeyframes = styles.DefineKeyframes("dm-rise", map[string]styles.Style{
    "from": {Opacity: "0", Transform: "translateY(12px)"},
    "to":   {Opacity: "1", Transform: "none"},
})

var AnimatedCard = styles.Style{
    Padding:       styles.Px(20),
    Animation:     "dm-rise .4s ease both",
    Keyframe:      &RiseKeyframes,
    ReducedMotion: styles.ReducedMotionNone(),
}
```

For multiple rules, use the slice field, for example `Keyframes: []styles.Keyframes{RiseKeyframes, FadeKeyframes}`. If both fields define the same name, `Keyframe` wins. `base.Merge(override)` collects rules in the resulting `Keyframes` slice, with the override winning by name.

To share an animation across components or a loop, put the rule in a theme on the page's root style. Each child only needs the animation name and timing.

```go
var Page = styles.Style{
    ThemeDefs: []styles.Theme{{Keyframes: []styles.Keyframes{RiseKeyframes}}},
}

var Card = styles.Style{Animation: "dm-rise .4s ease both"}
```

Keyframes are global in the resulting CSS, even on a named theme. They work without any theme variables. Within one style, an explicit `Keyframe` or `Keyframes` rule takes precedence over a theme rule with the same name. Across components, the first rule registered for that name wins for the render pass.

### Typed Custom Properties (`@property`)

Register typed CSS custom properties so browsers can smoothly interpolate values like angles or colors:

```go
var AngleProp = styles.DefineProperty("--angle", "<angle>", "0deg", false)
var SpinAngle = styles.DefineKeyframes("spin-angle", map[string]styles.Style{
    "from": {Extra: map[string]string{"--angle": "0deg"}},
    "to":   {Extra: map[string]string{"--angle": "360deg"}},
})

var NeonCard = styles.Style{
    Property:  &AngleProp,
    Keyframe:  &SpinAngle,
    Border:    "2px solid transparent",
    Bg:        "conic-gradient(from var(--angle), #38bdf8, #a855f7, #38bdf8) border-box",
    Animation: "spin-angle 3s linear infinite",
}
```

### Entry & Exit Animations (`Starting` / `Exit`)

Use `Starting` for native `@starting-style` entry transitions and `Exit` for exit animations before a WebSocket patch removes an element from the DOM (`client.js` automatically applies `data-gox-leaving`, preserves removed stylesheet rules until the transition/animation finishes, and respects `prefers-reduced-motion`):

```go
var ToastStyle = styles.Style{
    Opacity:    "1",
    Transform:  "translateY(0)",
    Transition: "opacity 200ms ease, transform 200ms ease",
    Starting:   &styles.Style{Opacity: "0", Transform: "translateY(8px)"},
    Exit:       &styles.Style{Opacity: "0", Transform: "translateY(8px)"},
}
```

### Multi-Theme Palettes (`:root`, `[data-theme="..."]`, and `styles.Var`)

Use `Order` for item ordering, `BackgroundImage` and `BackgroundRepeat` for backgrounds, and `TransitionBehavior` and `InterpolateSize` for transitions. Scroll containers support `ScrollbarWidth`, `ScrollbarColor`, `ScrollbarGutter`, `OverscrollBehavior` and `ScrollBehavior`.

To opt into intrinsic size transitions globally, set `root.InterpolateSize = "allow-keywords"` on the theme returned by `styles.DefineRootVars` before adding it to `ThemeDefs`. Only `allow-keywords` and `numeric-only` are emitted on `:root`. Named themes ignore this field. A key called `interpolate-size` in the variables map still defines `--interpolate-size`.

Define global CSS custom-property themes and reference them with `styles.Var(...)`. Attach them to a root style via `ThemeDefs` (or serialize them with `styles.CompileThemes(...)`), and override individual styles per theme via `Themes`:

```go
var LightPalette = styles.DefineRootVars(map[string]string{
    "surface": "#ffffff",
    "ink":     "#0f172a",
})
var OceanPalette = styles.DefineTheme("ocean", map[string]string{
    "surface": "#082f49",
    "ink":     "#e0f2fe",
})

var Shell = styles.Style{
    ThemeDefs: []styles.Theme{LightPalette, OceanPalette},
    Bg:        styles.Var("surface", "#fff"),
    Color:     styles.Var("ink"),
    Themes: map[string]*styles.Style{
        "ocean": {Border: "1px solid #0284c7"},
    },
}
```
`DefineRootVars` and `ThemeDefs` also accept the safe global property `interpolate-size` (emitted as `interpolate-size:allow-keywords;` on `:root`).

### Feature Queries (`Supports`) and Scroll-Driven Animations

```go
var Reveal = styles.Style{
    Opacity: "1",
    Supports: map[string]*styles.Style{
        "animation-timeline: view()": {
            Animation:         "fade-in linear both",
            AnimationTimeline: "view()",
            AnimationRange:    "entry 0% cover 40%",
        },
    },
}
```

Named scroll and view timelines can be declared and scoped using the typed fields. CSS motion paths support independently styling the path, distance, rotation, and anchor. For example, a scrolling container can drive a marker along a path:

```go
var ScrollContainer = styles.Style{
    Overflow: "auto",
    Height: "24rem",
    ScrollTimelineName: "--progress",
    ScrollTimelineAxis: "block",
}
var Marker = styles.Style{
    OffsetPath: `path("M 0 0 L 100 50")`,
    OffsetRotate: "auto",
    Supports: map[string]*styles.Style{
        "animation-timeline: scroll()": {
            Animation: "travel linear both",
            AnimationTimeline: "--progress",
        },
    },
    Keyframes: []styles.Keyframes{
        styles.DefineKeyframes("travel", map[string]styles.Style{
            "from": {OffsetDistance: "0%"},
            "to": {OffsetDistance: "100%"},
        }),
    },
    ReducedMotion: styles.ReducedMotionNone(),
}
```

Place the marker inside the scroll container. Browser support varies; keep the feature query and reduced-motion override. For text gradients, use `styles.TextGradient("linear-gradient(90deg, red, blue)")` and merge other typography as needed.

---

## Connection State Banners (`data-gox-state`)

`#gox-root` carries the live WebSocket state in `data-gox-state`:

| Value | When |
|---|---|
| `connecting` | Server-rendered default, and the first connection attempt |
| `connected` | The socket is open |
| `reconnecting` | The socket closed after it had connected; `client.js` is retrying with jittered backoff |

An offline banner needs no JavaScript:

```css
.offline-banner { display: none; }
#gox-root[data-gox-state="reconnecting"] .offline-banner { display: block; }
```

Each change is also announced on `window`, for code that needs to react:

```js
window.addEventListener("gox:connection", (ev) => console.log(ev.detail.state));
```

## Pending Event Feedback (`data-gox-pending`)

A button, form, or input that dispatched a server event carries `data-gox-pending="1"` until the matching acknowledgement arrives, or until the socket disconnects. Loading and disabled states need no JavaScript:

```css
[data-gox-pending] { opacity: 0.7; pointer-events: none; }
```

## Sharing Styles Across `.gox` Components via a Go Package

You can centralize reusable `styles.Style` values, `Keyframes`, and helper functions in a plain Go package and import them from multiple `.gox` components.

### 1. Project layout and root `go.mod`

```text
myapp/
├── go.mod
├── _mod.gox
└── core/
    ├── App.gox
    ├── components/
    │   └── Card.gox
    └── theme/
        ├── tokens.go
        ├── layout.style.go
        └── home.style.go
```

`core/theme/` is an ordinary Go package: `govex init` creates a single `styles.go` starter file, but you are **not** restricted to one file — split your styles across multiple files (`tokens.go`, `layout.style.go`, `home.style.go`, `cards.style.go`, etc.) as your app grows.

`go.mod` at the project root declares your module path and minimum Go version (Go 1.22+):

```go
module myapp

go 1.22
```

> **Note:** `"govex/styles"` works natively in **both** `.gox` components and plain `.go` packages (including `go build ./...`, `go vet ./...`, `go test ./...`, and `gopls`). If your local Go package itself is named `package styles`, alias the import as `goxstyles "govex/styles"`.

### 2. Shared Go styles package (`core/theme/*.go`)

```go
package theme

import (
    goxstyles "github.com/govex-go/govex/pkg/styles"
)

var FadeIn = goxstyles.DefineKeyframes("fade-in", map[string]goxstyles.Style{
    "from": {Opacity: "0"},
    "to":   {Opacity: "1"},
})

var Surface = goxstyles.Style{
    Padding:       goxstyles.Px(20),
    Radius:        goxstyles.Px(10),
    Bg:            goxstyles.Colors.White,
    Border:        goxstyles.Border(1, goxstyles.Colors.Gray200),
    Animation:     "fade-in .3s ease both",
    Keyframes:     []goxstyles.Keyframes{FadeIn},
    ReducedMotion: goxstyles.ReducedMotionNone(),
    Dark:          &goxstyles.Style{Bg: goxstyles.Colors.Gray900, Color: goxstyles.Colors.White},
}

func Badge(bg string) goxstyles.Style {
    return goxstyles.Style{
        Padding: goxstyles.EdgeXY(goxstyles.Px(4), goxstyles.Px(10)),
        Radius:  "99px",
        Bg:      bg,
        Color:   goxstyles.Colors.White,
    }
}
```

#### Splitting a theme across files

If `landing.style.go` and `home.style.go` both define a `BrandLogo` style, give each group a named field in `theme.Set`. This example uses the `goxstyles` import from the `theme` package above.

```go
type LandingStyles struct{ BrandLogo goxstyles.Style }
type HomeStyles struct{ BrandLogo goxstyles.Style }

type Set struct {
    Landing LandingStyles
    Home    HomeStyles
}

var Site = Set{
    Landing: LandingStyles{BrandLogo: goxstyles.Style{Width: "160px"}},
    Home:    HomeStyles{BrandLogo: goxstyles.Style{Width: "96px"}},
}
```

Use `style={theme.Site.Home.BrandLogo}` on the home page and `style={theme.Site.Landing.BrandLogo}` on the landing page. If you embed both groups anonymously, `theme.Site.BrandLogo` can pass `govex check` but fail at `govex build` with an `ambiguous selector` error.

### 3. Importing from multiple `.gox` components

`_mod.gox`:

```text
map {
    root -> "./core/App.gox"
    ui   -> "./core/components/"
}
```

`core/components/Card.gox`:

```go
mod ui

import "myapp/core/theme"

export component Card(title string) {
    return (
        <article style={theme.Surface}>
            <h2>{title}</h2>
            <span style={theme.Badge(theme.Surface.Bg)}>Live</span>
        </article>
    )
}
```

`core/App.gox`:

```go
mod app

from "ui" use { Card }
import "myapp/core/theme"

export component App() {
    return (
        <main style={theme.Surface}>
            <Card title="Shared styles" />
        </main>
    )
}
```

### 4. How GoVex resolves the SDK (no manual `replace` or `go mod tidy`)

If your project has a root `go.mod` and a Go file imports `govex/styles` or `github.com/govex-go/govex/pkg/...`, both `govex build` and `govex dev` set up the SDK even when you provide your own `main.go`.

1. GoVex extracts the SDK into `.gox/_sdk/` and generates the `govex` alias module in `.gox/_govex/`.
2. GoVex writes a managed root `go.work` linking `.`, `./.gox/_sdk`, and `./.gox/_govex`. This lets `go build`, `go vet`, `go test`, and `gopls` resolve the imports offline.

If your `go.mod` already declares the GoVex dependency or you maintain your own `go.work`, GoVex leaves workspace configuration to you.

### 5. Verify the project

```bash
govex build . -o dist/myapp
go vet ./...
go test ./...
```

---

## Reactive Viewport & Device Detection (`ctx.Viewport()`)

For pure visual changes (padding, grids, typography), prefer CSS `@media` rules via `govex/styles` because they apply instantaneously with zero server round-trip.

When you need **conditional server/component logic** based on device form factor or screen dimensions (for example, rendering a `<MobileDrawer />` on phones vs a `<Sidebar />` on desktop), call `ctx.Viewport()`:

```go
export component Shell() {
    derived vp = ctx.Viewport()

    return (
        <div>
            @go(if vp.IsMobile() {
                <MobileNav />
            } else {
                <DesktopSidebar />
            })
            <p>{fmt.Sprintf("%s (%dx%d)", vp.Breakpoint(), vp.Width, vp.Height)}</p>
        </div>
    )
}
```

### Fields & helpers on `runtime.Viewport`

| Member | Type / Return | Description |
|---|---|---|
| `vp.Width` / `vp.Height` | `int` | Browser viewport width & height in CSS pixels (`0` during initial SSR until WebSocket connects) |
| `vp.Touch` | `bool` | Whether the device reports touch / coarse pointer input |
| `vp.IsMobile()` / `vp.Mobile` | `bool` | `Width < 768` (or mobile `User-Agent` / `Sec-CH-UA-Mobile` during SSR) |
| `vp.IsTablet()` / `vp.Tablet` | `bool` | `768 <= Width < 1024` (or tablet `User-Agent` during SSR) |
| `vp.IsDesktop()` / `vp.Desktop` | `bool` | `Width >= 1024` (default fallback) |
| `vp.Breakpoint()` | `string` | Returns `"mobile"`, `"tablet"`, or `"desktop"` |
| `vp.Known` | `bool` | `true` once the browser has reported concrete dimensions over WebSocket |

### How SSR & resize syncing work

- **Opt-in & zero overhead**: `client.js` only attaches a `resize` listener and sends `"viewport"` messages when at least one rendered component calls `ctx.Viewport()`.
- **Initial SSR**: Before the WebSocket connects, GoVex seeds `Viewport` from `User-Agent` and `Sec-CH-UA-Mobile` headers to minimize layout flash.
- **Live updates**: Once WebSocket connects, `client.js` reports `innerWidth`, `innerHeight`, and touch capability, and sends debounced (`150ms`) updates on `resize` whenever dimensions or touch state change.

---

## Zero-Network Pointer Effects (`trackPointer`, `styles.Spotlight`, `styles.Tilt3D`)

Add `trackPointer` (which compiles to `data-gox-pointer="1"`) on any container to drive 60 FPS cursor spotlights and 3D tilt effects via CSS custom properties with zero WebSocket traffic (automatically disabled when `prefers-reduced-motion: reduce` matches):

- `--gx-px`, `--gx-py` — pointer coordinates in `px` relative to the element's top-left corner.
- `--gx-nx`, `--gx-ny` — normalized coordinates in `[-1, 1]` from the element's center (reset to `0` on `pointerleave`).
- `styles.Spotlight(radius, color string)` — radial-gradient spotlight following `--gx-px` / `--gx-py`.
- `styles.Tilt3D(maxDeg float64)` — subtle 3D perspective tilt driven by `--gx-nx` / `--gx-ny`.
