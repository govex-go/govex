package runtime

import (
	"testing"
	"time"
)

func TestContextTimezoneDefaultsAndSet(t *testing.T) {
	var nilCtx *Context
	if nilCtx.Location() != time.UTC {
		t.Fatalf("nilCtx.Location() = %v, want UTC", nilCtx.Location())
	}
	if nilCtx.Timezone() != "UTC" {
		t.Fatalf("nilCtx.Timezone() = %q, want UTC", nilCtx.Timezone())
	}
	if nilCtx.Now().Location() != time.UTC {
		t.Fatalf("nilCtx.Now().Location() = %v, want UTC", nilCtx.Now().Location())
	}

	ctx := NewContext()
	if ctx.Location() != time.UTC || ctx.Timezone() != "UTC" {
		t.Fatalf("default Location=%v Timezone=%q, want UTC", ctx.Location(), ctx.Timezone())
	}

	paris, err := time.LoadLocation("Europe/Paris")
	if err != nil {
		t.Skipf("Europe/Paris tzdata unavailable: %v", err)
	}
	ctx.SetTimeLocation(paris, "Europe/Paris")
	if ctx.Location() != paris {
		t.Fatalf("ctx.Location() = %v, want %v", ctx.Location(), paris)
	}
	if ctx.Timezone() != "Europe/Paris" {
		t.Fatalf("ctx.Timezone() = %q, want Europe/Paris", ctx.Timezone())
	}
	if ctx.Now().Location() != paris {
		t.Fatalf("ctx.Now().Location() = %v, want %v", ctx.Now().Location(), paris)
	}
}
