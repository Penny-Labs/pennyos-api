package finance

import "testing"

func TestPortfolioTargets(t *testing.T) {
	f := newFixture(t)
	const path = "portfolio-targets"
	f.request("PUT", path, object{"targets": []portfolioTarget{}}, 400)
	f.request("PUT", path, object{"version": 0}, 400)
	for _, invalid := range [][]portfolioTarget{
		{{"Fund", "50"}, {" fund ", "50"}}, {{" ", "100"}},
		{{"A", "99.99"}}, {{"A", "100.01"}}, {{"A", "0"}, {"B", "100"}},
		{{"A", "-1"}, {"B", "101"}}, {{"A", "50.005"}, {"B", "49.995"}},
	} {
		f.request("PUT", path, portfolioTargets{Targets: invalid}, 400)
	}
	plan := portfolioTargets{Targets: []portfolioTarget{{" fund ", "33.33"}, {"B", "33.33"}, {"cash", "33.34"}}}
	saved := decode[portfolioTargets](t, f.request("PUT", path, plan, 200))
	if saved.Version != 1 || saved.Targets[0].Symbol != "FUND" || saved.Targets[2].Symbol != "CASH" {
		t.Fatalf("unexpected plan %+v", saved)
	}
	f.request("PUT", path, plan, 409)
	f.feature("household", true)
	for _, other := range []*fixture{f.anotherWorkspace(), f.with("mode=fixture"), f.with("views=household"), f.with("views=personal,household")} {
		if data := decode[portfolioTargets](t, other.request("GET", path, nil, 200)); data.Version != 0 || len(data.Targets) > 0 {
			t.Fatal("target mix crossed view, data mode or workspace")
		}
	}
	f.with("views=personal,household").request("PUT", path, plan, 200)
	f.feature("household", false)
	f.with("views=personal,household").request("GET", path, nil, 403)
	if p := decode[portfolioTargets](t, f.request("GET", path, nil, 200)); p.Targets[2].Percent != "33.34" {
		t.Fatal("incorrect saved share")
	}
	saved.Targets = []portfolioTarget{}
	f.request("PUT", path, saved, 200)
	if p := decode[portfolioTargets](t, f.request("GET", path, nil, 200)); p.Version != 2 || len(p.Targets) != 0 {
		t.Fatal("could not clear saved target mix")
	}
}
