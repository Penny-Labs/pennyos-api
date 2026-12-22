package finance

import (
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/shopspring/decimal"
)

var (
	cashPattern  = regexp.MustCompile(`^-?[0-9]{1,16}(\.[0-9]{1,2})?$`)
	unitsPattern = regexp.MustCompile(`^[0-9]{1,16}(\.[0-9]{1,8})?$`)
)

// Cash and units travel as base-ten strings. Reject excess precision rather
// than implicitly rounding a value at a database or browser boundary.
func normalizeCash(raw *string, signed bool) error {
	if raw == nil {
		return nil
	}
	if !cashPattern.MatchString(*raw) {
		return invalid("invalid_amount")
	}
	n := decimal.RequireFromString(*raw)
	if !signed && n.IsNegative() {
		return invalid("negative_amount")
	}
	*raw = n.StringFixed(2)
	return nil
}

func validText(v string, max int) bool {
	return strings.TrimSpace(v) != "" && utf8.RuneCountInString(v) <= max && strings.IndexFunc(v, unicode.IsControl) < 0
}

func supportedCurrency(currency string) bool {
	return slices.Contains([]string{"USD", "CAD", "EUR", "GBP", "AUD", "CHF"}, currency)
}

func validDate(value string) bool {
	_, err := time.Parse(time.DateOnly, value)
	return err == nil && value >= "0001-01-01"
}

func isStale(date, today string) bool {
	cutoff, _ := time.Parse(time.DateOnly, today)
	return date != "" && date < cutoff.AddDate(0, 0, -30).Format(time.DateOnly)
}

func money(n decimal.Decimal) *string {
	v := n.StringFixed(2)
	return &v
}
