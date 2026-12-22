package finance

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
)

const april = "from=2026-04-01&through=2026-04-30"

func TestActivityJSONMatchesReportAcrossWrites(t *testing.T) {
	r := activityReport{Records: []*flowRecord{}}
	r.Period.AccountIDs = []string{"example"}
	r.Totals.Spending = "123.45"
	r.Categories = []categoryTotal{{Category: "Café & shop"}}
	r.Debts = []debt{{Payments: []string{"payment"}}}
	for _, count := range []int{0, 1, 200} {
		for len(r.Records) < count {
			row := &flowRecord{Treatment: "movement", Match: "matched", Counterpart: "payment"}
			row.Entry.Description = "Café, \"North\"\n<market>"
			row.Details.Notes = strings.Repeat("a", len(r.Records))
			r.Records = append(r.Records, row)
		}
		want, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		var written, compact bytes.Buffer
		if err := r.writeJSON(&written); err != nil {
			t.Fatal(err)
		}
		if err := json.Compact(&compact, written.Bytes()); err != nil || !bytes.Equal(compact.Bytes(), want) {
			t.Fatalf("changed JSON for %d records: %v", count, err)
		}
		client, server := io.Pipe()
		_ = client.Close()
		if err := r.writeJSON(server); !errors.Is(err, io.ErrClosedPipe) {
			t.Fatalf("missing write error for %d records: %v", count, err)
		}
		_ = server.Close()
	}
}

func (f *fixture) activity() activityReport {
	f.t.Helper()
	return decode[activityReport](f.t, f.request("GET", "activity", nil, 200))
}

func (f *fixture) importRows(a accountDetail, body string) {
	f.t.Helper()
	preview := f.preview(a, body)
	if preview.Status != "preview" {
		f.t.Fatalf("invalid fixture: %+v", preview.Rows)
	}
	if f.apply(preview).Status != "applied" {
		f.t.Fatal("apply failed")
	}
}

func TestActivityByImport(t *testing.T) {
	f := newFixture(t)
	a, b := f.open("bank", "100"), f.open("bank", "42")
	const same = "coffee,2026-04-02,Coffee,-2,USD,expense,Food,,"
	old := f.apply(f.preview(a, same+"\nmeal,2026-04-02,Cafe,-10,USD,expense,Food,,"))
	next := f.preview(a, same+"\nmeal,2026-04-02,Cafe,-12,USD,expense,Food,,")
	filter := april + "&importId=" + next.ID
	f.with(filter).request("GET", "activity", nil, 400)
	f.apply(next)
	f.importRows(b, same)
	f.with(filter+"&accounts="+b.ID).request("GET", "activity", nil, 404)
	f.with(filter+"&mode=fixture").request("GET", "activity", nil, 404)
	f.anotherWorkspace().with(filter).request("GET", "activity", nil, 404)
	f.with(filter+"&importId="+old.ID).request("GET", "activity", nil, 400)
	before, after := f.with("importId="+old.ID).activity(), f.with(filter).activity()
	if len(before.Records) != 1 || before.Totals.Spending != "2.00" || len(after.Records) != 1 ||
		after.Totals.Spending != "12.00" || !slices.Equal(after.Period.AccountIDs, []string{a.ID}) ||
		after.Period.ImportID != next.ID || after.Records[0].Revision != 2 {
		t.Fatal("must show only current revisions written by the requested import")
	}
}

func (r activityReport) find(t *testing.T, external string) flowRecord {
	t.Helper()
	for _, e := range r.Records {
		if e.Entry.ExternalID == external {
			return *e
		}
	}
	t.Fatalf("missing %s", external)
	return flowRecord{}
}

