package styles

import (
	"strings"
	"testing"
)

func TestPointerHelpers(t *testing.T) {
	s := Spotlight("", "")
	if !strings.Contains(s.BackgroundImage, "var(--gx-px, 50%) var(--gx-py, 50%)") {
		t.Fatalf("Spotlight default = %q", s.BackgroundImage)
	}
	s2 := Spotlight("240px", "rgba(255,0,0,0.2)")
	if !strings.Contains(s2.BackgroundImage, "240px circle") || !strings.Contains(s2.BackgroundImage, "rgba(255,0,0,0.2)") {
		t.Fatalf("Spotlight custom = %q", s2.BackgroundImage)
	}

	t1 := Tilt3D(0)
	if !strings.Contains(t1.Transform, "8deg") {
		t.Fatalf("Tilt3D default = %q", t1.Transform)
	}
	t2 := Tilt3D(12.5)
	if !strings.Contains(t2.Transform, "12.5deg") {
		t.Fatalf("Tilt3D custom = %q", t2.Transform)
	}
}
