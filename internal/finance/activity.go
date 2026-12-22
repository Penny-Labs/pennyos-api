package finance

import (
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
)

type classification struct {
	Kind      string `json:"kind"`
	Category  string `json:"category"`
	Reference string `json:"reference"`
}

type entryData struct {
	ExternalID  string `json:"externalId"`
	Date        string `json:"date"`
	Description string `json:"description"`
	Amount      string `json:"amount"`
	Currency    string `json:"currency"`
	classification
	Basis *string `json:"basis"`
}

// Only mapped source values are retained with a revision. Older imports and
// manual entries have a single amount and no statement-specific fields.
type sourceEntry struct {
	entryData
	Memo      string `json:"memo,omitempty"`
	Debit     string `json:"debit,omitempty"`
	Credit    string `json:"credit,omitempty"`
	Direction string `json:"direction,omitempty"`
}

type revision struct {
	Revision   int         `json:"revision"`
	ImportID   string      `json:"importId,omitempty"`
	ObservedAt time.Time   `json:"observedAt"`
	Original   sourceEntry `json:"original"`
}

type transaction struct {
	Split          *splitPlan         `json:"split,omitempty"`
	ID             string             `json:"id"`
	AccountID      string             `json:"accountId"`
	SourceID       string             `json:"sourceId"`
	Revision       int                `json:"revision"`
	ImportID       string             `json:"importId,omitempty"`
	ObservedAt     time.Time          `json:"observedAt"`
	Entry          entryData          `json:"entry"`
	Details        transactionDetails `json:"details"`
	DetailVersion  int                `json:"detailVersion"`
	ReviewKey      string             `json:"reviewKey"`
	RecurringMatch string             `json:"recurringMatch,omitempty"`
	SourceValues   *editableFields    `json:"sourceValues,omitempty"`
	Corrected      bool               `json:"corrected"`
	Rule           *ruleResult        `json:"rule,omitempty"`
	History        []revision         `json:"history,omitempty"`
}

func (c *classification) normalize() string {
	c.Kind = strings.TrimSpace(c.Kind)
	c.Category = strings.TrimSpace(c.Category)
	c.Reference = strings.TrimSpace(c.Reference)
	switch c.Kind {
	case "income", "expense", "refund", "transfer", "card_payment", "loan_payment", "sale", "buy",
		"dividend", "reinvestment", "deposit", "withdrawal", "owner_contribution", "owner_withdrawal",
		"interest", "distribution", "unclassified":
	default:
		return "Choose a supported kind or use unclassified."
	}
	if c.Category != "" && !validText(c.Category, 80) {
		return "Use at most 80 characters for the category."
	}
	if c.Reference != "" && !validText(c.Reference, 120) {
		return "Use at most 120 characters for the matching reference."
	}
	return ""
}

func (entry *entryData) normalize(currency, today string) string {
	entry.ExternalID = strings.TrimSpace(entry.ExternalID)
	entry.Description = strings.TrimSpace(entry.Description)
	entry.Currency = strings.TrimSpace(entry.Currency)
	entry.Date = strings.TrimSpace(entry.Date)
	entry.Amount = strings.TrimSpace(entry.Amount)
	if !validText(entry.ExternalID, 120) {
		return "Supply a stable external_id of up to 120 characters."
	}
	if !validDate(entry.Date) || entry.Date > today {
		return "Use a valid YYYY-MM-DD date through today."
	}
	if !validText(entry.Description, 240) {
		return "Enter a description of up to 240 characters on one line."
	}
	if normalizeCash(&entry.Amount, true) != nil {
		return "Use a signed decimal amount with up to two decimal places."
	}
	if entry.Currency != currency {
		return "Use the selected account currency (" + currency + ")."
	}
	if err := entry.classification.normalize(); err != "" {
		return err
	}
	if entry.Basis != nil {
		value := strings.TrimSpace(*entry.Basis)
		if value == "" {
			entry.Basis = nil
		} else {
			entry.Basis = &value
			if entry.Kind != "sale" || normalizeCash(entry.Basis, false) != nil {
				return "Enter nonnegative cost basis only for a sale, or leave it blank."
			}
		}
	}
	return ""
}

