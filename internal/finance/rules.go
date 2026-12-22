package finance

import (
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/shopspring/decimal"
)

// Each manually chosen field blocks only the matching automatic action.
type ruleOverrides struct {
	ManualTags   bool `json:"manualTags,omitempty"`
	ManualName   bool `json:"manualName,omitempty"`
	ManualIgnore bool `json:"manualIgnore,omitempty"`
}

type ruleDefinition struct {
	Name          string         `json:"name"`
	Enabled       bool           `json:"enabled"`
	Draft         bool           `json:"draft,omitempty"`
	Continue      bool           `json:"continue,omitempty"`
	Priority      int            `json:"priority"`
	Source        string         `json:"source"`
	Match         string         `json:"match"`
	Pattern       string         `json:"pattern"`
	CaseSensitive bool           `json:"caseSensitive,omitempty"`
	Conditions    *ruleCondition `json:"conditions,omitempty"`
	Direction     string         `json:"direction"`
	Minimum       *string        `json:"minimum"`
	Maximum       *string        `json:"maximum"`
	Kind          string         `json:"kind"`
	Category      string         `json:"category"`
	Rename        string         `json:"rename,omitempty"`
	Ignore        bool           `json:"ignore,omitempty"`
	Tags          []string       `json:"tags,omitempty"`
}

type transactionRule struct {
	UpdatedAt  *time.Time     `json:"updatedAt,omitempty"`
	ID         string         `json:"id"`
	AccountID  string         `json:"accountId"`
	Version    int            `json:"version"`
	Definition ruleDefinition `json:"definition"`
}

// Keep the outcome even if the rule is renamed, paused or deleted. Neither
// the source revision nor a manual correction is a rule's scratch space.
type ruleResult struct {
	ID         string       `json:"id"`
	Name       string       `json:"name"`
	Kind       string       `json:"kind"`
	Category   string       `json:"category"`
	Rename     string       `json:"rename,omitempty"`
	Ignore     bool         `json:"ignore,omitempty"`
	Tags       []string     `json:"tags,omitempty"`
	Additional []ruleCredit `json:"additional,omitempty"`
}

type ruleCredit struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func (d *ruleDefinition) normalize() error {
	d.Name = strings.TrimSpace(d.Name)
	d.Pattern = strings.TrimSpace(d.Pattern)
	d.Category = strings.TrimSpace(d.Category)
	d.Rename = strings.TrimSpace(d.Rename)
	if d.Rename != "" && !validText(d.Rename, 240) {
		return invalid("invalid_rule_name")
	}
	if !validText(d.Name, 100) || d.Priority < 1 || d.Priority > 9999 || d.Draft && d.Enabled {
		return invalid("invalid_rule")
	}
	if d.Source != "all" && d.Source != "import" && d.Source != "manual" {
		return invalid("invalid_rule")
	}
	if d.Direction != "any" && d.Direction != "in" && d.Direction != "out" {
		return invalid("invalid_rule")
	}
	switch d.Match {
	case "contains", "equals", "starts_with", "ends_with":
		if !validText(d.Pattern, 240) || d.Conditions != nil {
			return invalid("invalid_rule")
		}
	case "group":
		if d.Conditions == nil || d.Pattern != "" || d.CaseSensitive {
			return invalid("invalid_rule_conditions")
		}
		if err := d.Conditions.normalize(0); err != nil {
			return err
		}
	default:
		return invalid("invalid_rule")
	}
	if err := normalizeTags(d.Tags); err != nil {
		return err
	}
	if d.Kind == "" && d.Category == "" && len(d.Tags) == 0 && d.Rename == "" && !d.Ignore {
		return invalid("missing_rule_action")
	}
	action := classification{Kind: d.Kind, Category: d.Category}
	if action.Kind == "" {
		action.Kind = "unclassified"
	}
	if action.normalize() != "" || d.Kind != strings.TrimSpace(d.Kind) {
		return invalid("invalid_classification")
	}
	for _, amount := range []*string{d.Minimum, d.Maximum} {
		if err := normalizeCash(amount, false); err != nil {
			return err
		}
	}
	if d.Minimum != nil && d.Maximum != nil && decimal.RequireFromString(*d.Minimum).GreaterThan(decimal.RequireFromString(*d.Maximum)) {
		return invalid("invalid_rule_range")
	}
	return nil
}

