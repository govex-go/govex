# GoVex FlowCart Example (Modular Architecture)

This example combines GoVex's full feature stack in a clean modular structure:

- **`core/theme/styles.go`**: Dedicated Go theme package separating reusable `styles.Style` definitions, `AutoGrid`, `Hover`, and `Dark` mode from `.gox` components.
- **`core/store/cart.go`**: Decentralized state powered by `pkg/flow`:
  - `flow.DefineWithActions` (`Data / Ctrl / Actions`) keeping user actions (`UpdateQty`, `Reset`) isolated from `Ctrl`.
  - `flow.Derived` (`CartCount`, `CartTotal`) consumed in `.gox` via `derived flow`.
  - `flow.DefineShared` (`Activity`) broadcasting live add counts across open browser tabs.
  - `Ctrl.Batch(...)` coalescing a 3-item starter set add into a single WebSocket render patch.
- **`core/pages/Catalog.gox`**: Live debounced search (`bind:live`), category buttons, and a toggle for what is in stock.
- **`_app.gox`**: Multi-page routing with `transitions = "slide"`, `static = "./public"`, and persistent layout shell (`Main.gox`).

## Run Locally

```bash
go run ./cmd/govex dev examples/flowcart --port 6544
```

Verify sources without building a binary:

```bash
go run ./cmd/govex check examples/flowcart
```
