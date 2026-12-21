package finance

import (
	"fmt"
	"strings"
	"testing"
)

func ruleFor(a accountDetail) ruleRequest {
	return ruleRequest{AccountID: a.ID, Definition: ruleDefinition{
		Name: "Market purchases", Priority: 100, Enabled: true, Source: "import",
		Match: "contains", Pattern: "market", Direction: "out", Kind: "expense", Category: "Groceries",
	}}
}

func TestRuleMatching(t *testing.T) {
	minimum, maximum := "15.63", "9007199254740993.24"
	d := ruleFor(accountDetail{}).Definition
	d.Minimum, d.Maximum = &minimum, &maximum
	check(t, d.normalize())
	for _, tc := range []struct {
		match, description, amount, source string
		want                               bool
	}{
		{"starts_with", "MARKET, East", "-15.63", "import", true},
		{"ends_with", "East Market", "-9007199254740993.24", "import", true},
		{"contains", "My Market shop", "-9007199254740993.25", "import", false},
		{"contains", "My Market shop", "-15.62", "import", false},
		{"contains", "My Market shop", "15.63", "import", false},
		{"equals", "Market shop", "-16", "import", false},
		{"equals", "market", "-16", "manual", false},
		{"equals", "mArKeT", "-16", "import", true},
	} {
		d.Match = tc.match
		if d.matches(entryData{Description: tc.description, Amount: tc.amount}, tc.source) != tc.want {
			t.Errorf("unexpected match for %+v", tc)
		}
	}
}

func TestAutomaticRulePriorityAndManualScope(t *testing.T) {
	f := newFixture(t)
	a := f.open("bank", "500")
	bank := ruleFor(a)
	bank.Definition.Source = "all"
	f.request("POST", "rules", bank, 201)
	cash := ruleFor(a)
	cash.Definition.Source = "manual"
	cash.Definition.Name = "Farm market"
	cash.Definition.Category = "Produce"
	cash.Definition.Priority = 2
	f.request("POST", "rules", cash, 201)
	first := f.preview(a, "a,2026-04-01,Farm market,-20,USD,unclassified,,,\n")
	if first.Rows[0].Rule.Category != "Groceries" {
		t.Fatal("manual rule matched statement")
	}
	path := "accounts/" + a.ID + "/transactions"
	row := object{"externalId": "stable", "date": "2026-04-02", "amount": "-25", "currency": "USD", "description": "Farm market", "kind": "unclassified"}
	f.request("POST", path, row, 201)
	f.request("POST", path, row, 201)
	if entries := f.entries(a); len(entries) != 1 || entries[0].Entry.Category != "Produce" {
		t.Fatal("manual rule priority or retry failed")
	}
	cash.Definition.Category = ""
	cash.Definition.Kind = ""
	f.request("POST", "rules", cash, 400)
	cash.Definition.Kind = "expense"
	low, high := "5.25", "5.24"
	cash.Definition.Minimum, cash.Definition.Maximum = &low, &high
	f.request("POST", "rules/test", cash, 400)
}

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

