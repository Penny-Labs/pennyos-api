package finance

import "testing"

func TestCSVStatementValues(t *testing.T) {
	for _, tc := range []struct{ raw, currency, mark, want string }{
		{"CHF 1’200.09", "CHF", "", "1200.09"},
		{"$9,007,199,254,740,993.45", "USD", "", "9007199254740993.45"},
		{"£3\u202f405,30 DR", "GBP", "", "-3405.30"},
		{"US$ -0.99", "USD", "", "-0.99"},
		{"(C$123.04)", "CAD", "", "-123.04"},
		{"−23,34 €", "EUR", "", "-23.34"},
		{"A$ .4", "AUD", "", "0.40"},
		{"1,234", "USD", ".", "1234.00"},
		{"1.234", "EUR", ",", "1234.00"},
		{"1,234", "USD", "", ""},
		{"12.333", "USD", ".", ""},
		{"1,23,4.00", "USD", ".", ""},
		{"1.2.3", "USD", "", ""},
		{"(−1.23)", "USD", "", ""},
		{"€100", "USD", "", ""},
		{"-$-5", "USD", "", ""},
		{"1e9", "USD", "", ""},
		{"000,02", "USD", "", "0.02"},
	} {
		got, msg := statementMoney(tc.raw, tc.currency, tc.mark, false)
		if got != tc.want || (msg == "") != (tc.want != "") {
			t.Errorf("%q got %q (%s), want %q", tc.raw, got, msg, tc.want)
		}
	}
	for _, tc := range []struct{ raw, order, want string }{
		{"2026-04-01T16:57:53.110Z", "", "2026-04-01"},
		{"20260405", "", "2026-04-05"},
		{"04/05/26", "", ""},
		{"04/05/26", "dmy", "2026-05-04"},
		{"04/05/26", "mdy", "2026-04-05"},
		{"04.30.2026", "", "2026-04-30"},
		{"25 Feb 2026", "", "2026-02-25"},
		{"2025-02-29", "", ""},
		{"31/04/2026", "dmy", ""},
		{"61", "excel", "1900-03-01"},
		{"60", "excel", ""},
		{"1704067200", "unix", "2024-01-01"},
		{"1704067200000", "unix_ms", "2024-01-01"},
	} {
		if got := statementDate(tc.raw, tc.order); got != tc.want {
			t.Errorf("%q as %s got %q, want %q", tc.raw, tc.order, got, tc.want)
		}
	}
}