// Write a bounded batch in one statement. The external ID is unique within
// each account/source and the input, so it pairs every changed parent with
// exactly one revision regardless of the order of INSERT ... RETURNING.
const writeEntries = `WITH batch AS (
    SELECT value->'entry'->>'externalId' AS external_id, value->'entry' AS data, value->'original' AS original,
        value->'correction' AS correction,value->'rule' AS rule_result
    FROM jsonb_array_elements($5::jsonb)
    WHERE value->>'action' IN ('insert','update')
), changed AS (
    INSERT INTO pennyos.activity(workspace_id,account_id,source_id,external_id,correction,rule_result)
        SELECT $1::uuid,$2::uuid,$3::uuid,external_id,correction,rule_result FROM batch
    ON CONFLICT (workspace_id,account_id,source_id,external_id)
        DO UPDATE SET revision=activity.revision+1,
            details=activity.details-'reviewed',
            correction=CASE WHEN activity.split_plan IS NULL THEN COALESCE(activity.correction,excluded.correction) ELSE activity.correction END,
            rule_result=CASE WHEN activity.correction IS NOT NULL OR activity.split_plan IS NOT NULL THEN activity.rule_result ELSE excluded.rule_result END
    RETURNING id,revision,external_id
)
INSERT INTO pennyos.activity_revisions(workspace_id,account_id,source_id,entry_id,revision,
    import_id,effective,amount,data,original)
SELECT $1::uuid,$2::uuid,$3::uuid,id,revision,NULLIF($4,'')::uuid,
    (data->>'date')::date,(data->>'amount')::numeric,data,original
FROM changed JOIN batch USING (external_id)`

func (s *scope) persistRows(a *account, src, job string, rows []importRow) error {
	for _, row := range rows {
		if row.Action == "insert" || row.Action == "update" {
			_, err := s.tx.Exec(s.ctx, writeEntries, s.workspace, a.ID, src, job, rows)
			return err
		}
	}
	return nil
}

type activityFilter struct {
	removed  bool
	limit    *int
	offset   int
	importID string
}

// Restrict the source before pagination. Switching the activity source
// leaves older revisions intact but must not displace any visible rows.
func (s *scope) activityFor(accounts []*account, from, through string, filter activityFilter) ([]transaction, error) {
	ids := []string{}
	for _, a := range accounts {
		if a.Capabilities.Activity {
			ids = append(ids, a.ID)
		}
	}
	entries := []transaction{}
	if len(ids) == 0 {
		return entries, nil
	}
	rows, err := s.activityRows(ids, from, through, filter)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		e, err := scanTransaction(rows)
		if err != nil {
			return nil, err
		}
		entries = append(entries, e)
	}
	return entries, rows.Err()
}

const selectedActivity = `SELECT t.id::text,t.account_id::text,t.source_id::text,t.revision,
        COALESCE(r.import_id::text,''),r.observed_at,r.data,t.correction,t.rule_result,t.details,t.detail_version,t.split_plan
        FROM pennyos.activity t
        JOIN pennyos.account_sources src ON (src.workspace_id,src.account_id,src.id)=(t.workspace_id,t.account_id,t.source_id)
            AND 'activity'=ANY(src.fields)
        JOIN pennyos.activity_revisions r ON r.workspace_id=t.workspace_id
            AND r.entry_id=t.id AND r.revision=t.revision
        WHERE t.workspace_id=$1::uuid AND t.account_id::text=ANY($2)`

const currentActivity = selectedActivity + " AND t.removed_at IS NULL"

func (s *scope) activityRows(ids []string, from, through string, filter activityFilter) (pgx.Rows, error) {
	query := currentActivity
	if filter.removed {
		query = selectedActivity + " AND t.removed_at IS NOT NULL"
	}
	return s.tx.Query(s.ctx, query+`
            AND COALESCE((t.details->>'date')::date,r.effective) BETWEEN $3::text::date AND $4::text::date
            AND ($7::text='' OR r.import_id=NULLIF($7::text,'')::uuid)
        ORDER BY COALESCE((t.details->>'date')::date,r.effective) DESC,r.observed_at DESC,t.id LIMIT $5 OFFSET $6`,
		s.workspace, ids, from, through, filter.limit, filter.offset, filter.importID)
}

// A form opened before a change of authority must not silently post to
// the new source. Clients can pin the selection they actually reviewed.
func (s *scope) activityAccount(r *http.Request) (*account, error) {
	a, err := s.account(chi.URLParam(r, "accountId"))
	if err != nil {
		return nil, err
	}
	if source, ok := s.query["sourceId"]; ok {
		if len(source) != 1 || source[0] == "" {
			return nil, invalid("invalid_selection")
		}
		if source[0] != a.authority("activity") {
			return nil, &problem{http.StatusConflict, "activity_source_changed"}
		}
	}
	return a, nil
}

