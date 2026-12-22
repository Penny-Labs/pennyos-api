package finance

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

type importInput struct {
	open     func() io.Reader
	prior    func([]string) (map[string]int, error)
	UploadID string      `json:"uploadId,omitempty"`
	SourceID string      `json:"sourceId"`
	CSV      string      `json:"csv,omitempty"`
	Format   csvFormat   `json:"format"`
	Mapping  *csvMapping `json:"mapping,omitempty"`
}

type csvIssue struct {
	Line    int    `json:"line"`
	Message string `json:"message"`
}

type csvInspection struct {
	ColumnKey    string        `json:"columnKey,omitempty"`
	Format       csvFormat     `json:"format"`
	Columns      []csvColumn   `json:"columns"`
	Standard     bool          `json:"standard"`
	Mapping      csvMapping    `json:"mapping"`
	Types        []csvKindRule `json:"types,omitempty"`
	Accounts     []string      `json:"accounts"`
	Skipped      int           `json:"skipped"`
	Total        int           `json:"total"`
	Failed       int           `json:"failed"`
	Unclassified int           `json:"unclassified"`
	Issues       []csvIssue    `json:"issues,omitempty"`
	Samples      []importRow   `json:"samples"`
}

func (p *csvIssue) Error() string { return p.Message }

// Both inspection and preview run these passes against the same immutable
// input. Only a batch of mapped rows is handed to the caller at a time.
const importBatchSize = 128

func (input importInput) stream(currency, today string, emit func([]importRow) error) (csvInspection, error) {
	check := csvInspection{Format: input.Format, Columns: []csvColumn{}, Accounts: []string{}}
	table := csvTable{csvInspection: &check, open: input.open}
	if table.open == nil {
		table.open = func() io.Reader { return strings.NewReader(input.CSV) }
	}
	kinds, err := table.configure(input.Mapping, currency)
	if err != nil {
		var issue *csvIssue
		if errors.As(err, &issue) {
			return check, emit(invalidCSV(issue.Line, issue.Message))
		}
		return check, err
	}
	m := check.Mapping
	occurrences := map[string]int{}
	rows := make([]importRow, 0, importBatchSize)
	flush := func() error {
		if input.prior != nil {
			keys := make([]string, 0, len(rows))
			for i := range rows {
				if rows[i].Error == "" {
					keys = append(keys, rows[i].Entry.ExternalID)
				}
			}
			previous, err := input.prior(keys)
			if err != nil {
				return err
			}
			occurrences = previous
		}
		for i := range rows {
			row := &rows[i]
			if row.Error == "" {
				key := row.Entry.ExternalID
				occurrences[key]++
				if m.ExternalID == 0 {
					row.Entry.ExternalID = key + "-" + strconv.Itoa(occurrences[key])
				} else if occurrences[key] > 1 {
					row.Error = "Each transaction ID must be unique. Choose another ID column or generate IDs."
				}
			}
			if row.Error != "" {
				row.Action = "error"
			}
		}
		if err := emit(rows); err != nil {
			return err
		}
		rows = rows[:0]
		return nil
	}
	err = table.scan(func(record csvRecord) error {
		if record.problem == "" && m.Account != 0 && strings.TrimSpace(record.cell(m.Account)) != m.AccountValue {
			return nil
		}
		row := importRow{Line: record.line, Action: "ready", Error: record.problem}
		if row.Error == "" {
			row.Original = m.original(record)
			row.Entry = row.Original.entryData
			if !check.Standard || input.Mapping != nil {
				row.Error = m.convert(&row, currency, kinds)
			}
		}
		if row.Error == "" {
			if m.ExternalID == 0 {
				row.Entry.ExternalID = generatedKey(row.Entry)
			}
			row.Error = row.Entry.normalize(currency, today)
		}
		rows = append(rows, row)
		if len(rows) == importBatchSize {
			return flush()
		}
		return nil
	})
	if err == nil && len(rows) > 0 {
		err = flush()
	}
	return check, err
}

