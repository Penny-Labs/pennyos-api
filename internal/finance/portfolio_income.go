package finance

import (
	"cmp"
	"net/http"
	"slices"

	"github.com/shopspring/decimal"
)

type payoutKey struct {
	Month     string `json:"month"`
	AccountID string `json:"accountId"`
	Kind      string `json:"kind"`
}

type payout struct {
	payoutKey
	Amount string `json:"amount"`
	Count  int    `json:"count"`
}

type portfolioIncome struct {
	Period  period   `json:"period"`
	Payouts []payout `json:"payouts"`
}

// Keep one accumulator per account, month and payout type. Reuse cash-flow
// classification so edits, ignored parts and contradictory signs agree
// with the records that open from each amount.
func getPortfolioIncome(s *scope, _ *http.Request) (any, error) {
	p, err := s.cashPeriod()
	if err != nil {
		return nil, err
	}
	ids := []string{}
	for _, a := range p.accounts {
		if a.Capabilities.Holdings && p.exclusion(a) == "" {
			ids = append(ids, a.ID)
		}
	}
	p.AccountIDs = ids
	rows, err := s.activityRows(ids, p.From, p.Through, activityFilter{})
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type totals struct {
		amount decimal.Decimal
		count  int
	}
	byKey := map[payoutKey]totals{}
	for rows.Next() {
		e, err := scanTransaction(rows)
		if err != nil {
			return nil, err
		}
		switch e.Entry.Kind {
		case "dividend", "interest", "distribution":
		default:
			continue
		}
		line := e.flow("")
		if line.Treatment != "income" && line.Treatment != "distribution" {
			continue
		}
		key := payoutKey{Month: e.Entry.Date[:7], AccountID: e.AccountID, Kind: e.Entry.Kind}
		t := byKey[key]
		t.amount = t.amount.Add(decimal.RequireFromString(*line.Contribution))
		t.count++
		byKey[key] = t
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := portfolioIncome{Period: p.period, Payouts: make([]payout, 0, len(byKey))}
	for key, t := range byKey {
		out.Payouts = append(out.Payouts, payout{key, t.amount.StringFixed(2), t.count})
	}
	slices.SortFunc(out.Payouts, func(a, b payout) int {
		return cmp.Or(cmp.Compare(b.Month, a.Month), cmp.Compare(a.AccountID, b.AccountID), cmp.Compare(a.Kind, b.Kind))
	})
	return out, nil
}
