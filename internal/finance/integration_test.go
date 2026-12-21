package finance

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"
	"github.com/getkin/kin-openapi/routers/legacy"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/penny-labs/pennyos-api/internal/database"
	"github.com/penny-labs/pennyos-api/internal/identity"
)

type object = map[string]any

type fixture struct {
	t                        *testing.T
	admin                    *pgx.Conn
	pool                     *pgxpool.Pool
	handler                  http.Handler
	contract                 routers.Router
	user, session, workspace string
	query                    string
}

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	runtime, owner := os.Getenv("PENNYOS_TEST_RUNTIME_DATABASE_URL"), os.Getenv("PENNYOS_TEST_DATABASE_URL")
	if runtime == "" || owner == "" {
		t.Skip("supply a disposable migrated PostgreSQL database")
	}
	ctx := t.Context()
	cfg, err := pgxpool.ParseConfig(runtime)
	check(t, err)
	cfg.MaxConns = 1
	cfg.AfterConnect = database.CheckRuntime
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	check(t, err)
	t.Cleanup(pool.Close)
	admin, err := pgx.Connect(ctx, owner)
	check(t, err)
	t.Cleanup(func() { _ = admin.Close(context.Background()) })
	auth, err := identity.New(pool, make([]byte, 32), "http://localhost:3000")
	check(t, err)
	api := auth.Handler()
	Register(api, auth)
	router := chi.NewRouter()
	router.Mount("/v1", api)
	spec, err := openapi3.NewLoader().LoadFromFile("../../api/openapi.yaml")
	check(t, err)
	contract, err := legacy.NewRouter(spec)
	check(t, err)
	f := &fixture{t: t, admin: admin, pool: pool, handler: router, contract: contract, session: rand.Text()}
	check(t, admin.QueryRow(ctx, `INSERT INTO pennyos.users(email,active) VALUES($1,true) RETURNING id::text`, rand.Text()+"@example.test").Scan(&f.user))
	hash := sha256.Sum256([]byte(f.session))
	_, err = admin.Exec(ctx, `INSERT INTO pennyos.sessions(token_hash,user_id,expires_at,fresh_until)
        VALUES($1,$2::uuid,now()+interval '1 hour',now()+interval '5 minutes')`, hash[:], f.user)
	check(t, err)
	return f.anotherWorkspace()
}

func (f *fixture) anotherWorkspace() *fixture {
	copy := *f
	ctx := f.t.Context()
	check(f.t, f.admin.QueryRow(ctx, `INSERT INTO pennyos.workspaces(name,owner_id) VALUES($1,$2::uuid) RETURNING id::text`, rand.Text(), f.user).Scan(&copy.workspace))
	_, err := f.admin.Exec(ctx, `INSERT INTO pennyos.memberships(workspace_id,user_id) VALUES($1::uuid,$2::uuid)`, copy.workspace, copy.user)
	check(f.t, err)
	return &copy
}

func (f *fixture) with(query string) *fixture {
	copy := *f
	copy.query = query
	return &copy
}

func (f *fixture) call(method, path string, input any, want int) []byte {
	f.t.Helper()
	body, err := json.Marshal(input)
	check(f.t, err)
	route := "/v1/workspaces/" + f.workspace + "/" + path
	if f.query != "" {
		route += "?" + f.query
	}
	req := httptest.NewRequest(method, route, bytes.NewReader(body)).WithContext(f.t.Context())
	req.AddCookie(&http.Cookie{Name: "pennyos_session", Value: f.session})
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	f.handler.ServeHTTP(rec, req)
	if rec.Code != want {
		f.t.Fatalf("%s %s returned %d, want %d: %.180s", method, path, rec.Code, want, rec.Body.String())
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		f.t.Fatal("private response is cacheable")
	}
	op, params, err := f.contract.FindRoute(req)
	check(f.t, err)
	response := &openapi3filter.ResponseValidationInput{
		RequestValidationInput: &openapi3filter.RequestValidationInput{Request: req, Route: op, PathParams: params},
		Status:                 rec.Code, Header: rec.Header(), Options: &openapi3filter.Options{IncludeResponseStatus: true},
	}
	response.SetBodyBytes(rec.Body.Bytes())
	check(f.t, openapi3filter.ValidateResponse(f.t.Context(), response))
	return rec.Body.Bytes()
}

func (f *fixture) request(method, path string, input any, want int) []byte {
	f.t.Helper()
	return f.call(method, "finance/"+path, input, want)
}

func decode[T any](t *testing.T, body []byte) T {
	t.Helper()
	var result T
	check(t, json.Unmarshal(body, &result))
	return result
}

func newAccountInput(kind string) object {
	return object{"name": "Test " + kind, "kind": kind, "owner": "personal", "included": true, "currency": "USD", "method": "reported"}
}

func (f *fixture) create(input object) accountDetail {
	f.t.Helper()
	return decode[accountDetail](f.t, f.request("POST", "accounts", input, 201))
}

