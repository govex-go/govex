package store

import (
	"fmt"
	"strings"

	"github.com/newoxanamerym/GoVex/pkg/flow"
)

type Product struct {
	ID       string
	Name     string
	Category string
	Price    int
	InStock  bool
	Ground   string // tile colour
}

var Categories = []string{"All", "Hardware", "Accessories", "Audio"}

var Products = []Product{
	{ID: "kb-mech", Name: "Tactile keyboard", Category: "Hardware", Price: 129, InStock: true, Ground: "#ffd23f"},
	{ID: "mouse-ergo", Name: "Wireless mouse", Category: "Hardware", Price: 79, InStock: true, Ground: "#00d4ff"},
	{ID: "stand-alu", Name: "Laptop stand", Category: "Accessories", Price: 54, InStock: true, Ground: "#dde8ff"},
	{ID: "dac-amp", Name: "USB-C DAC", Category: "Audio", Price: 145, InStock: false, Ground: "#ffe3dc"},
	{ID: "cable-coil", Name: "Coiled cable", Category: "Accessories", Price: 29, InStock: true, Ground: "#00d4ff"},
	{ID: "mon-arm", Name: "Monitor arm", Category: "Hardware", Price: 110, InStock: false, Ground: "#ffd23f"},
}

func FilterProducts(query, category string, inStockOnly bool) []Product {
	q := strings.ToLower(strings.TrimSpace(query))
	out := make([]Product, 0, len(Products))
	for _, p := range Products {
		if category != "" && category != "All" && p.Category != category {
			continue
		}
		if inStockOnly && !p.InStock {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(p.Name), q) && !strings.Contains(strings.ToLower(p.Category), q) {
			continue
		}
		out = append(out, p)
	}
	return out
}

type CartItem struct {
	ID     string
	Name   string
	Price  int
	Qty    int
	Ground string
}

type CartState struct {
	Items []CartItem
}

type CartActions struct {
	Add       func(p Product)
	UpdateQty func(id string, delta int)
	Remove    func(id string)
	Reset     func()
}

// Cart is session-isolated: each browser tab owns an independent Vault while sharing
// reactive access across Main.gox, Catalog.gox, and Cart.gox without prop drilling.
var Cart = flow.DefineWithActions("cart", CartState{}, func(ctrl flow.Controller[CartState]) CartActions {
	return CartActions{
		Add: func(p Product) {
			ctrl.Mutate(func(s *CartState) {
				for i := range s.Items {
					if s.Items[i].ID == p.ID {
						s.Items[i].Qty++
						return
					}
				}
				s.Items = append(s.Items, CartItem{
					ID:     p.ID,
					Name:   p.Name,
					Price:  p.Price,
					Qty:    1,
					Ground: p.Ground,
				})
			})
		},
		UpdateQty: func(id string, delta int) {
			ctrl.Mutate(func(s *CartState) {
				for i := range s.Items {
					if s.Items[i].ID == id {
						next := s.Items[i].Qty + delta
						if next <= 0 {
							s.Items = append(s.Items[:i], s.Items[i+1:]...)
						} else {
							s.Items[i].Qty = next
						}
						return
					}
				}
			})
		},
		Remove: func(id string) {
			ctrl.Mutate(func(s *CartState) {
				for i := range s.Items {
					if s.Items[i].ID == id {
						s.Items = append(s.Items[:i], s.Items[i+1:]...)
						return
					}
				}
			})
		},
		Reset: func() {
			ctrl.Reset()
		},
	}
})

// Derived flows automatically recompute from Cart when bound via `derived flow`.
var CartCount = flow.Derived(Cart, func(s CartState) int {
	total := 0
	for _, it := range s.Items {
		total += it.Qty
	}
	return total
})

var CartTotal = flow.Derived(Cart, func(s CartState) int {
	sum := 0
	for _, it := range s.Items {
		sum += it.Price * it.Qty
	}
	return sum
})

// Summary is the short text in the header.
func Summary(count, total int) string {
	if count == 1 {
		return fmt.Sprintf("1 item, $%d", total)
	}
	return fmt.Sprintf("%d items, $%d", count, total)
}

type ActivityState struct {
	TotalAdded int
	LastEvent  string
}

// Activity is a real-time shared flow: updates from any open tab fan out to all connected tabs.
var Activity = flow.DefineShared("activity", ActivityState{
	TotalAdded: 0,
	LastEvent:  "Nobody has added anything yet",
})

func RecordActivity(ctrl flow.Controller[ActivityState], label string) {
	ctrl.Mutate(func(a *ActivityState) {
		a.TotalAdded++
		a.LastEvent = fmt.Sprintf("Someone added the %s", label)
	})
}
