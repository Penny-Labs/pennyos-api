package finance

import (
	"cmp"
	"net/http"
	"slices"

	"github.com/shopspring/decimal"
)

type flowTotals struct {
	Income        string  `json:"income"`
	Spending      string  `json:"spending"`
	Net           string  `json:"net"`
	Proceeds      string  `json:"proceeds"`
	KnownGain     *string `json:"knownGain"`
	Distributions string  `json:"distributions"`
	UnknownBasis  int     `json:"unknownBasis"`
	Records       int     `json:"records"`
	Pending       int     `json:"pending"`
	Ignored       int     `json:"ignored"`
	IncomeCount   int     `json:"incomeCount"`
	SpendingCount int     `json:"spendingCount"`
	Uncertain     int     `json:"uncertain"`
	Unreviewed    int     `json:"unreviewed"`
	Unmatched     int     `json:"unmatched"`
	NoActivity    int     `json:"noActivity"`
	Stale         int     `json:"stale"`
	Excluded      int     `json:"excluded"`
	UnsupportedFX int     `json:"unsupportedFx"`
	Latest        string  `json:"latest"`
}

type flowRecord struct {
	transaction
	Treatment    string  `json:"treatment"`
	Contribution *string `json:"contribution"`
	Gain         *string `json:"gain"`
	Match        string  `json:"match,omitempty"`
	Counterpart  string  `json:"counterpart,omitempty"`
}

type categoryTotal struct {
	Treatment string `json:"treatment"`
	Category  string `json:"category"`
	Amount    string `json:"amount"`
	Count     int    `json:"count"`
}

type activityCoverage struct {
	AccountID string `json:"accountId"`
	SourceID  string `json:"sourceId"`
	Omitted   string `json:"omitted,omitempty"`
	Count     int    `json:"count"`
	First     string `json:"first"`
	Latest    string `json:"latest"`
	Stale     bool   `json:"stale"`
}

type debt struct {
	AccountID  string   `json:"accountId"`
	Omitted    string   `json:"omitted,omitempty"`
	Owed       *string  `json:"owed"`
	Effective  string   `json:"effective"`
	Stale      bool     `json:"stale"`
	EmbeddedIn string   `json:"embeddedIn,omitempty"`
	Payments   []string `json:"payments"`
}

type activityReport struct {
	Period     period              `json:"period"`
	Totals     flowTotals          `json:"totals"`
	Categories []categoryTotal     `json:"categories"`
	Records    []flowRecord        `json:"records"`
	Coverage   []*activityCoverage `json:"coverage"`
	Debts      []debt              `json:"debts"`
	GrossDebt  *string             `json:"grossDebt"`
}

func (s *scope) cashPeriod() (selection, error) {
	p, err := s.selectPeriod()
	if err != nil {
		return p, err
	}
	if currency, ok := s.query["currency"]; ok {
		if len(currency) != 1 || !supportedCurrency(currency[0]) {
			return p, invalid("unsupported_currency")
		}
		p.Currency = currency[0]
	}
	return p, nil
}

func getActivity(s *scope, _ *http.Request) (any, error) {
	p, err := s.cashPeriod()
	if err != nil {
		return nil, err
	}
	if ids, ok := s.query["importId"]; ok {
		if len(ids) != 1 || ids[0] == "" {
			return nil, invalid("invalid_selection")
		}
		job, a, err := s.loadImport(ids[0])
		if err != nil {
			return nil, err
		}
		i := slices.Index(p.AccountIDs, job.AccountID)
		if i == -1 {
			return nil, missing
		}
		if job.Status != "applied" || a.authority("activity") != job.SourceID {
			return nil, invalid("invalid_selection")
		}
		p.ImportID = job.ID
		// A statement can span years. Start with all its current revisions
		// unless the caller explicitly narrowed the dates.
		if !s.query.Has("from") {
			p.From = "0001-01-01"
		}
		p.accounts = p.accounts[i : i+1]
		p.AccountIDs = p.AccountIDs[i : i+1]
	}
	return s.activityReport(p)
}

func (s *scope) activityReport(p selection) (activityReport, error) {
	entries, err := s.activityFor(p.accounts, p.From, p.Through, activityFilter{importID: p.ImportID})
	if err != nil {
		return activityReport{}, err
	}
	return summarizeActivity(p, entries), nil
}