func (d ruleDefinition) matches(entry entryData, source string) bool {
	if d.Source != "all" && d.Source != source {
		return false
	}
	if d.Conditions != nil {
		if !d.Conditions.matches(entry) {
			return false
		}
	} else if !literalMatch(d.Match, entry.Description, d.Pattern, d.CaseSensitive) {
		return false
	}
	amount := decimal.RequireFromString(entry.Amount)
	if (d.Direction == "in" && !amount.IsPositive()) || (d.Direction == "out" && !amount.IsNegative()) {
		return false
	}
	magnitude := amount.Abs()
	return (d.Minimum == nil || !magnitude.LessThan(decimal.RequireFromString(*d.Minimum))) &&
		(d.Maximum == nil || !magnitude.GreaterThan(decimal.RequireFromString(*d.Maximum)))
}

func (r transactionRule) result() *ruleResult {
	d := r.Definition
	return &ruleResult{ID: r.ID, Name: d.Name, Kind: d.Kind, Category: d.Category, Tags: slices.Clone(d.Tags), Rename: d.Rename, Ignore: d.Ignore}
}

// On a new transaction each field belongs to the earliest rule that sets
// it. A continued match can still add tags and fill in the other fields.
func (r *ruleResult) include(next transactionRule) {
	d := next.Definition
	contributed := false
	if r.Kind == "" && d.Kind != "" {
		r.Kind = d.Kind
		contributed = true
	}
	if r.Category == "" && d.Category != "" {
		r.Category = d.Category
		contributed = true
	}
	if r.Rename == "" && d.Rename != "" {
		r.Rename = d.Rename
		contributed = true
	}
	if !r.Ignore && d.Ignore {
		r.Ignore = true
		contributed = true
	}
	for _, tag := range d.Tags {
		if !slices.ContainsFunc(r.Tags, func(existing string) bool { return strings.EqualFold(existing, tag) }) {
			r.Tags = append(r.Tags, tag)
			contributed = true
		}
	}
	if contributed {
		r.Additional = append(r.Additional, ruleCredit{next.ID, d.Name})
	}
}

func (e entryData) classified(rule *ruleResult, correction *classification) classification {
	if correction != nil {
		return *correction
	}
	result := e.classification
	if rule != nil {
		if rule.Kind != "" {
			result.Kind = rule.Kind
		}
		if rule.Category != "" {
			result.Category = rule.Category
		}
	}
	return result
}

type ruleSet []transactionRule

func (rules ruleSet) suggest(rows []importRow, source string) {
	if len(rules) == 0 {
		return
	}
	for i := range rows {
		row := &rows[i]
		if row.Error != "" || row.Action == "duplicate" || row.Preserved {
			continue
		}
		for _, rule := range rules {
			d := rule.Definition
			if d.Enabled && d.matches(row.Entry, source) && !d.conflicts(row.Entry) {
				if row.Rule == nil {
					row.Rule = rule.result()
				} else {
					row.Rule.include(rule)
				}
				if !d.Continue {
					break
				}
			}
		}
	}
}

func (d ruleDefinition) conflicts(e entryData) bool {
	return e.Basis != nil && d.Kind != "" && d.Kind != "sale"
}

func (s *scope) rules(accounts []string) (ruleSet, error) {
	rows, err := s.tx.Query(s.ctx, `SELECT id::text,account_id::text,version,definition,updated_at FROM pennyos.transaction_rules
		WHERE workspace_id=$1::uuid AND account_id::text=ANY($2)
		ORDER BY (definition->>'priority')::int,created_at,id`, s.workspace, accounts)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := ruleSet{}
	for rows.Next() {
		var rule transactionRule
		if err := rows.Scan(&rule.ID, &rule.AccountID, &rule.Version, &rule.Definition, &rule.UpdatedAt); err != nil {
			return nil, err
		}
		result = append(result, rule)
	}
	return result, rows.Err()
}