func TestReconciledIncomeSpendingAndDebt(t *testing.T) {
	f := newFixture(t)
	bank, savings := f.open("bank", "1350"), f.open("bank", "500")
	card, loan := f.open("card", "0"), f.open("loan", "675.13")
	f.importRows(bank, `before,2026-03-31,Bill,-200,USD,expense,,,
salary,2026-04-01,Pay,1250.50,USD,income,Salary,,
send,2026-04-05,Save,-500,USD,transfer,,save,
paycard,2026-04-10,Pay card,-100,USD,card_payment,,bill,
payloan,2026-04-10,Principal,-25,USD,loan_payment,,loan,
after,2026-05-01,Bonus,200,USD,income,,,
`)
	f.importRows(savings, "receive,2026-04-06,Save,500,USD,transfer,,save,\n")
	f.importRows(card, `shop,2026-04-02,Shoes,-100,USD,expense,Clothing,,
credit,2026-04-11,Payment,100,USD,card_payment,,bill,
`)
	f.importRows(loan, "principal,2026-04-30,Payment,25,USD,loan_payment,,loan,\n")
	r := f.with(april).activity()
	if r.Totals.Income != "1250.50" || r.Totals.Spending != "100.00" || r.Totals.Net != "1150.50" || r.Totals.Records != 8 || r.Totals.Unmatched != 0 || r.Totals.Latest != "2026-04-30" {
		t.Fatalf("flow %+v", r.Totals)
	}
	if len(r.Categories) != 2 || r.Categories[1] != (categoryTotal{"spending", "Clothing", "100.00", 1}) {
		t.Fatal(r.Categories)
	}
	for _, pair := range [][2]string{{"send", "receive"}, {"paycard", "credit"}, {"payloan", "principal"}} {
		a, b := r.find(t, pair[0]), r.find(t, pair[1])
		if a.Match != "matched" || b.Match != "matched" || a.Counterpart != b.ID || b.Counterpart != a.ID || a.Contribution != nil || b.Contribution != nil {
			t.Fatal("incorrect match", pair)
		}
	}
	if len(r.Debts) != 2 || r.GrossDebt == nil || *r.GrossDebt != "675.13" || !slices.Equal(r.Debts[0].Payments, []string{r.find(t, "credit").ID}) {
		t.Fatalf("debts %+v", r.Debts)
	}
	only := f.with(april + "&accounts=" + bank.ID + "," + bank.ID).activity()
	if only.Totals.Unmatched != 3 || only.Totals.Spending != "0.00" || only.Totals.Records != 4 || len(only.Period.AccountIDs) != 1 || only.find(t, "send").Counterpart != "" {
		t.Fatal(only.Totals)
	}
	prior := f.with("through=2026-04-29").activity()
	if prior.Period.From != "2026-04-01" || prior.Totals.Unmatched != 1 || prior.GrossDebt != nil || prior.Debts[0].Omitted != "missing" {
		t.Fatal("period boundary")
	}
	shop := r.find(t, "shop")
	f.request("PUT", "transactions/"+shop.ID+"/classification", object{"correction": classification{Kind: "unclassified"}}, 200)
	r = f.with(april).activity()
	if r.Totals.Spending != "0.00" || r.Totals.SpendingCount != 0 || r.Totals.IncomeCount != 1 || r.Totals.Uncertain != 1 || !r.find(t, "shop").Corrected {
		t.Fatal("stale correction")
	}
}

func TestInvestmentReturnsAndUncertainCoverage(t *testing.T) {
	f := newFixture(t)
	investments := f.open("brokerage", "18400")
	f.importRows(investments, `profit,2026-04-05,Sale,1500,USD,sale,,,1000
loss,2026-04-05,Sale,50,USD,sale,,,150
unknown,2026-04-05,Sale,100,USD,sale,,,
div,2026-04-05,Dividend,25.35,USD,dividend,,,
reinvest,2026-04-05,Reinvest,-25.35,USD,reinvestment,,,
units,2026-04-05,Trade,-125,USD,buy,,,
distribution,2026-04-05,Distribution,500,USD,distribution,,,
bank,2026-04-05,Deposit,250,USD,deposit,,transfer,
missing,2026-04-05,Misc,-3.15,USD,unclassified,,,
wrong,2026-04-05,Bad sign,100,USD,expense,,,
fee,2026-04-05,Fee,-9,USD,expense,Fees,,
refund,2026-04-05,Refund,2,USD,refund,Fees,,
`)
	skip := newAccountInput("bank")
	skip["included"] = false
	f.importRows(f.create(skip), "ignored,2026-04-05,Excluded,600,USD,income,,,\n")
	cad := newAccountInput("card")
	cad["currency"] = "CAD"
	cad["opening"] = object{"date": "2026-04-01", "amount": "60"}
	f.importRows(f.create(cad), "foreign,2026-04-05,Excluded,-60,CAD,expense,,,\n")
	f.open("bank", "0")
	r := f.with("from=2026-04-01&through=2026-05-15").activity()
	g := r.Totals
	if g.Proceeds != "1650.00" || g.KnownGain == nil || *g.KnownGain != "400.00" || g.UnknownBasis != 1 || r.find(t, "unknown").Gain != nil || *r.find(t, "loss").Gain != "-100.00" || g.Distributions != "500.00" {
		t.Fatal(g)
	}
	if g.Income != "25.35" || g.Spending != "7.00" || g.Net != "18.35" || g.Uncertain != 2 || g.Unmatched != 1 || g.Stale != 1 || g.NoActivity != 1 || g.UnsupportedFX != 1 || g.Excluded != 1 {
		t.Fatal(g)
	}
	if r.find(t, "foreign").Treatment != "unsupported_fx" || r.find(t, "ignored").Treatment != "excluded" || r.GrossDebt != nil {
		t.Fatal("exclusion failed")
	}
}

