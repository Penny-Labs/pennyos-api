package finance

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestOverviewStreamsFullPeriodAndRetainsRecentMatches(t *testing.T) {
	f := newFixture(t)
	bank := f.open("bank", "200")
	other := f.open("bank", "81")
	var lines strings.Builder
	for i := 0; i < 525; i++ {
		fmt.Fprintf(&lines, "food-%d,2026-04-07,Market,-1.25,USD,expense,Food,,\n", i)
	}
	lines.WriteString("sale,2026-04-15,Sale,80,USD,sale,Fund,,75\n" +
		"div,2026-04-14,Dividend,4,USD,dividend,Fund,,\n" +
		"inc,2026-04-13,Pay,1000,USD,income,Pay,,\n" +
		"ret,2026-04-20,Refund,3,USD,refund,Food,,\n" +
		"unknown,2026-04-25,Check,-4,USD,unclassified,,,\n" +
		"amb,2026-04-28,Unclear,-6,USD,transfer,,many,\n" +
		"move,2026-04-30,Move,-10,USD,transfer,,one,")
	f.importRows(bank, lines.String())
	f.importRows(other, "old,2026-04-01,Earlier side,10,USD,transfer,,one,\n"+
		"other,2026-04-02,Possible side,6,USD,transfer,,many,\n"+
		"third,2026-04-03,Also possible,6,USD,transfer,,many,")
	selected := f.with(april)
	full := selected.activity()
	summary := selected.overview()
	history := summary.CashFlowHistory
	if len(history) != 30 || history[6].Spending != "656.25" || history[12].Income != "1000.00" ||
		history[13].Income != "4.00" || history[19].Spending != "-3.00" ||
		history[14].Income != "0.00" || history[29].Spending != "0.00" {
		t.Fatalf("overview timeline lost older postings or included a sale or transfer: %+v", history)
	}
	if len(summary.Recent) != 5 || !reflect.DeepEqual(summary.Flow, full.Totals) ||
		!reflect.DeepEqual(summary.Categories, full.Categories) || !reflect.DeepEqual(summary.Recent, full.Records[:5]) {
		t.Fatal("summary and activity disagree")
	}
	if summary.Flow.Spending != "653.25" || summary.Flow.Income != "1004.00" || summary.Flow.Unmatched != 3 ||
		summary.Recent[0].Match != "matched" || summary.Recent[0].Counterpart != full.find(t, "old").ID ||
		summary.Recent[1].Match != "ambiguous" || summary.Flow.Uncertain != 1 {
		t.Fatalf("wrong summary: %+v", summary.Flow)
	}
	partial := f.with(april + "&accounts=" + bank.ID).overview()
	if partial.Recent[0].Match != "unmatched" || partial.Flow.Unmatched != 2 {
		t.Fatal("matched a payment outside the selection")
	}
}
