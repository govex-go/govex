package styles

import (
	"strings"
	"testing"
)

func TestTimelineAndMotionPathFields(t *testing.T) {
	s := Style{
		Hover:          &Style{Opacity: "0.9"},
		ScrollTimeline: "--scroll block", ScrollTimelineName: "--scroll", ScrollTimelineAxis: "block",
		ViewTimeline: "--view inline", ViewTimelineName: "--view", ViewTimelineAxis: "inline",
		ViewTimelineInset: "20%", TimelineScope: "--view, --scroll",
		OffsetPath: "path(\"M 10 80 L 30 90\")", OffsetDistance: "25%", OffsetRotate: "auto 20deg", OffsetAnchor: "center",
	}
	merged := s.Merge(Style{OffsetDistance: "75%", ViewTimelineInset: "10%"})
	cloned := cloneStyle(&merged)
	_, compiled := cloned.CompileClass()
	for _, want := range []string{
		"scroll-timeline:--scroll block;", "scroll-timeline-name:--scroll;", "scroll-timeline-axis:block;",
		"view-timeline:--view inline;", "view-timeline-name:--view;", "view-timeline-axis:inline;",
		"view-timeline-inset:10%;", "timeline-scope:--view, --scroll;",
		"offset-path:path(\"M 10 80 L 30 90\");", "offset-distance:75%;", "offset-rotate:auto 20deg;", "offset-anchor:center;",
	} {
		if !strings.Contains(cloned.CSS(), want) || !strings.Contains(compiled, want) {
			t.Errorf("missing %q in CSS or compiled class: %s / %s", want, cloned.CSS(), compiled)
		}
	}
	if s.OffsetDistance != "25%" || s.ViewTimelineInset != "20%" {
		t.Fatal("merge changed original")
	}
}

func TestTextGradientHelper(t *testing.T) {
	gradient := "linear-gradient(90deg, red, blue)"
	s := TextGradient(gradient).Merge(Style{FontWeight: "700", Hover: &Style{Opacity: "0.8"}})
	_, compiled := s.CompileClass()
	for _, want := range []string{
		"background-image:" + gradient + ";", "background-clip:text;", "-webkit-background-clip:text;",
		"-webkit-text-fill-color:transparent;", "color:transparent;", "font-weight:700;",
	} {
		if !strings.Contains(s.CSS(), want) || !strings.Contains(compiled, want) {
			t.Errorf("missing %q in %s / %s", want, s.CSS(), compiled)
		}
	}
}
