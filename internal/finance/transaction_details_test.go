package finance

import "testing"

func TestManualEntryAnnotations(t *testing.T) {
	f := newFixture(t)
	a := f.open("bank", "320")
	path := "accounts/" + a.ID + "/transactions"
	input := object{"externalId": "manual", "date": "2026-04-01", "description": "Market", "currency": "USD", "amount": "-30", "kind": "expense", "category": "Groceries"}
	for _, bad := range []object{{"amount": "-50"}, {"tags": []string{"Trip", "trip"}}} {
		input["details"] = bad
		f.request("POST", path, input, 400)
	}
	if len(f.entries(a)) != 0 {
		t.Fatal("invalid details should not save an entry")
	}
	input["details"] = object{"tags": []string{" Personal "}, "notes": " Receipt ", "channel": "Cash", "pending": true, "taxDeductible": true}
	id := decode[map[string]string](t, f.request("POST", path, input, 201))["id"]
	row := f.with(april).activity().find(t, "manual")
	if row.ID != id || row.Treatment != "pending" || row.Details.Notes != "Receipt" || row.Details.Tags[0] != "Personal" || !row.Details.TaxDeductible || row.Details.Channel != "Cash" {
		t.Fatalf("manual details not saved %+v", row)
	}
	f.request("PUT", "transactions/"+id+"/details", object{"detailVersion": row.DetailVersion, "revision": 1, "details": object{"notes": "Cleared"}}, 200)
	f.request("POST", path, input, 201)
	if entries := f.entries(a); len(entries) != 1 || entries[0].Details.Notes != "Cleared" || entries[0].Revision != 1 || f.with(april).activity().Totals.Spending != "30.00" {
		t.Fatal("retry duplicated an entry or overwrote later changes")
	}
}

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
func TestSaveCorrectionAndReviewTogether(t *testing.T) {
	f := newFixture(t)
	bank := f.open("bank", "200")
	f.importRows(bank, "one,2026-04-03,Grocer,-23.50,USD,expense,Food,,")
	original := f.entries(bank)[0]
	path := "transactions/" + original.ID
	body := object{"reviewed": true, "correction": classification{Kind: "expense", Category: "Groceries", Reference: "weekly"}}
	f.request("PUT", path+"/classification", body, 400)
	body["reviewKey"] = original.ReviewKey
	edited := decode[transaction](t, f.request("PUT", path+"/details", object{
		"revision": 1, "detailVersion": 0, "details": object{"notes": "Keep this", "tags": []string{"Family"}},
	}, 200))
	f.request("PUT", path+"/classification", body, 409)
	if e := f.entries(bank)[0]; e.Corrected || e.Details.Reviewed || e.ReviewKey != edited.ReviewKey {
		t.Fatal("a stale correction modified the transaction")
	}
	body["reviewKey"] = edited.ReviewKey
	saved := decode[transaction](t, f.request("PUT", path+"/classification", body, 200))
	if !saved.Details.Reviewed || saved.Entry.Category != "Groceries" || saved.Entry.Reference != "weekly" ||
		saved.DetailVersion != 2 || saved.Details.Notes != "Keep this" || len(saved.Details.Tags) != 1 {
		t.Fatalf("combined edit lost data %+v", saved)
	}
	f.request("PUT", path+"/classification", body, 409)
	reset := decode[transaction](t, f.request("PUT", path+"/classification", object{"reset": true}, 200))
	if !reset.Details.Reviewed || reset.DetailVersion != 2 || reset.Entry.Category != "Food" {
		t.Fatal("a classification-only change touched review details")
	}
	body["reviewKey"] = reset.ReviewKey
	body["reviewed"] = false
	body["correction"] = classification{Kind: "bad"}
	f.request("PUT", path+"/classification", body, 400)
	if !f.entries(bank)[0].Details.Reviewed {
		t.Fatal("an invalid correction changed the review status")
	}
	body["correction"] = classification{Kind: "expense", Category: "Fresh"}
	reopened := decode[transaction](t, f.request("PUT", path+"/classification", body, 200))
	if reopened.Details.Reviewed || reopened.DetailVersion != 3 || reopened.Entry.Category != "Fresh" {
		t.Fatal("reopening and correcting an entry must save both changes")
	}
}
