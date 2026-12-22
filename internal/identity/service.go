package identity

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/mail"
	"net/url"
	"strings"
	"sync/atomic"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	errConflict     = errors.New("state changed")
	errInvalid      = errors.New("invalid request")
	errUnauthorized = errors.New("authentication required or credentials invalid")
	errForbidden    = errors.New("workspace access denied")
	errFresh        = errors.New("fresh authentication required")
	errNotFound     = errors.New("resource not found")
	errThrottled    = errors.New("too many attempts")
)

const (
	sessionLifetime = 12 * time.Hour
	freshLifetime   = 5 * time.Minute
	setupLifetime   = 10 * time.Minute
)

type Service struct {
	db            *pgxpool.Pool
	secrets       cipher.AEAD
	passkeys      *webauthn.WebAuthn
	csrf          *http.CrossOriginProtection
	secureCookies bool
	passwordSlots chan struct{}
	lastCleanup   atomic.Int64
	now           func() time.Time
}

func New(db *pgxpool.Pool, key []byte, origin string) (*Service, error) {
	block, err := aes.NewCipher(key)
	if err != nil || len(key) != 32 {
		return nil, errors.New("PENNYOS_SECRET_KEY must contain 32 bytes")
	}
	originURL, err := url.Parse(origin)
	if err != nil || originURL.Hostname() == "" {
		return nil, errors.New("invalid authentication origin")
	}
	csrf := http.NewCrossOriginProtection()
	if err := csrf.AddTrustedOrigin(origin); err != nil {
		return nil, errors.New("configure the browser authentication origin")
	}
	csrf.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, http.StatusForbidden, struct {
			Code string `json:"code"`
		}{"invalid_request_origin"})
	}))
	box, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return nil, err
	}
	passkeys, err := webauthn.New(&webauthn.Config{
		RPID:          originURL.Hostname(),
		RPDisplayName: "PennyOS",
		RPOrigins:     []string{origin},
		AuthenticatorSelection: protocol.AuthenticatorSelection{
			ResidentKey:      protocol.ResidentKeyRequirementRequired,
			UserVerification: protocol.VerificationRequired,
		},
	})
	if err != nil {
		return nil, errors.New("configure passkeys for the authentication origin")
	}
	return &Service{
		db: db, secrets: box, passkeys: passkeys, csrf: csrf,
		secureCookies: originURL.Scheme == "https", passwordSlots: make(chan struct{}, 4), now: time.Now,
	}, nil
}

func normalizedEmail(email string) (string, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	address, err := mail.ParseAddress(email)
	if err != nil || address.Address != email || len(email) > 254 {
		return "", errInvalid
	}
	return email, nil
}

func digest(value string) []byte {
	hash := sha256.Sum256([]byte(value))
	return hash[:]
}

func (s *Service) seal(context string, secret []byte) []byte {
	return s.secrets.Seal(nil, nil, secret, []byte(context))
}

func (s *Service) open(context string, ciphertext []byte) ([]byte, error) {
	return s.secrets.Open(nil, nil, ciphertext, []byte(context))
}

type account struct {
	id, email    string
	passwordHash []byte
	totp         []byte
	lastTOTPStep int64
	active       bool
}

func getAccount(ctx context.Context, tx pgx.Tx, id string) (account, error) {
	var a account
	err := tx.QueryRow(ctx, `SELECT id::text, email, password_hash, totp_secret, totp_counter, active
		FROM pennyos.users WHERE id = $1::uuid FOR UPDATE`, id).
		Scan(&a.id, &a.email, &a.passwordHash, &a.totp, &a.lastTOTPStep, &a.active)
	return a, deniedIfMissing(err)
}

func accountID(ctx context.Context, db *pgxpool.Pool, email string) (string, error) {
	var id string
	err := db.QueryRow(ctx, `SELECT id::text FROM pennyos.users WHERE email = $1`, email).Scan(&id)
	return id, deniedIfMissing(err)
}

func deniedIfMissing(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return errUnauthorized
	}
	return err
}

func createFlow(ctx context.Context, tx pgx.Tx, user, kind string, details []byte, duration time.Duration) (string, error) {
	token := rand.Text()
	_, err := tx.Exec(ctx, `INSERT INTO pennyos.auth_flows(token_hash, kind, user_id, details, expires_at)
		VALUES ($1, $2, $3::uuid, $4, now() + $5::bigint * interval '1 second')`,
		digest(token), kind, user, details, int64(duration.Seconds()))
	return token, err
}

