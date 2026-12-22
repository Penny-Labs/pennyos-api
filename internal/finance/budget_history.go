package finance

import (
	"cmp"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/shopspring/decimal"
)

type budgetHistory struct {
	Period     period          `json:"period"`
	Months     []budgetMonth   `json:"months"`
	Categories []categoryTotal `json:"categories"`
	Income     string          `json:"income"`
	Spending   string          `json:"spending"`
	Bills      string          `json:"bills"`
	Uncertain  int             `json:"uncertain"`
	Pending    int             `json:"pending"`
	Ignored    int             `json:"ignored"`
}

type budgetMonth struct {
	Month    string `json:"month"`
	Income   string `json:"income"`
	Spending string `json:"spending"`
}

// Keep the subtotal consistent with the bill filter in Insights. A scheduled
// merchant covers every contributing part. Otherwise check each category.
var billCategory = regexp.MustCompile(`(?i)^(bills?( & utilities)?|subscriptions?|utilities)$`)

type billName struct {
	account, name string
}

type billIndex struct {
	names, matches map[billName]bool
}

func (plan schedule) billsIn(currency string) billIndex {
	bills := billIndex{names: map[billName]bool{}, matches: map[billName]bool{}}
	for _, item := range plan.Items {
		if item.Kind == "income" || item.Status == "dismissed" || item.Currency != currency {
			continue
		}
		name := strings.ToLower(item.Name)
		bills.names[billName{item.AccountID, name}] = true
		bills.matches[billName{item.AccountID, cmp.Or(item.Match, name)}] = true
	}
	return bills
}

func (b billIndex) scheduled(e transaction) bool {
	if len(b.names) == 0 {
		return false
	}
	name := strings.ToLower(strings.Join(strings.Fields(e.Entry.Description), " "))
	merchant := trailingReference.ReplaceAllString(name, "")
	return b.names[billName{e.AccountID, name}] || b.names[billName{"", name}] ||
		b.matches[billName{e.AccountID, merchant}] || b.matches[billName{"", merchant}]
}

// Budget setup, forecasts and target alerts only need subtotals. Read one
// entry at a time and keep one accumulator per month and spending category.
func getBudgetHistory(s *scope, _ *http.Request) (any, error) {
	p, err := s.cashPeriod()
	if err != nil {
		return nil, err
	}
	plan, err := s.schedule()
	if err != nil {
		return nil, err
	}
	bills := plan.billsIn(p.Currency)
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
	var billTotal decimal.Decimal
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
				scheduled := bills.scheduled(e)
				line.addCategories(n, func(name string, amount decimal.Decimal) {
					amounts[name] = amounts[name].Add(amount)
					counts[name]++
					if scheduled || billCategory.MatchString(name) {
						billTotal = billTotal.Add(amount)
					}
				})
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
	report.Bills = billTotal.StringFixed(2)
	report.Income, report.Spending = total.income.StringFixed(2), total.spending.StringFixed(2)
	for _, name := range slices.Sorted(maps.Keys(amounts)) {
		report.Categories = append(report.Categories, categoryTotal{"spending", name, amounts[name].StringFixed(2), counts[name]})
	}
	return report, nil
}
