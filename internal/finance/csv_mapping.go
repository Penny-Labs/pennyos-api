package finance

import (
	"slices"
	"strings"
	"unicode"

	"golang.org/x/text/currency"
)

type csvKindRule struct {
	Value string `json:"value"`
	Kind  string `json:"kind"`
}

// Positions are one-based so even unnamed or duplicate columns are selectable.
// Zero leaves a field unmapped. An explicit map replaces all suggestions.
type csvMapping struct {
	Date                int           `json:"date"`
	Description         int           `json:"description"`
	Memo                int           `json:"memo"`
	Amount              int           `json:"amount"`
	Debit               int           `json:"debit"`
	Credit              int           `json:"credit"`
	Direction           int           `json:"direction"`
	Currency            int           `json:"currency"`
	ExternalID          int           `json:"externalId"`
	Category            int           `json:"category"`
	Kind                int           `json:"kind"`
	Reference           int           `json:"reference"`
	Basis               int           `json:"basis"`
	Account             int           `json:"account"`
	AccountValue        string        `json:"accountValue"`
	DateOrder           string        `json:"dateOrder"`
	DecimalMark         string        `json:"decimalMark"`
	Invert              bool          `json:"invert"`
	MinorUnits          bool          `json:"minorUnits"`
	InflowValue         string        `json:"inflowValue"`
	OutflowValue        string        `json:"outflowValue"`
	KindRules           []csvKindRule `json:"kindRules,omitempty"`
	DefaultKind         string        `json:"defaultKind"`
	FallbackDescription string        `json:"fallbackDescription"`
}

func (m csvMapping) validate(columns []csvColumn, currency string) string {
	// A bank type can identify both the sign and the classification.
	kindColumn := m.Kind
	if m.Direction == kindColumn {
		kindColumn = 0
	}
	used := map[int]bool{}
	for _, col := range []int{m.Date, m.Description, m.Memo, m.Amount, m.Debit, m.Credit, m.Direction, m.Currency,
		m.ExternalID, m.Category, kindColumn, m.Reference, m.Basis, m.Account} {
		if col == 0 {
			continue
		}
		if col < 1 || col > len(columns) {
			return "Choose columns from this file."
		}
		if used[col] {
			return "Choose a different column for each field."
		}
		used[col] = true
	}
	switch {
	case m.FallbackDescription != "" && !validText(m.FallbackDescription, 240):
		return "Use a fallback description of up to 240 characters on one line."
	case m.Date == 0:
		return "Choose a transaction date column."
	case m.Description == 0 && m.Memo == 0 && strings.TrimSpace(m.FallbackDescription) == "":
		return "Choose a description column or provide a fallback description."
	case (m.Amount != 0) == (m.Debit != 0 || m.Credit != 0):
		return "Choose one amount column or separate money out and money in columns."
	case m.Amount == 0 && (m.Invert || m.Direction != 0), m.Direction != 0 && m.Invert:
		return "Use only one method to set the sign of a transaction."
	case m.InflowValue != "" && strings.EqualFold(strings.TrimSpace(m.InflowValue), strings.TrimSpace(m.OutflowValue)):
		return "Use different labels for money in and money out."
	case !slices.Contains([]string{"", "mdy", "dmy", "ymd", "excel", "unix", "unix_ms"}, m.DateOrder):
		return "Choose a supported date order."
	case m.DecimalMark != "" && m.DecimalMark != "." && m.DecimalMark != ",":
		return "Choose a period or comma for the decimal mark."
	case len(m.KindRules) > maxRows || m.Kind == 0 && len(m.KindRules) != 0:
		return "Choose the classification column for your labels."
	case m.Account == 0 && m.AccountValue != "":
		return "Choose the column that identifies the account."
	}
	for _, col := range []int{m.Amount, m.Debit, m.Credit, m.Basis} {
		if col == 0 {
			continue
		}
		if _, unit := columnCurrency(columns[col-1].Label); unit != "" && !matchesCurrency(unit, currency) {
			return "The column currency differs from the account. Choose an amount in " + currency + "."
		}
	}
	if kind := m.DefaultKind; kind != "" && kind != "by_sign" {
		value := classification{Kind: kind}
		return value.normalize()
	}
	return ""
}

