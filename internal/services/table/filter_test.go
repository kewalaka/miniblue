package table

import "testing"

func TestEvalFilterEdgeCases(t *testing.T) {
	entity := EntityRecord{
		PartitionKey: "org'1",
		RowKey:       "r001",
		Timestamp:    "2026-04-15T10:30:00.0000000Z",
		Properties: map[string]any{
			"Name":               "Alice",
			"Score":              float64(95.5),
			"BigNum":             "9007199254740995",
			"BigNum@odata.type":  "Edm.Int64",
			"Active":             true,
			"Created":            "2026-04-15T10:30:00Z",
			"Created@odata.type": "Edm.DateTime",
			"RefId":              "12345678-1234-1234-1234-1234567890ab",
			"RefId@odata.type":   "Edm.Guid",
		},
	}

	cases := []struct {
		expr string
		want bool
	}{
		{"PartitionKey eq 'org''1'", true},
		{"Name ne 'Bob' and Active eq true", true},
		{"not (Active eq false)", true},
		{"Score gt 95 and Score lt 96", true},
		{"BigNum eq 9007199254740995L", true},
		{"BigNum gt 9007199254740994L", true},
		{"Created eq datetime'2026-04-15T10:30:00Z'", true},
		{"Timestamp ge datetime'2026-04-15T00:00:00Z'", true},
		{"RefId eq guid'12345678-1234-1234-1234-1234567890AB'", true},
		{"MissingProp eq 'anything'", false},
		{"MissingProp ne 'anything'", false},
		{"MissingProp eq null", true},
		{"Name ne null", true},
		{"(RowKey eq 'r002' or RowKey eq 'r001') and Score ge 95.5", true},
	}

	lookup := entityPropertyLookup(entity)
	for _, tc := range cases {
		node, err := parseFilter(tc.expr)
		if err != nil {
			t.Fatalf("parseFilter(%q) error: %v", tc.expr, err)
		}
		got, err := node.eval(lookup)
		if err != nil {
			t.Fatalf("eval(%q) error: %v", tc.expr, err)
		}
		if got != tc.want {
			t.Errorf("eval(%q) = %v, want %v", tc.expr, got, tc.want)
		}
	}

	invalid := []string{
		"PartitionKey eq 'unterminated",
		"PartitionKey ==",
		"(PartitionKey eq 'a'",
		"PartitionKey eq 'a' extra",
	}
	for _, expr := range invalid {
		if _, err := parseFilter(expr); err == nil {
			t.Errorf("expected parseFilter(%q) to fail", expr)
		}
	}
}
