package theme

import "github.com/govex-go/govex/pkg/styles"

// Table, severity badge, and responsive records styles (migrated from tables.css).
var (
	tableBaseRules = map[string]*styles.Style{
		" table": {
			Width:          "100%",
			BorderCollapse: "collapse",
			TextAlign:      "left",
			FontSize:       "16px",
			LineHeight:     "25px",
		},
		" :is(th, td)": {
			Padding: "12px 16px",
			Extra:   map[string]string{"vertical-align": "baseline"},
		},
		" thead th": {
			Padding:    "10px 16px",
			Bg:         "var(--soft)",
			Color:      "var(--mute)",
			FontWeight: "600",
			FontSize:   "14px",
			LineHeight: "20px",
			WhiteSpace: "nowrap",
		},
		" tbody tr": {
			BorderTop: "1px solid var(--rule)",
		},
		" tbody :is(th, td:first-child)": {
			Color:      "var(--ink)",
			FontWeight: "600",
		},
		" th a": {
			Color:          "inherit",
			TextDecoration: "none",
			Hover: &styles.Style{
				Color:               "var(--link)",
				TextDecoration:      "underline",
				TextUnderlineOffset: "3px",
			},
		},
		" .sev": {
			Display:    "inline-flex",
			AlignItems: "center",
			Gap:        "6px",
			FontWeight: "600",
			FontSize:   "15px",
			LineHeight: "24px",
		},
		" .sev .ic":     {Width: "18px", Height: "18px"},
		" .sev.error":   {Color: "var(--bad)"},
		" .sev.warning": {Color: "var(--warn)"},
	}

	recordsRules = map[string]*styles.Style{
		" thead": {
			Position: "absolute",
			Width:    "1px",
			Height:   "1px",
			Overflow: "hidden",
			Extra:    map[string]string{"clip-path": "inset(50%)"},
			Md: &styles.Style{
				Position: "static",
				Width:    "auto",
				Height:   "auto",
				Overflow: "visible",
				Extra:    map[string]string{"clip-path": "none"},
			},
		},
		" table": {
			Display: "block",
			Md:      &styles.Style{Display: "table"},
		},
		" tbody": {
			Display: "block",
			Md:      &styles.Style{Display: "table-row-group"},
		},
		" :is(td, th)": {
			Display: "block",
			Md:      &styles.Style{Display: "table-cell"},
		},
		" tbody tr": {
			Display: "block",
			Padding: "14px 16px",
			Md: &styles.Style{
				Display:   "table-row",
				Padding:   "0",
				BorderTop: "1px solid var(--rule)",
			},
		},
		" tbody tr:first-child": {
			BorderTop: "0",
		},
		" tbody :is(td, th)": {
			Padding: "0 0 4px",
			Md:      &styles.Style{Padding: "12px 16px"},
		},
		" td:first-child code": {
			WhiteSpace: "normal",
			Md:         &styles.Style{WhiteSpace: "nowrap"},
		},
	}

	Table = styles.Style{
		Margin:    "20px 0",
		OverflowX: "auto",
		Border:    "1px solid var(--rule)",
		Radius:    "10px",
		Rules:     tableBaseRules,
	}

	ProseTables = styles.Style{
		Rules: map[string]*styles.Style{
			" .table": {
				Margin:    "20px 0",
				OverflowX: "auto",
				Border:    "1px solid var(--rule)",
				Radius:    "10px",
				Rules:     tableBaseRules,
			},
			" .table td:first-child code": {
				WhiteSpace: "nowrap",
			},
			" .records": {
				Rules: recordsRules,
			},
		},
	}

	RecordsTable = Table.Merge(styles.Style{
		Margin: "0",
		Radius: "12px",
		Rules:  recordsRules,
	}).Merge(styles.Style{
		Rules: map[string]*styles.Style{
			" th":       {Padding: "8px 24px", FontSize: "17px", Extra: map[string]string{"vertical-align": "middle"}},
			" td":       {Padding: "8px 24px", FontSize: "17px", Extra: map[string]string{"vertical-align": "middle"}},
			" thead th": {Padding: "11px 24px", FontSize: "14px"},
			" tbody :is(td, th)": {
				Md: &styles.Style{Padding: "8px 24px"},
			},
		},
	})

	WithCopy = styles.Style{
		Display:        "flex",
		AlignItems:     "center",
		JustifyContent: "space-between",
		Gap:            "16px",
		Color:          "var(--ink)",
		Rules: map[string]*styles.Style{
			" code":        {FontSize: "15px"},
			" .copy":       {Color: "var(--mute)"},
			" .copy:hover": {Color: "var(--ink)"},
		},
	}
)