func csvKey(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsDigit(r) || unicode.IsLetter(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, s)
}

// Currency is often specified once in a column title, e.g. "Debit (GBP)".
// Keep the unit available for verification even if the column was mapped by hand.
func columnCurrency(label string) (name, unit string) {
	parts := strings.FieldsFunc(label, func(r rune) bool {
		return unicode.IsSpace(r) || strings.ContainsRune("[]()_-/:", r)
	})
	if n := len(parts); n > 0 {
		if isCurrencyUnit(parts[n-1]) {
			return strings.Join(parts[:n-1], " "), parts[n-1]
		}
		if isCurrencyUnit(parts[0]) {
			return strings.Join(parts[1:], " "), parts[0]
		}
	}
	return label, ""
}

func isCurrencyUnit(value string) bool {
	switch strings.ToUpper(value) {
	case "$", "US$", "C$", "CA$", "A$", "AU$", "€", "£":
		return true
	}
	if len(value) != 3 {
		return false
	}
	_, err := currency.ParseISO(value)
	return err == nil
}

func columnRole(label string) string {
	name, _ := columnCurrency(label)
	key := csvKey(name)
	switch key {
	case "date", "datemmddyyyy", "dateddmmyyyy", "dateyyyymmdd", "transactiondate", "transdate", "txndate", "datetime", "transactiondatetime", "timestamp",
		"effective", "effectivedate", "valuedate", "completeddate", "starteddate", "createdat", "datum", "fecha", "data", "dateoperation", "datedoperation":
		return "date"
	case "posteddate", "postingdate", "postdate", "dateposted", "bookeddate", "bookingdate", "posted", "buchungstag":
		return "posted"
	case "description", "merchantdescription", "payeeanddescription", "transactiondescription", "description1", "transdescription", "narrative", "narration", "details", "transactiondetails",
		"particulars", "libellé", "libelle", "descripcion", "descripción", "concepto", "verwendungszweck":
		return "description"
	case "name", "payee", "payeename", "merchant", "merchantname", "vendor", "counterparty", "beneficiary", "recipient", "payor", "payer":
		return "payee"
	case "notes", "note", "memo", "description2", "remarks", "additionalinfo", "extendeddetails":
		return "memo"
	case "amount", "amountin", "value", "transactionamount", "transactionamountin", "signedamount", "amountinlocalcurrency", "amountinbasecurrency", "transamount", "txnamt", "amt", "sum", "netamount", "net", "grossamount", "amountinaccountcurrency", "billingamount",
		"montant", "importe", "betrag", "valor", "importo", "bedrag":
		return "amount"
	case "amountcents", "amountincents", "amountminorunits", "cents":
		return "cents"
	case "debit", "debits", "debitamount", "debitamt", "amountdebit", "debitmoneyout", "debitwithdrawal", "withdrawal", "withdrawals", "withdrawalamount", "moneyout", "paidout", "outflow",
		"out", "payments", "charges", "charge", "dr", "débito", "débit", "soll", "cargo", "débitos":
		return "debit"
	case "credit", "credits", "creditamount", "creditamt", "amountcredit", "creditmoneyin", "creditdeposit", "deposit", "deposits", "depositamount", "moneyin", "paidin", "inflow", "in",
		"receipts", "cr", "crédit", "crédito", "haben", "abono", "créditos":
		return "credit"
	case "debitcredit", "creditdebit", "drcr", "crdr", "direction", "debitcreditindicator", "creditdebitindicator", "sign", "inout":
		return "direction"
	case "currency", "currencycode", "ccy", "isocurrency", "accountcurrency", "transactioncurrency", "devise", "moneda", "währung", "moeda":
		return "currency"
	case "id", "externalid", "transactionid", "transactionnumber", "transid", "txnid", "fitid", "uniqueid", "bankid", "entryid", "recordid":
		return "id"
	case "kind", "classification":
		return "kind"
	case "type", "transactiontype", "transtype", "txntype", "action", "tipo", "transactioncode":
		return "type"
	case "category", "categoryname", "transactioncategory", "spendingcategory", "catégorie", "categoria", "categoría":
		return "category"
	case "reference", "ref", "refno", "referencenumber", "transactionreference", "paymentreference", "transferid", "referencia":
		return "reference"
	case "basis", "costbasis", "totalcostbasis":
		return "basis"
	case "account", "accountname", "accountid", "accountnumber", "accountno", "acct", "acctno", "cardnumber", "iban", "compte", "cuenta", "konto":
		return "account"
	case "balance", "runningbalance", "runningbal", "currentbalance", "availablebalance", "ledgerbalance", "closingbalance",
		"checknumber", "checkno", "chequenumber", "chequeno", "check", "cheque", "serialnumber", "cardholder", "address", "city", "postcode", "zipcode",
		"status", "rate", "fee", "fees", "units", "quantity", "price", "exchange", "exchangerate", "saldo", "solde", "time", "tags", "accounttype":
		return "ignore"
	}
	return ""
}

