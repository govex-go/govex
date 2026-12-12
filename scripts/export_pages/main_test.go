package main

import (
	"reflect"
	"testing"
)

func TestInternalLinks(t *testing.T) {
	page := `<a class="x" href="/docs">a</a><a href="/docs/routing#guards">b</a><a href="/">c</a>` +
		`<a href="https://go.dev">d</a><a href="//cdn.example">e</a><a href="#top">f</a><link href="/site.css">`
	if got, want := internalLinks(page), []string{"/docs", "/docs/routing", "/"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}
