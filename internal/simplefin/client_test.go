package simplefin

import (
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

type testTransport func(*http.Request) (*http.Response, error)

func (fn testTransport) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }
func reply(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}
}

const claimURL = "https://beta-bridge.simplefin.org/simplefin/claim/fixture"
const accessURLForTest = "https://local:sample@beta-bridge.simplefin.org/simplefin"

// Only the one-use public DEMO token from the Bridge developer guide may
// be used for the optional live protocol check. CI stays entirely offline.
func TestBridgeDemo(t *testing.T) {
	token := os.Getenv("PENNYOS_TEST_BRIDGE_DEMO_TOKEN")
	if token == "" {
		t.Skip("no public Bridge demo selected")
	}
	raw, err := base64.StdEncoding.DecodeString(token)
	u, ok := bridgeURL(string(raw))
	if err != nil || !ok || !strings.HasPrefix(u.Path, "/simplefin/claim/DEMO-") {
		t.Fatal("expected a public demo token")
	}
	client := New()
	key, err := client.Claim(t.Context(), token)
	if err != nil {
		t.Fatal(err)
	}
	defer clear(key)
	accounts, err := client.Read(t.Context(), key, Query{})
	if err != nil || len(accounts) == 0 {
		t.Fatalf("read demo balances: %v, %d accounts", err, len(accounts))
	}
	today := time.Now().UTC().Truncate(24 * time.Hour)
	rows, err := client.Read(t.Context(), key, Query{AccountID: accounts[0].ID, From: today.AddDate(0, 0, -29), Through: today})
	if err != nil || len(rows) != 1 || rows[0].Reference() != accounts[0].Reference() {
		t.Fatalf("read demo transactions: %v, %d accounts", err, len(rows))
	}
	t.Logf("%d demo balances, %d entries on the selected account", len(accounts), len(rows[0].Transactions))
}

func TestClaimAndRead(t *testing.T) {
	c := New()
	from := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	c.http.Transport = testTransport(func(req *http.Request) (*http.Response, error) {
		if req.Method == "POST" {
			if req.URL.String() != claimURL {
				t.Fatal("unexpected claim URL")
			}
			return reply(200, accessURLForTest+"\n"), nil
		}
		username, pass, ok := req.BasicAuth()
		if req.URL.User != nil || !ok || username != "local" || pass != "sample" || req.URL.Path != "/simplefin/accounts" {
			t.Fatal("invalid access context")
		}
		q := req.URL.Query()
		if q.Get("version") != "2" {
			t.Fatal("protocol negotiation missing")
		}
		if q.Get("balances-only") != "" {
			if q.Get("balances-only") != "1" || len(q) != 2 {
				t.Fatal("invalid balance request")
			}
		} else if q.Get("start-date") != "1767225600" || q.Get("end-date") != "1767312000" || q.Get("account") != "sample & one" {
			t.Fatal("wrong account or date range")
		}
		return reply(200, `{"accounts":[{"id":"sample & one","conn_id":"one","currency":"USD","balance-date":1767225600,"balance":"12.34","name":"Checking","transactions":[{"amount":"12.34","description":"Credit","posted":1767225600,"id":"1"}]}]}`), nil
	})
	key, err := c.Claim(t.Context(), base64.StdEncoding.EncodeToString([]byte(claimURL)))
	if err != nil {
		t.Fatal(err)
	}
	balances, err := c.Read(t.Context(), key, Query{})
	if err != nil || len(balances) != 1 || len(balances[0].Transactions) != 0 {
		t.Fatal("balances leaked transactions")
	}
	data, err := c.Read(t.Context(), key, Query{AccountID: "sample & one", From: from, Through: from})
	if err != nil || len(data) != 1 || len(data[0].Transactions) != 1 || data[0].Reference() != balances[0].Reference() {
		t.Fatal("unexpected statement")
	}
}

func TestRejectedEndpointsDoNotReceiveRequests(t *testing.T) {
	c := New()
	c.http.Transport = testTransport(func(r *http.Request) (*http.Response, error) {
		t.Fatal("an unapproved endpoint reached the transport")
		return nil, nil
	})
	for _, addr := range []string{"https://localhost/simplefin/claim/sample", "https://example.org/simplefin/claim/sample", "http://bridge.simplefin.org/simplefin/claim/sample", claimURL + "?test", claimURL + "/.."} {
		_, err := c.Claim(t.Context(), base64.StdEncoding.EncodeToString([]byte(addr)))
		if !errors.Is(err, ErrToken) {
			t.Fatalf("unsafe claim result %v", err)
		}
	}
	if _, err := c.Read(t.Context(), []byte("https://local:sample@example.org/simplefin"), Query{}); !errors.Is(err, ErrRevoked) {
		t.Fatal("invalid destination")
	}
}

func TestProviderErrorsDoNotReturnSecretsOrPartialRecords(t *testing.T) {
	c := New()
	for _, tc := range []struct {
		status int
		body   string
		want   error
	}{
		{403, "private body", ErrRevoked},
		{429, "private body", ErrRate},
		{503, "private body", ErrUnavailable},
		{200, `{"accounts":[],"errors":["private body"]}`, ErrIncomplete},
		{200, `{"accounts":[],"errlist":[{"code":"con.auth","msg":"private body"}]}`, ErrConnection},
		{200, `{"accounts":[]}` + " trailing data", ErrIncomplete},
		{302, "private body", ErrUnavailable},
	} {
		calls := 0
		c.http.Transport = testTransport(func(r *http.Request) (*http.Response, error) {
			calls++
			res := reply(tc.status, tc.body)
			res.Header.Set("Location", "https://example.org")
			return res, nil
		})
		data, err := c.Read(t.Context(), []byte(accessURLForTest), Query{})
		if !errors.Is(err, tc.want) || data != nil || calls != 1 {
			t.Fatal("incorrect error handling")
		}
	}
	c.http.Transport = testTransport(func(r *http.Request) (*http.Response, error) { return reply(403, "private body"), nil })
	if _, err := c.Claim(t.Context(), base64.StdEncoding.EncodeToString([]byte(claimURL))); !errors.Is(err, ErrClaim) {
		t.Fatal("missing claim warning")
	}
}