func (f *fixture) open(kind, amount string) accountDetail {
	f.t.Helper()
	input := newAccountInput(kind)
	if amount != "" {
		input["opening"] = object{"date": "2026-04-30", "amount": amount}
	}
	return f.create(input)
}

func (f *fixture) detail(id string) accountDetail {
	f.t.Helper()
	return decode[accountDetail](f.t, f.request("GET", "accounts/"+id, nil, 200))
}

func TestPrivateAccountLifecycle(t *testing.T) {
	f := newFixture(t)
	other := f.anotherWorkspace()
	stranger := newFixture(t)
	a := f.open("brokerage", "9007199254740993.45")
	if a.Balance == nil || *a.Balance != "9007199254740993.45" || !a.Capabilities.Holdings || len(a.Sources) != 1 {
		t.Fatal("lost balance precision or source")
	}
	path := "accounts/" + a.ID
	wrong := newAccountInput("loan")
	wrong["embeddedIn"] = a.ID
	for _, outsider := range []*fixture{other, stranger, f.with("mode=fixture")} {
		outsider.request("GET", path, nil, 404)
		outsider.request("PUT", path, a.accountInput, 404)
		outsider.request("POST", "accounts", wrong, 404)
		if len(decode[[]account](t, outsider.request("GET", "accounts", nil, 200))) != 0 {
			t.Fatal("account escaped scope")
		}
	}
	stranger.workspace = f.workspace
	stranger.request("GET", "accounts", nil, 403)
	stranger.request("POST", path+"/sources", object{"label": "Other", "reference": "12"}, 403)
	f.with("views=household").request("GET", "accounts", nil, 403)
	f.with("mode=simulated").request("GET", "accounts", nil, 400)
	optional := newAccountInput("bank")
	optional["owner"] = "household"
	f.request("POST", "accounts", optional, 403)
	input := newAccountInput("bank")
	input["opening"] = object{"date": "2026-04-30", "amount": "1.005"}
	f.request("POST", "accounts", input, 400)
	match := object{"label": "Second statement", "reference": "broker-17"}
	result := decode[accountDetail](t, f.request("POST", path+"/sources", match, 201))
	if len(result.Sources) != 2 || result.Sources[1].Verified {
		t.Fatal("new link should need verification")
	}
	src := result.Sources[1].ID
	value := object{"sourceId": src, "date": "2026-04-30", "amount": "100.50"}
	f.request("POST", path+"/valuations", value, 400)
	f.request("PUT", path+"/sources/"+src, object{"verified": true, "fields": []string{"balance", "basis"}}, 200)
	f.request("POST", path+"/valuations", value, 201)
	for i, id := range []string{src, a.Sources[0].ID} {
		line := object{"symbol": "fund", "quantity": "0.12345678", "value": "110.20", "basis": []any{"80", nil}[i]}
		f.request("POST", path+"/positions", object{"date": "2026-04-30", "sourceId": id, "positions": []any{line}}, 201)
	}
	detail := f.detail(a.ID)
	if len(detail.Values) != 2 || *detail.Balance != "100.50" || detail.ValueSource != src || *detail.Positions[0].Basis != "80.00" || detail.Positions[0].Quantity != "0.12345678" {
		t.Fatal("failed to reconcile distinct authoritative sources")
	}
	if len(decode[[]account](t, f.request("GET", "accounts", nil, 200))) != 1 {
		t.Fatal("duplicate account or partially committed invalid input")
	}
	foreign := other.open("bank", "75")
	f.request("POST", path+"/valuations", object{"date": "2026-04-30", "amount": "42", "sourceId": foreign.Sources[0].ID}, 400)
	f.request("PUT", path+"/sources/"+foreign.Sources[0].ID, object{"verified": true, "fields": []string{"balance"}}, 404)
	f.request("POST", path+"/valuations", object{"date": "2026-05-01", "amount": nil, "sourceId": src}, 201)
	detail = f.detail(a.ID)
	if detail.Balance != nil || detail.Effective != "2026-05-01" {
		t.Fatal("unknown became a known value")
	}
	var count int
	check(t, f.pool.QueryRow(t.Context(), `SELECT count(*) FROM pennyos.accounts`).Scan(&count))
	if count != 0 {
		t.Fatal("transaction scope leaked")
	}
	_, err := f.admin.Exec(t.Context(), `UPDATE pennyos.memberships SET revoked_at=now() WHERE workspace_id=$1::uuid`, f.workspace)
	check(t, err)
	f.request("GET", path, nil, 403)
}

func TestAccountCategories(t *testing.T) {
	f := newFixture(t).with("mode=fixture")
	for _, kind := range []string{"bank", "card", "loan", "brokerage", "retirement", "hsa", "asset", "property", "liability"} {
		a := f.open(kind, "")
		if a.Kind != kind || a.Mode != "fixture" || a.Balance != nil || a.Positions != nil {
			t.Fatalf("unexpected %s defaults", kind)
		}
	}
	if len(decode[[]account](t, f.with("").request("GET", "accounts", nil, 200))) != 0 {
		t.Fatal("fixture affected actual records")
	}
}