func (s *Service) withFlow(ctx context.Context, token, kind string, run func(pgx.Tx, account, []byte) error) error {
	if token == "" {
		return errUnauthorized
	}
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var user string
		err := tx.QueryRow(ctx, `SELECT user_id::text FROM pennyos.auth_flows
			WHERE token_hash = $1 AND kind = $2 AND expires_at > now()`, digest(token), kind).Scan(&user)
		if err != nil {
			return deniedIfMissing(err)
		}
		a, err := getAccount(ctx, tx, user)
		if err != nil {
			return err
		}
		var details []byte
		err = tx.QueryRow(ctx, `DELETE FROM pennyos.auth_flows
			WHERE token_hash = $1 AND kind = $2 AND expires_at > clock_timestamp()
			RETURNING details`, digest(token), kind).Scan(&details)
		if err != nil {
			return deniedIfMissing(err)
		}
		return run(tx, a, details)
	})
}

type principal struct {
	workspaceID string
	userID      string
	hash        []byte
	persistent  bool
}

func (s *Service) authenticate(ctx context.Context, token string) (principal, error) {
	if token == "" {
		return principal{}, errUnauthorized
	}
	p := principal{hash: digest(token)}
	err := s.db.QueryRow(ctx, `SELECT user_id::text, sessions.persistent FROM pennyos.sessions
		JOIN pennyos.users ON users.id = sessions.user_id
		WHERE token_hash = $1 AND expires_at > now() AND active`, p.hash).Scan(&p.userID, &p.persistent)
	return p, deniedIfMissing(err)
}

func createSession(ctx context.Context, tx pgx.Tx, user string, persistent bool) (string, error) {
	token := rand.Text()
	_, err := tx.Exec(ctx, `INSERT INTO pennyos.sessions(token_hash, user_id, expires_at, fresh_until, persistent)
		VALUES ($1, $2::uuid, now() + $3::bigint * interval '1 second', now() + $4::bigint * interval '1 second', $5)`,
		digest(token), user, int64(sessionLifetime.Seconds()), int64(freshLifetime.Seconds()), persistent)
	return token, err
}

func requireSession(ctx context.Context, tx pgx.Tx, p principal, fresh bool) error {
	var recentlyVerified bool
	err := tx.QueryRow(ctx, `SELECT fresh_until > now() FROM pennyos.sessions
		WHERE token_hash = $1 AND user_id = $2::uuid AND expires_at > now() FOR SHARE`, p.hash, p.userID).Scan(&recentlyVerified)
	if err != nil {
		return deniedIfMissing(err)
	}
	if fresh && !recentlyVerified {
		return errFresh
	}
	return nil
}

func refreshSession(ctx context.Context, tx pgx.Tx, p principal) (string, error) {
	result, err := tx.Exec(ctx, `DELETE FROM pennyos.sessions
		WHERE token_hash = $1 AND user_id = $2::uuid AND expires_at > now()`, p.hash, p.userID)
	if err != nil {
		return "", err
	}
	if result.RowsAffected() != 1 {
		return "", errUnauthorized
	}
	return createSession(ctx, tx, p.userID, p.persistent)
}

func (s *Service) limit(ctx context.Context, namespace, key string, maxAttempts int) error {
	bucket := namespace + ":" + hex.EncodeToString(digest(key))
	var attempts int
	err := s.db.QueryRow(ctx, `INSERT INTO pennyos.auth_attempts(bucket, attempts, resets_at)
		VALUES ($1, 1, now() + interval '5 minutes')
		ON CONFLICT (bucket) DO UPDATE SET
			attempts = CASE WHEN auth_attempts.resets_at <= now() THEN 1
				ELSE LEAST(auth_attempts.attempts + 1, $2::int + 1) END,
			resets_at = CASE WHEN auth_attempts.resets_at <= now() THEN EXCLUDED.resets_at
				ELSE auth_attempts.resets_at END
		RETURNING attempts`, bucket, maxAttempts).Scan(&attempts)
	if err != nil {
		return err
	}
	now := time.Now().Unix()
	last := s.lastCleanup.Load()
	if now-last > 300 && s.lastCleanup.CompareAndSwap(last, now) {
		_, _ = s.db.Exec(ctx, `DELETE FROM pennyos.auth_attempts WHERE resets_at <= now();
			DELETE FROM pennyos.auth_flows WHERE expires_at <= now();
			DELETE FROM pennyos.sessions WHERE expires_at <= now()`)
	}
	if attempts > maxAttempts {
		return errThrottled
	}
	return nil
}
