// Package simplefin reads the SimpleFIN Bridge protocol. No caller can
// supply an arbitrary server, redirect destination or authentication header.
package simplefin

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var (
	ErrToken       = errors.New("invalid_simplefin_token")
	ErrClaim       = errors.New("simplefin_claim_failed")
	ErrRevoked     = errors.New("simplefin_access_denied")
	ErrConnection  = errors.New("simplefin_institution")
	ErrUnavailable = errors.New("simplefin_unavailable")
	ErrIncomplete  = errors.New("simplefin_incomplete")
	ErrRate        = errors.New("simplefin_rate_limit")
	claimPath      = regexp.MustCompile(`^/simplefin/claim/[A-Za-z0-9._~=-]+$`)
)

type Client struct{ http *http.Client }

func New() *Client {
	return &Client{http: &http.Client{
		Timeout:       20 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

// Validate both URLs, including the one returned by the token endpoint.
// Tokens and URL-bearing transport errors must not appear in logs or errors.
func bridgeURL(raw string) (*url.URL, bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || (u.Host != "bridge.simplefin.org" && u.Host != "beta-bridge.simplefin.org") ||
		u.Opaque != "" || u.RawPath != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return nil, false
	}
	return u, true
}

func accessURL(value []byte) (*url.URL, bool) {
	u, ok := bridgeURL(string(value))
	if !ok || u.User == nil || u.User.Username() == "" || strings.TrimSuffix(u.Path, "/") != "/simplefin" {
		return nil, false
	}
	password, ok := u.User.Password()
	return u, ok && password != ""
}

func (c *Client) Claim(ctx context.Context, token string) ([]byte, error) {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(token))
	if err != nil {
		return nil, ErrToken
	}
	u, ok := bridgeURL(string(raw))
	if !ok || u.User != nil || !claimPath.MatchString(u.Path) || strings.HasSuffix(u.Path, "/.") || strings.HasSuffix(u.Path, "/..") {
		return nil, ErrToken
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), nil)
	if err != nil {
		return nil, ErrToken
	}
	res, err := c.http.Do(req)
	if err != nil {
		return nil, ErrClaim
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return nil, ErrClaim
	}
	value, err := io.ReadAll(io.LimitReader(res.Body, 8193))
	if err != nil || len(value) > 8192 {
		return nil, ErrClaim
	}
	value = bytes.TrimSpace(value)
	if _, ok = accessURL(value); !ok {
		return nil, ErrClaim
	}
	return value, nil
}

type Transaction struct {
	ID          string `json:"id"`
	Amount      string `json:"amount"`
	Description string `json:"description"`
	Posted      int64  `json:"posted"`
	Pending     bool   `json:"pending"`
}

type Account struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Connection     string `json:"conn_id"`
	ConnectionName string `json:"conn_name"`
	Org            struct {
		ID     string `json:"id"`
		Name   string `json:"name"`
		Domain string `json:"domain"`
	} `json:"org"`
	Currency     string        `json:"currency"`
	Balance      string        `json:"balance"`
	BalanceDate  int64         `json:"balance-date"`
	Transactions []Transaction `json:"transactions"`
}

// Reference is stable across retries and reconnects. IDs need only be
// unique within the institution (v1) or connection (v2).
func (a Account) Reference() string {
	namespace := a.Connection
	if namespace == "" {
		namespace = a.Org.Domain + "/" + a.Org.ID
	}
	sum := sha256.Sum256([]byte(namespace + "\x00" + a.ID))
	return "sf-" + hex.EncodeToString(sum[:])
}

type Query struct {
	AccountID string
	From      time.Time
	Through   time.Time
}

func (c *Client) Read(ctx context.Context, access []byte, q Query) ([]Account, error) {
	u, ok := accessURL(access)
	if !ok {
		return nil, ErrRevoked
	}
	user := u.User.Username()
	password, _ := u.User.Password()
	u.User = nil
	u.Path = "/simplefin/accounts"
	params := url.Values{}
	params.Set("version", "2")
	if q.AccountID == "" {
		params.Set("balances-only", "1")
	} else {
		params.Set("account", q.AccountID)
		params.Set("start-date", strconv.FormatInt(q.From.Unix(), 10))
		params.Set("end-date", strconv.FormatInt(q.Through.AddDate(0, 0, 1).Unix(), 10))
	}
	u.RawQuery = params.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, ErrUnavailable
	}
	req.Header.Set("Accept", "application/json")
	req.SetBasicAuth(user, password)
	res, err := c.http.Do(req)
	if err != nil {
		return nil, ErrUnavailable
	}
	defer func() { _ = res.Body.Close() }()
	switch res.StatusCode {
	case 401, 403:
		return nil, ErrRevoked
	case 429:
		return nil, ErrRate
	case 200:
	default:
		return nil, ErrUnavailable
	}
	return decode(res.Body, q)
}

// Bridge supports both legacy errors and structured error codes. Present
// safe, actionable classes without echoing provider text or partial data.
func decode(body io.Reader, q Query) ([]Account, error) {
	var data struct {
		Errors   []string `json:"errors"`
		Problems []struct {
			Code string `json:"code"`
		} `json:"errlist"`
		Accounts []Account `json:"accounts"`
	}
	reader := json.NewDecoder(body)
	if reader.Decode(&data) != nil || reader.Decode(new(json.RawMessage)) != io.EOF {
		return nil, ErrIncomplete
	}
	for _, issue := range data.Problems {
		switch issue.Code {
		case "gen.auth":
			return nil, ErrRevoked
		case "con.auth":
			return nil, ErrConnection
		}
	}
	if len(data.Errors) != 0 || len(data.Problems) != 0 || data.Accounts == nil {
		return nil, ErrIncomplete
	}
	out := []Account{}
	seen := map[string]bool{}
	for _, a := range data.Accounts {
		if q.AccountID != "" && a.ID != q.AccountID {
			continue
		}
		if a.ID == "" || a.Name == "" || a.Currency == "" || seen[a.Reference()] {
			return nil, ErrIncomplete
		}
		seen[a.Reference()] = true
		if q.AccountID == "" {
			a.Transactions = nil
		}
		out = append(out, a)
	}
	return out, nil
}