func TestReviewStatementRulesAndEdits(t *testing.T) {
	f := newFixture(t)
	a := f.open("bank", "900")
	var body strings.Builder
	for i := 0; i < 264; i++ {
		fmt.Fprintf(&body, "shop%d,2026-04-02,MARKET %d,-10,USD,unclassified,,ref-%d,\n", i, i, i)
	}
	job := f.preview(a, body.String())
	path := "imports/" + job.ID
	edit := object{"position": 262, "line": 264, "correction": classification{"transfer", "Savings", "my-ref"}}
	f.with("mode=fixture").request("PUT", path+"/classification", edit, 404)
	f.request("PUT", path+"/classification", object{"position": 262, "line": 265, "reset": true}, 409)
	page := decode[importJob](t, f.with("offset=260&limit=4").request("PUT", path+"/classification", edit, 200))
	if page.ReviewVersion != 1 || page.Rows[2].Correction.Category != "Savings" {
		t.Fatal("lost draft edit")
	}
	filtered := decode[importJob](t, f.with("offset=262&limit=2&filter=unclassified").request("GET", path, nil, 200))
	if *filtered.FilteredTotal != 263 || len(filtered.Rows) != 1 || *filtered.Rows[0].Position != 263 {
		t.Fatal("filter did not retain the file position across pages")
	}
	f.request("PUT", path+"/classification", edit, 409)
	f.request("DELETE", path, nil, 409)
	f.request("POST", path+"/apply", object{}, 409)

	input := ruleFor(a)
	input.ImportID = job.ID
	review := decode[ruleReview](t, f.request("POST", "rules/test", input, 200))
	if review.Matched != 264 || review.Protected != 1 || review.Changes != 263 || len(review.Examples) != 5 || review.Examples[0].After.Category != "Groceries" {
		t.Fatalf("wrong preview %+v", review)
	}
	if len(f.entries(a)) != 0 || len(decode[ruleSet](t, f.request("GET", "rules", nil, 200))) != 0 {
		t.Fatal("test mutated activity or rules")
	}
	input.ApplyToken = review.Token
	input.Definition.Category = "Travel"
	f.request("POST", "rules", input, 409)
	if len(decode[ruleSet](t, f.request("GET", "rules", nil, 200))) != 0 {
		t.Fatal("committed stale review")
	}
	input.Definition.Category = "Groceries"
	saved := decode[transactionRule](t, f.request("POST", "rules", input, 201))
	if saved.Version != 1 || len(f.entries(a)) != 0 {
		t.Fatal("rule on a draft posted transactions")
	}
	page = decode[importJob](t, f.with("offset=260&limit=4").request("GET", path, nil, 200))
	if page.ReviewVersion != 2 || page.Rows[3].Rule.ID != saved.ID || page.Rows[2].Rule != nil {
		t.Fatal("missed edits on later pages")
	}
	done := decode[importJob](t, f.with("version=2").request("POST", path+"/apply", object{}, 200))
	if done.Status != "applied" {
		t.Fatal("review did not apply")
	}
	entries := f.entries(a)
	if len(entries) != 264 {
		t.Fatal("incomplete import")
	}
	for _, e := range entries {
		if e.Entry.ExternalID == "shop262" {
			if !e.Corrected || e.Entry.Category != "Savings" || e.Entry.Reference != "my-ref" {
				t.Fatal("lost explicit choice")
			}
		} else if e.Corrected || e.Entry.Category != "Groceries" || e.Entry.Kind != "expense" || e.Rule == nil || !strings.HasPrefix(e.Entry.Reference, "ref-") {
			t.Fatal("rule did not classify the source")
		}
	}
	again := f.preview(a, body.String())
	if again.Counts.Duplicates != 264 || again.Counts.Preserved != 1 || again.Rows[0].Current.Category != "Groceries" {
		t.Fatal("rule changed duplicate detection")
	}
	f.request("PUT", "imports/"+again.ID+"/classification", edit, 409)
	input.Definition.Category = "Supermarket"
	input.Version = saved.Version
	input.ApplyToken = ""
	review = decode[ruleReview](t, f.request("POST", "rules/test", input, 200))
	if review.Changes != 263 || review.Protected != 1 {
		t.Fatal("history test did not cover all batches")
	}
	input.ApplyToken = review.Token
	f.request("PUT", "rules/"+saved.ID, input, 200)
	filtered = decode[importJob](t, f.with("filter=duplicates&limit=1&offset=263").request("GET", "imports/"+again.ID, nil, 200))
	if *filtered.FilteredTotal != 264 || filtered.Rows[0].Current.Category != "Supermarket" {
		t.Fatal("current categories missing from duplicate row")
	}
	future := f.preview(a, "next,2026-04-07,Corner Market,-12.50,USD,unclassified,,,\n")
	if future.Rows[0].Rule.ID != saved.ID {
		t.Fatal("future import missed rule")
	}
}

