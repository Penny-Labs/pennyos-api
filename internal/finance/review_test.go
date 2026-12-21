package finance

import "testing"

func TestDiscardUnappliedImport(t *testing.T) {
	f := newFixture(t)
	a := f.open("bank", "500")
	record := "a,2026-04-01,Market,-20,USD,expense,Food,,\n"
	failed := f.preview(a, record+"broken")
	path := "imports/" + failed.ID
	for _, outsider := range []*fixture{f.anotherWorkspace(), f.with("mode=fixture")} {
		outsider.request("DELETE", path, nil, 404)
	}
	f.request("DELETE", path, nil, 200)
	f.request("GET", path, nil, 404)
	var remaining int
	check(t, f.admin.QueryRow(t.Context(), "SELECT count(*) FROM pennyos.import_rows WHERE import_id=$1::uuid", failed.ID).Scan(&remaining))
	if remaining != 0 {
		t.Fatal("retained draft decisions")
	}
	draft, old := f.preview(a, record), f.preview(a, record)
	f.request("DELETE", "imports/"+draft.ID, nil, 200)
	done := f.apply(f.preview(a, record))
	if f.apply(old).Status != "stale" {
		t.Fatal("expected stale preview")
	}
	f.request("DELETE", "imports/"+old.ID, nil, 200)
	replay := f.apply(f.preview(a, record))
	for _, applied := range []importJob{done, replay} {
		f.request("DELETE", "imports/"+applied.ID, nil, 409)
		f.request("PUT", "imports/"+applied.ID+"/classification", object{}, 409)
		if len(applied.Rows) != 1 || applied.Rows[0].TransactionID == "" {
			t.Fatal("applied import is missing its activity link")
		}
	}
	if len(f.entries(a)) != 1 {
		t.Fatal("discard affected applied activity")
	}
}

func TestCategoryReview(t *testing.T) {
	f := newFixture(t)
	a := f.open("bank", "300")
	job := f.preview(a, "a,2026-04-01,ABC,-2,USD,expense,Clothing,,\nb,2026-04-02,DEF,5,USD,unclassified,,,\nc,2026-04-03,GHI,3,USD,unclassified,,,")
	path := "imports/" + job.ID
	f.with("filter=unknown").request("GET", path, nil, 400)
	f.with("filter=duplicates&filter=uncategorized").request("GET", path, nil, 400)
	edit := object{"position": 1, "line": 3, "correction": classification{Kind: "income", Category: "Rentals"}}
	filtered := decode[importJob](t, f.with("filter=uncategorized").request("PUT", path+"/classification", edit, 200))
	if *filtered.FilteredTotal != 1 || *filtered.Rows[0].Position != 2 {
		t.Fatal("preview category not reflected in filter")
	}
	done := decode[importJob](t, f.with("version=1&filter=unclassified").request("POST", path+"/apply", object{}, 200))
	if done.Counts.Processed != 3 || *done.FilteredTotal != 1 || len(done.Rows) != 1 {
		t.Fatal("filtered apply changed the wrong number of rows")
	}
	entry := "transactions/" + done.Rows[0].TransactionID
	f.request("PUT", entry+"/classification", object{"correction": classification{Kind: "income", Category: "Rentals"}}, 200)
	filtered = decode[importJob](t, f.with("filter=uncategorized").request("GET", path, nil, 200))
	if *filtered.FilteredTotal != 0 || len(filtered.Rows) != 0 {
		t.Fatal("filter ignored correction after apply")
	}
}
