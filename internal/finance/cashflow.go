package finance

import (
	"bufio"
	"cmp"
	"encoding/json"
	"io"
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
	activitySummary
	Records         []*flowRecord `json:"records"`
	cashFlowHistory []cashFlowInterval
}

type activitySummary struct {
	Period     period              `json:"period"`
	Totals     flowTotals          `json:"totals"`
	Categories []categoryTotal     `json:"categories"`
	Coverage   []*activityCoverage `json:"coverage"`
	Debts      []debt              `json:"debts"`
	GrossDebt  *string             `json:"grossDebt"`
}

// Reconciliation needs the final set of movement matches, but encoding the
// report needn't allocate a second copy of the ledger. Write one record at
// a time after the workspace transaction has released its locks.
func (r activityReport) writeJSON(w io.Writer) error {
	summary, err := json.Marshal(r.activitySummary)
	if err != nil {
		return err
	}
	out := bufio.NewWriterSize(w, 32<<10)
	// Extend the summary object with the records array. Buffered writes
	// preserve the first error for the next Encode or Flush.
	_, _ = out.Write(summary[:len(summary)-1])
	_, _ = out.WriteString(`,"records":[`)
	enc := json.NewEncoder(out)
	for i, line := range r.Records {
		if i > 0 {
			_ = out.WriteByte(',')
		}
		if err := enc.Encode(line); err != nil {
			return err
		}
	}
	_, _ = out.WriteString("]}\n")
	return out.Flush()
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
	return s.activityReport(p, 0)
}

// Overview and Activity read the same ordered stream. Keep the full detail
// only for Activity. A positive recent limit never limits the totals.
func (s *scope) activityReport(p selection, recent int) (activityReport, error) {
	r := activityReport{
		activitySummary: activitySummary{Period: p.period, Coverage: []*activityCoverage{}, Debts: []debt{}},
		Records:         []*flowRecord{},
	}
	sources := map[string]*activityCoverage{}
	ids := []string{}
	for _, a := range p.accounts {
		if !a.Capabilities.Activity {
			continue
		}
		item := &activityCoverage{AccountID: a.ID, SourceID: a.authority("activity"), Omitted: p.exclusion(a)}
		sources[a.ID] = item
		r.Coverage = append(r.Coverage, item)
		ids = append(ids, a.ID)
	}
	rows, err := s.activityRows(ids, p.From, p.Through, activityFilter{importID: p.ImportID})
	if err != nil {
		return r, err
	}
	defer rows.Close()
	payments := map[string][]string{}
	groups := movementGroups{}
	amounts := flowAmounts{sums: map[string]decimal.Decimal{}, categories: map[categoryKey]categorySum{}}
	if recent > 0 {
		amounts.timeline = newCashFlowBuckets(p.period)
	}
	for rows.Next() {
		e, err := scanTransaction(rows)
		if err != nil {
			return r, err
		}
		src := sources[e.AccountID]
		src.Count++
		if src.First == "" || e.Entry.Date < src.First {
			src.First = e.Entry.Date
		}
		src.Latest = max(src.Latest, e.Entry.Date)
		if recent == 0 && e.Split == nil && !e.ignored() && !e.Details.Pending && (e.Entry.Kind == "loan_payment" || e.Entry.Kind == "card_payment") {
			payments[e.AccountID] = append(payments[e.AccountID], e.ID)
		}
		line := e.flow(src.Omitted)
		if line.Treatment == "movement" {
			r.Totals.Unmatched++
			groups.add(e)
		}
		amounts.add(&r.Totals, line)
		if recent == 0 || len(r.Records) < recent {
			// Grow the index without copying every previously retained transaction.
			saved := line
			r.Records = append(r.Records, &saved)
		}
	}
	if err := rows.Err(); err != nil {
		return r, err
	}
	groups.finish(&r)
	amounts.finish(&r)
	r.summarizeCoverage()
	if recent == 0 {
		r.summarizeDebts(p, payments)
	}
	return r, nil
}