func listRules(s *scope, _ *http.Request) (any, error) {
	accounts, err := s.accounts("")
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(accounts))
	for _, a := range accounts {
		ids = append(ids, a.ID)
	}
	return s.rules(ids)
}

type ruleRequest struct {
	AccountID  string         `json:"accountId"`
	Definition ruleDefinition `json:"definition"`
	Version    int            `json:"version"`
	ImportID   string         `json:"importId"`
	ApplyToken string         `json:"applyToken"`
}

func readRule(s *scope, r *http.Request) (*account, ruleRequest, error) {
	input, err := read[ruleRequest](r)
	if err != nil {
		return nil, input, err
	}
	a, err := s.account(input.AccountID)
	if err != nil {
		return nil, input, err
	}
	if a.authority("activity") == "" {
		return nil, input, invalid("activity_unsupported")
	}
	return a, input, input.Definition.normalize()
}

func testRule(s *scope, r *http.Request) (any, error) {
	a, input, err := readRule(s, r)
	if err != nil {
		return nil, err
	}
	rule := transactionRule{AccountID: a.ID, Definition: input.Definition}
	return s.reviewRule(a, rule, input.ImportID, "")
}

func saveRule(s *scope, r *http.Request) (any, error) {
	a, input, err := readRule(s, r)
	if err != nil {
		return nil, err
	}
	if input.Definition.Draft && input.ApplyToken != "" {
		return nil, invalid("draft_rule")
	}
	rule := transactionRule{ID: chi.URLParam(r, "ruleId"), AccountID: a.ID, Definition: input.Definition}
	if rule.ID == "" {
		err = s.tx.QueryRow(s.ctx, `INSERT INTO pennyos.transaction_rules(workspace_id,account_id,definition)
			VALUES ($1::uuid,$2::uuid,$3) RETURNING id::text,version,updated_at`, s.workspace, a.ID, rule.Definition).Scan(&rule.ID, &rule.Version, &rule.UpdatedAt)
	} else {
		err = s.tx.QueryRow(s.ctx, `SELECT version FROM pennyos.transaction_rules
			WHERE workspace_id=$1::uuid AND account_id=$2::uuid AND id::text=$3`, s.workspace, a.ID, rule.ID).Scan(&rule.Version)
		if err != nil {
			return nil, err
		}
		if rule.Version != input.Version {
			return nil, conflict
		}
		err = s.tx.QueryRow(s.ctx, `UPDATE pennyos.transaction_rules SET definition=$1,version=version+1,updated_at=clock_timestamp()
			WHERE workspace_id=$2::uuid AND account_id=$3::uuid AND id::text=$4 RETURNING version,updated_at`,
			rule.Definition, s.workspace, a.ID, rule.ID).Scan(&rule.Version, &rule.UpdatedAt)
	}
	if err != nil {
		return nil, err
	}
	if input.ApplyToken != "" {
		if _, err := s.reviewRule(a, rule, input.ImportID, input.ApplyToken); err != nil {
			return nil, err
		}
	}
	return rule, nil
}

func deleteRule(s *scope, r *http.Request) (any, error) {
	id := chi.URLParam(r, "ruleId")
	var accountID string
	err := s.tx.QueryRow(s.ctx, "SELECT account_id::text FROM pennyos.transaction_rules WHERE workspace_id=$1::uuid AND id::text=$2", s.workspace, id).Scan(&accountID)
	if err != nil {
		return nil, err
	}
	if _, err := s.account(accountID); err != nil {
		return nil, err
	}
	version, err := pageNumber(s.query, "version", 0)
	if err != nil {
		return nil, err
	}
	tag, err := s.tx.Exec(s.ctx, "DELETE FROM pennyos.transaction_rules WHERE workspace_id=$1::uuid AND id::text=$2 AND version=$3", s.workspace, id, version)
	if err == nil && tag.RowsAffected() != 1 {
		return nil, conflict
	}
	return map[string]string{"id": id}, err
}
