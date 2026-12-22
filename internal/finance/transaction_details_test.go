package finance

import "testing"

func TestTransactionDetailsStaySeparateFromRevisions(t *testing.T) {
	f := newFixture(t)
	bank := f.open("bank", "500")
	f.importRows(bank, "market,2026-04-02,Market,-40,USD,expense,Food,,")
	e := f.entries(bank)[0]
	path := "transactions/" + e.ID + "/details"
	d := object{"description": "Community market", "amount": "-32.10", "date": "2026-03-31", "notes": "Split with a friend\nReviewed", "channel": "Debit", "tags": []string{"Trip", " Shared "}, "taxDeductible": true}
	change := object{"details": d, "revision": 1, "detailVersion": 0}
	f.anotherWorkspace().request("PUT", path, change, 404)
	f.with("mode=fixture").request("PUT", path, change, 404)
	for _, bad := range []object{{"date": "2050-01-01"}, {"amount": "-2.345"}, {"tags": []string{"Food", "FOOD"}}, {"tags": []string{"a,b"}}, {"flags": true}} {
		f.request("PUT", path, object{"details": bad, "revision": 1, "detailVersion": 0}, 400)
	}
	result := decode[transaction](t, f.request("PUT", path, change, 200))
	if result.Entry.Description != "Community market" || result.Entry.Amount != "-32.10" || result.Details.Tags[1] != "Shared" || !result.Details.TaxDeductible ||
		result.SourceValues.Amount != "-40.00" || result.History[0].Original.Description != "Market" || result.Corrected {
		t.Fatalf("unexpected override %+v", result)
	}
	f.request("PUT", path, change, 409)
	if len(f.with(april).activity().Records) != 0 {
		t.Fatal("original posting date still counted")
	}
	march := f.with("from=2026-03-01&through=2026-03-31")
	dashboard := decode[overview](t, march.request("GET", "overview", nil, 200))
	if dashboard.Flow.Spending != "32.10" || dashboard.Recent[0].Entry.Date != "2026-03-31" || dashboard.Categories[0].Amount != "32.10" {
		t.Fatal("dashboard and edited amount disagree")
	}
	f.importRows(bank, "market,2026-04-02,Market update,-41,USD,expense,Food,,")
	updated := f.entries(bank)[0]
	if updated.Entry.Amount != "-32.10" || updated.SourceValues.Description != "Market update" || updated.DetailVersion != 1 || updated.Details.Notes != d["notes"] {
		t.Fatal("a reimport lost the personal edit")
	}
	change["detailVersion"] = 1
	f.request("PUT", path, change, 409)
	change["revision"] = 2
	change["details"] = object{}
	reset := decode[transaction](t, f.request("PUT", path, change, 200))
	if reset.SourceValues != nil || reset.Entry.Description != "Market update" || reset.Entry.Amount != "-41.00" || len(reset.History) != 2 || f.with(april).activity().Totals.Spending != "41.00" {
		t.Fatal("clearing an edit should restore the latest source")
	}
}

func TestIgnoredAndPendingTransactions(t *testing.T) {
	f := newFixture(t)
	bank := f.open("bank", "500")
	f.importRows(bank, "pay,2026-04-02,Salary,40,USD,income,Pay,,\nbill,2026-04-03,Bill,-13,USD,expense,Bills,,")
	entries := f.entries(bank)
	for i, flag := range []string{"pending", "ignored"} {
		f.request("PUT", "transactions/"+entries[i].ID+"/details", object{"revision": 1, "detailVersion": 0, "details": object{flag: true}}, 200)
	}
	r := f.with(april).activity()
	if len(r.Records) != 2 || r.Records[0].Treatment != "pending" || r.Records[1].Treatment != "ignored" || r.Totals.Ignored != 1 || r.Totals.Pending != 1 || r.Totals.Net != "0.00" || len(r.Categories) != 0 {
		t.Fatalf("review flags changed totals %+v", r)
	}
}
