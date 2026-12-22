package finance

import (
	"slices"
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

func TestCashFlowHistoryExactAmountsAndPartialMonths(t *testing.T) {
	buckets := newCashFlowBuckets(period{From: "2024-01-31", Through: "2024-04-02"})
	buckets.add("2024-04-02", "spending", decimal.RequireFromString("-18.99"))
	buckets.add("2024-02-29", "income", decimal.RequireFromString("0.01"))
	buckets.add("2024-02-01", "income", decimal.RequireFromString("999999999999999.99"))
	buckets.add("2024-01-31", "spending", decimal.RequireFromString("18.99"))
	want := []cashFlowInterval{
		{"2024-01-31", "2024-01-31", "0.00", "18.99"},
		{"2024-02-01", "2024-02-29", "1000000000000000.00", "0.00"},
		{"2024-03-01", "2024-03-31", "0.00", "0.00"},
		{"2024-04-01", "2024-04-02", "0.00", "-18.99"},
	}
	if got := buckets.history(); !slices.Equal(got, want) {
		t.Fatalf("history = %+v", got)
	}
}

func TestCashFlowHistoryBoundedAcrossReportPeriods(t *testing.T) {
	for _, tc := range []struct {
		from, through string
		count         int
	}{
		{"2026-03-31", "2026-03-31", 1},
		{"2026-07-01", "2026-08-31", 62},
		{"2022-01-16", "2026-12-31", 60},
		{"2021-12-27", "2026-12-31", 6},
		{"0001-01-01", "2026-12-31", 60},
	} {
		history := newCashFlowBuckets(period{From: tc.from, Through: tc.through}).history()
		if len(history) != tc.count || history[0].From != tc.from || history[len(history)-1].Through != tc.through {
			t.Fatalf("%s to %s: got %d intervals", tc.from, tc.through, len(history))
		}
		next := tc.from
		for _, span := range history {
			if span.From != next || span.Through < span.From {
				t.Fatalf("noncontiguous interval after %s: %+v", next, span)
			}
			end, _ := time.Parse(time.DateOnly, span.Through)
			next = end.AddDate(0, 0, 1).Format(time.DateOnly)
		}
	}
}
