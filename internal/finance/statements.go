package finance

import (
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/shopspring/decimal"
)

type observation struct {
	SourceID   string    `json:"sourceId"`
	Date       string    `json:"date"`
	ObservedAt time.Time `json:"observedAt"`
}

type valuation struct {
	observation
	Amount *string `json:"amount"`
}

type position struct {
	Symbol   string  `json:"symbol"`
	Quantity string  `json:"quantity"`
	Value    *string `json:"value"`
	Basis    *string `json:"basis"`
}

type statement struct {
	observation
	Positions []position `json:"positions"`
}

func (s *scope) loadStatements(ids []string, byID map[string]*account) error {
	rows, err := s.tx.Query(s.ctx, `SELECT account_id::text,source_id::text,to_char(effective,'YYYY-MM-DD'),observed_at,amount::text
        FROM pennyos.valuations WHERE workspace_id=$1::uuid AND account_id::text=ANY($2)
        ORDER BY effective DESC,id DESC`, s.workspace, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var v valuation
		if err := rows.Scan(&id, &v.SourceID, &v.Date, &v.ObservedAt, &v.Amount); err != nil {
			return err
		}
		byID[id].values = append(byID[id].values, v)
	}
	if err = rows.Err(); err != nil {
		return err
	}
	positions, err := s.tx.Query(s.ctx, `SELECT account_id::text,source_id::text,to_char(effective,'YYYY-MM-DD'),observed_at,positions
        FROM pennyos.position_statements WHERE workspace_id=$1::uuid AND account_id::text=ANY($2)
        ORDER BY effective DESC,id DESC`, s.workspace, ids)
	if err != nil {
		return err
	}
	defer positions.Close()
	for positions.Next() {
		var id string
		var st statement
		if err := positions.Scan(&id, &st.SourceID, &st.Date, &st.ObservedAt, &st.Positions); err != nil {
			return err
		}
		byID[id].statements = append(byID[id].statements, st)
	}
	return positions.Err()
}

func (a *account) latestStatement(sourceID, date string) *statement {
	for i := range a.statements {
		st := &a.statements[i]
		if st.SourceID == sourceID && st.Date <= date {
			return st
		}
	}
	return nil
}

// Positions are a complete statement. A different basis authority must agree
// on symbol, quantity and statement date. A mismatch leaves basis unknown.
func (a *account) valueAt(date string) {
	a.Balance, a.Effective, a.ValueSource, a.Stale = nil, "", a.authority("balance"), false
	a.Positions, a.PositionsDate = nil, ""
	holdings := a.authority("holdings")
	if st := a.latestStatement(holdings, date); st != nil {
		a.PositionsDate = st.Date
		a.Positions = slices.Clone(st.Positions)
		basis := a.latestStatement(a.authority("basis"), st.Date)
		bySymbol := map[string]position{}
		if basis != nil && basis.Date == st.Date {
			for _, p := range basis.Positions {
				bySymbol[p.Symbol] = p
			}
		}
		for i, p := range a.Positions {
			other := bySymbol[p.Symbol]
			a.Positions[i].Basis = nil
			if other.Quantity == p.Quantity {
				a.Positions[i].Basis = other.Basis
			}
		}
	}
	if a.Method == "components" {
		a.ValueSource = holdings
		a.Effective = a.PositionsDate
		a.Balance = components(a.Positions)
	} else {
		for _, v := range a.values {
			if v.SourceID == a.ValueSource && v.Date <= date {
				a.Balance, a.Effective = v.Amount, v.Date
				break
			}
		}
	}
	a.Stale = isStale(a.Effective, date)
}

func components(items []position) *string {
	if items == nil {
		return nil
	}
	sum := decimal.Zero
	for _, p := range items {
		if p.Value == nil {
			return nil
		}
		sum = sum.Add(decimal.RequireFromString(*p.Value))
	}
	return money(sum)
}

func (s *scope) saveValue(accountID, sourceID, date string, amount *string, debt bool) error {
	if !validDate(date) || date > s.today {
		return invalid("invalid_date")
	}
	if err := normalizeCash(amount, !debt); err != nil {
		return err
	}
	_, err := s.tx.Exec(s.ctx, `INSERT INTO pennyos.valuations(workspace_id,account_id,source_id,effective,amount)
        VALUES ($1::uuid,$2::uuid,$3::uuid,$4::text::date,$5::text::numeric)`, s.workspace, accountID, sourceID, date, amount)
	return err
}

func addValuation(s *scope, r *http.Request) (any, error) {
	a, err := s.account(chi.URLParam(r, "accountId"))
	if err != nil {
		return nil, err
	}
	input, err := read[struct {
		SourceID string  `json:"sourceId"`
		Date     string  `json:"date"`
		Amount   *string `json:"amount"`
	}](r)
	if err != nil {
		return nil, err
	}
	if !a.hasSource(input.SourceID, true) {
		return nil, invalid("unverified_source")
	}
	if err = s.saveValue(a.ID, input.SourceID, input.Date, input.Amount, a.Capabilities.Debt); err != nil {
		return nil, err
	}
	return s.detail(a.ID)
}

func normalizePositions(rows []position) error {
	if rows == nil || len(rows) > 500 {
		return invalid("invalid_positions")
	}
	seen := map[string]bool{}
	for i := range rows {
		p := &rows[i]
		p.Symbol = strings.ToUpper(strings.TrimSpace(p.Symbol))
		if !validText(p.Symbol, 32) || seen[p.Symbol] {
			return invalid("invalid_symbol")
		}
		seen[p.Symbol] = true
		if !unitsPattern.MatchString(p.Quantity) {
			return invalid("invalid_quantity")
		}
		quantity := decimal.RequireFromString(p.Quantity)
		if !quantity.IsPositive() {
			return invalid("invalid_quantity")
		}
		p.Quantity = quantity.String()
		if err := normalizeCash(p.Value, false); err != nil {
			return err
		}
		if err := normalizeCash(p.Basis, false); err != nil {
			return err
		}
	}
	return nil
}

func addPositions(s *scope, r *http.Request) (any, error) {
	a, err := s.account(chi.URLParam(r, "accountId"))
	if err != nil {
		return nil, err
	}
	input, err := read[struct {
		SourceID  string     `json:"sourceId"`
		Date      string     `json:"date"`
		Positions []position `json:"positions"`
	}](r)
	if err != nil {
		return nil, err
	}
	if !a.Capabilities.Holdings {
		return nil, invalid("holdings_unsupported")
	}
	if !a.hasSource(input.SourceID, true) {
		return nil, invalid("unverified_source")
	}
	if !validDate(input.Date) || input.Date > s.today {
		return nil, invalid("invalid_date")
	}
	if err = normalizePositions(input.Positions); err != nil {
		return nil, err
	}
	_, err = s.tx.Exec(s.ctx, `INSERT INTO pennyos.position_statements(workspace_id,account_id,source_id,effective,positions)
        VALUES ($1::uuid,$2::uuid,$3::uuid,$4::text::date,$5)`, s.workspace, a.ID, input.SourceID, input.Date, input.Positions)
	if err != nil {
		return nil, err
	}
	return s.detail(a.ID)
}
