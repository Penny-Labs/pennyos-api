package finance

import (
	"fmt"
	"strings"
	"testing"
)

func countRows(rows []importRow) counts {
	var c counts
	c.add(rows)
	return c
}

func TestCSVContract(t *testing.T) {
	header := csvHeader + "\n"
	good := "x,2026-04-01,\"Shop, East\",-20.5,USD,expense,Travel,,\n"
	tests := []struct {
		name, data string
		failed     int
	}{
		{"BOM and quoting", "\ufeff" + header + good, 0},
		{"wrong header", "date,amount\n2026-01-01,100\n", 1},
		{"duplicate in file", header + good + good, 1},
		{"no rows", header, 1},
		{"truncated", header + good + "oops,broken", 1},
		{"unsupported currency", header + strings.Replace(good, "USD", "JPY", 1), 1},
		{"malformed amount", header + strings.Replace(good, "-20.5", "1.005", 1), 1},
		{"invalid date", header + strings.Replace(good, "04-01", "02-29", 1), 1},
		{"missing ID", header + good[1:], 1},
		{"future", header + strings.Replace(good, "2026", "2028", 1), 1},
		{"nul", header + good + "\x00", 1},
		{"unclosed quotes", header + good + "x,\"no", 1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, rows := (importInput{CSV: tc.data}).prepare("USD", "2026-04-30")
			if got := countRows(rows).Failed; got != tc.failed {
				t.Fatalf("got %d errors, want %d", got, tc.failed)
			}
			if tc.failed == 0 && (rows[0].Entry.Amount != "-20.50" || rows[0].Original.Amount != "-20.5" || rows[0].Entry.Description != "Shop, East") {
				t.Fatal("lost input or normalized value")
			}
		})
	}
}

func (f *fixture) preview(a accountDetail, body string) importJob {
	f.t.Helper()
	return decode[importJob](f.t, f.request("POST", "accounts/"+a.ID+"/imports", object{"sourceId": a.authority("activity"), "csv": csvHeader + "\n" + body}, 201))
}

func (f *fixture) apply(job importJob) importJob {
	f.t.Helper()
	return decode[importJob](f.t, f.request("POST", "imports/"+job.ID+"/apply", object{}, 200))
}

func (f *fixture) entries(a accountDetail) []transaction {
	f.t.Helper()
	return decode[[]transaction](f.t, f.request("GET", "accounts/"+a.ID+"/transactions", nil, 200))
}

