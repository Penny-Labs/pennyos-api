package finance

import (
	"slices"
	"testing"
)

func (f *fixture) feature(key string, enabled bool) {
	f.t.Helper()
	f.call("PUT", "features/"+key, object{"previous": !enabled, "enabled": enabled}, 200)
}

func (f *fixture) business(name string, percent any) business {
	f.t.Helper()
	return decode[business](f.t, f.request("POST", "businesses", object{"name": name, "ownershipPercent": percent}, 201))
}

func (f *fixture) assertAccounts(want ...string) {
	f.t.Helper()
	records := decode[[]account](f.t, f.request("GET", "accounts", nil, 200))
	got := []string{}
	for _, a := range records {
		got = append(got, a.ID)
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		f.t.Fatalf("accounts in %q: got %v, want %v", f.query, got, want)
	}
}

func TestContextActivationAndRetention(t *testing.T) {
	f := newFixture(t)
	household := f.with("views=household")
	f.request("GET", "businesses", nil, 403)
	f.request("POST", "businesses", object{"name": "Studio"}, 403)
	personal := f.open("bank", "350")
	shared := newAccountInput("card")
	shared["owner"] = "joint"
	f.request("POST", "accounts", shared, 403)
	f.feature("household", true)
	f.request("GET", "businesses", nil, 403)
	joint := household.create(shared)
	groceries := newAccountInput("bank")
	groceries["owner"] = "household"
	house := household.create(groceries)
	f.assertAccounts(personal.ID, joint.ID)
	household.assertAccounts(house.ID, joint.ID)
	both := f.with("views=personal,household,personal")
	both.assertAccounts(house.ID, joint.ID, personal.ID)
	job := household.preview(joint, "a,2026-01-05,Household food,-30.50,USD,expense,Groceries,,\n")
	f.feature("household", false)
	f.assertAccounts(personal.ID)
	household.request("GET", "accounts", nil, 403)
	f.request("GET", "accounts/"+joint.ID, nil, 404)
	f.request("POST", "imports/"+job.ID+"/apply", object{}, 404)
	household.request("POST", "imports/"+job.ID+"/apply", object{}, 403)
	f.feature("business", true)
	f.request("POST", "accounts", shared, 403)
	if list := decode[[]business](t, f.request("GET", "businesses", nil, 200)); len(list) != 0 {
		t.Fatal("activation created a business implicitly")
	}
	f.request("POST", "businesses", object{"name": "Bad", "ownershipPercent": "150"}, 400)
	one := f.business("Studio", "25")
	two := f.business("Second office", nil)
	if one.OwnershipPercent == nil || *one.OwnershipPercent != "25.0000" || two.OwnershipPercent != nil {
		t.Fatal("ownership precision or unknown lost")
	}
	first := f.with("views=" + one.ID)
	account := newAccountInput("bank")
	account["owner"] = "business"
	account["businessId"] = one.ID
	businessBank := first.create(account)
	stake := newAccountInput("ownership")
	stake["businessId"] = one.ID
	value := f.create(stake)
	f.request("POST", "accounts", stake, 409)
	f.request("PUT", "businesses/"+two.ID, object{"name": "New office"}, 200)
	f.with("views=" + two.ID).assertAccounts()
	f.with("mode=fixture&views="+one.ID).request("GET", "accounts", nil, 404)
	other := f.anotherWorkspace()
	other.feature("business", true)
	other.request("POST", "accounts", stake, 404)
	other.request("PUT", "businesses/"+one.ID, object{"name": "Not mine"}, 404)
	f.assertAccounts(personal.ID, value.ID)
	first.assertAccounts(businessBank.ID)
	f.feature("household", true)
	if household.apply(job).Status != "applied" {
		t.Fatal("valid retained preview was not recoverable")
	}
	f.with("views=personal,household,"+one.ID+","+two.ID).assertAccounts(joint.ID, personal.ID, house.ID, businessBank.ID, value.ID)
	f.feature("business", false)
	f.assertAccounts(personal.ID, joint.ID)
	first.request("GET", "accounts", nil, 403)
	f.request("GET", "accounts/"+value.ID, nil, 404)
	f.feature("business", true)
	first.assertAccounts(businessBank.ID)
	shared["owner"] = "personal"
	household.request("PUT", "accounts/"+joint.ID, shared, 200)
	household.assertAccounts(house.ID)
	if len(f.entries(joint)) != 1 {
		t.Fatal("moving the account lost its activity")
	}
}

func TestAmbiguousScopeCannotFallBackToActualRecords(t *testing.T) {
	f := newFixture(t)
	for _, query := range []string{
		"mode=actual&mode=fixture", "mode=fixture;views=personal", "mode=",
		"views=personal&views=household", "accounts=&accounts=id", "through=",
	} {
		f.with(query).request("POST", "accounts", newAccountInput("bank"), 400)
		f.with(query).request("GET", "overview", nil, 400)
	}
	f.assertAccounts()
	f.with("mode=fixture").assertAccounts()
}
