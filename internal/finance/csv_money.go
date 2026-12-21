package finance

import (
	"regexp"
	"strings"
)

// Separate the numeric part before interpreting signs and currency. A bank's
// running balance, a symbol for another currency or malformed punctuation must
// never become extra digits in the amount.
var (
	amountParts = regexp.MustCompile(`^([A-Z$£€ +\-]*)([0-9.,][0-9., ']*)([A-Z$£€ +\-]*)$`)
	moneyMarks  = strings.NewReplacer("−", "-", "’", "'", "\u00a0", " ", "\u202f", " ")
)

func digits(s string) bool {
	return s != "" && strings.Trim(s, "0123456789") == ""
}

func matchesCurrency(s, currency string) bool {
	switch strings.ToUpper(strings.TrimSpace(s)) {
	case "$":
		return currency == "USD" || currency == "CAD" || currency == "AUD"
	case "US$":
		return currency == "USD"
	case "CA$", "C$":
		return currency == "CAD"
	case "AU$", "A$":
		return currency == "AUD"
	case "€":
		return currency == "EUR"
	case "£":
		return currency == "GBP"
	default:
		return strings.ToUpper(strings.TrimSpace(s)) == currency
	}
}

func moneyParts(raw, currency string) (number string, negative bool, problem string) {
	s := moneyMarks.Replace(strings.ToUpper(strings.TrimSpace(raw)))
	if strings.HasPrefix(s, "(") && strings.HasSuffix(s, ")") {
		negative = true
		s = s[1 : len(s)-1]
	}
	parts := amountParts.FindStringSubmatch(s)
	if parts == nil {
		return "", false, "Check the amount and its currency."
	}
	signed := negative
	for _, side := range []string{parts[1], parts[3]} {
		side = strings.ReplaceAll(side, " ", "")
		for _, marker := range []string{"+", "-", "CR", "DR"} {
			if !strings.HasPrefix(side, marker) && !strings.HasSuffix(side, marker) {
				continue
			}
			if signed {
				return "", false, "Use only one sign or debit or credit marker per amount."
			}
			signed = true
			negative = marker == "-" || marker == "DR"
			side = strings.Replace(side, marker, "", 1)
		}
		if side != "" && !matchesCurrency(side, currency) {
			return "", false, "Use the selected account currency (" + currency + ")."
		}
	}
	return strings.TrimSpace(parts[2]), negative, ""
}

// A single separator before three digits could be grouping or extra precision.
// Only infer a decimal mark from unambiguous cents elsewhere in the statement.
func inferDecimal(records []csvRecord, columns []int, currency string) string {
	mark := ""
	for _, row := range records {
		for _, col := range columns {
			if col == 0 {
				continue
			}
			s, _, _ := moneyParts(row.cell(col), currency)
			i := strings.LastIndexAny(s, ".,")
			if i < 0 || len(s)-i > 3 || !digits(s[i+1:]) {
				continue
			}
			if mark != "" && mark != s[i:i+1] {
				return ""
			}
			mark = s[i : i+1]
		}
	}
	return mark
}

func ungroup(whole string) string {
	i := strings.IndexAny(whole, "., '")
	if i < 0 {
		return whole
	}
	parts := strings.Split(whole, whole[i:i+1])
	if !digits(parts[0]) || len(parts[0]) > 3 {
		return ""
	}
	for _, group := range parts[1:] {
		if len(group) != 3 || !digits(group) {
			return ""
		}
	}
	return strings.Join(parts, "")
}

func statementMoney(raw, currency, mark string, minor bool) (string, string) {
	const invalid = "Check the decimal mark and digit groups. Use at most two decimal places."
	number, negative, problem := moneyParts(raw, currency)
	if problem != "" {
		return "", problem
	}
	if minor {
		if !digits(number) {
			return "", "Use a whole number of cents or switch to currency units."
		}
		number = "00" + number
		number = strings.TrimLeft(number[:len(number)-2], "0") + "." + number[len(number)-2:]
		mark = "."
	}
	if mark == "" {
		if i := strings.LastIndexAny(number, ".,"); i >= 0 {
			if len(number)-i == 4 {
				return "", "Choose a decimal mark to distinguish thousands from fractional digits."
			}
			mark = number[i : i+1]
		} else {
			mark = "."
		}
	}
	whole, fraction, found := strings.Cut(number, mark)
	if found && (!digits(fraction) || len(fraction) > 2) {
		return "", invalid
	}
	if whole == "" && found {
		whole = "0"
	}
	value := ungroup(whole)
	if value == "" {
		return "", invalid
	}
	if found {
		value += "." + fraction
	}
	if negative {
		value = "-" + value
	}
	if normalizeCash(&value, true) != nil {
		return "", "Use at most 16 whole digits and two decimal places."
	}
	return value, ""
}

func direction(value, inflow, outflow string) int {
	s := strings.TrimSpace(value)
	switch {
	case s == "":
		return 0
	case strings.EqualFold(s, strings.TrimSpace(inflow)):
		return 1
	case strings.EqualFold(s, strings.TrimSpace(outflow)):
		return -1
	}
	switch strings.ToLower(s) {
	case "credit", "cr", "c", "in", "inflow", "deposit", "money in", "paid in", "+", "crédit", "crédito", "haben":
		return 1
	case "debit", "dr", "d", "out", "outflow", "withdrawal", "money out", "paid out", "-", "débit", "débito", "soll":
		return -1
	}
	return 0
}

func (m csvMapping) signedAmount(raw sourceEntry, currency string) (string, string) {
	parse := func(s string) (string, string) {
		return statementMoney(s, currency, m.DecimalMark, m.MinorUnits)
	}
	if m.Amount != 0 {
		value, err := parse(raw.Amount)
		if err != "" {
			return "", err
		}
		if m.Direction != 0 {
			switch direction(raw.Direction, m.InflowValue, m.OutflowValue) {
			case 0:
				return "", "Choose the labels that mean money in and money out."
			case -1:
				return negativeAmount(value), ""
			case 1:
				if strings.HasPrefix(value, "-") {
					return "", "A negative amount conflicts with the money in label."
				}
			}
		}
		if m.Invert {
			if strings.HasPrefix(value, "-") {
				return value[1:], ""
			}
			return negativeAmount(value), ""
		}
		return value, ""
	}

	// Banks use either blanks or zeroes on the unused side. A negative
	// debit is already signed. Two nonzero values cannot be netted safely.
	split := func(s string) (string, string) {
		switch strings.TrimSpace(s) {
		case "", "-", "—":
			return "", ""
		}
		return parse(s)
	}
	debit, err := split(raw.Debit)
	if err != "" {
		return "", "Check money out. " + err
	}
	credit, err := split(raw.Credit)
	if err != "" {
		return "", "Check money in. " + err
	}
	switch {
	case debit == "" && credit == "":
		return "", "Enter a value for money out or money in."
	case debit != "" && debit != "0.00" && credit != "" && credit != "0.00":
		return "", "Both money out and money in have a value. Use one per transaction."
	case strings.HasPrefix(credit, "-"):
		return "", "A negative amount conflicts with the money in column."
	case debit != "" && debit != "0.00":
		return negativeAmount(debit), ""
	case credit != "":
		return credit, ""
	default:
		return debit, ""
	}
}

func negativeAmount(value string) string {
	if value == "0.00" || strings.HasPrefix(value, "-") {
		return value
	}
	return "-" + value
}
