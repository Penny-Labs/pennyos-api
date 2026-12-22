package finance

import (
	"maps"
	"net/http"
	"slices"

	"github.com/shopspring/decimal"
)

type budgetHistory struct {
	Period     period          `json:"period"`
	Months     []budgetMonth   `json:"months"`
	Categories []categoryTotal `json:"categories"`
	Income     string          `json:"income"`
	Spending   string          `json:"spending"`
	Uncertain  int             `json:"uncertain"`
	Pending    int             `json:"pending"`
	Ignored    int             `json:"ignored"`
}

type budgetMonth struct {
	Month    string `json:"month"`
	Income   string `json:"income"`
	Spending string `json:"spending"`
}

// Budget setup and target alerts only need subtotals. Read one entry at a
// time and keep one accumulator per month and spending category.
func getBudgetHistory(s *scope, _ *http.Request) (any, error) {
	p, err := s.cashPeriod()
	if err != nil {
		return nil, err
	}
	ids := []string{}
	for _, a := range p.accounts {
		if a.Capabilities.Activity && p.exclusion(a) == "" {
			ids = append(ids, a.ID)
		}
	}
	p.AccountIDs = ids
	report := budgetHistory{Period: p.period, Months: []budgetMonth{}, Categories: []categoryTotal{}}
	rows, err := s.activityRows(ids, p.From, p.Through, activityFilter{})
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type bucket struct{ income, spending decimal.Decimal }
	months := map[string]bucket{}
	amounts := map[string]decimal.Decimal{}
	counts := map[string]int{}
	add := func(name string, n decimal.Decimal) {
		amounts[name] = amounts[name].Add(n)
		counts[name]++
	}
	for rows.Next() {
		e, err := scanTransaction(rows)
		if err != nil {
			return nil, err
		}
		line := e.flow("")
		switch line.Treatment {
		case "uncertain":
			report.Uncertain++
		case "pending":
			report.Pending++
		case "ignored":
			report.Ignored++
		case "income", "spending":
			key := line.Entry.Date[:7]
			m := months[key]
			n := decimal.RequireFromString(*line.Contribution)
			if line.Treatment == "income" {
				m.income = m.income.Add(n)
			} else {
				m.spending = m.spending.Add(n)
				line.addCategories(n, add)
			}
			months[key] = m
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var total bucket
	for _, key := range slices.Sorted(maps.Keys(months)) {
		m := months[key]
		total.income = total.income.Add(m.income)
		total.spending = total.spending.Add(m.spending)
		report.Months = append(report.Months, budgetMonth{key, m.income.StringFixed(2), m.spending.StringFixed(2)})
	}
	report.Income, report.Spending = total.income.StringFixed(2), total.spending.StringFixed(2)
	for _, name := range slices.Sorted(maps.Keys(amounts)) {
		report.Categories = append(report.Categories, categoryTotal{"spending", name, amounts[name].StringFixed(2), counts[name]})
	}
	return report, nil
}
