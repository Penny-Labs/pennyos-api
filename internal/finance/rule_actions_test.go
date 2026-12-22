package finance

import (
	"strings"
	"testing"
)

func TestRuleRenameAndIgnore(t *testing.T) {
	f := newFixture(t)
	bank := f.open("bank", "200")
	f.importRows(bank, "m1,2026-04-01,Market #00342,-16,USD,expense,Personal,,")
	input := ruleFor(bank)
	action := &input.Definition
	action.Kind, action.Category, action.Rename = "", "", strings.Repeat("x", 241)
	f.request("POST", "rules/test", input, 400)
	action.Rename, action.Ignore = " Market shop ", true
	review := decode[ruleReview](t, f.request("POST", "rules/test", input, 200))
	if review.Matched != 1 || review.Changes != 1 || review.Examples[0].PreviousName != "Market #00342" || review.Examples[0].Rename != "Market shop" || !review.Examples[0].Ignore {
		t.Fatalf("missing action preview %+v", review)
	}
	input.ApplyToken = review.Token
	f.request("POST", "rules", input, 201)
	before := f.entries(bank)[0]
	if before.Entry.Description != "Market shop" || before.SourceValues.Description != "Market #00342" || !before.ignored() || before.Details.Ignored != nil {
		t.Fatalf("rule did not preserve the source %+v", before)
	}
	if h := decode[budgetHistory](t, f.with(april).request("GET", "budget-history", nil, 200)); h.Ignored != 1 || h.Spending != "0.00" {
		t.Fatalf("incorrect budget: %+v", h)
	}

	// Rule matching continues to use the raw description and changing one
	// action must keep an earlier name and exclusion.
	next := ruleFor(bank)
	next.Definition.Pattern = "#00342"
	review = decode[ruleReview](t, f.request("POST", "rules/test", next, 200))
	if review.Changes != 1 || review.Examples[0].Rename != "" || review.Examples[0].Ignore {
		t.Fatalf("unexpected changes %+v", review)
	}
	next.ApplyToken = review.Token
	f.request("POST", "rules", next, 201)
	e := f.entries(bank)[0]
	if e.Entry.Description != "Market shop" || !e.ignored() || e.Entry.Category != "Groceries" {
		t.Fatal("classification removed other actions")
	}

	// An explicit inclusion and name survive both a new preview and reimport.
	path := "transactions/" + e.ID + "/details"
	f.request("PUT", path, object{"revision": 1, "detailVersion": 0, "details": object{"description": "Farm stand", "ignored": false}}, 200)
	input.ApplyToken = ""
	action.Rename = "Elsewhere"
	test := decode[ruleReview](t, f.request("POST", "rules/test", input, 200))
	if test.Protected != 1 || test.Changes != 0 {
		t.Fatalf("personal choices exposed to rule: %+v", test)
	}
	job := f.preview(bank, "m1,2026-04-01,Market #00342,-17,USD,expense,Personal,,")
	if !job.Rows[0].ManualName || !job.Rows[0].ManualIgnore || job.Rows[0].Rule.Rename != "Market shop" {
		t.Fatalf("overrides missing from preview %+v", job.Rows)
	}
	f.apply(job)
	e = f.entries(bank)[0]
	if e.Entry.Description != "Farm stand" || e.ignored() || f.with(april).activity().Totals.Spending != "17.00" {
		t.Fatalf("reimport lost choices %+v", e)
	}
	f.request("PUT", path, object{"revision": 2, "detailVersion": e.DetailVersion, "details": object{}}, 200)
	e = f.entries(bank)[0]
	if e.Entry.Description != "Market shop" || !e.ignored() {
		t.Fatal("clearing overrides did not follow the rule again")
	}
	f.request("POST", editPath, object{"entries": targets(e), "changes": object{"category": "Grocery", "ignored": false}}, 200)
	e = f.entries(bank)[0]
	if e.Entry.Description != "Market shop" || e.ignored() || !e.Rule.Ignore || e.Entry.Category != "Grocery" {
		t.Fatal("bulk actions discarded the rule or personal choice")
	}
}

func TestRuleNamePriorityAndReporting(t *testing.T) {
	f := newFixture(t)
	bank := f.open("bank", "500")
	first := ruleFor(bank)
	first.Definition.Kind, first.Definition.Category = "", ""
	first.Definition.Source, first.Definition.Rename, first.Definition.Continue = "all", "Weekly shop", true
	f.request("POST", "rules", first, 201)
	other := ruleFor(bank)
	other.Definition.Source, other.Definition.Rename, other.Definition.Ignore = "all", "Other name", true
	f.request("POST", "rules", other, 201)
	f.importRows(bank, "m,2026-04-03,Market #34567,-12,USD,unclassified,,,")
	e := f.entries(bank)[0]
	if e.Entry.Description != "Weekly shop" || !e.ignored() || e.Entry.Category != "Groceries" || len(e.Rule.Additional) != 1 {
		t.Fatalf("failed to compose rules %+v", e)
	}
	f.request("PUT", "transactions/"+e.ID+"/classification", object{"correction": classification{Kind: "expense", Category: "Snacks"}}, 200)
	current := f.entries(bank)[0]
	if current.Entry.Description != "Weekly shop" || !current.ignored() || current.Entry.Category != "Snacks" {
		t.Fatal("manual correction affected other rule actions")
	}
	input := object{"externalId": "manual", "date": "2026-04-10", "description": "Market", "amount": "-11", "kind": "expense", "currency": "USD"}
	f.request("POST", "accounts/"+bank.ID+"/transactions", input, 201)
	if r := f.with(april).activity(); r.Totals.Spending != "0.00" || r.Totals.Ignored != 2 {
		t.Fatalf("rule missing for manual purchase %+v", r.Totals)
	}
	f.request("PUT", "transactions/"+e.ID+"/classification", object{"reset": true}, 200)
	restored := f.entries(bank)[1]
	if restored.Entry.Description != "Market #34567" || restored.ignored() || restored.Rule != nil || restored.Entry.Kind != "unclassified" {
		t.Fatal("reset did not fully restore the source")
	}
}
