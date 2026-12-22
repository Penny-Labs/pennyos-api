package finance

import (
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
)

type accountInput struct {
	Name        string  `json:"name"`
	Institution *string `json:"institution,omitempty"`
	Kind        string  `json:"kind"`
	Currency    string  `json:"currency"`
	Owner       string  `json:"owner"`
	BusinessID  string  `json:"businessId,omitempty"`
	Included    bool    `json:"included"`
	EmbeddedIn  string  `json:"embeddedIn,omitempty"`
	Method      string  `json:"method"`
}

type capabilities struct {
	Debt     bool `json:"debt"`
	Holdings bool `json:"holdings"`
	Activity bool `json:"activity"`
}

func capabilitiesFor(kind string) (capabilities, bool) {
	switch kind {
	case "bank":
		return capabilities{Activity: true}, true
	case "loan", "card":
		return capabilities{Debt: true, Activity: true}, true
	case "brokerage", "retirement", "hsa":
		return capabilities{Activity: true, Holdings: true}, true
	case "liability":
		return capabilities{Debt: true}, true
	case "asset", "property", "ownership":
		return capabilities{}, true
	default:
		return capabilities{}, false
	}
}

type account struct {
	accountInput
	ID            string       `json:"id"`
	Mode          string       `json:"mode"`
	Capabilities  capabilities `json:"capabilities"`
	Sources       []source     `json:"sources"`
	Balance       *string      `json:"balance"`
	Effective     string       `json:"effective"`
	ValueSource   string       `json:"valueSource"`
	Stale         bool         `json:"stale"`
	Positions     []position   `json:"positions"`
	PositionsDate string       `json:"positionsDate"`
	values        []valuation
	statements    []statement
}

type accountDetail struct {
	account
	Values     []valuation `json:"valuations"`
	Statements []statement `json:"statements"`
}

func (a *account) detail() accountDetail {
	return accountDetail{*a, a.values, a.statements}
}

func (s *scope) prepareAccount(input *accountInput, id string) error {
	caps, ok := capabilitiesFor(input.Kind)
	if !ok {
		return invalid("invalid_kind")
	}
	input.Name = strings.TrimSpace(input.Name)
	if !validText(input.Name, 120) {
		return invalid("invalid_name")
	}
	if input.Institution != nil {
		*input.Institution = strings.TrimSpace(*input.Institution)
		if *input.Institution != "" && !validText(*input.Institution, 120) {
			return invalid("invalid_institution")
		}
	}
	if !supportedCurrency(input.Currency) {
		return invalid("unsupported_currency")
	}
	if input.Method != "reported" && (input.Method != "components" || !caps.Holdings) {
		return invalid("invalid_method")
	}
	if err := s.authorizeOwner(*input); err != nil {
		return err
	}
	if input.EmbeddedIn != "" {
		if !caps.Debt || input.EmbeddedIn == id {
			return invalid("invalid_embedded_debt")
		}
		parent, err := s.account(input.EmbeddedIn)
		if err != nil {
			return err
		}
		if parent.Capabilities.Debt || parent.Currency != input.Currency || parent.Method != "reported" ||
			parent.Owner != input.Owner || parent.BusinessID != input.BusinessID || parent.Kind == "ownership" {
			return invalid("invalid_embedded_debt")
		}
	}
	return nil
}

func createAccount(s *scope, r *http.Request) (any, error) {
	input, err := read[struct {
		accountInput
		Opening *struct {
			Date   string  `json:"date"`
			Amount *string `json:"amount"`
		} `json:"opening"`
	}](r)
	if err != nil {
		return nil, err
	}
	if err = s.prepareAccount(&input.accountInput, ""); err != nil {
		return nil, err
	}
	if !s.selected(input.accountInput) {
		return nil, invalid("outside_selection")
	}
	var id string
	err = s.tx.QueryRow(s.ctx, `INSERT INTO pennyos.accounts(workspace_id,mode,name,kind,currency,owner,business_id,included,embedded_in,method,institution)
        VALUES ($1::uuid,$2,$3,$4,$5,$6,NULLIF($7,'')::uuid,$8,NULLIF($9,'')::uuid,$10,NULLIF($11,'')) RETURNING id::text`,
		s.workspace, s.mode, input.Name, input.Kind, input.Currency, input.Owner, input.BusinessID,
		input.Included, input.EmbeddedIn, input.Method, input.Institution).Scan(&id)
	if err != nil {
		return nil, err
	}
	caps, _ := capabilitiesFor(input.Kind)
	var sourceID string
	err = s.tx.QueryRow(s.ctx, `INSERT INTO pennyos.account_sources(workspace_id,account_id,mode,label,reference,verified,fields)
        VALUES ($1::uuid,$2::uuid,$3,'Manual',$4,true,$5) RETURNING id::text`, s.workspace, id, s.mode, id, caps.fields()).Scan(&sourceID)
	if err != nil {
		return nil, err
	}
	if input.Opening != nil {
		if input.Method != "reported" {
			return nil, invalid("invalid_method")
		}
		err = s.saveValue(id, sourceID, input.Opening.Date, input.Opening.Amount, caps.Debt)
		if err != nil {
			return nil, err
		}
	}
	return s.detail(id)
}

