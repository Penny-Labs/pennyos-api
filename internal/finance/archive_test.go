package finance

import "testing"

func TestArchiveAndRestoreAccount(t *testing.T) {
	f := newFixture(t)
	a := f.open("bank", "21")
	done := f.apply(f.preview(a, "1,2026-04-01,Market,-3,USD,expense,Food,,"))
	f.request("POST", "rules", ruleFor(a), 201)
	path := "accounts/" + a.ID
	restore := path + "/restore"
	for _, other := range []*fixture{f.with("mode=fixture"), f.anotherWorkspace()} {
		other.request("POST", path+"/archive", object{}, 404)
	}
	f.request("POST", path+"/archive", object{}, 200)
	for _, other := range []*fixture{f.with("mode=fixture"), f.anotherWorkspace()} {
		other.request("POST", restore, object{}, 404)
		if len(decode[[]account](t, other.request("GET", "accounts/archived", nil, 200))) != 0 {
			t.Fatal("archived records leaked")
		}
	}
	for _, p := range []string{path, "transactions/" + done.Rows[0].TransactionID, "imports/" + done.ID} {
		f.request("GET", p, nil, 404)
	}
	if len(decode[ruleSet](t, f.request("GET", "rules", nil, 200))) != 0 || len(f.with(april).activity().Records) != 0 {
		t.Fatal("archived account included")
	}
	archived := decode[[]account](t, f.request("GET", "accounts/archived", nil, 200))
	if len(archived) != 1 || archived[0].ID != a.ID {
		t.Fatal("missing archive")
	}
	f.request("POST", restore, object{}, 200)
	if len(f.entries(a)) != 1 || len(decode[ruleSet](t, f.request("GET", "rules", nil, 200))) != 1 || f.with(april).activity().Totals.Spending != "3.00" {
		t.Fatal("history not restored")
	}
	f.request("GET", "imports/"+done.ID, nil, 200)
	f.request("POST", restore, object{}, 404)
}

func TestArchiveProtectsLinkedPlans(t *testing.T) {
	f := newFixture(t)
	home := f.open("property", "300")
	loan := newAccountInput("loan")
	loan["embeddedIn"] = home.ID
	debt := f.create(loan)
	for _, id := range []string{home.ID, debt.ID} {
		f.request("POST", "accounts/"+id+"/archive", object{}, 400)
	}
	f.feature("household", true)
	a := f.open("bank", "21")
	path := "accounts/" + a.ID + "/archive"
	plan := schedule{scheduleData: scheduleData{Items: []recurringItem{}, Goals: []savingsGoal{{ID: "g", Name: "Bike", AccountID: a.ID, Target: "300", By: "2027-04-01", Saved: "0", Monthly: "30", Currency: "USD"}}}}
	both := f.with("views=personal,household")
	both.request("PUT", "schedule", plan, 200)
	f.request("POST", path, object{}, 400)
	plan.Goals = []savingsGoal{}
	plan.Version = 1
	both.request("PUT", "schedule", plan, 200)
	f.request("POST", path, object{}, 200)
}
