package finance

import (
	"strings"
	"testing"
	"time"
)

func TestExpenseAlerts(t *testing.T) {
	f := newFixture(t)
	bank := f.open("bank", "500")
	now := time.Now().UTC()
	date := func(days int) string { return now.AddDate(0, 0, -days).Format(time.DateOnly) }
	f.importRows(bank, strings.Join([]string{
		"a," + date(29) + ",On the boundary,-50,USD,expense,Books,,",
		"old," + date(30) + ",Over a month ago,-70,USD,expense,Books,,",
		"small," + date(1) + ",Below threshold,-49.99,USD,expense,Other,,",
		"pending," + date(0) + ",Pending,-500,USD,expense,Other,,",
		"refund," + date(0) + ",Refund,500,USD,refund,Other,,",
		"split," + date(0) + ",Shared purchase,-90,USD,expense,Food,,",
		"move," + date(0) + ",Transfer,-250,USD,transfer,,,",
	}, "\n"))
	input := newAccountInput("card")
	input["included"] = false
	f.importRows(f.create(input), "excluded,"+date(0)+",Omitted,-150,USD,expense,Food,,")
	input["included"], input["currency"] = true, "EUR"
	f.importRows(f.create(input), "eu,"+date(0)+",Euros,-250,EUR,expense,Food,,")
	for _, e := range f.entries(bank) {
		switch e.Entry.ExternalID {
		case "pending":
			f.request("POST", editPath, object{"entries": targets(e), "changes": object{"pending": true}}, 200)
		case "split":
			f.request("PUT", "transactions/"+e.ID+"/splits", object{"reviewKey": e.ReviewKey, "parts": []splitPart{
				{Category: "Food", Amount: "55.25"}, {Category: "Gift", Amount: "34.75", Ignored: true},
			}}, 200)
		}
	}
	alerts := func(g *fixture) expenseAlerts {
		return decode[expenseAlerts](t, g.request("GET", "expense-alerts", nil, 200))
	}
	if got := alerts(f); got.ScheduleVersion != 0 || len(got.Expenses) != 0 {
		t.Fatal("unset spending limit returned expenses")
	}
	plan := decode[schedule](t, f.request("GET", "schedule", nil, 200))
	n := "50"
	plan.Thresholds.LargeExpense = &n
	plan = decode[schedule](t, f.request("PUT", "schedule", plan, 200))
	got := alerts(f)
	if got.ScheduleVersion != plan.Version || len(got.Expenses) != 2 || got.Expenses[0].Contribution != "55.25" ||
		got.Expenses[0].AccountID != bank.ID || got.Expenses[1].Description != "On the boundary" {
		t.Fatalf("wrong alert amounts or dates: %+v", got)
	}
	for _, other := range []*fixture{f.with("mode=fixture"), f.anotherWorkspace()} {
		if len(alerts(other).Expenses) != 0 {
			t.Fatal("expenses leaked between workspaces or modes")
		}
	}
	n = "55.26"
	plan.Thresholds.LargeExpense = &n
	f.request("PUT", "schedule", plan, 200)
	if got := alerts(f); got.ScheduleVersion != 2 || len(got.Expenses) != 0 {
		t.Fatal("higher limit counted the ignored share")
	}
}
