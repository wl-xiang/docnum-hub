package numfmt

import "testing"

func TestNormalizeMergesAdjacentTextAndFormats(t *testing.T) {
	raw := []byte(`[
		{"type":"text","value":"青政发〔"},
		{"type":"text","value":"办公厅"},
		{"type":"year","value":2026},
		{"type":"text","value":"〕"},
		{"type":"number"},
		{"type":"text","value":"号"}
	]`)
	res, err := ParseAndNormalize(raw, 2026, 12)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(res.Blocks) != 5 {
		t.Fatalf("expected 5 merged blocks, got %d", len(res.Blocks))
	}
	wantFormat := "青政发〔办公厅[YEAR:2026]〕[x]号"
	if res.FormatTemplate != wantFormat || res.PreviewSample != "青政发〔办公厅2026〕12号" {
		t.Fatalf("format=%q sample=%q", res.FormatTemplate, res.PreviewSample)
	}
}

func TestTemplateValidationRejectsInvalidShapes(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		year int64
	}{
		{"missing year", `[{"type":"number"}]`, 2026},
		{"missing number", `[{"type":"year","value":2026}]`, 2026},
		{"two numbers", `[{"type":"number"},{"type":"year","value":2026},{"type":"number"}]`, 2026},
		{"two years", `[{"type":"year","value":2026},{"type":"year","value":2026},{"type":"number"}]`, 2026},
		{"ascii left bracket", `[{"type":"text","value":"["},{"type":"year","value":2026},{"type":"number"}]`, 2026},
		{"control newline", `[{"type":"text","value":"a\nb"},{"type":"year","value":2026},{"type":"number"}]`, 2026},
		{"empty text", `[{"type":"text","value":"   "},{"type":"year","value":2026},{"type":"number"}]`, 2026},
		{"year mismatch", `[{"type":"year","value":2025},{"type":"number"}]`, 2026},
		{"three digit year", `[{"type":"year","value":826},{"type":"number"}]`, 0},
		{"unknown placeholder block", `[{"type":"serial","value":"x"},{"type":"year","value":2026},{"type":"number"}]`, 2026},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ParseAndNormalize([]byte(tc.raw), tc.year, 1); err == nil {
				t.Fatalf("expected rejection for %s", tc.name)
			}
		})
	}
}