func TestAtomicImportRecoveryAndCorrections(t *testing.T) {
	f := newFixture(t)
	a := f.open("bank", "350")
	row := "rent,2026-04-02,Family apartment,-100.25,USD,expense,Other,,\n"
	pay := "pay,2026-04-01,Business wages,450.50,USD,income,Salary,,\n"
	invalid := f.preview(a, row+"bad,row")
	if invalid.Status != "invalid" || invalid.Rows[1].Line != 3 || invalid.Counts.Failed != 1 {
		t.Fatal("invalid row not identified")
	}
	f.request("POST", "imports/"+invalid.ID+"/apply", object{}, 400)
	job := f.preview(a, row+pay)
	if job.Status != "preview" || job.Counts.Insert != 2 || len(f.entries(a)) != 0 {
		t.Fatal("preview changed activity")
	}
	foreign := f.anotherWorkspace()
	for _, other := range []*fixture{foreign, newFixture(t), f.with("mode=fixture")} {
		other.request("GET", "imports/"+job.ID, nil, 404)
		other.request("POST", "imports/"+job.ID+"/apply", object{}, 404)
		other.request("POST", "accounts/"+a.ID+"/imports", object{"sourceId": job.SourceID, "csv": csvHeader + "\n" + row}, 404)
	}

	// Reject only this job's final status transition after all revisions are
	// inserted. The client must be able to reload and retry the same preview.
	id := strings.ReplaceAll(job.ID, "-", "")
	constraint := "interrupt_" + id
	_, err := f.admin.Exec(t.Context(), fmt.Sprintf(`ALTER TABLE pennyos.imports ADD CONSTRAINT %s CHECK (id<>'%s' OR status<>'applied')`, constraint, job.ID))
	check(t, err)
	release := func() {
		_, err := f.admin.Exec(t.Context(), "ALTER TABLE pennyos.imports DROP CONSTRAINT IF EXISTS "+constraint)
		check(t, err)
	}
	defer release()
	f.request("POST", "imports/"+job.ID+"/apply", object{}, 503)
	if len(f.entries(a)) != 0 {
		t.Fatal("interruption committed partial activity")
	}
	reloaded := decode[importJob](t, f.request("GET", "imports/"+job.ID, nil, 200))
	if reloaded.Status != "preview" || reloaded.Counts.Processed != 0 {
		t.Fatal("lost durable preview")
	}
	release()
	done := f.apply(job)
	again := f.apply(job)
	if done.Status != "applied" || done.Counts.Processed != 2 || !again.AppliedAt.Equal(*done.AppliedAt) {
		t.Fatal("retry changed outcome")
	}
	entries := f.entries(a)
	if len(entries) != 2 || entries[0].Entry.ExternalID != "rent" {
		t.Fatal("wrong activity after recovery")
	}
	idPath := "transactions/" + entries[0].ID
	correction := object{"correction": object{"kind": "expense", "category": "Housing", "reference": ""}}
	foreign.request("PUT", idPath+"/classification", correction, 404)
	f.request("PUT", idPath+"/classification", correction, 200)
	repeat := f.apply(f.preview(a, row+pay))
	if repeat.Counts.Duplicates != 2 || repeat.Counts.Preserved != 1 || len(f.entries(a)) != 2 {
		t.Fatal("duplicate file added records")
	}
	changed := strings.Replace(row, "100.25", "116.80", 1)
	extra := "x,2026-04-03,New row,-20,USD,expense,Books,,\n"
	stale := f.preview(a, changed)
	overlap := f.apply(f.preview(a, changed+pay+extra))
	if overlap.Counts.Update != 1 || overlap.Counts.Insert != 1 || overlap.Counts.Duplicates != 1 || overlap.Counts.Preserved != 1 || len(f.entries(a)) != 3 {
		t.Fatalf("overlap %+v", overlap.Counts)
	}
	if f.apply(stale).Status != "stale" {
		t.Fatal("applied a stale preview")
	}
	detail := decode[transaction](t, f.request("GET", idPath, nil, 200))
	if detail.Entry.Amount != "-116.80" || detail.Entry.Category != "Housing" || !detail.Corrected || len(detail.History) != 2 || detail.History[1].Original.Amount != "-100.25" {
		t.Fatalf("lost source provenance or correction: %+v", detail)
	}
	reset := decode[transaction](t, f.request("PUT", idPath+"/classification", object{"reset": true}, 200))
	if reset.Corrected || reset.Entry.Category != "Other" {
		t.Fatal("did not restore current source")
	}
	var active bool
	check(t, f.admin.QueryRow(t.Context(), `SELECT household OR business FROM pennyos.workspaces WHERE id=$1::uuid`, f.workspace).Scan(&active))
	if active {
		t.Fatal("CSV contents enabled optional features")
	}
	f.request("GET", "imports", nil, 200)
}

func TestManualActivityRetries(t *testing.T) {
	f := newFixture(t)
	a := f.open("bank", "100")
	path := "accounts/" + a.ID + "/transactions"
	row := object{"externalId": "stable-key", "date": "2026-04-02", "amount": "12.34", "currency": "USD", "description": "Interest", "kind": "interest", "category": "Bank", "reference": ""}
	f.request("POST", path, row, 201)
	f.request("POST", path, row, 201)
	row["amount"] = "90"
	f.request("POST", path, row, 409)
	if len(f.entries(a)) != 1 {
		t.Fatal("manual retry duplicated income")
	}
}

func TestProtectTransactionFromStaleEdits(t *testing.T) {
	f := newFixture(t)
	bank := f.open("bank", "200")
	f.importRows(bank, "one,2026-04-03,Grocer,-23.50,USD,expense,Food,,")
	original := f.entries(bank)[0]
	path := "transactions/" + original.ID + "/classification"
	originalView := object{"revision": 1, "kind": "expense", "category": "Food", "reference": "", "corrected": false}
	first := object{"previous": originalView, "correction": classification{Kind: "expense", Category: "Groceries"}}
	f.request("PUT", path, first, 200)
	// A second tab still has the same source revision but a different category.
	f.request("PUT", path, object{"previous": originalView, "reset": true}, 409)
	corrected := object{"revision": 1, "kind": "expense", "category": "Groceries", "reference": "", "corrected": true}
	f.importRows(bank, "one,2026-04-03,Grocer,-21.50,USD,expense,Food,,")
	f.request("PUT", path, object{"previous": corrected, "reset": true}, 409)
	if row := f.entries(bank)[0]; row.Entry.Category != "Groceries" || row.Entry.Amount != "-21.50" || !row.Corrected {
		t.Fatal("stale reset changed an updated transaction")
	}
	corrected["revision"] = 2
	f.request("PUT", path, object{"previous": corrected, "reset": true}, 200)
	if row := f.entries(bank)[0]; row.Entry.Category != "Food" || row.Corrected {
		t.Fatal("reviewed reset did not restore the current source")
	}
}
