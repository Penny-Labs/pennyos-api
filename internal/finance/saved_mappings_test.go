package finance

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestSavedMappingScopeAndReuse(t *testing.T) {
	f := newFixture(t)
	a := f.open("bank", "750")
	source := a.authority("activity")
	path := "accounts/" + a.ID + "/imports/"
	const list = "mappings"
	scoped := f.with("sourceId=" + source)
	input := importInput{
		SourceID: source,
		CSV:      "Account,Date,Merchant,Value\nSecretKey,04/05/2026,Example Store,-9.99\nOtherAccount,04/05/2026,Other Shop,-5",
		Mapping:  &csvMapping{Account: 1, AccountValue: "SecretKey", Date: 2, DateOrder: "mdy", Description: 3, Amount: 4, DefaultKind: "by_sign"},
	}
	info := decode[csvInspection](t, f.request("POST", path+"inspect", input, 200))
	body := object{"version": 0, "action": "save", "name": " Wallet ", "statement": input}
	f.request("GET", path+list, nil, 400)
	f.with("sourceId="+a.ID).request("GET", path+list, nil, 409)
	f.anotherWorkspace().with("sourceId="+source).request("POST", path+list, body, 404)
	f.with("sourceId="+source+"&mode=fixture").request("GET", path+list, nil, 404)
	result := decode[savedMappings](t, scoped.request("POST", path+list, body, 200))
	scoped.request("POST", path+list, body, 409)
	saved := decode[savedMappings](t, scoped.request("GET", path+list, nil, 200))
	if result.Version != 1 || len(saved.Items) != 1 || saved.Items[0].Name != "Wallet" ||
		saved.Items[0].ColumnKey != info.ColumnKey || info.ColumnKey == "" || saved.Items[0].Mapping.DateOrder != "mdy" {
		t.Fatalf("missing or invalid saved mapping %+v", saved)
	}
	raw, _ := json.Marshal(saved)
	for _, text := range []string{"SecretKey", "OtherAccount", "Example Store", "9.99", "04/05/2026"} {
		if strings.Contains(string(raw), text) {
			t.Fatalf("stored example or account selection %s", text)
		}
	}
	changed := input
	changed.CSV = strings.Replace(input.CSV, "Example Store", "Travel", 1)
	changed.Mapping = &saved.Items[0].Mapping
	sample := decode[csvInspection](t, f.request("POST", path+"inspect", changed, 200))
	if sample.ColumnKey != info.ColumnKey || sample.Failed != 1 || len(sample.Accounts) != 2 {
		t.Fatal("different examples should match but require choosing a source account again")
	}
	changed.CSV = strings.Replace(changed.CSV, "Merchant,Value", "Value,Merchant", 1)
	reordered := decode[csvInspection](t, f.request("POST", path+"inspect", changed, 200))
	if reordered.ColumnKey == info.ColumnKey || len(f.entries(a)) > 0 {
		t.Fatal("different columns matched or saving a mapping wrote a transaction")
	}
	body["version"] = 1
	scoped.request("POST", path+list, body, 400)
	body["action"] = "replace"
	body["statement"] = changed
	scoped.request("POST", path+list, body, 400)
	body["statement"] = input
	scoped.request("POST", path+list, body, 200)
	next := decode[savedMappings](t, scoped.request("POST", path+list, object{"version": 2, "action": "remove", "name": "Wallet"}, 200))
	if next.Version != 3 || len(next.Items) != 0 {
		t.Fatal("mapping was not removed")
	}
}
