package finance

import (
	"slices"
	"testing"
)

func TestSplitTransactions(t *testing.T) {
	f := newFixture(t)
	a := f.open("bank", "100")
	f.importRows(a, "market,2026-04-02,Market,-52.01,USD,expense,Unsorted,,")
	e := f.entries(a)[0]
	path := "transactions/" + e.ID + "/splits"
	parts := []splitPart{{Category: " Food ", Amount: "30", Notes: "Weekend"}, {Category: "Supplies", Amount: "17.01"}, {Category: "Food", Amount: "1"}, {Category: "Personal", Amount: "4", Ignored: true}}
	body := object{"reviewKey": e.ReviewKey, "parts": parts}
	f.anotherWorkspace().request("PUT", path, body, 404)
	f.with("mode=fixture").request("PUT", path, body, 404)
	for _, bad := range [][]splitPart{
		nil, {{Category: "Food", Amount: "52.01"}},
		{{Category: "Food", Amount: "1"}, {Category: "More", Amount: "51.001"}},
		{{Category: "Food", Amount: "1"}, {Category: "", Amount: "51.01"}},
		{{Category: "Food", Amount: "0"}, {Category: "Other", Amount: "52.01"}},
		{{Category: "Food", Amount: "1"}, {Category: "Other", Amount: "51"}},
		{{Category: "Food", Amount: "-1"}, {Category: "Other", Amount: "53.01"}},
	} {
		f.request("PUT", path, object{"reviewKey": e.ReviewKey, "parts": bad}, 400)
	}
	saved := decode[transaction](t, f.request("PUT", path, body, 200))
	f.request("PUT", path, body, 409)
	if saved.Split == nil || saved.Split.NeedsReview || saved.Entry.Amount != "-52.01" || saved.History[0].Original.Category != "Unsorted" || saved.Split.Parts[0].Amount != "30.00" || saved.Split.Parts[0].Notes != "Weekend" {
		t.Fatalf("broken split %+v", saved)
	}
	report := f.with(april).activity()
	want := []categoryTotal{{"spending", "Food", "31.00", 1}, {"spending", "Supplies", "17.01", 1}}
	if len(report.Records) != 1 || report.Totals.Spending != "48.01" || report.Totals.SpendingCount != 1 || !slices.Equal(report.Categories, want) {
		t.Fatalf("split report %+v", report)
	}
	overview := decode[overview](t, f.with(april).request("GET", "overview", nil, 200))
	if !slices.Equal(overview.Categories, want) || overview.Flow.Net != "-48.01" || overview.Recent[0].Split == nil {
		t.Fatal("overview lost split")
	}
	labels := decode[[]labelUsage](t, f.request("GET", "labels", nil, 200))
	if !slices.Contains(labels, labelUsage{"category", "Food", 1, 0}) || !slices.Contains(labels, labelUsage{"category", "Personal", 1, 0}) || len(labels) != 3 {
		t.Fatalf("wrong label counts %+v", labels)
	}
	f.request("PUT", "transactions/"+e.ID+"/details", object{"revision": 1, "detailVersion": saved.DetailVersion, "details": object{"amount": "-40"}}, 400)
	f.request("PUT", "transactions/"+e.ID+"/classification", object{"correction": classification{Kind: "expense", Category: "Override"}}, 400)
	f.request("POST", editPath, object{"entries": targets(saved), "changes": object{"category": "Overwrite"}}, 400)
	rule := ruleFor(a)
	if review := decode[ruleReview](t, f.request("POST", "rules/test", rule, 200)); review.Protected != 1 || review.Changes != 0 {
		t.Fatal("rule would overwrite a split")
	}
	preview := f.preview(a, "market,2026-04-02,Market,-57.01,USD,expense,Other,,")
	if preview.Rows[0].Split == nil || !preview.Rows[0].Split.NeedsReview || !preview.Rows[0].Preserved {
		t.Fatalf("no reimport warning %+v", preview.Rows[0])
	}
	f.apply(preview)
	report = f.with(april).activity()
	if report.Totals.Uncertain != 1 || report.Totals.Net != "0.00" || len(report.Categories) != 0 || !report.Records[0].Split.NeedsReview {
		t.Fatal("stale allocations counted")
	}
	parts[0].Amount = "35.00"
	body["reviewKey"] = report.Records[0].ReviewKey
	fixed := decode[transaction](t, f.request("PUT", path, body, 200))
	if fixed.Split.NeedsReview || len(fixed.History) != 2 || f.with(april).activity().Totals.Spending != "53.01" {
		t.Fatal("rebalanced split not counted")
	}
	clear := decode[transaction](t, f.request("PUT", path, object{"reviewKey": fixed.ReviewKey, "parts": []splitPart{}}, 200))
	if clear.Split != nil || clear.Entry.Category != "Other" || len(clear.History) != 2 || f.with(april).activity().Totals.Spending != "57.01" {
		t.Fatal("removing a split should restore the latest source")
	}
}

func TestSplitIncomeRefundAndIgnored(t *testing.T) {
	f := newFixture(t)
	a := f.open("bank", "500")
	f.importRows(a, "salary,2026-04-01,Salary,10,USD,income,Salary,,\nrefund,2026-04-02,Refund,10,USD,refund,Market,,\nother,2026-04-03,Cash,10,USD,transfer,,,\nexpense,2026-04-04,Expense,-10,USD,expense,Shop,,")
	for _, e := range f.entries(a) {
		parts := []splitPart{{Category: "First", Amount: "7.25"}, {Category: "Second", Amount: "2.75", Ignored: true}}
		if e.Entry.Kind == "expense" {
			parts[0].Ignored = true
		}
		want := 200
		if e.Entry.Kind == "transfer" {
			want = 400
		}
		f.request("PUT", "transactions/"+e.ID+"/splits", object{"reviewKey": e.ReviewKey, "parts": parts}, want)
	}
	r := f.with(april).activity()
	if r.Totals.Income != "7.25" || r.Totals.Spending != "-7.25" || r.Totals.Net != "14.50" || r.Totals.Ignored != 1 || len(r.Categories) != 2 {
		t.Fatalf("incorrect split signs %+v", r.Totals)
	}
}
