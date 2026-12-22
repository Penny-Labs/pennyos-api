package finance

import (
	"net/http"
	"time"

	"github.com/shopspring/decimal"
)

type balanceCheck struct {
	Opening        string  `json:"opening"`
	From           string  `json:"from"`
	Through        string  `json:"through"`
	OpeningBalance string  `json:"openingBalance"`
	ClosingBalance *string `json:"closingBalance"`
	MoneyIn        string  `json:"moneyIn"`
	MoneyOut       string  `json:"moneyOut"`
	Expected       string  `json:"expected"`
	Difference     *string `json:"difference"`
	Posted         int     `json:"posted"`
	Pending        int     `json:"pending"`
	Ignored        int     `json:"ignored"`
	Edited         int     `json:"edited"`
	Unreviewed     int     `json:"unreviewed"`
}

// Require an observation on the requested date. Corrections are returned
// newest first, so a newer unknown value also supersedes an older amount.
func (a *account) closingBalance(date string) *string {
	source := a.authority("balance")
	for _, value := range a.values {
		if value.SourceID == source && value.Date == date {
			return value.Amount
		}
	}
	return nil
}

// Compare a bank balance or a card's amount owed without writing a valuation.
// Movements, unclassified entries and split purchases still post in full.
func getBalanceCheck(s *scope, r *http.Request) (any, error) {
	a, err := s.activityAccount(r)
	if err != nil {
		return nil, err
	}
	if a.Kind != "bank" && a.Kind != "card" {
		return nil, invalid("invalid_selection")
	}
	out := balanceCheck{Opening: s.query.Get("opening"), Through: s.query.Get("through")}
	date, err := time.Parse(time.DateOnly, out.Opening)
	if err != nil || !validDate(out.Through) || out.Through > s.today || out.Opening >= out.Through {
		return nil, invalid("invalid_period")
	}
	start := a.closingBalance(out.Opening)
	if start == nil {
		return nil, invalid("opening_balance_required")
	}
	out.OpeningBalance = *start
	out.From = date.AddDate(0, 0, 1).Format(time.DateOnly)
	out.ClosingBalance = a.closingBalance(out.Through)
	omit := s.query.Get("omitIgnored")
	if omit != "" && omit != "true" && omit != "false" {
		return nil, invalid("invalid_selection")
	}
	rows, err := s.activityRows([]string{a.ID}, out.From, out.Through, activityFilter{})
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	in, paid := decimal.Zero, decimal.Zero
	for rows.Next() {
		e, err := scanTransaction(rows)
		if err != nil {
			return nil, err
		}
		if e.Details.Pending {
			out.Pending++
			continue
		}
		if e.Details.Ignored || e.Split.allIgnored() {
			out.Ignored++
			if omit == "true" {
				continue
			}
		}
		out.Posted++
		if !e.Details.Reviewed {
			out.Unreviewed++
		}
		if e.Details.Amount != "" || e.Details.Date != "" {
			out.Edited++
		}
		n := decimal.RequireFromString(e.Entry.Amount)
		if n.IsNegative() {
			paid = paid.Sub(n)
		} else {
			in = in.Add(n)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out.MoneyIn = in.StringFixed(2)
	out.MoneyOut = paid.StringFixed(2)
	change := in.Sub(paid)
	if a.Kind == "card" {
		change = change.Neg()
	}
	expected := decimal.RequireFromString(*start).Add(change)
	out.Expected = expected.StringFixed(2)
	if out.ClosingBalance != nil {
		out.Difference = money(decimal.RequireFromString(*out.ClosingBalance).Sub(expected))
	}
	return out, nil
}
