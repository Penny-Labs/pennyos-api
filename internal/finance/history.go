package finance

import (
	"maps"
	"slices"

	"github.com/shopspring/decimal"
)

type datedAmount struct {
	AccountID string  `json:"accountId"`
	Amount    *string `json:"amount"`
}

type snapshot struct {
	Date            string        `json:"date"`
	NetWorth        *string       `json:"netWorth"`
	Portfolio       *string       `json:"portfolio"`
	Known           int           `json:"known"`
	PortfolioKnown  int           `json:"portfolioKnown"`
	Observations    []datedAmount `json:"observations"`
	total, invested decimal.Decimal
}

type change struct {
	From       string        `json:"from"`
	Through    string        `json:"through"`
	Amount     string        `json:"amount"`
	Components []datedAmount `json:"components"`
}

// Current balances may have different effective dates. History, in contrast,
// uses only observations on each exact date. No carry, interpolation or
// extrapolation. A second entry for a date corrects the first one.
func (r *balanceSheet) history() {
	dates := map[string]*snapshot{}
	investments := map[string]bool{}
	for _, item := range r.Composition {
		if item.Treatment != "asset" && item.Treatment != "debt" {
			continue
		}
		a := item.Account
		investments[a.ID] = a.Capabilities.Holdings
		a.eachValuation(r.Period, func(date string, amount *string) {
			point := dates[date]
			if point == nil {
				point = &snapshot{Date: date}
				dates[date] = point
			}
			signed := signedBalance(amount, a.Capabilities.Debt)
			point.Observations = append(point.Observations, datedAmount{a.ID, signed})
			if signed == nil {
				return
			}
			point.Known++
			value := decimal.RequireFromString(*signed)
			point.total = point.total.Add(value)
			if investments[a.ID] {
				point.PortfolioKnown++
				point.invested = point.invested.Add(value)
			}
		})
	}
	var firstNet, lastNet, firstPortfolio, lastPortfolio *snapshot
	r.History = []snapshot{}
	for _, date := range slices.Sorted(maps.Keys(dates)) {
		point := dates[date]
		if point.Known == r.NetWorth.Expected && point.Known > 0 {
			point.NetWorth = money(point.total)
			if firstNet == nil {
				firstNet = point
			}
			lastNet = point
		}
		if point.PortfolioKnown == r.Portfolio.Expected && point.PortfolioKnown > 0 {
			point.Portfolio = money(point.invested)
			if firstPortfolio == nil {
				firstPortfolio = point
			}
			lastPortfolio = point
		}
		r.History = append(r.History, *point)
	}
	r.NetChange = compareSnapshots(firstNet, lastNet, nil)
	r.PortfolioChange = compareSnapshots(firstPortfolio, lastPortfolio, investments)
}

// Statements and valuations arrive newest first, with the latest correction
// first on a given date. Only the chosen method and source supply history.
func (a *account) eachValuation(p period, add func(string, *string)) {
	previous := ""
	use := func(obs observation) bool {
		if obs.SourceID != a.ValueSource || obs.Date < p.From || obs.Date > p.Through || previous == obs.Date {
			return false
		}
		previous = obs.Date
		return true
	}
	if a.Method == "components" {
		for _, st := range a.statements {
			if use(st.observation) {
				add(st.Date, components(st.Positions))
			}
		}
		return
	}
	for _, v := range a.values {
		if use(v.observation) {
			add(v.Date, v.Amount)
		}
	}
}

func compareSnapshots(first, last *snapshot, subset map[string]bool) *change {
	if first == last {
		return nil
	}
	result := &change{From: first.Date, Through: last.Date}
	start := map[string]decimal.Decimal{}
	for _, obs := range first.Observations {
		if subset == nil || subset[obs.AccountID] {
			start[obs.AccountID] = decimal.RequireFromString(*obs.Amount)
		}
	}
	total := decimal.Zero
	for _, obs := range last.Observations {
		if before, ok := start[obs.AccountID]; ok {
			delta := decimal.RequireFromString(*obs.Amount).Sub(before)
			result.Components = append(result.Components, datedAmount{obs.AccountID, money(delta)})
			total = total.Add(delta)
		}
	}
	result.Amount = total.StringFixed(2)
	return result
}
