package finance

import (
	"net/http"
	"slices"
	"strings"

	"github.com/shopspring/decimal"
)

type recurringItem struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	AccountID   string `json:"accountId"`
	Kind        string `json:"kind"`
	Amount      string `json:"amount"`
	Currency    string `json:"currency"`
	Start       string `json:"start"`
	Frequency   string `json:"frequency"`
	Status      string `json:"status"`
	Match       string `json:"match"`
	Review      string `json:"review"`
	Notes       string `json:"notes"`
	Reminder    int    `json:"reminder"`
	PaidThrough string `json:"paidThrough"`
}

type savingsGoal struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Target    string `json:"target"`
	By        string `json:"by"`
	AccountID string `json:"accountId"`
	Saved     string `json:"saved"`
	Monthly   string `json:"monthly"`
	Currency  string `json:"currency"`
}

type thresholds struct {
	MinimumCash  *string `json:"minimumCash"`
	MaximumCard  *string `json:"maximumCard"`
	LargeExpense *string `json:"largeExpense"`
}

type scheduleData struct {
	Items      []recurringItem `json:"items"`
	Goals      []savingsGoal   `json:"goals"`
	Thresholds thresholds      `json:"thresholds"`
}

type schedule struct {
	Version int `json:"version"`
	scheduleData
}

func (s *scope) schedule() (schedule, error) {
	data := schedule{scheduleData: scheduleData{Items: []recurringItem{}, Goals: []savingsGoal{}}}
	var err error
	data.Version, err = s.planSection("schedule", &data.scheduleData)
	return data, err
}

func getSchedule(s *scope, _ *http.Request) (any, error) { return s.schedule() }

func saveSchedule(s *scope, r *http.Request) (any, error) {
	next, err := read[schedule](r)
	if err != nil {
		return nil, err
	}
	current, err := s.schedule()
	if err != nil {
		return nil, err
	}
	if current.Version != next.Version {
		return nil, conflict
	}
	accounts, err := s.accounts("")
	if err != nil {
		return nil, err
	}
	if err = next.normalize(accounts, s.today); err != nil {
		return nil, err
	}
	if err = s.storeSection("schedule", next.scheduleData); err != nil {
		return nil, err
	}
	next.Version++
	return next, nil
}

func (p *scheduleData) normalize(accounts []*account, today string) error {
	if p.Items == nil || p.Goals == nil {
		return invalid("invalid_request")
	}
	byID := map[string]*account{}
	for _, a := range accounts {
		byID[a.ID] = a
	}
	ids := map[string]bool{}
	for i := range p.Items {
		item := &p.Items[i]
		item.Name = strings.TrimSpace(item.Name)
		if ids[item.ID] || !validText(item.ID, 80) || !validText(item.Name, 240) || !validDate(item.Start) || !supportedCurrency(item.Currency) {
			return invalid("invalid_recurring")
		}
		ids[item.ID] = true
		if item.AccountID != "" {
			a := byID[item.AccountID]
			if a == nil || a.Currency != item.Currency || !a.Capabilities.Activity {
				return invalid("invalid_linked_account")
			}
		}
		if err := normalizeCash(&item.Amount, false); err != nil {
			return err
		}
		if !slices.Contains([]string{"bill", "subscription", "income"}, item.Kind) ||
			!slices.Contains([]string{"weekly", "biweekly", "monthly", "quarterly", "semiannual", "annual", "once"}, item.Frequency) ||
			!slices.Contains([]string{"active", "paused", "cancelled", "dismissed"}, item.Status) ||
			!slices.Contains([]string{"", "cancel", "negotiate", "trial"}, item.Review) ||
			item.Reminder < 0 || item.Reminder > 60 ||
			(item.Match != "" && !validText(item.Match, 240)) ||
			(item.Notes != "" && !validText(strings.ReplaceAll(item.Notes, "\n", " "), 1000)) ||
			(item.PaidThrough != "" && (!validDate(item.PaidThrough) || item.PaidThrough > today)) {
			return invalid("invalid_recurring")
		}
	}
	for i := range p.Goals {
		g := &p.Goals[i]
		g.Name = strings.TrimSpace(g.Name)
		if ids[g.ID] || !validText(g.ID, 80) || !validText(g.Name, 100) || !validDate(g.By) || !supportedCurrency(g.Currency) {
			return invalid("invalid_goal")
		}
		ids[g.ID] = true
		for _, n := range []*string{&g.Target, &g.Saved, &g.Monthly} {
			if err := normalizeCash(n, false); err != nil {
				return err
			}
		}
		if decimal.RequireFromString(g.Target).IsZero() {
			return invalid("invalid_goal")
		}
		if g.AccountID != "" {
			a := byID[g.AccountID]
			if a == nil || a.Kind != "bank" || a.Currency != g.Currency {
				return invalid("invalid_linked_account")
			}
		}
	}
	for _, n := range []*string{p.Thresholds.MinimumCash, p.Thresholds.MaximumCard, p.Thresholds.LargeExpense} {
		if err := normalizeCash(n, false); err != nil {
			return err
		}
	}
	return nil
}
