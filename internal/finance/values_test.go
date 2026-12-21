package finance

import "testing"

func TestDecimalInputs(t *testing.T) {
	for _, bad := range []string{"", "$1", "2.000", "1e3", "4,000", "NaN", "12345678901234567.89"} {
		if normalizeCash(&bad, true) == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	signed := "-24.5"
	if normalizeCash(&signed, true) != nil || signed != "-24.50" || normalizeCash(&signed, false) == nil {
		t.Fatal("incorrect debt sign or currency scale")
	}
	first, second := "0.10", "0.20"
	if value := components([]position{{Value: &first}, {Value: &second}}); value == nil || *value != "0.30" {
		t.Fatal("decimal sum lost precision")
	}
	if components(nil) != nil || components([]position{{}}) != nil || *components([]position{}) != "0.00" {
		t.Fatal("empty and missing statements must differ")
	}
	if normalizePositions([]position{{Symbol: "a", Quantity: "1"}, {Symbol: " A ", Quantity: "1"}}) == nil {
		t.Fatal("duplicate symbol accepted")
	}
	if normalizePositions([]position{{Symbol: "fund", Quantity: "0.000000001"}}) == nil {
		t.Fatal("excess precision accepted")
	}
}