func TestSaleBasisConflictingWithAnEarlierCorrection(t *testing.T) {
	f := newFixture(t)
	fund := f.open("brokerage", "1250")
	f.importRows(fund, "a,2026-04-01,Deposit,100,USD,unclassified,,,")
	path := "transactions/" + f.entries(fund)[0].ID + "/classification"
	f.request("PUT", path, object{"correction": classification{Kind: "income", Category: "Returns"}}, 200)
	f.importRows(fund, "a,2026-04-01,Completed sale,100,USD,sale,,,85")
	report := f.with(april).activity()
	line := report.find(t, "a")
	if !line.Corrected || line.Entry.Category != "Returns" || line.Treatment != "uncertain" || report.Totals.Income != "0.00" || report.Totals.Uncertain != 1 {
		t.Fatal("the updated sale must retain the correction without counting proceeds as income")
	}
	f.request("PUT", path, object{"reset": true}, 200)
	sale := f.with(april).activity()
	if sale.Totals.Proceeds != "100.00" || sale.Totals.Income != "0.00" || sale.Totals.Uncertain != 0 {
		t.Fatal("restoring the source did not recover sale proceeds")
	}
	assertAmount(t, sale.Totals.KnownGain, "15.00")
}

func TestActivitySelectionAndMovements(t *testing.T) {
	f := newFixture(t)
	f.feature("household", true)
	f.feature("business", true)
	entity := f.business("Sole manager", nil)
	input := newAccountInput("bank")
	input["owner"] = "joint"
	joint := f.create(input)
	input["owner"], input["businessId"] = "business", entity.ID
	business := f.with("views=" + entity.ID)
	company := business.create(input)
	f.importRows(joint, `fund,2026-04-01,Contribution,-125,USD,owner_contribution,,funds,
draw,2026-04-05,Draw,65,USD,owner_withdrawal,,draw,
food,2026-04-09,Market,-42,USD,expense,,,
`)
	business.importRows(company, `cash,2026-04-01,Contribution,125,USD,owner_contribution,,funds,
paid,2026-04-05,Draw,-65,USD,owner_withdrawal,,draw,
client,2026-04-18,Work,300,USD,income,,,
`)
	combined := f.with(april + "&views=personal,household," + entity.ID)
	r := combined.activity()
	if r.Totals.Net != "258.00" || r.Totals.Unmatched != 0 || r.Totals.Records != 6 || r.find(t, "cash").Counterpart != r.find(t, "fund").ID {
		t.Fatal(r.Totals)
	}
	personal := f.with(april).activity()
	if personal.Totals.Unmatched != 2 || personal.Totals.Net != "-42.00" || personal.find(t, "fund").Counterpart != "" {
		t.Fatal(personal.Totals)
	}
	f.with("accounts="+company.ID).request("GET", "activity", nil, 404)
	f.anotherWorkspace().with("accounts="+joint.ID).request("GET", "activity", nil, 404)
	stranger := newFixture(t)
	stranger.workspace = f.workspace
	stranger.request("GET", "activity", nil, 403)
	f.with("mode=fixture&"+april).request("GET", "transactions/"+r.find(t, "fund").ID, nil, 404)
	if f.with("mode=fixture&"+april).activity().Totals.Records != 0 {
		t.Fatal("actual data in fixture")
	}
	f.feature("business", false)
	combined.request("GET", "activity", nil, 403)
	f.feature("household", false)
	if len(f.with(april).activity().Records) != 0 {
		t.Fatal("disabled views leaked")
	}
	for _, bad := range []string{"through=0000-01-01", "from=2026-04-31", "through=3000-01-01", "from=2026-04-15&through=2026-04-14"} {
		f.with(bad).request("GET", "activity", nil, 400)
	}
}

func TestDoNotGuessMovementMatches(t *testing.T) {
	record := func(id, account, amount string) transaction {
		return transaction{ID: id, AccountID: account, Entry: entryData{Currency: "USD", Amount: amount, classification: classification{Kind: "transfer", Reference: "check"}}}
	}
	one, two := record("1", "a", "500"), record("2", "b", "-500")
	for _, items := range [][]transaction{
		{one, two, record("3", "c", "-500")},
		{one, record("2", "b", "-400")},
		{one, record("2", "a", "-500")},
		{record("1", "a", "0"), record("2", "b", "0")},
	} {
		groups := movementGroups{}
		var report activityReport
		for _, e := range items {
			groups.add(e)
			report.Totals.Unmatched++
			line := e.flow("")
			report.Records = append(report.Records, &line)
		}
		groups.finish(&report)
		if report.Totals.Unmatched != len(items) {
			t.Fatal(report.Totals)
		}
		for _, line := range report.Records {
			if line.Match != "ambiguous" || line.Counterpart != "" {
				t.Fatal(line)
			}
		}
	}
}
