package finance

import (
	"slices"
	"strings"
	"testing"
)

func TestBudgetHistoryMatchesCashFlow(t *testing.T) {
	f := newFixture(t)
	a, b := f.open("bank", "500"), f.open("card", "40")
	f.importRows(a, strings.Join([]string{
		"market,2026-03-12,Market,-25.01,USD,expense,Shop,,",
		"pay,2026-03-27,Salary,2000.30,USD,income,Pay,,",
		"transfer,2026-03-30,Transfer,-550,USD,transfer,,,",
		"refund,2026-04-12,Refund,8,USD,refund,Food,,",
		"pending,2026-04-13,Pending,-200,USD,expense,Bills,,",
		"unknown,2026-04-14,Unknown,15,USD,unclassified,,,",
		"later,2026-05-01,Not included,-140,USD,expense,Shop,,",
	}, "\n"))
	f.importRows(b, "elsewhere,2026-03-15,Elsewhere,-150,USD,expense,Travel,,")
	for _, entry := range f.entries(a) {
		switch entry.Entry.ExternalID {
		case "market":
			f.request("PUT", "transactions/"+entry.ID+"/splits", object{"reviewKey": entry.ReviewKey, "parts": []splitPart{
				{Category: "Food", Amount: "20.01"}, {Category: "Trip", Amount: "3.00"}, {Category: "Work", Amount: "2.00", Ignored: true},
			}}, 200)
		case "pending":
			f.request("POST", editPath, object{"entries": targets(entry), "changes": object{"pending": true}}, 200)
		}
	}
	const path = "budget-history"
	const rangeQuery = "from=2026-02-01&through=2026-04-30"
	selected := f.with(rangeQuery + "&accounts=" + a.ID)
	history := decode[budgetHistory](t, selected.request("GET", path, nil, 200))
	report := selected.activity()
	if history.Income != report.Totals.Income || history.Spending != report.Totals.Spending || history.Pending != 1 ||
		history.Uncertain != 1 || history.Spending != "15.01" || !slices.Equal(history.Months, []budgetMonth{
		{"2026-03", "2000.30", "23.01"}, {"2026-04", "0.00", "-8.00"},
	}) || !slices.Equal(history.Categories, []categoryTotal{{"spending", "Food", "12.01", 2}, {"spending", "Trip", "3.00", 1}}) {
		t.Fatalf("wrong budget history %+v", history)
	}
	f.with(rangeQuery+"&currency=unknown").request("GET", path, nil, 400)
	f.anotherWorkspace().with(rangeQuery+"&accounts="+a.ID).request("GET", path, nil, 404)
	for _, q := range []string{"currency=EUR", "mode=fixture"} {
		empty := decode[budgetHistory](t, f.with(rangeQuery+"&"+q).request("GET", path, nil, 200))
		if len(empty.Months) > 0 || len(empty.Categories) > 0 || len(empty.Period.AccountIDs) != 0 || empty.Spending != "0.00" {
			t.Fatal("history crossed the currency or sample boundary")
		}
	}
}