func TestHistoricalRuleReviewAndIsolation(t *testing.T) {
	f := newFixture(t)
	a := f.open("bank", "100")
	other := f.open("card", "100")
	row := "sale,2026-04-01,Market,-5.25,USD,unclassified,,,\n"
	done := f.apply(f.preview(a, row))
	f.apply(f.preview(other, row))
	input := ruleFor(a)
	input.ImportID = done.ID
	for _, outside := range []*fixture{f.with("mode=fixture"), f.anotherWorkspace()} {
		outside.request("POST", "rules/test", input, 404)
		outside.request("POST", "rules", input, 404)
	}
	input.AccountID = other.ID
	f.request("POST", "rules/test", input, 404)
	input.AccountID = a.ID
	input.ImportID = ""
	preview := decode[ruleReview](t, f.request("POST", "rules/test", input, 200))
	if preview.Changes != 1 || preview.Matched != 1 {
		t.Fatal("incorrect scope")
	}
	input.ApplyToken = preview.Token
	f.apply(f.preview(a, strings.Replace(row, "sale,", "later,", 1)))
	f.request("POST", "rules", input, 409)
	if f.entries(a)[0].Entry.Category != "" {
		t.Fatal("stale apply leaked")
	}
	input.ImportID = done.ID
	input.ApplyToken = ""
	input.ApplyToken = decode[ruleReview](t, f.request("POST", "rules/test", input, 200)).Token
	saved := decode[transactionRule](t, f.request("POST", "rules", input, 201))
	for _, e := range f.entries(a) {
		if (e.Entry.ExternalID == "sale") != (e.Entry.Category == "Groceries") {
			t.Fatal("changed wrong import")
		}
	}
	if f.entries(other)[0].Entry.Category != "" {
		t.Fatal("changed unrelated account")
	}
	path := "rules/" + saved.ID
	input.Version = saved.Version
	input.ApplyToken = ""
	input.ImportID = ""
	input.Definition.Enabled = false
	otherMode := f.with("mode=fixture")
	otherMode.request("PUT", path, input, 404)
	otherMode.request("DELETE", path, nil, 404)
	if len(decode[ruleSet](t, otherMode.request("GET", "rules", nil, 200))) != 0 {
		t.Fatal("rule crossed data mode")
	}
	f.request("PUT", path, input, 200)
	f.request("PUT", path, input, 409)
	if f.preview(a, strings.Replace(row, "sale,", "next,", 1)).Rows[0].Rule != nil {
		t.Fatal("paused rule ran")
	}
	f.with("version=1").request("DELETE", path, nil, 409)
	f.with("version=2").request("DELETE", path, nil, 200)
	record := decode[transaction](t, f.request("GET", "transactions/"+done.Rows[0].TransactionID, nil, 200))
	if record.Entry.Category != "Groceries" || record.History[0].Original.Category != "" || record.Rule == nil {
		t.Fatal("lost rule provenance or source")
	}
	f.request("PUT", "transactions/"+record.ID+"/classification", object{"reset": true}, 200)
	record = decode[transaction](t, f.request("GET", "transactions/"+record.ID, nil, 200))
	if record.Rule != nil || record.Entry.Category != "" {
		t.Fatal("restore did not undo rule")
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
	f.request("POST", "rules", ruleFor(a), 201)
	categories := "accounts/" + a.ID + "/categories"
	f.with("mode=fixture").request("GET", categories, nil, 404)
	f.anotherWorkspace().request("GET", categories, nil, 404)
	got := decode[[]string](t, f.request("GET", categories, nil, 200))
	if strings.Join(got, ",") != "Rentals,Clothing,Groceries" {
		t.Fatalf("unexpected suggestions %v", got)
	}
}