func accountTransactions(s *scope, r *http.Request) (any, error) {
	a, err := s.activityAccount(r)
	if err != nil {
		return nil, err
	}
	offset, err := pageNumber(s.query, "offset", 0)
	if err != nil {
		return nil, err
	}
	var limit *int
	if s.query.Has("limit") {
		n, err := pageNumber(s.query, "limit", 0)
		if err != nil || n < 1 || n > 500 {
			return nil, invalid("invalid_selection")
		}
		limit = &n
	}
	return s.activityFor([]*account{a}, "0001-01-01", s.today, activityFilter{limit: limit, offset: offset})
}

// Suggest familiar spellings without loading an account's full history.
// A deliberately cleared category takes precedence over rule and source.
func accountCategories(s *scope, r *http.Request) (any, error) {
	a, err := s.account(chi.URLParam(r, "accountId"))
	if err != nil {
		return nil, err
	}
	source := a.authority("activity")
	if source == "" {
		return nil, invalid("activity_unsupported")
	}
	rows, err := s.tx.Query(s.ctx, `WITH labels AS (
		SELECT COALESCE(t.correction->>'category', NULLIF(t.rule_result->>'category',''), r.data->>'category') AS category
		FROM pennyos.activity t JOIN pennyos.activity_revisions r
			ON (r.workspace_id,r.entry_id,r.revision)=(t.workspace_id,t.id,t.revision)
		WHERE t.workspace_id=$1::uuid AND t.account_id=$2::uuid AND t.source_id=$3::uuid AND t.removed_at IS NULL
		UNION ALL
		SELECT part->>'category' FROM pennyos.activity t CROSS JOIN LATERAL jsonb_array_elements(t.split_plan->'parts') part
		WHERE t.workspace_id=$1::uuid AND t.account_id=$2::uuid AND t.source_id=$3::uuid AND t.removed_at IS NULL
		UNION ALL
		SELECT definition->>'category' FROM pennyos.transaction_rules WHERE workspace_id=$1::uuid AND account_id=$2::uuid
	)
	SELECT category FROM labels WHERE category<>'' GROUP BY category ORDER BY count(*) DESC,category LIMIT 50`, s.workspace, a.ID, source)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

func addTransaction(s *scope, r *http.Request) (any, error) {
	a, err := s.activityAccount(r)
	if err != nil {
		return nil, err
	}
	input, err := read[struct {
		entryData
		Details *transactionAnnotations `json:"details"`
	}](r)
	if err != nil {
		return nil, err
	}
	if input.Details != nil {
		if err = input.Details.normalize(); err != nil {
			return nil, err
		}
	}
	src := a.authority("activity")
	if src == "" {
		return nil, invalid("activity_unsupported")
	}
	row := importRow{Original: sourceEntry{entryData: input.entryData}, Entry: input.entryData}
	if msg := row.Entry.normalize(a.Currency, s.today); msg != "" {
		return nil, invalid("invalid_transaction")
	}
	rows := []importRow{row}
	if err = s.plan(a.ID, src, rows); err != nil {
		return nil, err
	}
	if rows[0].Action == "error" {
		return nil, &problem{http.StatusConflict, "transaction_removed"}
	}
	if rows[0].Action == "update" {
		return nil, conflict
	}
	rules, err := s.rules([]string{a.ID})
	if err != nil {
		return nil, err
	}
	rules.suggest(rows, "manual")
	if err = s.persistRows(a, src, "", rows); err != nil {
		return nil, err
	}
	// A retry must never overwrite annotations saved after the first insert.
	if input.Details != nil && rows[0].Action == "insert" {
		_, err = s.tx.Exec(s.ctx, `UPDATE pennyos.activity SET details=$5 WHERE workspace_id=$1::uuid
			AND account_id=$2::uuid AND source_id=$3::uuid AND external_id=$4`,
			s.workspace, a.ID, src, row.Entry.ExternalID, input.Details)
		if err != nil {
			return nil, err
		}
	}
	var id string
	err = s.tx.QueryRow(s.ctx, `SELECT id::text FROM pennyos.activity WHERE workspace_id=$1::uuid
        AND account_id=$2::uuid AND source_id=$3::uuid AND external_id=$4`, s.workspace, a.ID, src, row.Entry.ExternalID).Scan(&id)
	return map[string]string{"id": id}, err
}

func scanTransaction(row pgx.Row) (transaction, error) {
	var e transaction
	var correction *classification
	err := row.Scan(&e.ID, &e.AccountID, &e.SourceID, &e.Revision, &e.ImportID, &e.ObservedAt, &e.Entry,
		&correction, &e.Rule, &e.Details, &e.DetailVersion, &e.Split)
	if err != nil {
		return e, err
	}
	e.Entry.classification = e.Entry.classified(e.Rule, correction)
	e.Corrected = correction != nil
	e.ReviewKey = e.reviewKey()
	e.applyDetails()
	if p := e.Split; p != nil {
		p.review(e.Entry)
	}
	return e, nil
}

func (s *scope) transaction(id string) (transaction, error) {
	return s.transactionInState(id, false)
}

func (s *scope) transactionInState(id string, removed bool) (transaction, error) {
	e, err := scanTransaction(s.tx.QueryRow(s.ctx, `SELECT t.id::text,t.account_id::text,t.source_id::text,t.revision,
        COALESCE(r.import_id::text,''),r.observed_at,r.data,t.correction,t.rule_result,t.details,t.detail_version,t.split_plan
        FROM pennyos.activity t JOIN pennyos.activity_revisions r
        ON r.workspace_id=t.workspace_id AND r.entry_id=t.id AND r.revision=t.revision
        WHERE t.workspace_id=$1::uuid AND t.id::text=$2 AND (t.removed_at IS NOT NULL)=$3`, s.workspace, id, removed))
	if err != nil {
		return e, err
	}
	a, err := s.account(e.AccountID)
	if err != nil {
		return e, err
	}
	if a.authority("activity") != e.SourceID {
		return e, missing
	}
	if a.Included {
		if k, ok := e.recurringKey(); ok {
			e.RecurringMatch = k.match
		}
	}
	rows, err := s.tx.Query(s.ctx, `SELECT revision,COALESCE(import_id::text,''),observed_at,original
        FROM pennyos.activity_revisions WHERE workspace_id=$1::uuid AND entry_id=$2::uuid ORDER BY revision DESC`, s.workspace, e.ID)
	if err != nil {
		return e, err
	}
	defer rows.Close()
	for rows.Next() {
		var previous revision
		if err = rows.Scan(&previous.Revision, &previous.ImportID, &previous.ObservedAt, &previous.Original); err != nil {
			return e, err
		}
		e.History = append(e.History, previous)
	}
	return e, rows.Err()
}

func getTransaction(s *scope, r *http.Request) (any, error) {
	return s.transaction(chi.URLParam(r, "entryId"))
}

// Corrections and rules can change without adding a source revision.
// Compare the classification the user reviewed as well as the revision.
type reviewedClassification struct {
	classification
	Revision  int  `json:"revision"`
	Corrected bool `json:"corrected"`
}

func correctTransaction(s *scope, r *http.Request) (any, error) {
	e, err := s.transaction(chi.URLParam(r, "entryId"))
	if err != nil {
		return nil, err
	}
	input, err := read[struct {
		Reset      bool                    `json:"reset"`
		Correction *classification         `json:"correction"`
		Previous   *reviewedClassification `json:"previous"`
		ReviewKey  string                  `json:"reviewKey"`
		Reviewed   *bool                   `json:"reviewed"`
	}](r)
	if err != nil || input.Reset == (input.Correction != nil) {
		return nil, invalid("invalid_classification")
	}
	if input.Reviewed != nil && input.ReviewKey == "" {
		return nil, invalid("invalid_request")
	}
	if (input.ReviewKey != "" && input.ReviewKey != e.ReviewKey) ||
		(input.Previous != nil && *input.Previous != (reviewedClassification{e.Entry.classification, e.Revision, e.Corrected})) {
		return nil, &problem{http.StatusConflict, "transaction_changed"}
	}
	if e.Split != nil {
		return nil, invalid("split_in_use")
	}
	if c := input.Correction; c != nil && (c.normalize() != "" || e.Entry.Basis != nil && c.Kind != "sale") {
		return nil, invalid("invalid_classification")
	}
	// A combined save must protect the annotations as well as the classification.
	// Ordinary classification edits leave the detail version alone.
	var details *transactionDetails
	if input.Reviewed != nil {
		details = &e.Details
		details.Reviewed = *input.Reviewed
	}
	_, err = s.tx.Exec(s.ctx, `UPDATE pennyos.activity SET correction=$1,
		details=COALESCE($4::jsonb,details),
		detail_version=detail_version+($4::jsonb IS NOT NULL)::int,
		rule_result=CASE WHEN $1::jsonb IS NOT NULL AND rule_result ?| ARRAY['tags','rename','ignore'] THEN rule_result END
        WHERE workspace_id=$2::uuid AND id=$3::uuid`,
		input.Correction, s.workspace, e.ID, details)
	if err != nil {
		return nil, err
	}
	return s.transaction(e.ID)
}
