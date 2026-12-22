package finance

import "testing"

func demoBudget() financialPlan {
	period := budgetPeriod{From: "2026-04-01", Through: "2026-04-30", Target: "100", Earnings: "250", Allocations: []allocation{
		{Category: "Food", Amount: "80"}, {Category: "Groceries", Amount: "60"}, {Category: "Dining", Amount: "20"},
	}}
	return financialPlan{planData: planData{
		Categories: []category{{"Food", ""}, {"Groceries", "Food"}, {"Dining", "Food"}},
		Tags:       []string{"Trip"},
		Budgets:    []budget{{ID: "budget", Name: "Everyday", Currency: "USD", Periods: []budgetPeriod{period}}},
	}}
}

func TestBudgetConstraints(t *testing.T) {
	for _, test := range []struct {
		name   string
		change func(*financialPlan)
	}{
		{"parent cap", func(p *financialPlan) { p.Budgets[0].Periods[0].Allocations[1].Amount = "60.01" }},
		{"top-level cap", func(p *financialPlan) { p.Budgets[0].Periods[0].Target = "79.99" }},
		{"negative", func(p *financialPlan) { p.Budgets[0].Periods[0].Allocations[0].Amount = "-80" }},
		{"overlap", func(p *financialPlan) { p.Budgets[0].Periods = append(p.Budgets[0].Periods, p.Budgets[0].Periods[0]) }},
		{"bad currency", func(p *financialPlan) { p.Budgets[0].Currency = "XY" }},
		{"duplicate", func(p *financialPlan) { p.Categories = append(p.Categories, category{"food", ""}) }},
		{"cycle", func(p *financialPlan) { p.Categories[0].Parent = "Dining" }},
		{"orphan", func(p *financialPlan) { p.Categories = p.Categories[:2] }},
		{"missing parent allocation", func(p *financialPlan) { p.Budgets[0].Periods[0].Allocations = p.Budgets[0].Periods[0].Allocations[1:] }},
	} {
		t.Run(test.name, func(t *testing.T) {
			p := demoBudget()
			test.change(&p)
			if p.normalize() == nil {
				t.Fatal("accepted invalid budget")
			}
		})
	}
}

func TestPlanningIsolation(t *testing.T) {
	f := newFixture(t)
	p := demoBudget()
	plan := decode[financialPlan](t, f.request("PUT", "planning", p, 200))
	if plan.Version != 1 || plan.Budgets[0].Periods[0].Target != "100.00" {
		t.Fatal("budget was not normalized")
	}
	f.request("PUT", "planning", p, 409)
	f.feature("household", true)
	for _, other := range []*fixture{f.anotherWorkspace(), f.with("mode=fixture"), f.with("views=household"), f.with("views=household,personal")} {
		if otherPlan := decode[financialPlan](t, other.request("GET", "planning", nil, 200)); otherPlan.Version != 0 || len(otherPlan.Budgets) != 0 {
			t.Fatal("plan visible outside the selected workspace, views or mode")
		}
	}
	f.with("views=household,personal").request("PUT", "planning", p, 200)
	if plan := decode[financialPlan](t, f.with("views=personal,household").request("GET", "planning", nil, 200)); plan.Version != 1 {
		t.Fatal("view order changed the plan")
	}
	f.feature("household", false)
	f.with("views=personal,household").request("GET", "planning", nil, 403)
	plan.Budgets[0].Periods[0].Closed = true
	closed := decode[financialPlan](t, f.request("PUT", "planning", plan, 200))
	closed.Budgets[0].Periods[0].Target = "150"
	f.request("PUT", "planning", closed, 400)
	closed.Budgets = []budget{}
	f.request("PUT", "planning", closed, 200)
}

func TestLabelUsageAndCurrency(t *testing.T) {
	f := newFixture(t)
	bank := f.open("bank", "20")
	f.importRows(bank, "food,2026-04-05,Market,-2,USD,expense,Food,,")
	other := newAccountInput("bank")
	other["currency"] = "CAD"
	cad := f.create(other)
	f.importRows(cad, "food,2026-04-03,Market,-5,CAD,expense,Food,,")
	f.request("PUT", "transactions/"+f.entries(bank)[0].ID+"/details", object{"revision": 1, "detailVersion": 0, "details": object{"tags": []string{"Trip"}}}, 200)
	if r := f.with(april + "&currency=CAD").activity(); r.Totals.Spending != "5.00" || r.Period.Currency != "CAD" || r.Totals.UnsupportedFX != 1 {
		t.Fatal("included a different currency")
	}
	f.with(april+"&currency=XYZ").request("GET", "activity", nil, 400)
	values := decode[[]labelUsage](t, f.request("GET", "labels", nil, 200))
	if len(values) != 2 || values[0].Transactions != 2 || values[1].Name != "Trip" {
		t.Fatalf("usage: %+v", values)
	}
	if len(decode[[]labelUsage](t, f.with("mode=fixture").request("GET", "labels", nil, 200))) != 0 {
		t.Fatal("fixture saw actual labels")
	}
	plan := decode[financialPlan](t, f.request("PUT", "planning", demoBudget(), 200))
	plan.Budgets = []budget{}
	plan.Tags = []string{}
	f.request("PUT", "planning", plan, 400)
	plan.Tags = []string{"Trip"}
	plan.Categories = []category{}
	f.request("PUT", "planning", plan, 400)
}
