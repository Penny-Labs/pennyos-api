package finance

import (
	"net/http"
	"strings"

	"github.com/shopspring/decimal"
)

// Targets are a user-authored plan for the USD holdings in this selection
// of views. A desired symbol need not be present on the latest statement.
type portfolioTarget struct {
	Symbol  string `json:"symbol"`
	Percent string `json:"percent"`
}

type portfolioTargets struct {
	Version int               `json:"version"`
	Targets []portfolioTarget `json:"targets"`
}

func (s *scope) portfolioTargets() (portfolioTargets, error) {
	p := portfolioTargets{Targets: []portfolioTarget{}}
	var err error
	p.Version, err = s.planSection("portfolio-targets", &p.Targets)
	return p, err
}

func getPortfolioTargets(s *scope, _ *http.Request) (any, error) {
	return s.portfolioTargets()
}

func savePortfolioTargets(s *scope, r *http.Request) (any, error) {
	next, err := read[struct {
		Version *int              `json:"version"`
		Targets []portfolioTarget `json:"targets"`
	}](r)
	if err != nil || next.Version == nil || next.Targets == nil {
		return nil, invalid("invalid_request")
	}
	current, err := s.portfolioTargets()
	if err != nil {
		return nil, err
	}
	if *next.Version != current.Version {
		return nil, conflict
	}
	total := decimal.Zero
	seen := make(map[string]bool, len(next.Targets))
	for i := range next.Targets {
		t := &next.Targets[i]
		t.Symbol = strings.ToUpper(strings.TrimSpace(t.Symbol))
		if !validText(t.Symbol, 32) || seen[t.Symbol] {
			return nil, invalid("invalid_symbol")
		}
		seen[t.Symbol] = true
		if !cashPattern.MatchString(t.Percent) {
			return nil, invalid("invalid_target_mix")
		}
		n := decimal.RequireFromString(t.Percent)
		if !n.IsPositive() {
			return nil, invalid("invalid_target_mix")
		}
		t.Percent = n.StringFixed(2)
		total = total.Add(n)
	}
	if len(next.Targets) != 0 && !total.Equal(decimal.NewFromInt(100)) {
		return nil, invalid("invalid_target_mix")
	}
	if err = s.storeSection("portfolio-targets", next.Targets); err != nil {
		return nil, err
	}
	return portfolioTargets{Version: current.Version + 1, Targets: next.Targets}, nil
}