func (t *csvTable) configure(mapping *csvMapping, currency string) (map[string]string, error) {
	if err := t.detect(); err != nil {
		return nil, err
	}
	var firstProblem *csvIssue
	typeColumn := 0
	directionOnly := true
	valid := false
	err := t.scan(func(row csvRecord) error {
		if row.problem != "" {
			if firstProblem == nil {
				firstProblem = &csvIssue{row.line, row.problem}
			}
			return nil
		}
		if !valid && mapping == nil {
			for i, col := range t.Columns {
				if columnRole(col.Label) == "type" {
					typeColumn = i + 1
					break
				}
			}
		}
		valid = true
		t.example(row)
		if typeColumn != 0 && direction(row.cell(typeColumn), "", "") == 0 {
			directionOnly = false
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if !valid && firstProblem != nil && len(t.Columns) == 0 {
		return nil, firstProblem
	}
	if mapping == nil {
		t.Mapping = suggestMapping(t.Columns, valid && directionOnly, currency)
	} else {
		t.Mapping = *mapping
	}
	m := &t.Mapping
	if problem := m.validate(t.Columns, currency); problem != "" {
		if !valid && firstProblem != nil {
			return nil, firstProblem
		}
		return nil, &csvIssue{t.Format.FirstLine, problem}
	}
	return t.infer(currency)
}

// Keep only the evidence needed to infer dates, amounts and statement types.
// A malformed row is always reported even when filtering another account.
func (t *csvTable) infer(currency string) (map[string]string, error) {
	m := &t.Mapping
	overrides, problem := m.kindOverrides()
	if problem != "" {
		return nil, &csvIssue{t.Format.FirstLine, problem}
	}
	declared := m.Kind != 0 && columnRole(t.Columns[m.Kind-1].Label) == "kind"
	kinds := map[string]string{}
	accounts := map[string]bool{}
	var dates dateEvidence
	var decimals decimalEvidence
	if m.Account != 0 && m.AccountValue != "" {
		for i := range t.Columns {
			t.Columns[i].Example = ""
		}
	}
	err := t.scan(func(r csvRecord) error {
		if r.problem != "" {
			return nil
		}
		if m.Account != 0 {
			value := strings.TrimSpace(r.cell(m.Account))
			if value == "" {
				return &csvIssue{t.Format.FirstLine, fmt.Sprintf("The account is blank on line %d. Check the account column.", r.line)}
			}
			if !accounts[value] {
				value = strings.Clone(value)
				t.Accounts = append(t.Accounts, value)
				accounts[value] = true
			}
			if m.AccountValue != "" && value != m.AccountValue {
				t.Skipped++
				return nil
			}
			if m.AccountValue != "" {
				t.example(r)
			}
		}
		if m.Kind != 0 {
			value := strings.TrimSpace(r.cell(m.Kind))
			if _, seen := kinds[value]; !seen && value != "" {
				value = strings.Clone(value)
				kind := statementKind(value, declared, overrides)
				kinds[value] = kind
				t.Types = append(t.Types, csvKindRule{Value: value, Kind: kind})
			}
		}
		if m.DateOrder == "" {
			dates.observe(r.cell(m.Date))
		}
		if m.DecimalMark == "" && !m.MinorUnits {
			for _, col := range []int{m.Amount, m.Debit, m.Credit, m.Basis} {
				if col != 0 {
					decimals.observe(r.cell(col), currency)
				}
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if m.Account != 0 {
		if len(t.Accounts) == 1 && m.AccountValue == "" {
			m.AccountValue = t.Accounts[0]
		}
		if !accounts[m.AccountValue] {
			t.Types = nil
			return nil, &csvIssue{t.Format.FirstLine, "Select which account in the file belongs to this destination."}
		}
	}
	if m.DateOrder == "" {
		m.DateOrder = dates.order(t.Columns[m.Date-1].Label)
	}
	if m.DecimalMark == "" && !m.MinorUnits {
		m.DecimalMark = decimals.mark()
	}
	return kinds, nil
}

func (m csvMapping) original(r csvRecord) sourceEntry {
	raw := sourceEntry{
		entryData: entryData{
			ExternalID: r.cell(m.ExternalID), Date: r.cell(m.Date), Description: r.cell(m.Description),
			Amount: r.cell(m.Amount), Currency: r.cell(m.Currency),
			classification: classification{Kind: r.cell(m.Kind), Category: r.cell(m.Category), Reference: r.cell(m.Reference)},
		},
		Memo: r.cell(m.Memo), Debit: r.cell(m.Debit), Credit: r.cell(m.Credit), Direction: r.cell(m.Direction),
	}
	if s := r.cell(m.Basis); s != "" {
		raw.Basis = &s
	}
	return raw
}

func (m csvMapping) convert(row *importRow, currency string, kinds map[string]string) string {
	raw, e := row.Original, &row.Entry
	e.Date = statementDate(raw.Date, m.DateOrder)
	if e.Date == "" {
		return "Check the date and choose the date order. For example, 04/05 can mean April 5 or May 4."
	}
	e.Description = strings.Join(strings.Fields(raw.Description+" "+raw.Memo), " ")
	if e.Description == "" {
		e.Description = strings.TrimSpace(m.FallbackDescription)
	}
	if m.Currency != 0 && !matchesCurrency(raw.Currency, currency) {
		return "Use the selected account currency (" + currency + ")."
	}
	e.Currency = currency
	amount, problem := m.signedAmount(raw, currency)
	if problem != "" {
		return problem
	}
	e.Amount = amount
	e.Kind = kinds[strings.TrimSpace(raw.Kind)]
	if e.Kind == "" {
		e.Kind = m.fallbackKind(amount)
	}
	if raw.Basis != nil && strings.TrimSpace(*raw.Basis) != "" {
		value, problem := statementMoney(*raw.Basis, currency, m.DecimalMark, m.MinorUnits)
		if problem != "" {
			return "Check the cost basis. " + problem
		}
		e.Basis = &value
	}
	return ""
}

// Statement type labels are institution-specific. For example, a card
// "Sale" can be a purchase. Require an explicit choice for investment and
// ownership terms outside a designated PennyOS classification column.
func (m csvMapping) kindOverrides() (map[string]string, string) {
	overrides := map[string]string{}
	for _, rule := range m.KindRules {
		value := strings.TrimSpace(rule.Value)
		kind := classification{Kind: rule.Kind}
		if _, duplicate := overrides[value]; duplicate || value == "" || rule.Kind != "" && kind.normalize() != "" {
			return nil, "Choose one classification per statement label."
		}
		overrides[value] = kind.Kind
	}
	return overrides, ""
}

func statementKind(value string, declared bool, overrides map[string]string) string {
	if kind, ok := overrides[value]; ok {
		return kind
	}
	kind := strings.ToLower(strings.Join(strings.Fields(strings.ReplaceAll(value, "-", " ")), "_"))
	class := classification{Kind: kind}
	if class.normalize() != "" {
		return ""
	}
	if !declared {
		switch kind {
		case "sale", "buy", "deposit", "withdrawal", "reinvestment", "distribution", "owner_contribution", "owner_withdrawal":
			return ""
		}
	}
	return kind
}

func (m csvMapping) fallbackKind(amount string) string {
	switch m.DefaultKind {
	case "":
		return "unclassified"
	case "by_sign":
		if amount == "0.00" {
			return "unclassified"
		}
		if strings.HasPrefix(amount, "-") {
			return "expense"
		}
		return "income"
	default:
		return m.DefaultKind
	}
}

// The occurrence number keeps identical purchases distinct within one file.
// No row number or filename enters the key, so overlapping statements can
// still match. A bank ID is preferable because it survives amount changes.
func generatedKey(e entryData) string {
	key := strings.Join([]string{e.Date, e.Description, e.Amount, e.Currency, strings.TrimSpace(e.Reference)}, "\x00")
	hash := sha256.Sum256([]byte(key))
	return fmt.Sprintf("csv-%x", hash)
}
