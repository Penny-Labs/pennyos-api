package finance

import (
	"net/http"

	"github.com/shopspring/decimal"
)

// Value requires complete coverage. KnownValue is the independently useful
// subtotal of dated USD inputs, even when some other balances are unknown.
type measure struct {
	Value         *string `json:"value"`
	KnownValue    *string `json:"knownValue"`
	Expected      int     `json:"expected"`
	Known         int     `json:"known"`
	UnsupportedFX int     `json:"unsupportedFx"`
	Stale         int     `json:"stale"`
	Earliest      string  `json:"earliest"`
	Latest        string  `json:"latest"`
	total         decimal.Decimal
}

func (m *measure) add(a *account, amount *string, unsupported bool) {
	m.Expected++
	if unsupported {
		m.UnsupportedFX++
	} else if amount != nil {
		m.Known++
		m.total = m.total.Add(decimal.RequireFromString(*amount))
		m.KnownValue = money(m.total)
		if a.Stale {
			m.Stale++
		}
		if m.Earliest == "" || a.Effective < m.Earliest {
			m.Earliest = a.Effective
		}
		m.Latest = max(m.Latest, a.Effective)
	}
	m.Value = nil
	if m.Known == m.Expected {
		m.Value = m.KnownValue
	}
}

type component struct {
	Account        *account  `json:"account"`
	Treatment      string    `json:"treatment"`
	Contribution   *string   `json:"contribution"`
	Business       *business `json:"business,omitempty"`
	PositionsStale bool      `json:"positionsStale"`
	UnknownBasis   int       `json:"unknownBasis"`
}

type overview struct {
	balanceSheet
	Flow            flowTotals         `json:"flow"`
	CashFlowHistory []cashFlowInterval `json:"cashFlowHistory"`
	Recent          []*flowRecord      `json:"recent"`
	Categories      []categoryTotal    `json:"categories"`
}

type balanceSheet struct {
	Period          period      `json:"period"`
	NetWorth        measure     `json:"netWorth"`
	Assets          measure     `json:"assets"`
	Deductions      measure     `json:"deductions"`
	Portfolio       measure     `json:"portfolio"`
	Composition     []component `json:"composition"`
	History         []snapshot  `json:"history"`
	NetChange       *change     `json:"netChange"`
	PortfolioChange *change     `json:"portfolioChange"`
}

func getOverview(s *scope, _ *http.Request) (any, error) {
	p, err := s.selectPeriod()
	if err != nil {
		return nil, err
	}
	activity, err := s.activityReport(p, 5)
	if err != nil {
		return nil, err
	}
	return overview{
		balanceSheet:    s.balanceSheet(p),
		Flow:            activity.Totals,
		CashFlowHistory: activity.cashFlowHistory,
		Categories:      activity.Categories,
		Recent:          activity.Records,
	}, nil
}

// Account values and history depend on dated valuations and holdings alone.
// A balance-only request never needs transaction notes, matches or categories.
func getBalanceSheet(s *scope, _ *http.Request) (any, error) {
	p, err := s.selectPeriod()
	if err != nil {
		return nil, err
	}
	return s.balanceSheet(p), nil
}

func (s *scope) balanceSheet(p selection) balanceSheet {
	report := balanceSheet{Period: p.period, Composition: []component{}}
	businesses := map[string]*business{}
	for i, b := range s.businesses {
		businesses[b.ID] = &s.businesses[i]
	}
	included := map[string]bool{}
	for _, a := range p.accounts {
		included[a.ID] = a.Included
	}

	for _, a := range p.accounts {
		item := component{Account: a, Business: businesses[a.BusinessID], PositionsStale: isStale(a.PositionsDate, p.Through)}
		for _, position := range a.Positions {
			if position.Basis == nil && position.Symbol != "CASH" {
				item.UnknownBasis++
			}
		}
		switch {
		case !a.Included:
			item.Treatment = "excluded"
		case a.Kind == "ownership" && s.views[a.BusinessID]:
			item.Treatment = "underlying_business"
		case included[a.EmbeddedIn]:
			item.Treatment = "embedded"
		default:
			report.include(&item, p.exclusion(a) == "unsupported_fx")
		}
		report.Composition = append(report.Composition, item)
	}
	report.history()
	return report
}

func signedBalance(amount *string, debt bool) *string {
	if amount == nil || !debt {
		return amount
	}
	return money(decimal.RequireFromString(*amount).Neg())
}

// Assets use signed equity. Liabilities are stored as positive amounts owed
// and only their net-worth contributions are negated.
func (r *balanceSheet) include(item *component, unsupported bool) {
	a := item.Account
	if unsupported {
		item.Treatment = "unsupported_fx"
	} else {
		item.Treatment = "asset"
		if a.Capabilities.Debt {
			item.Treatment = "debt"
		}
		item.Contribution = signedBalance(a.Balance, a.Capabilities.Debt)
	}
	r.NetWorth.add(a, item.Contribution, unsupported)
	if a.Capabilities.Debt {
		r.Deductions.add(a, a.Balance, unsupported)
	} else {
		r.Assets.add(a, a.Balance, unsupported)
	}
	if a.Capabilities.Holdings {
		r.Portfolio.add(a, a.Balance, unsupported)
	}
}
