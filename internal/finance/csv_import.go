package finance

import (
	"crypto/sha256"
	"fmt"
	"slices"
	"strings"
)

type importInput struct {
	SourceID string      `json:"sourceId"`
	CSV      string      `json:"csv"`
	Format   csvFormat   `json:"format"`
	Mapping  *csvMapping `json:"mapping,omitempty"`
}

type csvIssue struct {
	Line    int    `json:"line"`
	Message string `json:"message"`
}

type csvInspection struct {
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

// Inspection and durable preview use the same decoder. Only the original
// statement and explicit mapping cross the trust boundary, never client-
// supplied normalized entries, IDs for generated rows, or import decisions.
func (input importInput) prepare(currency, today string) (csvInspection, []importRow) {
	check := csvInspection{Format: input.Format, Columns: []csvColumn{}, Accounts: []string{}}
	records := check.readRecords(input.CSV)
	check.examples(records)
	if len(records) == 1 && records[0].problem != "" {
		return check, invalidCSV(records[0].line, records[0].problem)
	}
	if input.Mapping == nil {
		check.Mapping = suggestMapping(check.Columns, records, currency)
	} else {
		check.Mapping = *input.Mapping
	}
	m := &check.Mapping
	if problem := m.validate(check.Columns, currency); problem != "" {
		return check, invalidCSV(check.Format.FirstLine, problem)
	}
	if m.Account != 0 {
		var problem string
		records, problem = check.selectAccount(records)
		if problem != "" {
			return check, invalidCSV(check.Format.FirstLine, problem)
		}
		check.examples(records)
	}
	kinds, problem := check.statementKinds(records)
	if problem != "" {
		return check, invalidCSV(check.Format.FirstLine, problem)
	}
	if m.DateOrder == "" {
		m.DateOrder = inferDateOrder(records, m.Date, check.Columns[m.Date-1].Label)
	}
	if m.DecimalMark == "" && !m.MinorUnits {
		m.DecimalMark = inferDecimal(records, []int{m.Amount, m.Debit, m.Credit, m.Basis}, currency)
	}
	rows := make([]importRow, 0, len(records))
	seen := map[string]bool{}
	occurrences := map[[32]byte]int{}
	for _, record := range records {
		row := importRow{Line: record.line, Action: "ready", Error: record.problem}
		if row.Error == "" {
			row.Original = m.original(record)
			row.Entry = row.Original.entryData
			// Preserve the exact PennyOS template contract for existing clients.
			if !check.Standard || input.Mapping != nil {
				row.Error = m.convert(&row, currency, kinds)
			}
		}
		if row.Error == "" {
			if m.ExternalID == 0 {
				row.Entry.ExternalID = generatedID(row.Entry, occurrences)
			}
			row.Error = row.Entry.normalize(currency, today)
		}
		if row.Error == "" && seen[row.Entry.ExternalID] {
			row.Error = "Each transaction ID must be unique. Choose another ID column or generate IDs."
		}
		if row.Error != "" {
			row.Action = "error"
		} else {
			seen[row.Entry.ExternalID] = true
		}
		rows = append(rows, row)
	}
	return check, rows
}

// One preview always targets one verified source. A malformed record must
// still block the file even if its position in an account column is unknown.
func (c *csvInspection) selectAccount(records []csvRecord) ([]csvRecord, string) {
	m := &c.Mapping
	for _, r := range records {
		if r.problem != "" {
			continue
		}
		value := strings.TrimSpace(r.cell(m.Account))
		if value == "" {
			return nil, fmt.Sprintf("The account is blank on line %d. Check the account column.", r.line)
		}
		if !slices.Contains(c.Accounts, value) {
			c.Accounts = append(c.Accounts, value)
		}
	}
	if len(c.Accounts) == 1 && m.AccountValue == "" {
		m.AccountValue = c.Accounts[0]
	}
	if !slices.Contains(c.Accounts, m.AccountValue) {
		return nil, "Select which account in the file belongs to this destination."
	}
	selected := slices.DeleteFunc(records, func(r csvRecord) bool {
		return r.problem == "" && strings.TrimSpace(r.cell(m.Account)) != m.AccountValue
	})
	c.Skipped = len(records) - len(selected)
	return selected, ""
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
func (c *csvInspection) statementKinds(records []csvRecord) (map[string]string, string) {
	m := c.Mapping
	if m.Kind == 0 {
		return nil, ""
	}
	overrides := map[string]string{}
	for _, rule := range m.KindRules {
		value := strings.TrimSpace(rule.Value)
		kind := classification{Kind: rule.Kind}
		if _, duplicate := overrides[value]; duplicate || value == "" || rule.Kind != "" && kind.normalize() != "" {
			return nil, "Choose one classification per statement label."
		}
		overrides[value] = kind.Kind
	}
	declared := columnRole(c.Columns[m.Kind-1].Label) == "kind"
	kinds := map[string]string{}
	for _, r := range records {
		value := strings.TrimSpace(r.cell(m.Kind))
		if _, seen := kinds[value]; seen || value == "" || r.problem != "" {
			continue
		}
		kind, ok := overrides[value]
		if !ok {
			kind = strings.ToLower(strings.Join(strings.Fields(strings.ReplaceAll(value, "-", " ")), "_"))
			class := classification{Kind: kind}
			if class.normalize() != "" {
				kind = ""
			}
			if !declared {
				switch kind {
				case "sale", "buy", "deposit", "withdrawal", "reinvestment", "distribution", "owner_contribution", "owner_withdrawal":
					kind = ""
				}
			}
		}
		kinds[value] = kind
		c.Types = append(c.Types, csvKindRule{Value: value, Kind: kind})
	}
	return kinds, ""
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
func generatedID(e entryData, occurrences map[[32]byte]int) string {
	key := strings.Join([]string{e.Date, e.Description, e.Amount, e.Currency, strings.TrimSpace(e.Reference)}, "\x00")
	hash := sha256.Sum256([]byte(key))
	occurrences[hash]++
	return fmt.Sprintf("csv-%x-%d", hash, occurrences[hash])
}
