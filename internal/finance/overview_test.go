package finance

import (
	"reflect"
	"testing"
)

func (f *fixture) overview() overview {
	f.t.Helper()
	return decode[overview](f.t, f.request("GET", "overview", nil, 200))
}

func (f *fixture) value(a accountDetail, date string, amount any) {
	f.t.Helper()
	f.request("POST", "accounts/"+a.ID+"/valuations", object{"sourceId": a.authority("balance"), "date": date, "amount": amount}, 201)
}

func (f *fixture) positions(a accountDetail, date string, rows ...object) {
	f.t.Helper()
	f.request("POST", "accounts/"+a.ID+"/positions", object{"sourceId": a.authority("holdings"), "date": date, "positions": rows}, 201)
}

func (r overview) line(t *testing.T, id string) component {
	t.Helper()
	for _, item := range r.Composition {
		if item.Account.ID == id {
			return item
		}
	}
	t.Fatalf("missing component %s", id)
	return component{}
}

func assertAmount(t *testing.T, got *string, want string) {
	t.Helper()
	if got == nil {
		t.Fatalf("unknown, want %s", want)
	}
	if *got != want {
		t.Fatalf("got %s, want %s", *got, want)
	}
}

func TestBalanceSheetOmitsActivityAndMatchesOverview(t *testing.T) {
	f := newFixture(t)
	bank := f.open("bank", "500")
	f.value(bank, "2026-04-01", "425")
	f.importRows(bank, "rent,2026-04-06,Rent,-75,USD,expense,Housing,,")
	fund := f.open("brokerage", "230")
	f.positions(fund, "2026-04-30", object{"symbol": "FUND", "quantity": "5", "value": "225"})
	f.open("loan", "80")
	for _, filter := range []string{april, april + "&accounts=" + bank.ID, "through=2026-04-15", "mode=fixture"} {
		selected := f.with(filter)
		body := selected.request("GET", "balance-sheet", nil, 200)
		fields := decode[object](t, body)
		for _, key := range []string{"flow", "categories", "recent", "records"} {
			if _, ok := fields[key]; ok {
				t.Fatalf("unexpected activity field %q", key)
			}
		}
		sheet := decode[balanceSheet](t, body)
		if !reflect.DeepEqual(sheet, selected.overview().balanceSheet) {
			t.Fatalf("balance sheet and overview differ for %q", filter)
		}
		if filter == april {
			assertAmount(t, sheet.NetWorth.Value, "650.00")
			assertAmount(t, sheet.Portfolio.Value, "230.00")
		}
	}
	f.with("from=2026-04-30&through=2026-04-01").request("GET", "balance-sheet", nil, 400)
	f.with("mode=fixture&accounts="+bank.ID).request("GET", "balance-sheet", nil, 404)
	f.anotherWorkspace().with("accounts="+bank.ID).request("GET", "balance-sheet", nil, 404)
}

