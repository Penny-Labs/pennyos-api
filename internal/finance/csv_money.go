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
