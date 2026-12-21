package finance

import (
	"reflect"
	"strings"
	"testing"
)

const statementToday = "2026-04-30"

func TestCSVStatementFormats(t *testing.T) {
	for _, tc := range []struct {
		name, csv, currency       string
		format                    csvFormat
		mapping                   *csvMapping
		date, description, amount string
		line                      int
	}{
		{
			name:     "Excel separator, banner, localized deposit, quoted newline",
			csv:      "\ufeffsep=;\r\nSaved statement\r\nBuchungstag;Verwendungszweck;Soll;Haben;Währung\r\n23.04.2026;\"Müller;\r\nBonn\";;1.234,50 €;eur\r\n",
			currency: "EUR", date: "2026-04-23", description: "Müller; Bonn", amount: "1234.50", line: 4,
		},
		{
			name:     "currencies in headings, delimited preamble and extra empty cells",
			csv:      "Report,Summary\nBank,Statement\nPosting Date,Payee,Debit (GBP),Credit GBP,Running Balance\n2026-04-06,Market,15.00,,400.00,\n",
			currency: "GBP", date: "2026-04-06", description: "Market", amount: "-15.00", line: 4,
		},
		{
			name: "alternate layout with template labels and padded raw values",
			csv:  strings.ReplaceAll(csvHeader, ",", ";") + "\nq;19/04/2026; Store  ;12,30;USD;unclassified;Food;;",
			date: "2026-04-19", description: "Store", amount: "12.30", line: 2,
		},
		{
			name: "money in with a currency qualifier",
			csv:  "Date,Description,Money Out (USD),Money In (USD)\n2026-04-24,Wages,0,1250.00\n",
			date: "2026-04-24", description: "Wages", amount: "1250.00", line: 2,
		},
		{
			name: "tab separated with empty debit",
			csv:  "Payee\tMoney Out\tMoney In\tPosting Date\tBalance\nCash\t\t15.3\t4/29/26\t1,000.00\n",
			date: "2026-04-29", description: "Cash", amount: "15.30", line: 2,
		},
		{
			name: "pipe statement with currency, timestamp and escaped quotes",
			csv:  "Details|Amount|Date|Note\r\"Shop \"\"49\"\"\"|($1,250.50)|2026-04-01T23:30:45-07:00|extra\r",
			date: "2026-04-01", description: `Shop "49"`, amount: "-1250.50", line: 2,
		},
		{
			name: "credit indicator and unsigned amount",
			csv:  "Transaction Date,Merchant,Amount,Type,Category\n20260405,Coffee,10.35,DEBIT,Snacks\n",
			date: "2026-04-05", description: "Coffee", amount: "-10.35", line: 2,
		},
		{
			name: "headerless and arbitrary positions",
			csv:  "42.55-,Market,2026/04/19\n",
			date: "2026-04-19", description: "Market", amount: "-42.55", line: 1,
		},
		{
			name:    "alternate delimiter, custom quotes, bounded range, arbitrary duplicate headers",
			csv:     "Statement\nX~X~Y~Z~N\n'Lot~2'~'One'~1001~12-04-26~B\nTotal 10.01\n",
			format:  csvFormat{Delimiter: "~", Quote: "'", FirstLine: 2, LastLine: 3, Header: "present"},
			mapping: &csvMapping{Date: 4, DateOrder: "dmy", Description: 1, Memo: 2, Amount: 3, MinorUnits: true, Direction: 5, OutflowValue: "B"},
			date:    "2026-04-12", description: "Lot~2 One", amount: "-10.01", line: 3,
		},
		{
			name:    "no quoting with literal inch mark",
			csv:     "12\" ruler``2026.04.09``114",
			format:  csvFormat{Delimiter: "`", Quote: "none", Header: "absent"},
			mapping: &csvMapping{Description: 1, Date: 3, Amount: 5, Invert: true},
			date:    "2026-04-09", description: "12\" ruler", amount: "-114.00", line: 1,
		},
		{
			name:    "date and amount only with explicit fallback",
			csv:     "When,Delta\n\"April 1, 2026\",4.35 CR",
			mapping: &csvMapping{Date: 1, Amount: 2, FallbackDescription: "Daily interest"},
			date:    "2026-04-01", description: "Daily interest", amount: "4.35", line: 2,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.currency == "" {
				tc.currency = "USD"
			}
			input := importInput{CSV: tc.csv, Format: tc.format, Mapping: tc.mapping}
			info, rows := input.prepare(tc.currency, statementToday)
			if len(rows) != 1 || rows[0].Error != "" {
				t.Fatalf("inspection %+v, rows %+v", info, rows)
			}
			entry := rows[0].Entry
			if rows[0].Line != tc.line || entry.Date != tc.date || entry.Description != tc.description || entry.Amount != tc.amount || entry.Currency != tc.currency || entry.Kind != "unclassified" || entry.ExternalID == "" {
				t.Fatalf("wrong import %+v", rows[0])
			}
			// Sending the suggested format and mapping back must have the
			// same result as using automatic detection.
			input.Format, input.Mapping = info.Format, &info.Mapping
			if _, again := input.prepare(tc.currency, statementToday); !reflect.DeepEqual(again, rows) {
				t.Fatalf("changed on confirmation %+v", again)
			}
		})
	}
}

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

