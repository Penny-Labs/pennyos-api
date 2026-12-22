package finance

import (
	"strings"
	"testing"
)

func TestBalanceCheckUsesFullPostingsAndExactDates(t *testing.T) {
	f := newFixture(t)
	bank := f.open("bank", "100")
	f.value(bank, "2026-05-31", "81.00")
	f.value(bank, "2026-05-31", "80.25")
	f.importRows(bank, strings.Join([]string{
		"prior,2026-04-30,Already posted,-150,USD,expense,,,",
		"market,2026-05-01,Market,-20.01,USD,expense,Market,,",
		"unknown,2026-05-02,Unclassified,13.25,USD,unclassified,,,",
		"pending,2026-05-02,Not posted,-150,USD,expense,,,",
		"ignore,2026-05-02,Ignored,-2,USD,expense,,,",
		"end,2026-05-31,To card,-10,USD,card_payment,,,",
		"next,2026-06-01,Another statement,300,USD,income,,,",
	}, "\n"))
	for _, e := range f.entries(bank) {
		switch e.Entry.ExternalID {
		case "market":
			f.request("PUT", "transactions/"+e.ID+"/splits", object{"reviewKey": e.ReviewKey, "parts": []splitPart{
				{Category: "A", Amount: "10.01", Ignored: true}, {Category: "B", Amount: "10.00"},
			}}, 200)
		case "pending":
			f.request("POST", editPath, object{"entries": targets(e), "changes": object{"pending": true}}, 200)
		case "ignore":
			f.request("POST", editPath, object{"entries": targets(e), "changes": object{"ignored": true}}, 200)
		}
	}
	path := "accounts/" + bank.ID + "/balance-check"
	const query = "opening=2026-04-30&through=2026-05-31"
	get := func(q string) balanceCheck { return decode[balanceCheck](t, f.with(q).request("GET", path, nil, 200)) }
	r := get(query)
	if r.From != "2026-05-01" || r.Posted != 4 || r.Ignored != 1 || r.Pending != 1 || r.MoneyIn != "13.25" ||
		r.MoneyOut != "32.01" || r.Expected != "81.24" || r.Difference == nil || *r.Difference != "-0.99" {
		t.Fatalf("wrong comparison %+v", r)
	}
	if get(query+"&omitIgnored=true").Expected != "83.24" {
		t.Fatal("expected only the fully ignored entry to be left out")
	}
	f.with(query+"&mode=fixture").request("GET", path, nil, 404)
	f.anotherWorkspace().with(query).request("GET", path, nil, 404)
	f.with(query+"&sourceId="+bank.ID).request("GET", path, nil, 409)
	f.with("opening=2026-04-29&through=2026-05-30").request("GET", path, nil, 400)
	f.with("opening=2026-04-30&through=2026-04-30").request("GET", path, nil, 400)
	f.with(query).request("GET", "accounts/"+f.open("brokerage", "500").ID+"/balance-check", nil, 400)
	f.value(bank, "2026-05-31", nil)
	if got := get(query); got.ClosingBalance != nil || got.Difference != nil || got.Expected != "81.24" {
		t.Fatal("unknown closing observation must supersede the earlier value")
	}
	if len(f.detail(bank.ID).Values) != 4 {
		t.Fatal("checking must not add valuations")
	}
}

func TestCardCheckIncreasesOwedOnPurchase(t *testing.T) {
	f := newFixture(t)
	card := f.open("card", "170")
	f.importRows(card, "spend,2026-05-01,Purchase,-100,USD,expense,Food,,\npay,2026-05-02,Payment,80,USD,card_payment,,,")
	f.value(card, "2026-05-02", "190")
	result := decode[balanceCheck](t, f.with("opening=2026-04-30&through=2026-05-02").request("GET", "accounts/"+card.ID+"/balance-check", nil, 200))
	if result.Expected != "190.00" || result.Difference == nil || *result.Difference != "0.00" {
		t.Fatalf("wrong amount owed %+v", result)
	}
}
