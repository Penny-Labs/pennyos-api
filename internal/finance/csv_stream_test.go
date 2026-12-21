package finance

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"testing/iotest"
)

func TestCSVStreamsWholeStatement(t *testing.T) {
	// The only unambiguous date and decimal mark are in the last batch.
	// Repeated identical purchases must be numbered across batch boundaries.
	const total = 503
	const heading = "Date;Payee;Amount;Balance\r\n"
	r := "04/05/2026;\"Café\r\nEast\";1.234;" + strings.Repeat("x", 1100) + "\r\n"
	data := heading + strings.Repeat(r, total-1) + "21/04/2026;Last;0,50;0"
	input := importInput{open: func() io.Reader {
		return iotest.HalfReader(strings.NewReader(data))
	}}
	var seen int
	info, err := input.stream("USD", "2026-06-01", func(rows []importRow) error {
		if len(rows) > importBatchSize {
			t.Fatalf("unbounded batch of %d", len(rows))
		}
		for _, row := range rows {
			seen++
			if row.Error != "" || row.Line != seen*2 {
				t.Fatalf("transaction %d, line %d: %s", seen, row.Line, row.Error)
			}
			if seen == total {
				if row.Entry.Amount != "0.50" || row.Entry.Description != "Last" {
					t.Fatal("lost the final record")
				}
			} else if !strings.HasSuffix(row.Entry.ExternalID, fmt.Sprintf("-%d", seen)) ||
				row.Entry.Description != "Café East" || row.Entry.Date != "2026-05-04" || row.Entry.Amount != "1234.00" {
				t.Fatalf("transaction %d: %+v", seen, row.Entry)
			}
		}
		return nil
	})
	if err != nil || seen != total || info.Mapping.DateOrder != "dmy" || info.Mapping.DecimalMark != "," {
		t.Fatalf("got %d transactions, %v, %s/%s", seen, err, info.Mapping.DateOrder, info.Mapping.DecimalMark)
	}
}

func TestCSVUnrestrictedRowsAndColumns(t *testing.T) {
	const data = "2026-04-15,Shop,3.25"
	heading := "Date,Merchant," + strings.Repeat("Balance,", 300) + "Amount"
	input := importInput{CSV: heading + "\n2026-04-15,Shop," + strings.Repeat("10,", 300) + "3.25"}
	info, rows := input.prepare("USD", statementToday)
	if len(rows) != 1 || rows[0].Entry.Amount != "3.25" || info.Mapping.Amount != 303 {
		t.Fatalf("lost the amount column: %+v", rows)
	}
	var source strings.Builder
	source.WriteString("Date,Description,Amount,ID\n")
	for i := range 501 {
		fmt.Fprintf(&source, "%s,%d\n", data, i)
	}
	input.CSV = source.String()
	_, rows = input.prepare("USD", statementToday)
	if len(rows) != 501 || rows[500].Line != 502 || countRows(rows).Failed != 0 {
		t.Fatal("line 502 must be a normal transaction")
	}
	input.CSV += data + ",0"
	_, rows = input.prepare("USD", statementToday)
	if len(rows) != 502 || rows[501].Line != 503 || !strings.Contains(rows[501].Error, "unique") || countRows(rows).Failed != 1 {
		t.Fatal("missed the duplicate in the last batch")
	}
}

func TestCSVStreamFailuresAndBoundaries(t *testing.T) {
	const statement = "\ufeffsep=;\r\nDate;Merchant;Amount\r\n2026-04-01;\"Café \"\"B\"\"\r\nShop\";1.00"
	input := importInput{open: func() io.Reader { return iotest.OneByteReader(strings.NewReader(statement)) }}
	_, rows := input.prepare("USD", statementToday)
	if len(rows) != 1 || rows[0].Error != "" || rows[0].Entry.Description != "Café \"B\" Shop" || rows[0].Line != 3 {
		t.Fatalf("broken split character, CRLF or quoted field: %+v", rows)
	}
	failure := errors.New("read failed")
	input.open = func() io.Reader { return io.MultiReader(strings.NewReader(statement), iotest.ErrReader(failure)) }
	_, err := input.stream("USD", statementToday, func([]importRow) error { t.Fatal("delivered an incomplete statement"); return nil })
	if !errors.Is(err, failure) {
		t.Fatalf("lost read failure: %v", err)
	}
	input = importInput{CSV: "Date,Description,Amount\n" + strings.Repeat("2026-04-02,Shop,1\n", 600)}
	batches := 0
	_, err = input.stream("USD", statementToday, func([]importRow) error { batches++; return failure })
	if !errors.Is(err, failure) || batches != 1 {
		t.Fatal("continued after a failed batch")
	}
}
