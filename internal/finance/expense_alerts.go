package finance

import (
	"net/http"
	"time"

	"github.com/shopspring/decimal"
)

type expenseAlert struct {
	ID           string `json:"id"`
	AccountID    string `json:"accountId"`
	Revision     int    `json:"revision"`
	Date         string `json:"date"`
	Description  string `json:"description"`
	Contribution string `json:"contribution"`
}

type expenseAlerts struct {
	ScheduleVersion int            `json:"scheduleVersion"`
	Expenses        []expenseAlert `json:"expenses"`
}

// The alert list needs a link and the part that counts as spending, never
// the whole ledger or the notes and tags of unrelated transactions.
func getExpenseAlerts(s *scope, _ *http.Request) (any, error) {
	plan, err := s.schedule()
	if err != nil {
		return nil, err
	}
	out := expenseAlerts{ScheduleVersion: plan.Version, Expenses: []expenseAlert{}}
	if plan.Thresholds.LargeExpense == nil {
		return out, nil
	}
	minimum := decimal.RequireFromString(*plan.Thresholds.LargeExpense)
	accounts, err := s.accounts("")
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, a := range accounts {
		if a.Included && a.Currency == "USD" && a.Capabilities.Activity {
			ids = append(ids, a.ID)
		}
	}
	if len(ids) == 0 {
		return out, nil
	}
	today, _ := time.Parse(time.DateOnly, s.today)
	from := today.AddDate(0, 0, -29).Format(time.DateOnly)
	rows, err := s.activityRows(ids, from, s.today, activityFilter{})
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		e, err := scanTransaction(rows)
		if err != nil {
			return nil, err
		}
		if e.Entry.Kind != "expense" {
			continue
		}
		line := e.flow("")
		if line.Treatment != "spending" || decimal.RequireFromString(*line.Contribution).LessThan(minimum) {
			continue
		}
		out.Expenses = append(out.Expenses, expenseAlert{
			ID: e.ID, AccountID: e.AccountID, Revision: e.Revision, Date: e.Entry.Date,
			Description: e.Entry.Description, Contribution: *line.Contribution,
		})
	}
	return out, rows.Err()
}
