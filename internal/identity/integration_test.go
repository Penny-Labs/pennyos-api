package identity

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/penny-labs/pennyos-api/internal/database"
	"github.com/pquerna/otp/totp"
)

const fixturePassword = "fixture password with no real account"

func TestLocalIdentityAndWorkspaceIsolation(t *testing.T) {
	runtimeURL := os.Getenv("PENNYOS_TEST_RUNTIME_DATABASE_URL")
	adminURL := os.Getenv("PENNYOS_TEST_DATABASE_URL")
	if runtimeURL == "" || adminURL == "" {
		t.Skip("set disposable PostgreSQL runtime and migrator URLs after applying migrations")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	config, err := pgxpool.ParseConfig(runtimeURL)
	must(t, err)
	config.MaxConns = 1
	config.AfterConnect = database.CheckRuntime
	pool, err := pgxpool.NewWithConfig(ctx, config)
	must(t, err)
	defer pool.Close()
	adminConfig, err := pgxpool.ParseConfig(adminURL)
	must(t, err)
	if err := database.ProvisionRuntime(ctx, adminConfig, "this-is-not-the-runtime-password"); err == nil {
		t.Fatal("role provisioning accepted a different password for the existing role")
	}
	admin, err := pgx.Connect(ctx, adminURL)
	must(t, err)
	defer func() { _ = admin.Close(ctx) }()
	if err := database.CheckRuntime(ctx, admin); err == nil {
		t.Fatal("migration role was accepted as a runtime role")
	}

	key := make([]byte, 32)
	_, err = rand.Read(key)
	must(t, err)
	s, err := New(pool, key, "http://localhost:8080")
	must(t, err)
	now := time.Now().Truncate(30 * time.Second)
	s.now = func() time.Time { return now }
	address := net.ParseIP("2001:db8::")
	_, err = rand.Read(address[4:])
	must(t, err)
	remote := net.JoinHostPort(address.String(), "12345")
	router := chi.NewRouter()
	router.Mount("/v1", http.HandlerFunc(s.Handler().ServeHTTP))
	request := func(method, path string, body any, cookie *http.Cookie, status int) *httptest.ResponseRecorder {
		t.Helper()
		payload, err := json.Marshal(body)
		must(t, err)
		req := httptest.NewRequest(method, "http://localhost:8080/v1"+path, bytes.NewReader(payload)).WithContext(ctx)
		req.RemoteAddr = remote
		req.Header.Set("Content-Type", "application/json")
		if cookie != nil {
			req.AddCookie(cookie)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != status {
			t.Fatalf("%s %s returned %d, want %d", method, path, rec.Code, status)
		}
		return rec
	}
	post := func(path string, body any, cookie *http.Cookie, status int) *httptest.ResponseRecorder {
		t.Helper()
		return request(http.MethodPost, path, body, cookie, status)
	}
	finishSetup := func(grant, kind string) (string, []string) {
		t.Helper()
		setup := decodeFixture[setupResult](t, post("/auth/setup/start", setupInput{Token: grant, Password: fixturePassword, Kind: kind, WorkspaceName: "My first home"}, nil, http.StatusOK))
		retry := decodeFixture[setupResult](t, post("/auth/setup/start", setupInput{Token: grant, Password: fixturePassword, Kind: kind, WorkspaceName: "My first home"}, nil, http.StatusOK))
		post("/auth/setup/finish", codeInput{setup.SetupToken, "000000"}, nil, http.StatusUnauthorized)
		uri, err := url.Parse(retry.TOTPURI)
		must(t, err)
		secret := uri.Query().Get("secret")
		code, err := totp.GenerateCode(secret, now)
		must(t, err)
		codes := decodeFixture[codesResult](t, post("/auth/setup/finish", codeInput{retry.SetupToken, code}, nil, http.StatusOK))
		post("/auth/setup/finish", codeInput{retry.SetupToken, code}, nil, http.StatusUnauthorized)
		return secret, codes.RecoveryCodes
	}
	signInWith := func(email, secret string, remember *bool) *http.Cookie {
		t.Helper()
		token := decodeFixture[tokenResult](t, post("/auth/password/start", passwordInput{email, fixturePassword}, nil, http.StatusOK)).Token
		request(http.MethodGet, "/workspace", nil, nil, http.StatusUnauthorized)
		now = now.Add(30 * time.Second)
		code, err := totp.GenerateCode(secret, now)
		must(t, err)
		credentials := map[string]any{"token": token, "code": code}
		if remember != nil {
			credentials["remember"] = *remember
		}
		rec := post("/auth/password/finish", credentials, nil, http.StatusNoContent)
		post("/auth/password/finish", codeInput{token, code}, nil, http.StatusUnauthorized)
		cookies := rec.Result().Cookies()
		if len(cookies) != 1 || !cookies[0].HttpOnly {
			t.Fatal("password plus MFA did not establish a protected session cookie")
		}
		persistent := remember == nil || *remember
		if (persistent && cookies[0].MaxAge != int(sessionLifetime.Seconds())) || (!persistent && cookies[0].MaxAge != 0) {
			t.Fatal("session persistence does not match the login choice")
		}
		return cookies[0]
	}
	signIn := func(email, secret string) *http.Cookie { return signInWith(email, secret, nil) }
	newTester := func() (string, []string, *http.Cookie, workspaceContext) {
		t.Helper()
		email := "tester-" + rand.Text() + "@example.test"
		grant, err := s.IssueSetup(ctx, email, false)
		must(t, err)
		secret, codes := finishSetup(grant, "enroll")
		cookie := signIn(email, secret)
		view := decodeFixture[workspaceContext](t, request(http.MethodGet, "/workspace", nil, cookie, http.StatusOK))
		return email, codes, cookie, view
	}
	aliceEmail, aliceCodes, alice, aliceView := newTester()
	bobEmail, _, bob, bobView := newTester()
	if aliceView.WorkspaceID == bobView.WorkspaceID || aliceView.UserID == bobView.UserID {
		t.Fatal("testers did not get separate identities and workspaces")
	}
	for _, view := range []workspaceContext{aliceView, bobView} {
		if view.Features != (features{Personal: true}) {
			t.Fatalf("new account feature defaults were %+v", view.Features)
		}
		var memberships int
		must(t, admin.QueryRow(ctx, `SELECT count(*) FROM pennyos.memberships WHERE user_id = $1::uuid`, view.UserID).Scan(&memberships))
		if memberships != 1 {
			t.Fatalf("retried setup created %d owner memberships", memberships)
		}
	}
	alicePath := "/workspaces/" + aliceView.WorkspaceID
	bobPath := "/workspaces/" + bobView.WorkspaceID
	another := decodeFixture[workspaceContext](t, post("/workspaces", map[string]string{"name": "  Family  "}, alice, http.StatusCreated))
	if another.Name != "Family" || another.UserID != aliceView.UserID || another.Features != (features{Personal: true}) {
		t.Fatalf("unexpected created workspace %+v", another)
	}
	post("/workspaces", map[string]string{"name": "family"}, alice, http.StatusConflict)
	post("/workspaces", map[string]string{"name": "  "}, alice, http.StatusBadRequest)
	post("/workspaces", map[string]string{"name": "Ignored", "userId": bobView.UserID}, alice, http.StatusBadRequest)
	picker := decodeFixture[[]workspaceContext](t, request(http.MethodGet, "/workspaces", nil, alice, http.StatusOK))
	if len(picker) != 2 || picker[0] != aliceView || picker[0].Name != "My first home" || picker[1] != another {
		t.Fatalf("incorrect picker: %+v", picker)
	}
	otherPath := "/workspaces/" + another.WorkspaceID
	request(http.MethodGet, otherPath, nil, bob, http.StatusForbidden)
	request(http.MethodGet, bobPath, nil, alice, http.StatusForbidden)
	request(http.MethodGet, otherPath, nil, alice, http.StatusOK)
	enable := map[string]bool{"previous": false, "enabled": true}
	request(http.MethodPut, otherPath+"/features/business", enable, bob, http.StatusForbidden)
	request(http.MethodPut, otherPath+"/features/business", enable, alice, http.StatusOK)
	request(http.MethodPut, otherPath+"/features/business", enable, alice, http.StatusConflict)
	request(http.MethodPut, otherPath+"/features/business", map[string]bool{"previous": true, "enabled": false}, alice, http.StatusOK)
	aliceFlags := decodeFixture[features](t, request(http.MethodPut, alicePath+"/features/household", enable, alice, http.StatusOK))
	bobFlags := decodeFixture[features](t, request(http.MethodPut, bobPath+"/features/business", enable, bob, http.StatusOK))
	if aliceFlags != (features{Personal: true, Household: true}) || bobFlags != (features{Personal: true, Business: true}) {
		t.Fatalf("activations were not independent: %+v %+v", aliceFlags, bobFlags)
	}
	both := decodeFixture[features](t, request(http.MethodPut, alicePath+"/features/business", enable, alice, http.StatusOK))
	if both != (features{Personal: true, Household: true, Business: true}) {
		t.Fatalf("the second activation changed the first flag: %+v", both)
	}

	aliceConnection := decodeFixture[connection](t, post(alicePath+"/connections", map[string]string{"label": "Alice fixture"}, alice, http.StatusCreated))
	bobConnection := decodeFixture[connection](t, post(bobPath+"/connections", map[string]string{"label": "Bob fixture"}, bob, http.StatusCreated))
	list := decodeFixture[[]connection](t, request(http.MethodGet, bobPath+"/connections", nil, bob, http.StatusOK))
	if len(list) != 1 || list[0].ID != bobConnection.ID {
		t.Fatal("connection listing crossed the workspace boundary")
	}
	originalID := bobPath + "/connections/" + aliceConnection.ID
	request(http.MethodGet, otherPath+"/connections/"+aliceConnection.ID, nil, alice, http.StatusNotFound)
	request(http.MethodGet, alicePath+"/connections", nil, bob, http.StatusForbidden)
	alicePath += "/connections/" + aliceConnection.ID
	bobPath += "/connections/" + bobConnection.ID
	request(http.MethodGet, originalID, nil, bob, http.StatusNotFound)
	request(http.MethodDelete, originalID, nil, bob, http.StatusNotFound)
	post(originalID+"/rotate", nil, bob, http.StatusNotFound)
	post("/workspaces/"+bobView.WorkspaceID+"/connections", map[string]string{"label": "injected", "credentialReference": aliceConnection.ID}, bob, http.StatusBadRequest)
	post(alicePath+"/fixture-read", nil, alice, http.StatusNoContent)
	readCredential := func() []byte {
		var ciphertext []byte
		must(t, admin.QueryRow(ctx, "SELECT ciphertext FROM pennyos.connection_credentials WHERE workspace_id = $1::uuid AND connection_id = $2::uuid",
			aliceView.WorkspaceID, aliceConnection.ID).Scan(&ciphertext))
		secret, err := s.open("connection:"+aliceView.WorkspaceID+":"+aliceConnection.ID, ciphertext)
		must(t, err)
		if bytes.Equal(secret, ciphertext) {
			t.Fatal("the fixture credential is stored as plaintext")
		}
		return secret
	}
	beforeRotate := readCredential()
	post(alicePath+"/rotate", nil, alice, http.StatusNoContent)
	afterRotate := readCredential()
	if bytes.Equal(beforeRotate, afterRotate) {
		t.Fatal("rotation did not replace the fixture credential")
	}
	metadata := request(http.MethodGet, alicePath, nil, alice, http.StatusOK)
	if bytes.Contains(metadata.Body.Bytes(), beforeRotate) || bytes.Contains(metadata.Body.Bytes(), afterRotate) {
		t.Fatal("protected credential was exposed in connection metadata")
	}
	transferred := decodeFixture[workspaceContext](t, request(http.MethodGet, "/workspace", nil, alice, http.StatusOK))
	if transferred.Features != both {
		t.Fatalf("fixture read changed optional features: %+v", transferred.Features)
	}

	var pid, reusedPID, visible int
	must(t, pool.QueryRow(ctx, `SELECT pg_backend_pid(), count(*) FROM pennyos.connections`).Scan(&pid, &visible))
	if visible != 0 {
		t.Fatal("a completed transaction left workspace scope on the pooled connection")
	}
	err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		_, err := scopedWorkspace(ctx, tx, bobView.UserID, bobView.WorkspaceID)
		if err != nil {
			return err
		}
		// Deliberately omit the workspace predicate to exercise PostgreSQL's policy.
		must(t, tx.QueryRow(ctx, `SELECT count(*) FROM pennyos.connections`).Scan(&visible))
		if visible != 1 {
			t.Fatalf("RLS returned %d connections for Bob", visible)
		}
		_, err = tx.Exec(ctx, `INSERT INTO pennyos.connection_credentials (workspace_id, connection_id, ciphertext)
			VALUES ($1::uuid, $2::uuid, '\x01')`, bobView.WorkspaceID, aliceConnection.ID)
		return err
	})
	var constraint *pgconn.PgError
	if !errors.As(err, &constraint) || constraint.Code != "23503" {
		t.Fatalf("cross-workspace credential reference did not fail its foreign key: %v", err)
	}
	must(t, pool.QueryRow(ctx, `SELECT pg_backend_pid(), count(*) FROM pennyos.connections`).Scan(&reusedPID, &visible))
	if visible != 0 || pid != reusedPID {
		t.Fatal("workspace scope survived rollback or the test did not reuse its connection")
	}
	alicePrincipal, err := s.authenticate(ctx, alice.Value)
	must(t, err)
	intent, err := s.newReadIntent(ctx, alicePrincipal, aliceConnection.ID)
	must(t, err)
	request(http.MethodDelete, alicePath, nil, alice, http.StatusNoContent)
	if err := s.executeFixtureRead(ctx, intent); !errors.Is(err, errForbidden) {
		t.Fatalf("revoked connection job was not denied: %v", err)
	}
	if err := s.executeFixtureRead(ctx, ReadIntent{}); !errors.Is(err, errForbidden) {
		t.Fatalf("job without context was not denied: %v", err)
	}

	bobPrincipal, err := s.authenticate(ctx, bob.Value)
	must(t, err)
	intent, err = s.newReadIntent(ctx, bobPrincipal, bobConnection.ID)
	must(t, err)
	_, err = admin.Exec(ctx, `UPDATE pennyos.sessions SET fresh_until = now() - interval '1 second' WHERE user_id = $1::uuid`, bobView.UserID)
	must(t, err)
	post(bobPath+"/rotate", nil, bob, http.StatusForbidden)
	_, err = admin.Exec(ctx, `UPDATE pennyos.memberships SET revoked_at = now() WHERE user_id = $1::uuid`, bobView.UserID)
	must(t, err)
	request(http.MethodGet, "/workspace", nil, bob, http.StatusForbidden)
	_, err = admin.Exec(ctx, "DELETE FROM pennyos.memberships WHERE user_id = $1::uuid", bobView.UserID)
	must(t, err)
	request(http.MethodGet, "/workspace", nil, bob, http.StatusForbidden)
	request(http.MethodPut, "/workspaces/"+bobView.WorkspaceID+"/features/household", enable, bob, http.StatusForbidden)
	if err := s.executeFixtureRead(ctx, intent); !errors.Is(err, errForbidden) {
		t.Fatalf("job with revoked membership was not denied: %v", err)
	}

	recover := recoveryInput{passwordInput{aliceEmail, fixturePassword}, aliceCodes[0]}
	reset := decodeFixture[tokenResult](t, post("/auth/recovery", recover, nil, http.StatusOK))
	post("/auth/recovery", recover, nil, http.StatusUnauthorized)
	secret, _ := finishSetup(reset.Token, "reset")
	request(http.MethodGet, "/workspace", nil, alice, http.StatusUnauthorized)
	alice = signIn(aliceEmail, secret)
	recovered := decodeFixture[workspaceContext](t, request(http.MethodGet, "/workspace", nil, alice, http.StatusOK))
	if recovered.WorkspaceID != aliceView.WorkspaceID || recovered.Features != both {
		t.Fatal("recovery changed the workspace or its feature settings")
	}

	remember := false
	secondSession := signInWith(aliceEmail, secret, &remember)
	now = now.Add(30 * time.Second)
	reauthCode, err := totp.GenerateCode(secret, now)
	must(t, err)
	rotation := post("/auth/reauth/password", map[string]string{"password": fixturePassword, "code": reauthCode}, secondSession, http.StatusNoContent).Result().Cookies()
	if len(rotation) != 1 || !rotation[0].HttpOnly || rotation[0].MaxAge != 0 {
		t.Fatal("reauthentication made a temporary session persistent")
	}
	request(http.MethodGet, "/workspaces", nil, secondSession, http.StatusUnauthorized)
	secondSession = rotation[0]
	request(http.MethodGet, "/workspaces", nil, secondSession, http.StatusOK)
	post("/auth/logout-all", nil, alice, http.StatusNoContent)
	request(http.MethodGet, "/workspaces", nil, secondSession, http.StatusUnauthorized)
	request(http.MethodGet, "/workspaces", nil, alice, http.StatusUnauthorized)
	operatorReset, err := s.IssueSetup(ctx, bobEmail, true)
	must(t, err)
	finishSetup(operatorReset, "reset")
	request(http.MethodGet, "/workspace", nil, bob, http.StatusUnauthorized)
}

func decodeFixture[T any](t *testing.T, response *httptest.ResponseRecorder) T {
	t.Helper()
	var result T
	must(t, json.Unmarshal(response.Body.Bytes(), &result))
	return result
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
