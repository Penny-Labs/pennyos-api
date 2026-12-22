package finance

import (
	"fmt"
	"testing"
)

func TestDeclineUnconfirmedSource(t *testing.T) {
	f := newFixture(t)
	first, second := f.open("bank", "15"), f.open("bank", "27")
	path := "accounts/" + first.ID + "/sources"
	proposal := object{"label": "Statement", "reference": "everyday"}
	detail := decode[accountDetail](t, f.request("POST", path, proposal, 201))
	candidate := detail.Sources[1].ID
	other := "accounts/" + second.ID + "/sources"
	f.request("POST", other, proposal, 409)
	f.anotherWorkspace().request("DELETE", path+"/"+candidate, nil, 404)
	f.with("mode=fixture").request("DELETE", path+"/"+candidate, nil, 404)
	f.request("DELETE", other+"/"+candidate, nil, 404)
	f.request("DELETE", path+"/"+first.Sources[0].ID, nil, 409)
	declined := decode[accountDetail](t, f.request("DELETE", path+"/"+candidate, nil, 200))
	if len(declined.Sources) != 1 || declined.ValueSource != first.ValueSource || *declined.Balance != "15.00" {
		t.Fatal("declining a proposed match changed the verified account")
	}
	f.request("DELETE", path+"/"+candidate, nil, 404)
	matched := decode[accountDetail](t, f.request("POST", other, proposal, 201))
	confirmed := other + "/" + matched.Sources[1].ID
	f.request("PUT", confirmed, object{"verified": true, "fields": []string{"activity"}}, 200)
	f.request("DELETE", confirmed, nil, 409)
}

func TestRuntimeCanDeleteOnlyUnconfirmedSources(t *testing.T) {
	f := newFixture(t)
	bank := f.open("bank", "")
	path := "accounts/" + bank.ID + "/sources"
	f.request("POST", path, object{"label": "Checking", "reference": "test"}, 201)
	ctx := t.Context()
	tx, err := f.pool.Begin(ctx)
	check(t, err)
	defer func() { _ = tx.Rollback(ctx) }()
	_, err = tx.Exec(ctx, `SELECT set_config('pennyos.user_id', $1, true), set_config('pennyos.workspace_id', $2, true)`, f.user, f.workspace)
	check(t, err)

	// Omit the application's verified check deliberately. The database must
	// preserve the verified source even when it has no observations yet.
	result, err := tx.Exec(ctx, `DELETE FROM pennyos.account_sources WHERE account_id=$1`, bank.ID)
	check(t, err)
	var remaining string
	check(t, tx.QueryRow(ctx, `SELECT id::text FROM pennyos.account_sources WHERE account_id=$1`, bank.ID).Scan(&remaining))
	if result.RowsAffected() != 1 || remaining != bank.Sources[0].ID {
		t.Fatal("runtime deletion did not preserve exactly the verified source")
	}
}

func TestBrowseImportHistory(t *testing.T) {
	f := newFixture(t)
	bank := f.open("bank", "12")
	failed := f.preview(bank, "bad,row")
	for i := 1; i <= 50; i++ {
		f.preview(bank, fmt.Sprintf("item-%d,2026-04-01,Shop,-3,USD,expense,,,", i))
	}
	sample := f.with("mode=fixture")
	sample.preview(sample.open("bank", "77"), "bad,row")
	first := decode[[]importJob](t, f.request("GET", "imports", nil, 200))
	if len(first) != 50 {
		t.Fatal("changed the default recent import window")
	}
	last := decode[[]importJob](t, f.with("offset=50&limit=10").request("GET", "imports", nil, 200))
	if len(last) != 1 || last[0].ID != failed.ID || last[0].Status != "invalid" || len(last[0].Rows) != 0 {
		t.Fatal("older failed preview is unreachable or includes row contents")
	}
	f.request("DELETE", "imports/"+failed.ID, nil, 200)
	if page := decode[[]importJob](t, f.with("offset=50").request("GET", "imports", nil, 200)); len(page) != 0 {
		t.Fatal("discarded preview still listed")
	}
	for _, query := range []string{"offset=-1", "limit=0", "limit=51", "limit=1&limit=2"} {
		f.with(query).request("GET", "imports", nil, 400)
	}
}

func TestAccountActivityPagesAndSourceChanges(t *testing.T) {
	f := newFixture(t)
	bank := f.open("bank", "8")
	path := "accounts/" + bank.ID
	src := bank.authority("activity")
	f.apply(f.preview(bank, "first,2026-04-01,Original,-15,USD,expense,,,"))
	detail := decode[accountDetail](t, f.request("POST", path+"/sources", object{"label": "Statement", "reference": "new"}, 201))
	next := detail.Sources[1].ID
	detail = decode[accountDetail](t, f.request("PUT", path+"/sources/"+next, object{"verified": true, "fields": []string{"activity"}}, 200))
	f.apply(f.preview(detail, "one,2026-04-04,New,-5,USD,expense,,,\ntwo,2026-04-03,Older,-6,USD,expense,,,"))
	entry := object{"date": "2026-04-02", "externalId": "manual", "description": "Lunch", "amount": "-4", "currency": "USD", "kind": "expense"}
	stale := f.with("sourceId=" + src)
	stale.request("POST", path+"/transactions", entry, 409)
	stale.request("GET", path+"/transactions", nil, 409)
	for _, query := range []string{"limit=0", "limit=501", "offset=-1", "sourceId=", "sourceId=" + next + "&sourceId=" + next} {
		f.with(query).request("GET", path+"/transactions", nil, 400)
	}
	f.with("sourceId="+next).request("POST", path+"/transactions", entry, 201)
	for offset, description := range []string{"New", "Older", "Lunch"} {
		page := f.with(fmt.Sprintf("limit=1&offset=%d&sourceId=%s", offset, next)).entries(detail)
		if len(page) != 1 || page[0].Entry.Description != description || page[0].SourceID != next {
			t.Fatalf("wrong entry for source at offset %d", offset)
		}
	}
	if len(f.entries(detail)) != 3 || len(f.with("offset=3&limit=1").entries(detail)) != 0 {
		t.Fatal("account history included a transaction from the previous source")
	}
	report := decode[activityReport](t, f.with("from=2026-04-01&through=2026-04-30&limit=1").request("GET", "activity", nil, 200))
	if len(report.Records) != 3 || report.Totals.Spending != "15.00" {
		t.Fatal("account pagination changed report totals")
	}
}
