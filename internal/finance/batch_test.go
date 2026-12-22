package finance

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

const editPath = "transactions/batch"

func targets(entries ...transaction) []editTarget {
	t := make([]editTarget, len(entries))
	for i, e := range entries {
		t[i] = editTarget{e.ID, e.ReviewKey}
	}
	return t
}

func TestEditTransactions(t *testing.T) {
	f := newFixture(t)
	a, b := f.open("bank", "500"), f.open("card", "20")
	rule := ruleFor(a)
	rule.Definition.Tags = []string{"Weekly", "Food"}
	f.request("POST", "rules", rule, 201)
	f.importRows(a, "market,2026-04-01,Market,-42,USD,unclassified,,reference,")
	f.importRows(b, "meal,2026-04-05,Lunch,-9,USD,expense,Food,,")
	e := f.entries(b)[0]
	f.request("PUT", "transactions/"+e.ID+"/details", object{"revision": 1, "detailVersion": 0, "details": object{"notes": "Keep me", "amount": "-10.50", "tags": []string{"Personal"}}}, 200)
	entries := targets(f.entries(a)[0], f.entries(b)[0])
	body := object{"entries": entries, "changes": object{"category": " Meals ", "ignored": true, "taxDeductible": true, "tagAction": "add", "tags": []string{"weekly", " Trip "}}}
	f.anotherWorkspace().request("POST", editPath, body, 404)
	f.with("mode=fixture").request("POST", editPath, body, 404)
	f.with("accounts="+a.ID).request("POST", editPath, body, 404)
	f.request("POST", editPath, body, 200)
	f.request("POST", editPath, body, 409)
	report := f.with(april).activity()
	one, two := report.find(t, "market"), report.find(t, "meal")
	if report.Totals.Ignored != 2 || report.Totals.Spending != "0.00" || !one.Corrected || !two.Corrected ||
		one.Entry.Category != "Meals" || one.Entry.Kind != "expense" || one.Entry.Reference != "reference" ||
		!one.Details.TaxDeductible || !slices.Equal(one.Details.Tags, []string{"Weekly", "Food", "Trip"}) ||
		two.Details.Notes != "Keep me" || two.Entry.Amount != "-10.50" || !slices.Equal(two.Details.Tags, []string{"Personal", "weekly", "Trip"}) {
		t.Fatalf("batch overwrote unrelated fields or missed a change %+v %+v", one, two)
	}
	body["entries"] = targets(one.transaction, two.transaction)
	body["changes"] = object{"ignored": false, "tagAction": "remove", "tags": []string{"TRIP"}}
	f.request("POST", editPath, body, 200)
	report = f.with(april).activity()
	if report.Totals.Spending != "52.50" || !slices.Equal(report.find(t, "market").Details.Tags, []string{"Weekly", "Food"}) {
		t.Fatal("wrong totals after restoring spending")
	}
	body["entries"] = targets(f.entries(a)[0])
	body["changes"] = object{"category": "", "tagAction": "replace", "tags": []string{}}
	f.request("POST", editPath, body, 200)
	f.importRows(a, "market,2026-04-02,Market,-43,USD,unclassified,,reference,")
	next := f.entries(a)[0]
	if next.Entry.Category != "" || next.Details.Tags == nil || len(next.Details.Tags) != 0 || !next.Details.TaxDeductible || next.Revision != 2 {
		t.Fatal("statement reimport replaced personal changes")
	}
}

func TestReviewedRevision(t *testing.T) {
	f := newFixture(t)
	a := f.open("bank", "100")
	const daily = "daily,2026-04-03,Market,-4,USD,expense,Food,,"
	const unchanged = "bus,2026-04-02,Ride,-1,USD,expense,Travel,,"
	f.importRows(a, daily+"\n"+unchanged)
	entries := f.entries(a)
	f.request("POST", editPath, object{"entries": targets(entries...), "changes": object{"reviewed": true, "taxDeductible": true}}, 200)
	f.importRows(a, daily+"\n"+unchanged)
	reviewed := f.entries(a)
	for _, row := range reviewed {
		if !row.Details.Reviewed || row.Revision != 1 {
			t.Fatal("a duplicate reopened a checked entry")
		}
	}
	f.importRows(a, "daily,2026-04-03,Market,-6,USD,expense,Food,,\n"+unchanged)
	f.request("POST", editPath, object{"entries": targets(reviewed...), "changes": object{"reviewed": true}}, 409)
	report := f.with(april).activity()
	market, bus := report.find(t, "daily"), report.find(t, "bus")
	if market.Details.Reviewed || !market.Details.TaxDeductible || !bus.Details.Reviewed || report.Totals.Spending != "7.00" || report.Totals.Unreviewed != 1 {
		t.Fatal("updated row must reopen independently of other edits and rows")
	}
	f.request("POST", editPath, object{"entries": targets(bus.transaction), "changes": object{"reviewed": false}}, 200)
	if f.with(april).activity().find(t, "bus").Details.Reviewed {
		t.Fatal("could not reopen a checked entry")
	}
}

func TestBatchValidatesBeforeCommit(t *testing.T) {
	f := newFixture(t)
	a := f.open("bank", "50")
	var csv strings.Builder
	for i := 0; i < importBatchSize+1; i++ {
		fmt.Fprintf(&csv, "item-%d,2026-04-02,Market,-2,USD,expense,Shop,,\n", i)
	}
	f.importRows(a, csv.String())
	rows := f.entries(a)
	selected := targets(rows...)
	if len(selected) <= importBatchSize {
		t.Fatal("need multiple batches")
	}
	for _, change := range []object{{}, {"kind": "unknown"}, {"tagAction": "add"}, {"tags": []string{"x"}}, {"tagAction": "replace", "tags": []string{"A", "a"}}, {"name": "unsupported"}} {
		f.request("POST", editPath, object{"entries": selected, "changes": change}, 400)
	}
	for _, invalidTargets := range [][]editTarget{nil, {selected[0], selected[0]}, {{"bad", selected[0].ReviewKey}}, {{selected[0].ID, ""}}} {
		f.request("POST", editPath, object{"entries": invalidTargets, "changes": object{"pending": true}}, 400)
	}
	last := rows[len(rows)-1]
	f.request("PUT", "transactions/"+last.ID+"/classification", object{"correction": classification{Kind: "expense", Category: "Snacks"}}, 200)
	body := object{"entries": selected, "changes": object{"pending": true}}
	f.request("POST", editPath, body, 409)
	if r := f.with(april).activity(); r.Totals.Pending != 0 {
		t.Fatal("partial commit before stale final row")
	}
	body["entries"] = targets(f.entries(a)...)
	f.request("POST", editPath, body, 200)
	if r := f.with(april).activity(); r.Totals.Pending != len(rows) {
		t.Fatal("not all selected rows updated")
	}
	f.importRows(a, "sale,2026-04-03,Sale,20,USD,sale,Proceeds,,10")
	f.request("POST", editPath, object{"entries": targets(f.entries(a)...), "changes": object{"kind": "expense"}}, 400)
}
