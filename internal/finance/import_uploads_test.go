package finance

import (
	"fmt"
	"strings"
	"testing"
)

func (f *fixture) upload(a accountDetail, parts ...string) importInput {
	f.t.Helper()
	path := "accounts/" + a.ID + "/imports/uploads"
	input := importInput{SourceID: a.authority("activity")}
	for i, content := range parts {
		part := uploadPart{SourceID: input.SourceID, UploadID: input.UploadID, Part: i, Content: content, Final: i == len(parts)-1}
		accepted := decode[uploadProgress](f.t, f.request("POST", path, part, 200))
		if accepted.Parts != i+1 || accepted.Complete != part.Final || i > 0 && accepted.ID != input.UploadID {
			f.t.Fatal("unexpected upload progress")
		}
		input.UploadID = accepted.ID
	}
	return input
}

func TestChunkedStatement(t *testing.T) {
	f := newFixture(t)
	a := f.open("bank", "100")
	const n = 809
	header := "Date;Payee;Amount;Balance\r"
	row := "04/05/2025;\"Café \"\"East\"\"\r\nBranch\";1.234;" + strings.Repeat("x", 3000) + "\r\n"
	// The file exceeds the JSON request limit. Boundaries include CRLF,
	// escaped quotes, the middle of a field and the final unterminated row.
	parts := []string{header, "\n04/05/2025;\"Café \"", "\"East\"\"\r"}
	rest := "\nBranch\";1.234;0\r\n" + strings.Repeat(row, n-2) + "21/04/2025;Last;1,23;0"
	// Keep JSON fragments on UTF-8 boundaries.
	for len(rest) > 192*1024 {
		i := 192 * 1024
		for rest[i]&0xc0 == 0x80 {
			i++
		}
		parts = append(parts, rest[:i])
		rest = rest[i:]
	}
	parts = append(parts, rest)
	path := "accounts/" + a.ID + "/imports"
	input := f.upload(a, parts...)
	inspect := func() csvInspection { return decode[csvInspection](t, f.request("POST", path+"/inspect", input, 200)) }
	info := inspect()
	if info.Failed != 0 || info.Total != n || info.Mapping.DateOrder != "dmy" || info.Mapping.DecimalMark != "," || info.Samples[0].Entry.Amount != "1234.00" || info.Samples[0].Entry.Description != "Café \"East\" Branch" {
		t.Fatalf("bad upload inspection: %d of %d, %v", info.Failed, info.Total, info.Issues)
	}
	input.Mapping = &info.Mapping
	input.Format = info.Format
	input.Mapping.DefaultKind = "by_sign"
	if checked := inspect(); checked.Total != n || checked.Samples[0].Entry.Kind != "income" {
		t.Fatal("could not reuse upload to review the mapping")
	}
	if len(decode[[]importJob](t, f.request("GET", "imports", nil, 200))) != 0 {
		t.Fatal("inspection saved a job")
	}
	job := decode[importJob](t, f.with("offset=807&limit=2").request("POST", path, input, 201))
	if job.Counts.Insert != n || len(job.Rows) != 2 || !strings.HasSuffix(job.Rows[0].Entry.ExternalID, "-808") || job.Rows[1].Entry.Amount != "1.23" {
		t.Fatal("lost occurrence count or last row")
	}
	f.request("POST", path+"/inspect", input, 409)
	f.assertUploadRemoved(input.UploadID)
	if f.with("limit=1").apply(job).Counts.Processed != n {
		t.Fatal("incomplete apply")
	}
	second := f.upload(a, parts...)
	second.Mapping = input.Mapping
	second.Format = input.Format
	overlap := decode[importJob](t, f.with("limit=1").request("POST", path, second, 201))
	if overlap.Counts.Duplicates != n || overlap.Counts.Insert != 0 {
		t.Fatal("repeating an upload wrote new transactions")
	}
}

