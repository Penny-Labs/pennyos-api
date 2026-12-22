package finance

import "testing"

const removedPath = "transactions/removed"

func TestManualRemoval(t *testing.T) {
	f := newFixture(t)
	a := f.open("bank", "320")
	base := "accounts/" + a.ID
	input := object{"externalId": "hand", "date": "2026-04-01", "description": "Market", "currency": "USD", "amount": "-30", "kind": "expense", "category": "Food", "details": object{"notes": "Receipt", "tags": []string{"Trip"}, "reviewed": true}}
	f.request("POST", base+"/transactions", input, 201)
	original := f.entries(a)[0]
	path := "transactions/" + original.ID
	action := path + "/removal"
	change := func(e transaction, remove bool) object { return object{"reviewKey": e.ReviewKey, "removed": remove} }
	parts := []splitPart{{Category: "Food", Amount: "24.50"}, {Category: "Other", Amount: "5.50", Ignored: true}}
	current := decode[transaction](t, f.request("PUT", path+"/splits", object{"reviewKey": original.ReviewKey, "parts": parts}, 200))
	f.request("PUT", action, object{"reviewKey": current.ReviewKey}, 400)
	f.request("PUT", action, change(original, true), 409)
	for _, other := range []*fixture{f.with("mode=fixture"), f.anotherWorkspace()} {
		other.request("PUT", action, change(current, true), 404)
	}
	if f.with(april).activity().Totals.Spending != "24.50" {
		t.Fatal("unsuccessful removal changed spending")
	}
	// A pending CSV update must become stale rather than change a removed record.
	const csv = "hand,2026-04-01,Market,-50,USD,expense,Food,,"
	pending := f.preview(a, csv)
	f.request("PUT", action, change(current, true), 200)
	f.request("GET", path, nil, 404)
	f.request("PUT", path+"/details", object{"details": object{}, "revision": 1, "detailVersion": current.DetailVersion}, 404)
	f.request("POST", editPath, object{"entries": targets(current), "changes": object{"reviewed": false}}, 404)
	f.request("POST", base+"/transactions", input, 409)
	if len(f.entries(a)) != 0 || len(f.with(april).activity().Records) != 0 {
		t.Fatal("removed expense still visible")
	}
	if len(decode[[]string](t, f.request("GET", base+"/categories", nil, 200))) != 0 {
		t.Fatal("removed purchase still suggests categories")
	}
	testRule := ruleFor(a)
	testRule.Definition.Source = "manual"
	if decode[ruleReview](t, f.request("POST", "rules/test", testRule, 200)).Matched != 0 {
		t.Fatal("rules matched a removed expense")
	}
	if f.apply(pending).Status != "stale" || f.preview(a, csv).Status != "invalid" {
		t.Fatal("an import could silently change or resurrect a removed record")
	}

	get := func(scope *fixture) []transaction {
		return decode[[]transaction](t, scope.request("GET", removedPath, nil, 200))
	}
	removed := get(f.with(april))
	if len(removed) != 1 || removed[0].ID != original.ID || removed[0].ReviewKey == current.ReviewKey {
		t.Fatalf("wrong removed list: %+v", removed)
	}
	restore := change(removed[0], false)
	for _, other := range []*fixture{f.with(april + "&mode=fixture"), f.anotherWorkspace().with(april)} {
		if len(get(other)) != 0 {
			t.Fatal("removed entry leaked")
		}
		other.request("PUT", action, restore, 404)
	}
	f.request("POST", base+"/archive", object{}, 200)
	if len(get(f.with(april))) != 0 {
		t.Fatal("archived account visible")
	}
	f.request("PUT", action, restore, 404)
	f.request("POST", base+"/restore", object{}, 200)
	f.request("PUT", action, change(current, false), 409)
	f.request("PUT", action, restore, 200)
	f.request("PUT", action, restore, 404)
	f.request("PUT", action, change(current, true), 409)
	f.request("POST", base+"/transactions", input, 201)
	row := decode[transaction](t, f.request("GET", path, nil, 200))
	if len(row.History) != 1 || row.Details.Notes != "Receipt" || !row.Details.Reviewed || row.Details.Tags[0] != "Trip" || row.Split == nil || !row.Split.Parts[1].Ignored ||
		len(get(f.with(april))) != 0 || f.with(april).activity().Totals.Spending != "24.50" {
		t.Fatalf("restore lost data or counted twice: %+v", row)
	}
}

func TestRemovedListAndImportedProtection(t *testing.T) {
	f := newFixture(t)
	a := f.open("bank", "300")
	other := f.open("bank", "100")
	f.importRows(a, "bank,2026-04-10,Coffee,-5,USD,expense,Food,,")
	imported := f.entries(a)[0]
	f.request("PUT", "transactions/"+imported.ID+"/removal", object{"reviewKey": imported.ReviewKey, "removed": true}, 400)
	for i, day := range []string{"2026-04-20", "2026-04-21", "2026-05-01"} {
		f.request("POST", "accounts/"+a.ID+"/transactions", object{"externalId": day, "date": day, "description": "Toll", "amount": "-1", "currency": "USD", "kind": "expense"}, 201)
		e := f.entries(a)[0]
		f.request("PUT", "transactions/"+e.ID+"/removal", object{"reviewKey": e.ReviewKey, "removed": true}, 200)
		if e.Entry.Date != day {
			t.Fatalf("unexpected date for fixture %d", i)
		}
	}
	list := func(q string) []transaction {
		return decode[[]transaction](t, f.with(april+q).request("GET", removedPath, nil, 200))
	}
	if len(list("")) != 2 || list("&limit=1")[0].Entry.Date != "2026-04-21" || list("&offset=1&limit=1")[0].Entry.Date != "2026-04-20" ||
		len(list("&accounts="+other.ID)) != 0 || f.with(april).activity().Totals.Spending != "5.00" {
		t.Fatal("dates, accounts, pagination or imported activity changed")
	}
	for _, q := range []string{"limit=0", "offset=-1", "limit=1&limit=1"} {
		f.with(q).request("GET", removedPath, nil, 400)
	}
}