func editAccount(s *scope, r *http.Request) (any, error) {
	a, err := s.account(chi.URLParam(r, "accountId"))
	if err != nil {
		return nil, err
	}
	input, err := read[accountInput](r)
	if err != nil {
		return nil, err
	}
	if input.Currency != a.Currency || input.Kind != a.Kind {
		return nil, invalid("immutable_account_type")
	}
	if err = s.prepareAccount(&input, a.ID); err != nil {
		return nil, err
	}
	if input.Owner != a.Owner || input.BusinessID != a.BusinessID || input.Method != a.Method {
		var linked bool
		err = s.tx.QueryRow(s.ctx, `SELECT EXISTS (SELECT FROM pennyos.accounts WHERE workspace_id=$1::uuid AND embedded_in=$2::uuid)`, s.workspace, a.ID).Scan(&linked)
		if err != nil {
			return nil, err
		}
		if linked {
			return nil, invalid("unlink_debt_first")
		}
	}
	_, err = s.tx.Exec(s.ctx, `UPDATE pennyos.accounts
        SET name=$1,owner=$2,business_id=NULLIF($3,'')::uuid,included=$4,embedded_in=NULLIF($5,'')::uuid,method=$6,
            institution=NULLIF(COALESCE($9,institution),'')
        WHERE workspace_id=$7::uuid AND id=$8::uuid`,
		input.Name, input.Owner, input.BusinessID, input.Included, input.EmbeddedIn, input.Method, s.workspace, a.ID, input.Institution)
	if err != nil {
		return nil, err
	}
	// The new owner can be outside the previously selected view.
	return map[string]string{"id": a.ID}, nil
}

func getAccount(s *scope, r *http.Request) (any, error) {
	return s.detail(chi.URLParam(r, "accountId"))
}

func listAccounts(s *scope, _ *http.Request) (any, error) {
	return s.accounts("")
}

func (s *scope) detail(id string) (accountDetail, error) {
	a, err := s.account(id)
	if err != nil {
		return accountDetail{}, err
	}
	return a.detail(), nil
}

func (s *scope) account(id string) (*account, error) {
	if id == "" {
		return nil, missing
	}
	items, err := s.accounts(id)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, missing
	}
	return items[0], nil
}

// Resolve the authorized account set once, then batch-load its sources and
// statements. A shared account appears once regardless of the number of views.
func (s *scope) accounts(id string) ([]*account, error) {
	return s.accountList(id, false)
}

func (s *scope) accountList(id string, archived bool) ([]*account, error) {
	rows, err := s.tx.Query(s.ctx, `SELECT id::text,name,kind,currency,owner,COALESCE(business_id::text,''),
        included,COALESCE(embedded_in::text,''),method,institution
        FROM pennyos.accounts WHERE workspace_id=$1::uuid AND mode=$2 AND ($3='' OR id::text=$3)
        AND (archived_at IS NOT NULL)=$4
        ORDER BY lower(name),lower(institution),id`, s.workspace, s.mode, id, archived)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []*account{}
	byID := map[string]*account{}
	ids := []string{}
	for rows.Next() {
		a := &account{Mode: s.mode, Sources: []source{}, values: []valuation{}, statements: []statement{}}
		err = rows.Scan(&a.ID, &a.Name, &a.Kind, &a.Currency, &a.Owner, &a.BusinessID, &a.Included, &a.EmbeddedIn, &a.Method, &a.Institution)
		if err != nil {
			return nil, err
		}
		if !s.selected(a.accountInput) {
			continue
		}
		a.Capabilities, _ = capabilitiesFor(a.Kind)
		byID[a.ID] = a
		items = append(items, a)
		ids = append(ids, a.ID)
	}
	if err = rows.Err(); err != nil || len(items) == 0 {
		return items, err
	}
	if err = s.loadSources(ids, byID); err != nil {
		return nil, err
	}
	if err = s.loadStatements(ids, byID); err != nil {
		return nil, err
	}
	for _, a := range items {
		a.valueAt(s.today)
	}
	return items, nil
}
