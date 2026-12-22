package finance

import "testing"

func TestCreditHistoryIsPersonalAndVersioned(t *testing.T) {
	f := newFixture(t)
	history := creditHistory{creditData: creditData{
		Scores:   []creditScore{{"2026-01-01", " Provider  ", " Model A", 710}, {"2026-01-01", "Provider", "Model B", 700}},
		ReviewOn: "2026-05-01", DropThreshold: 20,
	}}
	saved := decode[creditHistory](t, f.request("PUT", "credit", history, 200))
	if saved.Version != 1 || saved.Scores[0].Source != "Provider" || saved.Scores[0].Model != "Model A" {
		t.Fatal("not normalized")
	}
	f.request("PUT", "credit", history, 409)
	f.feature("household", true)
	for _, other := range []*fixture{f.with("mode=fixture"), f.anotherWorkspace()} {
		if got := decode[creditHistory](t, other.request("GET", "credit", nil, 200)); got.Version != 0 || len(got.Scores) != 0 {
			t.Fatal("credit record escaped personal scope")
		}
	}
	for _, views := range []string{"household", "personal,household"} {
		f.with("views="+views).request("GET", "credit", nil, 400)
		f.with("views="+views).request("PUT", "credit", saved, 400)
	}
	for _, item := range []creditScore{
		{"2026-01-01", "provider", "model a", 710},
		{"2026-02-30", "Provider", "Model A", 710},
		{"9999-01-01", "Provider", "Model A", 710},
		{"2026-02-01", "Provider", "Model A", 0},
	} {
		bad := saved
		bad.Scores = append(saved.Scores, item)
		f.request("PUT", "credit", bad, 400)
	}
	saved.Scores = []creditScore{}
	f.request("PUT", "credit", saved, 200)
	if got := decode[creditHistory](t, f.request("GET", "credit", nil, 200)); got.Version != 2 || len(got.Scores) != 0 {
		t.Fatal("removal failed")
	}
}