func summarizeActivity(p selection, entries []transaction) activityReport {
	r := activityReport{Period: p.period, Coverage: []*activityCoverage{}, Debts: []debt{}, Records: make([]flowRecord, len(entries))}
	sources := map[string]*activityCoverage{}
	for _, a := range p.accounts {
		if !a.Capabilities.Activity {
			continue
		}
		item := &activityCoverage{AccountID: a.ID, SourceID: a.authority("activity"), Omitted: p.exclusion(a)}
		r.Coverage = append(r.Coverage, item)
		sources[a.ID] = item
	}
	payments := map[string][]string{}
	refs := map[string][]int{}
	for i, e := range entries {
		if !e.Details.Reviewed {
			r.Totals.Unreviewed++
		}
		src := sources[e.AccountID]
		src.Count++
		if src.First == "" || e.Entry.Date < src.First {
			src.First = e.Entry.Date
		}
		src.Latest = max(src.Latest, e.Entry.Date)
		if e.Split == nil && !e.Details.Ignored && !e.Details.Pending && (e.Entry.Kind == "loan_payment" || e.Entry.Kind == "card_payment") {
			payments[e.AccountID] = append(payments[e.AccountID], e.ID)
		}
		rec := e.flow(src.Omitted)
		switch rec.Treatment {
		case "excluded", "unsupported_fx":
		case "ignored":
			r.Totals.Ignored++
		case "pending":
			r.Totals.Pending++
		default:
			r.Totals.Records++
			if rec.Treatment == "movement" {
				rec.Match = "unmatched"
				if key := e.Entry.Reference; key != "" {
					refs[key] = append(refs[key], i)
				}
			}
		}
		r.Records[i] = rec
	}
	for _, group := range refs {
		matchMovement(r.Records, group)
	}
	r.summarizeCategories()
	r.summarizeCoverage()
	r.summarizeDebts(p, payments)
	return r
}

func (e transaction) flow(omission string) flowRecord {
	r := flowRecord{transaction: e, Treatment: omission}
	switch {
	case omission != "":
	case e.Details.Ignored || e.Split.allIgnored():
		r.Treatment = "ignored"
	case e.Details.Pending:
		r.Treatment = "pending"
	default:
		r.classify()
	}
	return r
}

func (r flowRecord) addCategories(amount decimal.Decimal, add func(string, decimal.Decimal)) {
	if r.Split == nil {
		add(r.Entry.Category, amount)
		return
	}
	for category, n := range r.Split.contributions() {
		add(category, n)
	}
}

// Classification, not the sign alone, determines income and spending.
// Contradictory signs remain reviewable without manufacturing cash flow.
func (r *flowRecord) classify() {
	e := r.Entry
	r.Treatment = "uncertain"
	if p := r.Split; p != nil {
		if p.NeedsReview {
			return
		}
		r.Treatment = "spending"
		if p.Kind != "expense" && p.Kind != "refund" {
			r.Treatment = "income"
		}
		sum := decimal.Zero
		for _, amount := range p.contributions() {
			sum = sum.Add(amount)
		}
		r.Contribution = money(sum)
		return
	}
	// A reimport can add a sale basis after the user classified the
	// earlier record. Preserve their edit, but do not count conflicting
	// proceeds as ordinary income until they review the sale.
	if e.Basis != nil && e.Kind != "sale" {
		return
	}
	n := decimal.RequireFromString(e.Amount)
	switch e.Kind {
	case "income", "interest", "dividend":
		if !n.IsNegative() {
			r.Treatment = "income"
			r.Contribution = money(n)
		}
	case "expense", "refund":
		if (e.Kind == "expense" && !n.IsPositive()) || (e.Kind == "refund" && !n.IsNegative()) {
			r.Treatment = "spending"
			r.Contribution = money(n.Neg())
		}
	case "distribution":
		if !n.IsNegative() {
			r.Treatment = "distribution"
			r.Contribution = money(n)
		}
	case "sale":
		if !n.IsNegative() {
			r.Treatment = "proceeds"
			r.Contribution = money(n)
			if e.Basis != nil {
				r.Gain = money(n.Sub(decimal.RequireFromString(*e.Basis)))
			}
		}
	case "buy", "reinvestment":
		r.Treatment = "investment"
	case "transfer", "card_payment", "loan_payment", "deposit", "withdrawal", "owner_contribution", "owner_withdrawal":
		r.Treatment = "movement"
	}
}