func (e transaction) flow(omission string) flowRecord {
	r := flowRecord{transaction: e, Treatment: omission}
	switch {
	case omission != "":
	case e.ignored() || e.Split.allIgnored():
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

// Matching needs the first movement and a possible partner, even when a
// counterpart is older than the recent rows. A third occurrence invalidates
// the pair. A blank reference never establishes a match.
type movementGroup struct {
	firstID, account, currency, amount string
	secondID                           string
	count                              int
}

type movementGroups map[string]*movementGroup

func (groups movementGroups) add(e transaction) {
	key := e.Entry.Reference
	if key == "" {
		return
	}
	g := groups[key]
	if g == nil {
		groups[key] = &movementGroup{firstID: e.ID, account: e.AccountID, currency: e.Entry.Currency, amount: e.Entry.Amount, count: 1}
		return
	}
	g.count++
	if g.count == 2 && g.account != e.AccountID && g.currency == e.Entry.Currency {
		first := decimal.RequireFromString(g.amount)
		if !first.IsZero() && first.Equal(decimal.RequireFromString(e.Entry.Amount).Neg()) {
			g.secondID = e.ID
		}
	}
}

func (g *movementGroup) matched() bool { return g.count == 2 && g.secondID != "" }

func (groups movementGroups) finish(r *activityReport) {
	for _, g := range groups {
		if g.matched() {
			r.Totals.Unmatched -= 2
		}
	}
	for _, line := range r.Records {
		if line.Treatment != "movement" {
			continue
		}
		g := groups[line.Entry.Reference]
		switch {
		case g == nil || g.count == 1:
			line.Match = "unmatched"
		case g.matched():
			line.Match = "matched"
			line.Counterpart = g.firstID
			if line.ID == g.firstID {
				line.Counterpart = g.secondID
			}
		default:
			line.Match = "ambiguous"
		}
	}
}

type categoryKey struct{ kind, category string }
type categorySum struct {
	amount decimal.Decimal
	count  int
}
type flowAmounts struct {
	sums       map[string]decimal.Decimal
	categories map[categoryKey]categorySum
	timeline   cashFlowBuckets
}

func (a flowAmounts) add(totals *flowTotals, line flowRecord) {
	if !line.Details.Reviewed {
		totals.Unreviewed++
	}
	switch line.Treatment {
	case "excluded", "unsupported_fx":
		return
	case "ignored":
		totals.Ignored++
		return
	case "pending":
		totals.Pending++
		return
	}
	totals.Records++
	if line.Treatment == "uncertain" {
		totals.Uncertain++
	}
	if line.Contribution == nil {
		return
	}
	amount := decimal.RequireFromString(*line.Contribution)
	a.sums[line.Treatment] = a.sums[line.Treatment].Add(amount)
	switch line.Treatment {
	case "income", "spending":
		if a.timeline != nil {
			a.timeline.add(line.Entry.Date, line.Treatment, amount)
		}
		if line.Treatment == "income" {
			totals.IncomeCount++
		} else {
			totals.SpendingCount++
		}
		line.addCategories(amount, func(name string, n decimal.Decimal) {
			key := categoryKey{line.Treatment, name}
			group := a.categories[key]
			group.amount = group.amount.Add(n)
			group.count++
			a.categories[key] = group
		})
	case "proceeds":
		if line.Gain == nil {
			totals.UnknownBasis++
		} else {
			a.sums["gain"] = a.sums["gain"].Add(decimal.RequireFromString(*line.Gain))
		}
	}
}

func (a flowAmounts) finish(r *activityReport) {
	totals, sums := &r.Totals, a.sums
	r.cashFlowHistory = a.timeline.history()
	totals.Income = sums["income"].StringFixed(2)
	totals.Spending = sums["spending"].StringFixed(2)
	totals.Net = sums["income"].Sub(sums["spending"]).StringFixed(2)
	totals.Proceeds = sums["proceeds"].StringFixed(2)
	totals.Distributions = sums["distribution"].StringFixed(2)
	if gain, ok := sums["gain"]; ok {
		totals.KnownGain = money(gain)
	}
	r.Categories = []categoryTotal{}
	for key, group := range a.categories {
		r.Categories = append(r.Categories, categoryTotal{key.kind, key.category, group.amount.StringFixed(2), group.count})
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