func (f *fixture) assertUploadRemoved(id string) {
	f.t.Helper()
	var gone bool
	check(f.t, f.admin.QueryRow(f.t.Context(), `SELECT NOT EXISTS (SELECT FROM pennyos.import_uploads WHERE id=$1)
		AND NOT EXISTS (SELECT FROM pennyos.import_parts WHERE upload_id=$1)`, id).Scan(&gone))
	if !gone {
		f.t.Fatal("upload still retained")
	}
}

func TestUploadScopeOrderAndExpiration(t *testing.T) {
	f := newFixture(t)
	a := f.open("bank", "100")
	b := f.open("bank", "200")
	path := "accounts/" + a.ID + "/imports"
	part := uploadPart{SourceID: a.authority("activity"), Content: "Date,Payee,Amount,ID\n"}
	first := decode[uploadProgress](t, f.request("POST", path+"/uploads", part, 200))
	part.UploadID = first.ID
	input := importInput{SourceID: part.SourceID, UploadID: first.ID}
	f.request("POST", path+"/inspect", input, 409)
	f.request("POST", path, input, 409)
	part.Part = 2
	part.Content = "2026-04-01,Shop,2.00,a\n"
	part.Final = true
	f.request("POST", path+"/uploads", part, 409)
	part.Part = 1
	for _, foreign := range []*fixture{f.anotherWorkspace(), newFixture(t), f.with("mode=fixture")} {
		foreign.request("POST", path+"/uploads", part, 404)
		foreign.request("POST", path+"/inspect", input, 404)
		foreign.request("DELETE", path+"/uploads/"+first.ID, nil, 404)
	}
	f.request("POST", "accounts/"+b.ID+"/imports/inspect", importInput{SourceID: b.authority("activity"), UploadID: first.ID}, 409)
	f.request("POST", path+"/uploads", part, 200)
	f.request("POST", path+"/uploads", part, 409)
	f.request("POST", path+"/inspect", input, 200)
	input.CSV = "other content"
	f.request("POST", path, input, 400)
	input.CSV = ""
	f.request("DELETE", path+"/uploads/"+first.ID, nil, 200)
	f.assertUploadRemoved(first.ID)
	f.request("POST", path+"/inspect", input, 409)
	expired := f.upload(a, "Date,Payee,Amount\n2026-04-01,Market,12")
	active := f.upload(b, "Date,Payee,Amount\n2026-04-01,Bank,7")
	_, err := f.admin.Exec(t.Context(), "UPDATE pennyos.import_uploads SET expires_at=now()-interval '1 minute' WHERE id=$1", expired.UploadID)
	check(t, err)
	f.request("POST", path+"/inspect", expired, 409)
	_, err = f.pool.Exec(t.Context(), "SELECT pennyos.expire_import_uploads()")
	check(t, err)
	f.assertUploadRemoved(expired.UploadID)
	f.request("POST", "accounts/"+b.ID+"/imports/inspect", active, 200)
}

func TestUploadedIDsAcrossBatches(t *testing.T) {
	f := newFixture(t)
	a := f.open("bank", "100")
	var rows strings.Builder
	for i := range 550 {
		fmt.Fprintf(&rows, "2026-04-01,Shop,1,bank-%d\n", i)
	}
	input := f.upload(a, "Date,Description,Amount,ID\n", rows.String(), "2026-04-02,Another,2,bank-0")
	path := "accounts/" + a.ID + "/imports"
	info := decode[csvInspection](t, f.request("POST", path+"/inspect", input, 200))
	if info.Failed != 1 || info.Issues[0].Line != 552 || !strings.Contains(info.Issues[0].Message, "unique") {
		t.Fatal("missed duplicate across parts")
	}
	job := decode[importJob](t, f.with("limit=1").request("POST", path, input, 201))
	if job.Status != "invalid" || job.Counts.Failed != 1 {
		t.Fatal("accepted repeated ID")
	}
	f.request("POST", "imports/"+job.ID+"/apply", object{}, 400)
	f.assertUploadRemoved(input.UploadID)
}