func hasStatementHeader(fields []string) bool {
	date, amount := false, false
	for _, value := range fields {
		switch columnRole(value) {
		case "date", "posted":
			date = true
		case "amount", "cents", "debit", "credit":
			amount = true
		}
	}
	return date && amount
}

func looksLikeData(fields []string) bool {
	for _, s := range fields {
		s = strings.TrimSpace(s)
		if digits(s) || statementDate(s, "mdy") != "" || statementDate(s, "dmy") != "" {
			return true
		}
	}
	return false
}

// Only use contents to fill gaps when a column has a single plausible role.
// Balance, reference and other recognized metadata never enter this fallback.
func sampleRole(s, currency string) string {
	if s == "" || len(s) > 500 {
		return ""
	}
	if statementDate(s, "mdy") != "" || statementDate(s, "dmy") != "" || statementDate(s, "ymd") != "" {
		return "date"
	}
	if isCurrencyUnit(s) {
		return "currency"
	}
	if direction(s, "", "") != 0 {
		return "direction"
	}
	if _, err := statementMoney(s, currency, "", false); err == "" {
		return "amount"
	}
	if strings.IndexFunc(s, unicode.IsLetter) >= 0 {
		return "description"
	}
	return ""
}

func directionColumn(records []csvRecord, position int) bool {
	found := false
	for _, row := range records {
		if row.problem != "" {
			continue
		}
		if direction(row.cell(position), "", "") == 0 {
			return false
		}
		found = true
	}
	return found
}

func suggestMapping(columns []csvColumn, records []csvRecord, currency string) csvMapping {
	known := map[string][]int{}
	inferred := map[string][]int{}
	for i, col := range columns {
		role := columnRole(col.Label)
		if role == "" {
			role = sampleRole(col.Example, currency)
			inferred[role] = append(inferred[role], i+1)
		} else {
			known[role] = append(known[role], i+1)
		}
	}
	choose := func(roles ...string) int {
		for _, source := range []map[string][]int{known, inferred} {
			for _, role := range roles {
				switch choices := source[role]; len(choices) {
				case 0:
					continue
				case 1:
					return choices[0]
				default:
					return 0
				}
			}
		}
		return 0
	}
	m := csvMapping{
		Date:        choose("posted", "date"),
		Description: choose("description", "payee", "memo"),
		Currency:    choose("currency"), ExternalID: choose("id"), Category: choose("category"),
		Kind: choose("kind"), Reference: choose("reference"), Basis: choose("basis"), Account: choose("account"),
	}
	if len(known["debit"])+len(known["credit"]) != 0 && len(known["amount"]) == 0 {
		// A zero on the other side could hide a transaction if we
		// silently dropped one of several possible debit or credit fields.
		if len(known["debit"]) <= 1 && len(known["credit"]) <= 1 {
			m.Debit, m.Credit = choose("debit"), choose("credit")
		}
	} else {
		m.Amount = choose("cents", "amount")
		m.MinorUnits = choose("cents") != 0
		m.Direction = choose("direction")
	}
	if i := choose("type"); i != 0 {
		if m.Amount != 0 && m.Direction == 0 && directionColumn(records, i) {
			m.Direction = i
		} else if m.Kind == 0 {
			m.Kind = i
		}
	}
	return m
}
