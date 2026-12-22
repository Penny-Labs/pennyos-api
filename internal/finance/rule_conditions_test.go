package finance

import (
	"slices"
	"testing"
)

func TestGroupConditions(t *testing.T) {
	group := ruleCondition{Mode: "all", Terms: []ruleCondition{
		{Field: "amount", Operator: "gte", Value: "9007199254740993.24"},
		{Field: "date", Operator: "lt", Value: "2026-04-01"},
		{Field: "category", Operator: "not_equals", Value: "Toys"},
		{Mode: "any", Terms: []ruleCondition{
			{Field: "description", Operator: "starts_with", Value: "Deli", CaseSensitive: true},
			{Field: "reference", Operator: "equals", Value: "personal"},
		}},
	}}
	check(t, group.normalize(0))
	e := entryData{Description: "Deli Market", Amount: "-9007199254740993.24", Date: "2026-03-31"}
	if !group.matches(e) {
		t.Fatal("missed exact absolute bound")
	}
	e.Description = "DELI Market"
	if group.matches(e) {
		t.Fatal("ignored letter case")
	}
	e.Reference = "Personal"
	if !group.matches(e) {
		t.Fatal("ignored other alternative")
	}
	e.Amount = "-9007199254740993.23"
	if group.matches(e) {
		t.Fatal("lost cents")
	}
	for _, bad := range []ruleCondition{
		{}, {Mode: "any"}, {Field: "amount", Operator: "contains", Value: "9"},
		{Field: "date", Operator: "equals", Value: "2026-02-29"},
		{Field: "description", Operator: "lt", Value: "Car"},
		{Field: "unknown", Operator: "equals", Value: "x"},
		{Mode: "any", Terms: []ruleCondition{group}, Value: "x"},
	} {
		invalid := ruleCondition{Mode: "any", Terms: []ruleCondition{bad}}
		if invalid.normalize(0) == nil {
			t.Errorf("accepted malformed condition %+v", bad)
		}
	}
}

func TestRuleGroupsTagsAndManualChoice(t *testing.T) {
	f := newFixture(t)
	bank := f.open("bank", "100")
	first := ruleFor(bank)
	d := &first.Definition
	d.Match, d.Pattern, d.Continue, d.Kind = "group", "", true, ""
	d.Conditions = &ruleCondition{Mode: "any", Terms: []ruleCondition{
		{Field: "description", Operator: "contains", Value: "market"},
		{Field: "category", Operator: "equals", Value: "Produce"},
	}}
	d.Tags = []string{"Food"}
	one := decode[transactionRule](t, f.request("POST", "rules", first, 201))
	if one.UpdatedAt == nil {
		t.Fatal("missing edit time")
	}
	second := ruleFor(bank)
	second.Definition.Category = "Another"
	second.Definition.Tags = []string{"food", "Weekend"}
	two := decode[transactionRule](t, f.request("POST", "rules", second, 201))
	job := f.preview(bank, "x,2026-04-01,Market,-20,USD,unclassified,,,\n")
	result := job.Rows[0].Rule
	if result.ID != one.ID || len(result.Additional) != 1 || result.Additional[0].ID != two.ID || result.Category != "Groceries" || result.Kind != "expense" || !slices.Equal(result.Tags, []string{"Food", "Weekend"}) {
		t.Fatalf("priority/continuation mismatch %+v", result)
	}
	f.apply(job)
	action := ruleFor(bank)
	action.Definition.Kind, action.Definition.Category = "", ""
	action.Definition.Tags = []string{"Local"}
	test := decode[ruleReview](t, f.request("POST", "rules/test", action, 200))
	if test.Changes != 1 || test.Examples[0].After.Category != "Groceries" || !slices.Equal(test.Examples[0].AfterTags, []string{"Local"}) {
		t.Fatalf("wrong test %+v", test)
	}
	action.ApplyToken = test.Token
	f.request("POST", "rules", action, 201)
	row := f.entries(bank)[0]
	if row.Entry.Category != "Groceries" || row.Entry.Kind != "expense" || !slices.Equal(row.Rule.Tags, []string{"Local"}) {
		t.Fatal("tag action replaced classification")
	}
	labels := decode[[]labelUsage](t, f.request("GET", "labels", nil, 200))
	if !slices.Contains(labels, labelUsage{"tag", "Local", 1, 1}) {
		t.Fatal("missing rule label usage")
	}
	path := "transactions/" + row.ID + "/details"
	f.request("PUT", path, object{"details": object{"tags": []string{}}, "revision": 1, "detailVersion": 0}, 200)
	action.ApplyToken = ""
	action.Definition.Tags = []string{"Different"}
	protected := decode[ruleReview](t, f.request("POST", "rules/test", action, 200))
	if protected.Protected != 1 || protected.Changes != 0 {
		t.Fatalf("manual tags unprotected %+v", protected)
	}
	f.importRows(bank, "x,2026-04-01,Market,-21,USD,unclassified,,,\n")
	if e := f.entries(bank)[0]; e.Details.Tags == nil || len(e.Details.Tags) > 0 {
		t.Fatal("reimport lost empty tag override")
	}
	labels = decode[[]labelUsage](t, f.request("GET", "labels", nil, 200))
	for _, label := range labels {
		if label.Kind == "tag" && label.Transactions != 0 {
			t.Fatalf("overridden tags counted %+v", labels)
		}
	}
}

func TestDraftRuleOnlyTests(t *testing.T) {
	f := newFixture(t)
	a := f.open("bank", "30")
	input := ruleFor(a)
	input.Definition.Draft = true
	f.request("POST", "rules", input, 400)
	input.Definition.Enabled = false
	f.request("POST", "rules", input, 201)
	job := f.preview(a, "a,2026-04-01,Market,-5,USD,unclassified,,,")
	if job.Rows[0].Rule != nil {
		t.Fatal("draft ran automatically")
	}
	input.ImportID = job.ID
	input.ApplyToken = decode[ruleReview](t, f.request("POST", "rules/test", input, 200)).Token
	f.request("POST", "rules", input, 400)
}