func matchMovement(records []flowRecord, group []int) {
	if len(group) == 1 {
		return
	}
	if len(group) == 2 {
		a, b := &records[group[0]], &records[group[1]]
		x, y := decimal.RequireFromString(a.Entry.Amount), decimal.RequireFromString(b.Entry.Amount)
		if a.AccountID != b.AccountID && a.Entry.Currency == b.Entry.Currency && !x.IsZero() && x.Equal(y.Neg()) {
			a.Match, b.Match = "matched", "matched"
			a.Counterpart, b.Counterpart = b.ID, a.ID
			return
		}
	}
	for _, index := range group {
		records[index].Match = "ambiguous"
	}
}

func (r *activityReport) summarizeCategories() {
	type group struct{ kind, category string }
	sums := map[string]decimal.Decimal{}
	categories := map[group]decimal.Decimal{}
	counts := map[group]int{}
	totals := &r.Totals
	for _, line := range r.Records {
		switch line.Match {
		case "unmatched", "ambiguous":
			totals.Unmatched++
		}
		if line.Treatment == "uncertain" {
			totals.Uncertain++
		}
		if line.Contribution == nil {
			continue
		}
		amount := decimal.RequireFromString(*line.Contribution)
		sums[line.Treatment] = sums[line.Treatment].Add(amount)
		switch line.Treatment {
		case "income", "spending":
			if line.Treatment == "income" {
				totals.IncomeCount++
			} else {
				totals.SpendingCount++
			}
			line.addCategories(amount, func(name string, n decimal.Decimal) {
				key := group{line.Treatment, name}
				categories[key] = categories[key].Add(n)
				counts[key]++
			})
		case "proceeds":
			if line.Gain == nil {
				totals.UnknownBasis++
			} else {
				sums["gain"] = sums["gain"].Add(decimal.RequireFromString(*line.Gain))
			}
		}
	}
	totals.Income = sums["income"].StringFixed(2)
	totals.Spending = sums["spending"].StringFixed(2)
	totals.Net = sums["income"].Sub(sums["spending"]).StringFixed(2)
	totals.Proceeds = sums["proceeds"].StringFixed(2)
	totals.Distributions = sums["distribution"].StringFixed(2)
	if gain, ok := sums["gain"]; ok {
		totals.KnownGain = money(gain)
	}
	r.Categories = []categoryTotal{}
	for key, amount := range categories {
		r.Categories = append(r.Categories, categoryTotal{key.kind, key.category, amount.StringFixed(2), counts[key]})
	}
	slices.SortFunc(r.Categories, func(a, b categoryTotal) int {
		return cmp.Or(cmp.Compare(a.Treatment, b.Treatment), cmp.Compare(a.Category, b.Category))
	})
}

func (r *activityReport) summarizeCoverage() {
	t := &r.Totals
	for _, src := range r.Coverage {
		src.Stale = isStale(src.Latest, r.Period.Through)
		switch src.Omitted {
		case "excluded":
			t.Excluded++
		case "unsupported_fx":
			t.UnsupportedFX++
		default:
			t.Latest = max(t.Latest, src.Latest)
			if src.Count == 0 {
				t.NoActivity++
			} else if src.Stale {
				t.Stale++
			}
		}
	}
}

// Gross debt describes what is owed. The separate net-worth calculation
// decides whether reported equity has already deducted a linked liability.
func (r *activityReport) summarizeDebts(p selection, payments map[string][]string) {
	var total decimal.Decimal
	for _, a := range p.accounts {
		if !a.Capabilities.Debt {
			continue
		}
		item := debt{AccountID: a.ID, Omitted: p.exclusion(a), Owed: a.Balance, Effective: a.Effective,
			Stale: a.Stale, EmbeddedIn: a.EmbeddedIn, Payments: append([]string{}, payments[a.ID]...)}
		if item.Omitted == "" {
			if a.Balance == nil {
				item.Omitted = "missing"
			} else {
				total = total.Add(decimal.RequireFromString(*a.Balance))
				r.GrossDebt = money(total)
			}
		}
		r.Debts = append(r.Debts, item)
	}
}
