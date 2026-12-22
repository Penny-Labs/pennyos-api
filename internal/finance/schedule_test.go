package finance

import (
	"strings"
	"testing"
)

func TestRecurringIntervals(t *testing.T) {
	for name, dates := range map[string][]string{
		"weekly":      {"2026-03-28", "2026-03-21", "2026-03-14"},
		"biweekly":    {"2026-01-30", "2026-01-16", "2026-01-02"},
		"monthly":     {"2024-03-31", "2024-02-29", "2024-01-31"},
		"quarterly":   {"2026-07-01", "2026-04-01", "2026-01-01"},
		"semiannual":  {"2026-07-01", "2026-01-01"},
		"annual":      {"2025-01-01", "2024-01-01"},
		"mismatch":    {"2026-03-28", "2026-03-21", "2026-02-14"},
		"coincidence": {"2026-02-01", "2026-01-01"},
	} {
		var payments []occurrence
		for _, d := range dates {
			payments = append(payments, occurrence{Date: d})
		}
		expected := name
		if name == "mismatch" || name == "coincidence" {
			expected = ""
		}
		if got := cadence(payments); got != expected {
			t.Errorf("%s: got %s", name, got)
		}
	}
}

func TestRecurringSuggestionsAndSchedule(t *testing.T) {
	f := newFixture(t)
	bank := f.open("bank", "500")
	card := f.open("card", "15")
	f.importRows(bank, strings.Join([]string{
		"b1,2026-01-31,Studio REF 09234,-9.99,USD,expense,Subscriptions,,",
		"b2,2026-02-28,Studio REF 11234,-9.99,USD,expense,Subscriptions,,",
		"b3,2026-03-31,Studio REF 36234,-12.99,USD,expense,Subscriptions,,",
		"x1,2026-01-01,Move money,-50,USD,transfer,,,",
		"x2,2026-02-01,Move money,-50,USD,transfer,,,",
		"x3,2026-03-01,Move money,-50,USD,transfer,,,",
		"pay,2025-01-05,Annual bonus,100,USD,income,Pay,,",
		"pay2,2026-01-05,Annual bonus,130,USD,income,Pay,,",
	}, "\n"))
	f.importRows(card, "c1,2026-04-01,Studio REF 87299,-14,USD,expense,Subscriptions,,")
	suggestions := decode[[]recurringSeries](t, f.request("GET", "recurring", nil, 200))
	if len(suggestions) != 2 || suggestions[0].Match != "studio" || suggestions[0].Kind != "subscription" || suggestions[0].History[0].Amount != "12.99" ||
		suggestions[0].History[1].Amount != "9.99" || suggestions[1].Kind != "income" {
		t.Fatalf("unexpected suggestions %+v", suggestions)
	}
	e := suggestions[0].History[0]
	f.request("PUT", "transactions/"+e.EntryID+"/details", object{"details": object{"ignored": true}, "revision": 1, "detailVersion": 0}, 200)
	if len(decode[[]recurringSeries](t, f.request("GET", "recurring", nil, 200))) != 1 {
		t.Fatal("ignored purchase still counted")
	}
	plan := decode[schedule](t, f.request("GET", "schedule", nil, 200))
	plan.Items = append(plan.Items, recurringItem{ID: "a", Name: "Gym", Match: "studio", Amount: "12.99", AccountID: bank.ID, Kind: "subscription", Currency: "USD", Start: "2026-03-31", Status: "active", Frequency: "monthly", Review: "cancel", Reminder: 3})
	plan.Goals = append(plan.Goals, savingsGoal{ID: "g", Name: "Garden", AccountID: bank.ID, Target: "1000", By: "2027-03-31", Saved: "0", Monthly: "20", Currency: "USD"})
	n := "25"
	plan.Thresholds.MinimumCash = &n
	for _, other := range []*fixture{f.with("mode=fixture"), f.anotherWorkspace()} {
		other.request("PUT", "schedule", plan, 400)
		if len(decode[[]recurringSeries](t, other.request("GET", "recurring", nil, 200))) != 0 {
			t.Fatal("suggestions crossed access boundary")
		}
	}
	f.request("PUT", "schedule", plan, 200)
	f.request("PUT", "schedule", plan, 409)
	next := decode[schedule](t, f.request("GET", "schedule", nil, 200))
	if next.Version != 1 || *next.Thresholds.MinimumCash != "25.00" || len(next.Items) != 1 || next.Goals[0].Target != "1000.00" {
		t.Fatal("missing saved schedule")
	}
	next.Goals[0].AccountID = card.ID
	f.request("PUT", "schedule", next, 400)
	next.Goals = []savingsGoal{}
	next.Items[0].Frequency = "unknown"
	f.request("PUT", "schedule", next, 400)
}
