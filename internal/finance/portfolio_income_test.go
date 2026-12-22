package finance

import (
	"slices"
	"strings"
	"testing"
)

func TestPortfolioIncome(t *testing.T) {
	f := newFixture(t)
	fund := f.open("brokerage", "1200")
	ira := f.open("retirement", "300")
	bank := f.open("bank", "90")
	f.importRows(fund, strings.Join([]string{
		"a,2026-04-01,Dividend,15.25,USD,dividend,Fund,,",
		"b,2026-04-23,Dividend,6.50,USD,dividend,Fund,,",
		"c,2026-04-23,Pending,111,USD,interest,Interest,,",
		"d,2026-04-24,Reinvestment,-15,USD,reinvestment,Fund,,",
		"e,2026-04-26,Wrong sign,-5,USD,dividend,Fund,,",
		"f,2026-04-28,Sale,117,USD,sale,Fund,,1.00",
		"g,2026-04-30,Distribution,50,USD,distribution,Plan,,",
		"h,2026-05-01,Outside,400,USD,interest,Interest,,",
		"i,2026-03-15,Interest,1.25,USD,interest,Yield,,",
	}, "\n"))
	for _, e := range f.entries(fund) {
		switch e.Entry.ExternalID {
		case "a":
			f.request("PUT", "transactions/"+e.ID+"/splits", object{"reviewKey": e.ReviewKey, "parts": []splitPart{{Category: "Interest", Amount: "10.00"}, {Category: "Other", Amount: "5.25", Ignored: true}}}, 200)
		case "c":
			f.request("POST", editPath, object{"entries": targets(e), "changes": object{"pending": true}}, 200)
		}
	}
	f.importRows(ira, "a,2026-04-03,Interest,29,USD,interest,Interest,,")
	f.importRows(bank, "a,2026-04-03,Interest,70,USD,interest,Interest,,")
	const q = "from=2026-03-01&through=2026-04-30"
	const path = "portfolio-income"
	get := func(query string) portfolioIncome {
		return decode[portfolioIncome](t, f.with(query).request("GET", path, nil, 200))
	}
	result := get(q)
	if len(result.Period.AccountIDs) != 2 || slices.Contains(result.Period.AccountIDs, bank.ID) || len(result.Payouts) != 4 {
		t.Fatalf("unexpected selection %+v", result)
	}
	result = get(q + "&accounts=" + fund.ID)
	want := []payout{
		{payoutKey{"2026-04", fund.ID, "distribution"}, "50.00", 1},
		{payoutKey{"2026-04", fund.ID, "dividend"}, "16.50", 2},
		{payoutKey{"2026-03", fund.ID, "interest"}, "1.25", 1},
	}
	if !slices.Equal(result.Payouts, want) {
		t.Fatalf("unexpected payouts %+v", result.Payouts)
	}
	for _, scope := range []string{"mode=fixture", "currency=EUR", "accounts=" + bank.ID} {
		if len(get(q+"&"+scope).Payouts) > 0 {
			t.Fatal("non-investment or out-of-scope records were included")
		}
	}
	f.anotherWorkspace().with(q+"&accounts="+fund.ID).request("GET", path, nil, 404)
	f.with("from=invalid").request("GET", path, nil, 400)
}
