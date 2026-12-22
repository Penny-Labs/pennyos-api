package finance

import (
	"maps"
	"slices"
	"strings"
)

type period struct {
	From       string   `json:"from"`
	Through    string   `json:"through"`
	Currency   string   `json:"currency"`
	Mode       string   `json:"mode"`
	Views      []string `json:"views"`
	AccountIDs []string `json:"accountIds"`
	ImportID   string   `json:"importId,omitempty"`
}

type selection struct {
	period
	accounts []*account
}

// Both reports use the same inclusive UTC range and authorized account set.
// An unknown filter never silently broadens the result to all accounts.
func (s *scope) selectPeriod() (selection, error) {
	p := selection{period: period{
		From: s.query.Get("from"), Through: s.query.Get("through"), Currency: "USD", Mode: s.mode,
		Views: slices.Sorted(maps.Keys(s.views)), AccountIDs: []string{},
	}}
	if p.Through == "" {
		p.Through = s.today
	}
	if !validDate(p.Through) || p.Through > s.today {
		return p, invalid("invalid_period")
	}
	if p.From == "" {
		p.From = p.Through[:8] + "01"
	}
	if !validDate(p.From) || p.From > p.Through {
		return p, invalid("invalid_period")
	}

	all, err := s.accounts("")
	if err != nil {
		return p, err
	}
	raw := s.query.Get("accounts")
	wanted := map[string]bool{}
	if raw != "" {
		for _, id := range strings.Split(raw, ",") {
			wanted[id] = true
		}
	}
	for _, a := range all {
		if raw != "" && !wanted[a.ID] {
			continue
		}
		delete(wanted, a.ID)
		if p.Through != s.today {
			a.valueAt(p.Through)
		}
		p.accounts = append(p.accounts, a)
		p.AccountIDs = append(p.AccountIDs, a.ID)
	}
	if len(wanted) > 0 {
		return p, missing
	}
	return p, nil
}

func (p selection) exclusion(a *account) string {
	if !a.Included {
		return "excluded"
	}
	if a.Currency != p.Currency {
		return "unsupported_fx"
	}
	return ""
}