func TestCSVDoesNotSilentlyGuess(t *testing.T) {
	for _, tc := range []struct {
		name, data string
		mapping    *csvMapping
	}{
		{"ambiguous day", "Date,Merchant,Amount\n04/05/2026,Shop,12", nil},
		{"balance is not an amount", "Date,Payee,Balance\n2026-04-03,Store,123", nil},
		{"ambiguous amount", "Date;Merchant;Amount\n2026-04-04;Shop;1.234", nil},
		{"two active sides", "Date,Merchant,Debit,Credit\n2026-04-01,Shop,15,27", nil},
		{"empty sides", "Date,Merchant,Debit,Credit\n2026-04-01,Shop,,", nil},
		{"unknown direction", "Date,Merchant,Amount,Direction\n2026-04-01,Shop,11,G", nil},
		{"conflicting direction", "Date,Merchant,Amount,Direction\n2026-04-01,Shop,-11,CR", nil},
		{"foreign currency prefix", "Date,Description,ZAR Amount\n2026-04-01,Shop,11", nil},
		{"foreign currency without headers", "2026-04-01,Shop,11,EUR", nil},
		{"different currency in header", "Date,Description,Amount (EUR)\n2026-04-01,Shop,11", nil},
		{"different currency symbol in header", "Date,Description,Amount (£)\n2026-04-01,Shop,11", nil},
		{"different currency", "Date,Merchant,Amount,Currency\n2026-04-01,Shop,11,GBP", nil},
		{"incomplete ID", "Date,Merchant,Amount,FITID\n2026-04-01,Shop,11,", nil},
		{"duplicate debit and a zero credit", "Date,Merchant,Debit,Debit,Credit\n2026-04-01,Shop,25,26,0", nil},
		{"duplicate plausible fields", "Date,Merchant,Amount,Amount\n2026-04-01,Shop,11,10", nil},
		{"illegal column", "Date,Merchant,Amount\n2026-04-01,Shop,11", &csvMapping{Date: 1, Description: 2, Amount: 900}},
		{"field reused", "Date,Merchant,Amount\n2026-04-01,Shop,11", &csvMapping{Date: 1, Description: 3, Amount: 3}},
		{"unmapped required", "Date,Merchant,Amount\n2026-04-01,Shop,11", &csvMapping{Date: 1, Amount: 3}},
		{"competing signs", "Date,Merchant,Amount,Debit\n2026-04-01,Shop,11,11", &csvMapping{Date: 1, Description: 2, Amount: 3, Debit: 4}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, rows := (importInput{CSV: tc.data, Mapping: tc.mapping}).prepare("USD", statementToday)
			if countRows(rows).Failed != 1 {
				t.Fatalf("unsafe interpretation %+v", rows)
			}
		})
	}
}

func TestCSVWholeFileInferenceAndGeneratedIDs(t *testing.T) {
	heading := "Date;Merchant;Category;Amount\n"
	shop := "04/05/2025;Shop;Other;1.234\n"
	coffee := "21/04/2025;Cafe;Dining;2,30-\n"
	check, rows := (importInput{CSV: heading + shop + coffee + shop}).prepare("USD", statementToday)
	if countRows(rows).Failed != 0 || check.Mapping.DateOrder != "dmy" || check.Mapping.DecimalMark != "," || rows[0].Entry.Date != "2025-05-04" || rows[0].Entry.Amount != "1234.00" || rows[0].Entry.ExternalID == rows[2].Entry.ExternalID {
		t.Fatalf("failed to interpret full statement %+v", rows)
	}
	_, again := (importInput{CSV: heading + coffee + strings.Replace(shop, "1.234", "1234,00", 1)}).prepare("USD", statementToday)
	if !reflect.DeepEqual(rows[0].Entry, again[1].Entry) || !reflect.DeepEqual(rows[1].Entry, again[0].Entry) {
		t.Fatal("unstable IDs after reordering, reformatting or overlap")
	}
}

