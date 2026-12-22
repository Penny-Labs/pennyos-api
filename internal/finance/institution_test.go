package finance

import (
	"strings"
	"testing"
)

func TestAccountInstitutions(t *testing.T) {
	f := newFixture(t)
	input := newAccountInput("bank")
	input["name"] = "Checking"
	input["institution"] = "  Wells Fargo  "
	first := f.create(input)
	input["institution"] = "Chase"
	second := f.create(input)
	if first.ID == second.ID || first.Name != "Checking" || second.Name != first.Name {
		t.Fatal("the institution changed the account name or identity")
	}
	checkBank := func(a account, want string) {
		t.Helper()
		if a.Institution == nil || *a.Institution != want {
			t.Fatalf("expected %q for account %s", want, a.ID)
		}
	}
	checkBank(first.account, "Wells Fargo")
	checkBank(second.account, "Chase")
	list := decode[[]account](t, f.request("GET", "accounts", nil, 200))
	if len(list) != 2 || list[0].ID != second.ID || list[1].ID != first.ID {
		t.Fatal("expected both Checking accounts ordered by institution")
	}
	checkBank(list[0], "Chase")
	checkBank(list[1], "Wells Fargo")

	path := "accounts/" + first.ID
	for _, other := range []*fixture{f.with("mode=fixture"), f.anotherWorkspace()} {
		other.request("PUT", path, input, 404)
	}
	// An older client can still rename an account without erasing its bank.
	delete(input, "institution")
	input["name"] = "Daily"
	f.request("PUT", path, input, 200)
	checkBank(f.detail(first.ID).account, "Wells Fargo")
	input["institution"] = "Caisse de Montréal"
	f.request("PUT", path, input, 200)
	f.request("POST", path+"/archive", object{}, 200)
	archived := decode[[]account](t, f.request("GET", "accounts/archived", nil, 200))
	if len(archived) != 1 || archived[0].Name != "Daily" {
		t.Fatal("missing archived account")
	}
	checkBank(archived[0], "Caisse de Montréal")
	f.request("POST", path+"/restore", object{}, 200)
	input["institution"] = ""
	f.request("PUT", path, input, 200)
	if f.detail(first.ID).Institution != nil {
		t.Fatal("empty institution did not clear the bank")
	}
	checkBank(f.detail(second.ID).account, "Chase")
}

func TestIconLookupRequiresWorkspaceAccess(t *testing.T) {
	f := newFixture(t)
	path := "institutions/unknown-bank/icon"
	f.request("GET", path, nil, 404)
	other := *f
	other.workspace = newFixture(t).workspace
	other.request("GET", path, nil, 403)
	other.session = ""
	other.request("GET", path, nil, 401)
}

func TestInstitutionValidation(t *testing.T) {
	f := newFixture(t)
	input := newAccountInput("card")
	input["institution"] = "   "
	a := f.create(input)
	if a.Institution != nil {
		t.Fatal("whitespace-only institution was stored")
	}
	for _, value := range []string{"Credit\nUnion", strings.Repeat("é", 121)} {
		input["institution"] = value
		f.request("POST", "accounts", input, 400)
		f.request("PUT", "accounts/"+a.ID, input, 400)
	}
	input["institution"] = strings.Repeat("é", 120)
	f.request("PUT", "accounts/"+a.ID, input, 200)
}