func TestOverviewEquityOrComponentsAndDebt(t *testing.T) {
	f := newFixture(t)
	r := f.with(april).overview()
	if r.NetWorth.Value != nil || r.NetWorth.KnownValue != nil || r.NetChange != nil || len(r.History) != 0 {
		t.Fatal("invented empty valuation")
	}
	bank := f.open("bank", "5200")
	f.importRows(bank, "rent,2026-04-01,Rent,-1300,USD,expense,Housing,,\n")
	fund := f.open("brokerage", "10000")
	f.positions(fund, "2026-04-30", object{"symbol": "ETF", "quantity": "20", "value": "9650"})
	retirement := newAccountInput("retirement")
	retirement["method"] = "components"
	ira := f.create(retirement)
	f.positions(ira, "2026-04-30", object{"symbol": "ETF", "quantity": "20", "value": "17500", "basis": "8500"}, object{"symbol": "CASH", "quantity": "1", "value": "500"})
	// A separate reported figure is retained for inspection but not counted.
	f.value(ira, "2026-04-30", "123456")
	hsa := f.open("hsa", "1350.50")
	home := f.open("property", "200000")
	f.open("asset", "975")
	f.open("card", "125")
	f.open("liability", "2500")
	mortgage := newAccountInput("loan")
	mortgage["embeddedIn"] = home.ID
	mortgage["opening"] = object{"amount": "60000", "date": "2026-04-30"}
	loan := f.create(mortgage)
	ignored := newAccountInput("bank")
	ignored["included"] = false
	ignored["opening"] = object{"amount": "1000000", "date": "2026-04-12"}
	skip := f.create(ignored)
	r = f.with(april).overview()
	assertAmount(t, r.NetWorth.Value, "232900.50")
	assertAmount(t, r.Assets.Value, "235525.50")
	assertAmount(t, r.Portfolio.Value, "29350.50")
	assertAmount(t, r.Deductions.Value, "2625.00")
	if r.NetWorth.Known != 8 || r.Portfolio.Known != 3 || r.Flow.Spending != "1300.00" || len(r.History) != 1 || r.NetChange != nil {
		t.Fatal("scope", r.NetWorth, r.Portfolio, r.Flow, r.History)
	}
	assertAmount(t, r.History[0].NetWorth, "232900.50")
	assertAmount(t, r.History[0].Portfolio, "29350.50")
	if r.line(t, loan.ID).Treatment != "embedded" || r.line(t, skip.ID).Treatment != "excluded" {
		t.Fatal("deducted twice")
	}
	if r.line(t, fund.ID).UnknownBasis != 1 || r.line(t, ira.ID).UnknownBasis != 0 || r.line(t, hsa.ID).Account.Positions != nil {
		t.Fatal("missing position coverage")
	}
	assertAmount(t, f.with(april+"&accounts="+loan.ID).overview().NetWorth.Value, "-60000.00")
	assertAmount(t, f.with(april).activity().GrossDebt, "62625.00")
	newInput := home.accountInput
	newInput.Included = false
	f.request("PUT", "accounts/"+home.ID, newInput, 200)
	assertAmount(t, f.with(april).overview().NetWorth.Value, "-27099.50")
	f.positions(ira, "2026-04-30", object{"symbol": "ETF", "quantity": "20"})
	r = f.with(april).overview()
	if r.Portfolio.Value != nil || r.NetWorth.Value != nil || r.History[0].NetWorth != nil || r.History[0].Portfolio != nil {
		t.Fatal("missing component treated as zero or replaced by reported figure")
	}
	assertAmount(t, r.Portfolio.KnownValue, "11350.50")
}

func TestActualSnapshotDatesAndChange(t *testing.T) {
	f := newFixture(t)
	bank := f.open("bank", "250")
	fund := f.open("brokerage", "700")
	debt := f.open("loan", "50")
	f.value(bank, "2026-04-01", "100")
	f.value(debt, "2026-04-01", "100")
	f.value(fund, "2026-04-01", "500")
	f.value(bank, "2026-04-15", "110")
	f.value(bank, "2026-04-15", nil)
	f.value(fund, "2026-04-15", "510")
	f.value(fund, "2026-04-30", "675")
	f.value(fund, "2026-05-01", "1000")
	r := f.with(april).overview()
	if len(r.History) != 3 || r.History[1].NetWorth != nil || r.History[1].Known != 1 || r.History[1].Date != "2026-04-15" || len(r.History[1].Observations) != 2 {
		t.Fatal("missing-date carry", r.History)
	}
	assertAmount(t, r.NetWorth.Value, "875.00")
	assertAmount(t, r.History[1].Portfolio, "510.00")
	assertAmount(t, r.History[2].NetWorth, "875.00")
	if r.NetChange == nil || r.NetChange.Amount != "375.00" || r.NetChange.From != "2026-04-01" || r.NetChange.Through != "2026-04-30" || len(r.NetChange.Components) != 3 {
		t.Fatal("incorrect comparison", r.NetChange)
	}
	if r.PortfolioChange == nil || r.PortfolioChange.Amount != "175.00" || len(r.PortfolioChange.Components) != 1 {
		t.Fatal("portfolio change", r.PortfolioChange)
	}
	for _, line := range r.NetChange.Components {
		if line.AccountID == debt.ID {
			assertAmount(t, line.Amount, "50.00")
		}
	}
	part := f.with("through=2026-04-16").overview()
	if part.NetWorth.Value != nil || part.NetChange != nil || part.NetWorth.Earliest != "2026-04-01" || part.NetWorth.Latest != "2026-04-15" {
		t.Fatal(part.NetWorth)
	}
	assertAmount(t, part.NetWorth.KnownValue, "410.00")
	stale := f.with("through=2026-06-01").overview()
	if stale.NetWorth.Stale != 3 || len(stale.History) != 0 || stale.NetChange != nil {
		t.Fatal(stale)
	}
	assertAmount(t, stale.NetWorth.Value, "1200.00")
}

