package styles

import "testing"

func TestMergeGridColsAndTemplateColumnsOverride(t *testing.T) {
	// A GridCols override must clear a base GridTemplateColumns, otherwise
	// appendCSS prefers the stale template and ignores the override.
	base := Style{GridTemplateColumns: "repeat(4, 1fr)"}
	out := base.Merge(Style{GridCols: "1fr"})
	if out.GridCols != "1fr" || out.GridTemplateColumns != "" {
		t.Errorf("GridCols override: GridCols = %q, GridTemplateColumns = %q; want \"1fr\", \"\"", out.GridCols, out.GridTemplateColumns)
	}

	// A GridTemplateColumns override must clear a base GridCols.
	base2 := Style{GridCols: "repeat(3, 1fr)"}
	out2 := base2.Merge(Style{GridTemplateColumns: "2fr 1fr"})
	if out2.GridTemplateColumns != "2fr 1fr" || out2.GridCols != "" {
		t.Errorf("GridTemplateColumns override: GridCols = %q, GridTemplateColumns = %q; want \"\", \"2fr 1fr\"", out2.GridCols, out2.GridTemplateColumns)
	}

	// When the override sets both, both are kept as given.
	out3 := base.Merge(Style{GridCols: "1fr", GridTemplateColumns: "2fr"})
	if out3.GridCols != "1fr" || out3.GridTemplateColumns != "2fr" {
		t.Errorf("both set: GridCols = %q, GridTemplateColumns = %q; want \"1fr\", \"2fr\"", out3.GridCols, out3.GridTemplateColumns)
	}
}
