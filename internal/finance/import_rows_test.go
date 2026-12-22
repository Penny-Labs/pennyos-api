package finance

import (
	"fmt"
	"strings"
	"testing"
)

func TestPagedStatementDecisions(t *testing.T) {
	f := newFixture(t)
	a := f.open("bank", "100")
	path := "accounts/" + a.ID + "/imports"
	var data strings.Builder
	data.WriteString("ID,Date,Payee,Amount,Balance\n")
	const n = 617
	for i := range n {
		fmt.Fprintf(&data, "id-%d,2026-04-01,Shop %d,5,%s\n", i, i, strings.Repeat("x", 970))
	}
	input := importInput{SourceID: a.authority("activity"), CSV: data.String()}
	preview := func() importJob {
		return decode[importJob](t, f.with("limit=20").request("POST", path, input, 201))
	}
	job := preview()
	if len(job.Rows) != 20 || job.Counts.Insert != n || job.Counts.Total != n || job.Status != "preview" {
		t.Fatalf("wrong first page %d, %+v", len(job.Rows), job.Counts)
	}
	read := "imports/" + job.ID
	for _, q := range []string{"limit=0", "limit=-4", "offset=bad", "offset=2&offset=3", "limit=20&limit=21"} {
		f.with(q).request("GET", read, nil, 400)
	}
	tail := decode[importJob](t, f.with("limit=20&offset=600").request("GET", read, nil, 200))
	if len(tail.Rows) != 17 || tail.Rows[16].Line != 618 || tail.RowOffset != 600 {
		t.Fatal("lost the end of the file")
	}
	f.anotherWorkspace().with("limit=20&offset=600").request("GET", read, nil, 404)
	// A changed decision after several batches must prevent the entire apply.
	changed := f.preview(a, "id-616,2026-04-01,Updated,2,USD,expense,,,\n")
	f.apply(changed)
	if f.with("limit=1").apply(job).Status != "stale" || len(f.entries(a)) != 1 {
		t.Fatal("stale last batch committed earlier rows")
	}
	revised := preview()
	if revised.Counts.Insert != n-1 || revised.Counts.Update != 1 {
		t.Fatal("wrong decisions after revalidation")
	}
	done := f.with("offset=616&limit=1").apply(revised)
	if done.Counts.Processed != n || len(done.Rows) != 1 || done.Rows[0].Action != "update" || done.Status != "applied" {
		t.Fatal("only applied the displayed page")
	}
	if replay := f.with("limit=1").apply(revised); !replay.AppliedAt.Equal(*done.AppliedAt) {
		t.Fatal("replayed job")
	}
	if repeat := preview(); repeat.Counts.Duplicates != n {
		t.Fatal("incomplete duplicate detection")
	}
	var retained int
	check(t, f.admin.QueryRow(t.Context(), "SELECT count(*) FROM pennyos.import_rows WHERE import_id=$1 AND decision::text LIKE '%xxxxxx%'", job.ID).Scan(&retained))
	if retained != 0 {
		t.Fatal("retained an unmapped column")
	}
}

func TestReplayMatchesOnlyTheOriginalAccountAndSource(t *testing.T) {
	f := newFixture(t)
	first, second := f.open("bank", "100"), f.open("bank", "200")
	const purchase = "same,2026-04-03,Local store,-2.50,USD,expense,Food,,"
	original := f.apply(f.preview(first, purchase))
	other := f.apply(f.preview(second, purchase))
	path := "accounts/" + first.ID + "/sources"
	detail := decode[accountDetail](t, f.request("POST", path, object{"label": "Monthly export", "reference": "another"}, 201))
	detail = decode[accountDetail](t, f.request("PUT", path+"/"+detail.Sources[1].ID, object{"verified": true, "fields": []string{"activity"}}, 200))
	replacement := f.apply(f.preview(detail, purchase))
	seen := map[string]bool{}
	for _, job := range []importJob{original, other, replacement} {
		id := job.Rows[0].TransactionID
		if job.Counts.Insert != 1 || id == "" || seen[id] {
			t.Fatal("one external ID conflated separate accounts or sources")
		}
		seen[id] = true
	}
	replay := f.apply(f.preview(detail, purchase))
	if replay.Counts.Duplicates != 1 || replay.Rows[0].TransactionID != replacement.Rows[0].TransactionID {
		t.Fatal("duplicate linked to the wrong transaction")
	}
	history := decode[importJob](t, f.request("GET", "imports/"+original.ID, nil, 200))
	if history.Rows[0].TransactionID != "" || history.Rows[0].Current != nil {
		t.Fatal("old statement exposed an inactive source")
	}
}

func TestLateErrorsArePagedAndBlockTheWholeJob(t *testing.T) {
	f := newFixture(t)
	a := f.open("bank", "100")
	path := "accounts/" + a.ID + "/imports"
	input := importInput{SourceID: a.authority("activity"), CSV: "Date,Payee,Amount\n" + strings.Repeat("2026-04-01,Good,3.50\n", 520) + strings.Repeat("2026-04-01,Invalid,xx\n", 104)}
	report := decode[csvInspection](t, f.with("issueOffset=100").request("POST", path+"/inspect", input, 200))
	if report.Total != 624 || report.Failed != 104 || len(report.Issues) != 4 || report.Issues[3].Line != 625 || report.Samples[0].Line != 522 {
		t.Fatal("lost late errors")
	}
	job := decode[importJob](t, f.with("limit=1").request("POST", path, input, 201))
	first := decode[importJob](t, f.with("limit=1").request("GET", "imports/"+job.ID, nil, 200))
	if first.Status != "invalid" || first.Counts.Failed != 104 || first.Rows[0].Line != 522 || first.Rows[0].Action != "error" {
		t.Fatal("invalid rows were hidden")
	}
	f.request("POST", "imports/"+job.ID+"/apply", object{}, 400)
	if len(f.entries(a)) != 0 {
		t.Fatal("partially applied an invalid statement")
	}
}

func TestLegacyInlinePreview(t *testing.T) {
	f := newFixture(t)
	a := f.open("bank", "100")
	job := f.preview(a, "first,2026-04-01,First,5,USD,expense,,,\nsecond,2026-04-02,Second,6,USD,expense,,,\n")
	// Reproduce the version 6 storage shape with no new row records.
	_, err := f.admin.Exec(t.Context(), "UPDATE pennyos.imports SET rows=$1 WHERE id=$2", job.Rows, job.ID)
	check(t, err)
	_, err = f.admin.Exec(t.Context(), "DELETE FROM pennyos.import_rows WHERE import_id=$1", job.ID)
	check(t, err)
	path := "imports/" + job.ID
	part := decode[importJob](t, f.with("limit=1&offset=1").request("GET", path, nil, 200))
	if len(part.Rows) != 1 || part.Rows[0].Entry.Description != "Second" {
		t.Fatal("failed to reload legacy rows")
	}
	filtered := decode[importJob](t, f.with("filter=uncategorized&limit=1&offset=1").request("GET", path, nil, 200))
	edit := object{"position": *filtered.Rows[0].Position, "line": filtered.Rows[0].Line, "correction": classification{Kind: "income", Category: "Commission"}}
	f.request("PUT", path+"/classification", edit, 200)
	applied := decode[importJob](t, f.with("version=1").request("POST", path+"/apply", object{}, 200))
	if applied.Counts.Processed != 2 || applied.Rows[1].Current.Category != "Commission" || applied.Rows[0].Current.Category != "" {
		t.Fatal("failed to edit and apply a legacy preview")
	}
}
