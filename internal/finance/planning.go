package finance

import (
	"errors"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
)

// A section is edited as one versioned document so a category and its budget
// allocations change atomically. All writes already hold the workspace lock.
func (s *scope) planSection(section string, data any) (int, error) {
	var version int
	err := s.tx.QueryRow(s.ctx, `SELECT version,data FROM pennyos.workspace_plans
		WHERE workspace_id=$1 AND mode=$2 AND views=$3 AND section=$4`,
		s.workspace, s.mode, slices.Sorted(maps.Keys(s.views)), section).Scan(&version, data)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	return version, err
}

func (s *scope) storeSection(section string, data any) error {
	_, err := s.tx.Exec(s.ctx, `INSERT INTO pennyos.workspace_plans (workspace_id,mode,views,section,data)
		VALUES ($1,$2,$3,$4,$5) ON CONFLICT (workspace_id,mode,views,section)
		DO UPDATE SET data=EXCLUDED.data, version=workspace_plans.version+1`,
		s.workspace, s.mode, slices.Sorted(maps.Keys(s.views)), section, data)
	return err
}

type category struct {
	Name   string `json:"name"`
	Parent string `json:"parent"`
}

type allocation struct {
	Category string `json:"category"`
	Amount   string `json:"amount"`
}

type budgetPeriod struct {
	From        string       `json:"from"`
	Through     string       `json:"through"`
	Target      string       `json:"target"`
	Earnings    string       `json:"earnings"`
	Closed      bool         `json:"closed"`
	Allocations []allocation `json:"allocations"`
}

type budget struct {
	ID       string         `json:"id"`
	Name     string         `json:"name"`
	Currency string         `json:"currency"`
	Periods  []budgetPeriod `json:"periods"`
}

type planData struct {
	Categories []category `json:"categories"`
	Tags       []string   `json:"tags"`
	Budgets    []budget   `json:"budgets"`
}

type financialPlan struct {
	Version int `json:"version"`
	planData
}

func (s *scope) planning() (financialPlan, error) {
	plan := financialPlan{planData: planData{Categories: []category{}, Tags: []string{}, Budgets: []budget{}}}
	var err error
	plan.Version, err = s.planSection("planning", &plan.planData)
	return plan, err
}

func getPlanning(s *scope, _ *http.Request) (any, error) { return s.planning() }

func savePlanning(s *scope, r *http.Request) (any, error) {
	next, err := read[financialPlan](r)
	if err != nil {
		return nil, err
	}
	current, err := s.planning()
	if err != nil {
		return nil, err
	}
	if next.Version != current.Version {
		return nil, conflict
	}
	if err = next.normalize(); err != nil {
		return nil, err
	}
	if err = current.checkChanges(s, next); err != nil {
		return nil, err
	}
	if err = s.storeSection("planning", next.planData); err != nil {
		return nil, err
	}
	next.Version++
	return next, nil
}

func (p *planData) normalize() error {
	if p.Categories == nil || p.Tags == nil || p.Budgets == nil {
		return invalid("invalid_request")
	}
	if err := normalizeTags(p.Tags); err != nil {
		return err
	}
	parents := map[string]string{}
	seen := map[string]bool{}
	for _, c := range p.Categories {
		key := strings.ToLower(c.Name)
		if c.Name != strings.TrimSpace(c.Name) || !validText(c.Name, 80) || seen[key] {
			return invalid("invalid_category")
		}
		seen[key] = true
		parents[c.Name] = c.Parent
	}
	for _, parent := range parents {
		if parent != "" {
			if ancestor, ok := parents[parent]; !ok || ancestor != "" {
				return invalid("invalid_parent")
			}
		}
	}
	ids := map[string]bool{}
	names := map[string]bool{}
	for i := range p.Budgets {
		b := &p.Budgets[i]
		b.Name = strings.TrimSpace(b.Name)
		name := strings.ToLower(b.Name)
		if !validText(b.ID, 80) || !validText(b.Name, 100) || ids[b.ID] || names[name] || b.Periods == nil {
			return invalid("invalid_budget")
		}
		if !supportedCurrency(b.Currency) {
			return invalid("unsupported_currency")
		}
		ids[b.ID], names[name] = true, true
		slices.SortFunc(b.Periods, func(a, b budgetPeriod) int { return strings.Compare(a.From, b.From) })
		last := ""
		for j := range b.Periods {
			period := &b.Periods[j]
			if !validDate(period.From) || !validDate(period.Through) || period.From > period.Through || period.From <= last {
				return invalid("invalid_budget_period")
			}
			last = period.Through
			if err := period.normalize(parents); err != nil {
				return err
			}
		}
	}
	return nil
}

func (p *budgetPeriod) normalize(parents map[string]string) error {
	if p.Allocations == nil {
		return invalid("invalid_allocation")
	}
	if err := normalizeCash(&p.Target, false); err != nil {
		return err
	}
	if err := normalizeCash(&p.Earnings, false); err != nil {
		return err
	}
	amounts := map[string]decimal.Decimal{}
	subtotals := map[string]decimal.Decimal{}
	for i := range p.Allocations {
		a := &p.Allocations[i]
		parent, ok := parents[a.Category]
		_, duplicate := amounts[a.Category]
		if !ok || duplicate {
			return invalid("invalid_allocation")
		}
		if err := normalizeCash(&a.Amount, false); err != nil {
			return err
		}
		amounts[a.Category] = decimal.RequireFromString(a.Amount)
		subtotals[parent] = subtotals[parent].Add(amounts[a.Category])
	}
	amounts[""] = decimal.RequireFromString(p.Target)
	for parent, sum := range subtotals {
		if limit, exists := amounts[parent]; !exists || sum.GreaterThan(limit) {
			return invalid("allocation_over_limit")
		}
	}
	return nil
}

// Deleting a whole budget is explicit. A closed period on a retained
// budget cannot be silently rewritten by another editor.
func (p planData) checkChanges(s *scope, next financialPlan) error {
	oldParents := map[string]string{}
	for _, c := range p.Categories {
		oldParents[c.Name] = c.Parent
	}
	newParents := map[string]string{}
	for _, c := range next.Categories {
		newParents[c.Name] = c.Parent
	}
	for _, old := range p.Budgets {
		for _, b := range next.Budgets {
			if b.ID != old.ID {
				continue
			}
			for _, period := range old.Periods {
				if !period.Closed {
					continue
				}
				found := slices.ContainsFunc(b.Periods, func(n budgetPeriod) bool {
					return n.Closed && n.From == period.From && n.Through == period.Through && n.Target == period.Target && n.Earnings == period.Earnings && slices.Equal(n.Allocations, period.Allocations)
				})
				if !found || b.Currency != old.Currency {
					return invalid("period_closed")
				}
				for _, a := range period.Allocations {
					if oldParents[a.Category] != newParents[a.Category] {
						return invalid("period_closed")
					}
				}
			}
		}
	}
	removed := map[string]bool{}
	for name := range oldParents {
		if _, ok := newParents[name]; !ok {
			removed["category:"+strings.ToLower(name)] = true
		}
	}
	for _, name := range p.Tags {
		if !slices.Contains(next.Tags, name) {
			removed["tag:"+strings.ToLower(name)] = true
		}
	}
	if len(removed) == 0 {
		return nil
	}
	labels, err := s.labelUsage()
	if err != nil {
		return err
	}
	for _, item := range labels {
		if removed[item.Kind+":"+strings.ToLower(item.Name)] {
			return invalid("label_in_use")
		}
	}
	return nil
}