func TestOverviewCoverageAndCurrentAuthorities(t *testing.T) {
	f := newFixture(t)
	a := f.open("bank", "450")
	src := decode[accountDetail](t, f.request("POST", "accounts/"+a.ID+"/sources", object{"label": "Statement", "reference": "month-01"}, 201))
	var extra string
	for _, source := range src.Sources {
		if !source.Verified {
			extra = source.ID
		}
	}
	f.request("PUT", "accounts/"+a.ID+"/sources/"+extra, object{"verified": true, "fields": []string{"balance"}}, 200)
	f.request("POST", "accounts/"+a.ID+"/valuations", object{"sourceId": extra, "date": "2026-04-01", "amount": "250"}, 201)
	r := f.with(april).overview()
	assertAmount(t, r.NetWorth.Value, "250.00")
	if len(r.History) != 1 || r.History[0].Date != "2026-04-01" || r.Composition[0].Account.ValueSource != extra {
		t.Fatal("competing sources")
	}
	fx := newAccountInput("bank")
	fx["currency"] = "EUR"
	fx["opening"] = object{"amount": "200", "date": "2026-04-01"}
	foreign := f.create(fx)
	r = f.with(april).overview()
	if r.NetWorth.UnsupportedFX != 1 || r.NetWorth.Value != nil || r.History[0].NetWorth != nil || r.line(t, foreign.ID).Treatment != "unsupported_fx" {
		t.Fatal("unsupported FX", r.NetWorth)
	}
	assertAmount(t, r.NetWorth.KnownValue, "250.00")
	assertAmount(t, r.line(t, foreign.ID).Account.Balance, "200.00")
	sample := f.with(april + "&mode=fixture")
	sampleAccount := sample.open("bank", "999999")
	sample.importRows(sampleAccount, "windfall,2026-04-01,Sample,4500,USD,income,,,\n")
	assertAmount(t, sample.overview().NetWorth.Value, "999999.00")
	if f.with(april).overview().Flow.Income != "0.00" {
		t.Fatal("sample leaked")
	}
	f.with("accounts="+sampleAccount.ID).request("GET", "overview", nil, 404)
	f.with("mode=simulated").request("GET", "overview", nil, 400)
	outsider := newFixture(t)
	outsider.with("accounts="+a.ID).request("GET", "overview", nil, 404)
	outsider.workspace = f.workspace
	outsider.request("GET", "overview", nil, 403)
}

func TestPersonalStakeVersusBusinessAndJointOverlap(t *testing.T) {
	f := newFixture(t)
	f.feature("business", true)
	f.feature("household", true)
	b := f.business("One", nil)
	other := f.business("Two", "50")
	input := newAccountInput("bank")
	input["owner"] = "joint"
	joint := f.create(input)
	f.value(joint, "2026-04-30", "200")
	company := f.with("views=" + b.ID)
	input["owner"], input["businessId"] = "business", b.ID
	bank := company.create(input)
	company.value(bank, "2026-04-30", "500")
	stake := newAccountInput("ownership")
	stake["businessId"] = b.ID
	personal := f.create(stake)
	if f.with(april).overview().NetWorth.Value != nil {
		t.Fatal("invented unknown ownership value")
	}
	f.value(personal, "2026-04-30", "150")
	stake["businessId"] = other.ID
	second := f.create(stake)
	f.value(second, "2026-04-30", "90")
	assertAmount(t, f.with(april).overview().NetWorth.Value, "440.00")
	combined := f.with(april + "&views=personal,household," + b.ID).overview()
	assertAmount(t, combined.NetWorth.Value, "790.00")
	assertAmount(t, combined.History[0].NetWorth, "790.00")
	excluded := combined.line(t, personal.ID)
	if excluded.Treatment != "underlying_business" || excluded.Contribution != nil || excluded.Business.OwnershipPercent != nil || combined.NetWorth.Expected != 3 {
		t.Fatal("included both sides", excluded)
	}
	assertAmount(t, f.with(april+"&views=household").overview().NetWorth.Value, "200.00")
	assertAmount(t, f.with(april+"&views="+b.ID).overview().NetWorth.Value, "500.00")
	f.feature("business", false)
	assertAmount(t, f.with(april).overview().NetWorth.Value, "200.00")
	f.with(april+"&views="+b.ID).request("GET", "overview", nil, 403)
}