func TestCSVAlternateFormatRevision(t *testing.T) {
	f := newFixture(t)
	a := f.open("brokerage", "0")
	path := "accounts/" + a.ID + "/imports"
	preview := func(text string) importJob {
		return decode[importJob](t, f.request("POST", path, object{"csv": text, "sourceId": a.authority("activity")}, 201))
	}
	csv := "TimeStamp,ID,Amount,Transaction Description,Cost basis,Kind,Ref\n2026-04-16 12:30:00,a-12,$120.00,Security,$100,Sale,R1\n"
	if done := f.apply(preview(csv)); done.Counts.Insert != 1 {
		t.Fatalf("unexpected sale %+v", done)
	}
	changed := preview(strings.Replace(csv, "$120.00", "$135.50", 1))
	if changed.Counts.Update != 1 || changed.Rows[0].Previous != 1 {
		t.Fatalf("expected revised sale %+v", changed)
	}
	f.apply(changed)
	entries := f.entries(a)
	if len(entries) != 1 || entries[0].Entry.Amount != "135.50" || entries[0].Entry.Kind != "sale" || entries[0].Entry.Reference != "R1" || *entries[0].Entry.Basis != "100.00" {
		t.Fatalf("incorrect mapping %+v", entries)
	}
}

func TestCSVStatementTypes(t *testing.T) {
	input := importInput{CSV: "Date (DD/MM/YYYY),Merchant,Type,Amount\n03/04/2026,Wages,Deposit,80\n07/04/2026,Street Market,Sale,-24"}
	view, rows := input.prepare("USD", statementToday)
	if len(rows) != 2 || countRows(rows).Failed != 0 || rows[0].Entry.Date != "2026-04-03" || rows[1].Entry.Date != "2026-04-07" || view.Mapping.Direction != 0 || view.Mapping.Kind != 3 || rows[1].Entry.Kind != "unclassified" {
		t.Fatalf("statement label was treated as a sign or as an investment sale %+v", rows)
	}
	input.Mapping = &view.Mapping
	input.Mapping.KindRules = []csvKindRule{{Value: "Deposit", Kind: "income"}, {Value: "Sale", Kind: "expense"}}
	input.Mapping.Direction = 3
	input.Mapping.OutflowValue = "Sale"
	_, rows = input.prepare("USD", statementToday)
	if countRows(rows).Failed != 0 || rows[0].Entry.Kind != "income" || rows[1].Entry.Kind != "expense" || rows[1].Original.Kind != "Sale" {
		t.Fatalf("incorrect classification rules %+v", rows)
	}
	for _, rule := range []csvKindRule{{Value: "Sale", Kind: "refund"}, {Value: "Other", Kind: "bogus"}} {
		input.Mapping.KindRules = append(input.Mapping.KindRules[:2], rule)
		if _, bad := input.prepare("USD", statementToday); countRows(bad).Failed != 1 {
			t.Fatal("accepted conflicting or invalid rule")
		}
	}
}

func FuzzCSVMapping(f *testing.F) {
	for _, statement := range []string{
		"Date,Merchant,Amount\n2026-04-23,Shop,10.99",
		"sep=;\r\nMemo;Montant;Date\r\n\"A;B\";12,34;25.04.2026",
		"2026/04/03\tShop\t45.60\n",
		"\ufeff\nDATE,AMOUNT\n\"",
		"sep=;\n\n",
	} {
		f.Add(statement)
	}
	f.Fuzz(func(t *testing.T, statement string) {
		input := importInput{CSV: statement}
		check, rows := input.prepare("USD", statementToday)
		if len(rows) == 0 {
			t.Fatal("returned no rows and no diagnostic")
		}
		if countRows(rows).Failed != 0 || check.Standard {
			return
		}
		input.Mapping, input.Format = &check.Mapping, check.Format
		_, confirmed := input.prepare("USD", statementToday)
		if !reflect.DeepEqual(rows, confirmed) {
			t.Fatalf("confirmation changed an accepted import %+v to %+v", rows, confirmed)
		}
	})
}
