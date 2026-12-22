package identity

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/pquerna/otp"
	"github.com/pquerna/otp/totp"
	"golang.org/x/crypto/argon2"
)

const (
	passwordSaltSize = 16
	passwordKeySize  = 32
)

func (s *Service) hashPassword(ctx context.Context, password string, salt []byte) ([]byte, error) {
	select {
	case s.passwordSlots <- struct{}{}:
		defer func() { <-s.passwordSlots }()
	default:
		return nil, errThrottled
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return argon2.IDKey([]byte(password), salt, 3, 64*1024, 1, passwordKeySize), nil
}

func (s *Service) makePassword(ctx context.Context, password string) ([]byte, error) {
	if utf8.RuneCountInString(password) < 15 || len(password) > 512 {
		return nil, errInvalid
	}
	salt := make([]byte, passwordSaltSize)
	if _, err := rand.Read(salt); err != nil {
		return nil, err
	}
	key, err := s.hashPassword(ctx, password, salt)
	return append(salt, key...), err
}

func (s *Service) verifyPassword(ctx context.Context, password string, stored []byte) error {
	if len(password) > 512 {
		return errUnauthorized
	}
	hasPassword := len(stored) == passwordSaltSize+passwordKeySize
	if !hasPassword {
		stored = make([]byte, passwordSaltSize+passwordKeySize)
	}
	key, err := s.hashPassword(ctx, password, stored[:passwordSaltSize])
	if err != nil {
		return err
	}
	if subtle.ConstantTimeCompare(stored[passwordSaltSize:], key) != 1 || !hasPassword {
		return errUnauthorized
	}
	return nil
}

func matchingTOTPStep(secret, code string, after int64, now time.Time) (int64, error) {
	step := now.Unix() / 30
	for _, offset := range []int64{0, -1, 1} {
		attempt := step + offset
		valid, err := totp.ValidateCustom(code, secret, time.Unix(attempt*30, 0), totp.ValidateOpts{
			Period: 30, Digits: otp.DigitsSix, Algorithm: otp.AlgorithmSHA1,
		})
		if err == nil && valid && attempt > after {
			return attempt, nil
		}
	}
	return 0, errUnauthorized
}

func (s *Service) verifyMFA(ctx context.Context, tx pgx.Tx, a account, code string) error {
	if len(a.totp) == 0 {
		return errUnauthorized
	}
	secret, err := s.open("totp:"+a.id, a.totp)
	if err != nil {
		return err
	}
	step, err := matchingTOTPStep(string(secret), code, a.lastTOTPStep, s.now())
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE pennyos.users SET totp_counter = $1 WHERE id = $2::uuid`, step, a.id)
	return err
}

// IssueSetup creates a pending local account or issues an operator reset for
// an existing account. Only the operator CLI exposes this operation.
func (s *Service) IssueSetup(ctx context.Context, email string, reset bool) (string, error) {
	email, err := normalizedEmail(email)
	if err != nil {
		return "", err
	}
	var token string
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if !reset {
			if _, err := tx.Exec(ctx, `INSERT INTO pennyos.users(email) VALUES($1) ON CONFLICT (email) DO NOTHING`, email); err != nil {
				return err
			}
		}
		var user string
		var active bool
		err := tx.QueryRow(ctx, `SELECT id::text, active FROM pennyos.users WHERE email = $1 FOR UPDATE`, email).Scan(&user, &active)
		if err != nil {
			return deniedIfMissing(err)
		}
		if active != reset {
			return errors.New("account state does not match the requested setup operation")
		}
		if _, err := tx.Exec(ctx, `DELETE FROM pennyos.auth_flows
			WHERE user_id = $1::uuid AND kind IN ('enroll', 'reset', 'setup')`, user); err != nil {
			return err
		}
		kind := "enroll"
		if reset {
			kind = "reset"
		}
		token, err = createFlow(ctx, tx, user, kind, nil, time.Hour)
		return err
	})
	return token, err
}

type setupDetails struct {
	WorkspaceName string
	Kind          string
	PasswordHash  []byte
	TOTPSecret    string
	GrantHash     []byte
}

type setupResult struct {
	SetupToken string `json:"setupToken"`
	TOTPURI    string `json:"totpUri"`
}

func (s *Service) startSetup(ctx context.Context, token, password, kind, name string) (setupResult, error) {
	if kind != "enroll" && kind != "reset" {
		return setupResult{}, errInvalid
	}
	if kind == "enroll" {
		if name == "" {
			name = "Personal"
		}
		if !validName(name) {
			return setupResult{}, errInvalid
		}
	}
	hash, err := s.makePassword(ctx, password)
	if err != nil {
		return setupResult{}, err
	}
	var result setupResult
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var userID string
		err := tx.QueryRow(ctx, `SELECT user_id::text FROM pennyos.auth_flows
			WHERE token_hash = $1 AND kind = $2 AND expires_at > now()`, digest(token), kind).Scan(&userID)
		if err != nil {
			return deniedIfMissing(err)
		}
		a, err := getAccount(ctx, tx, userID)
		if err != nil {
			return err
		}
		var valid bool
		err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM pennyos.auth_flows
			WHERE token_hash = $1 AND kind = $2 AND expires_at > clock_timestamp())`, digest(token), kind).Scan(&valid)
		if err != nil {
			return err
		}
		if !valid || a.active != (kind == "reset") {
			return errUnauthorized
		}
		key, err := totp.Generate(totp.GenerateOpts{Issuer: "PennyOS", AccountName: a.email, SecretSize: 20})
		if err != nil {
			return err
		}
		details, err := json.Marshal(setupDetails{
			Kind: kind, WorkspaceName: name, PasswordHash: hash, TOTPSecret: key.Secret(), GrantHash: digest(token),
		})
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM pennyos.auth_flows WHERE user_id = $1::uuid AND kind = 'setup'`, a.id); err != nil {
			return err
		}
		result.TOTPURI = key.URL()
		result.SetupToken, err = createFlow(ctx, tx, a.id, "setup", s.seal("setup:"+a.id, details), setupLifetime)
		return err
	})
	return result, err
}

func (s *Service) finishSetup(ctx context.Context, token, code string) ([]string, error) {
	var recovery []string
	err := s.withFlow(ctx, token, "setup", func(tx pgx.Tx, a account, payload []byte) error {
		raw, err := s.open("setup:"+a.id, payload)
		if err != nil {
			return err
		}
		var details setupDetails
		if err := json.Unmarshal(raw, &details); err != nil {
			return err
		}
		var grantValid bool
		err = tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM pennyos.auth_flows
			WHERE token_hash = $1 AND kind = $2 AND expires_at > clock_timestamp())`, details.GrantHash, details.Kind).Scan(&grantValid)
		if err != nil {
			return err
		}
		if !grantValid || a.active != (details.Kind == "reset") {
			return errUnauthorized
		}
		counter, err := matchingTOTPStep(details.TOTPSecret, code, -1, s.now())
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE pennyos.users SET active = true, password_hash = $1,
			totp_secret = $2, totp_counter = $3 WHERE id = $4::uuid`,
			details.PasswordHash, s.seal("totp:"+a.id, []byte(details.TOTPSecret)), counter, a.id); err != nil {
			return err
		}
		if a.active {
			if _, err := tx.Exec(ctx, `DELETE FROM pennyos.passkeys WHERE user_id = $1::uuid`, a.id); err != nil {
				return err
			}
		} else if _, err := provisionWorkspace(ctx, tx, a.id, details.WorkspaceName); err != nil {
			return err
		}
		if err := revokeCredentials(ctx, tx, a.id); err != nil {
			return err
		}
		recovery, err = issueRecoveryCodes(ctx, tx, a.id)
		return err
	})
	return recovery, err
}

func revokeCredentials(ctx context.Context, tx pgx.Tx, user string) error {
	if _, err := tx.Exec(ctx, `DELETE FROM pennyos.sessions WHERE user_id = $1::uuid`, user); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `DELETE FROM pennyos.auth_flows WHERE user_id = $1::uuid`, user)
	return err
}

func issueRecoveryCodes(ctx context.Context, tx pgx.Tx, user string) ([]string, error) {
	if _, err := tx.Exec(ctx, `DELETE FROM pennyos.recovery_codes WHERE user_id = $1::uuid`, user); err != nil {
		return nil, err
	}
	codes := make([]string, 8)
	for i := range codes {
		codes[i] = rand.Text()
		if _, err := tx.Exec(ctx, `INSERT INTO pennyos.recovery_codes(user_id, code_hash)
			VALUES ($1::uuid, $2)`, user, digest(codes[i])); err != nil {
			return nil, err
		}
	}
	return codes, nil
}

func (s *Service) recoverMFA(ctx context.Context, email, password, code string) (string, error) {
	user, err := accountID(ctx, s.db, email)
	if err != nil {
		if errors.Is(err, errUnauthorized) {
			return "", s.verifyPassword(ctx, password, nil)
		}
		return "", err
	}
	var token string
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		a, err := getAccount(ctx, tx, user)
		if err != nil {
			return err
		}
		if err := s.verifyPassword(ctx, password, a.passwordHash); err != nil {
			return err
		}
		if !a.active {
			return errUnauthorized
		}
		result, err := tx.Exec(ctx, `DELETE FROM pennyos.recovery_codes WHERE user_id = $1::uuid AND code_hash = $2`, a.id, digest(code))
		if err != nil {
			return err
		}
		if result.RowsAffected() != 1 {
			return errUnauthorized
		}
		token, err = createFlow(ctx, tx, user, "reset", nil, setupLifetime)
		return err
	})
	return token, err
}

func (s *Service) startPassword(ctx context.Context, email, password string) (string, error) {
	user, err := accountID(ctx, s.db, email)
	if err != nil {
		if errors.Is(err, errUnauthorized) {
			return "", s.verifyPassword(ctx, password, nil)
		}
		return "", err
	}
	var token string
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		a, err := getAccount(ctx, tx, user)
		if err != nil {
			return err
		}
		if err := s.verifyPassword(ctx, password, a.passwordHash); err != nil {
			return err
		}
		if !a.active {
			return errUnauthorized
		}
		token, err = createFlow(ctx, tx, user, "password", nil, setupLifetime)
		return err
	})
	return token, err
}

func (s *Service) finishPassword(ctx context.Context, token, code string, persistent bool) (string, error) {
	var session string
	err := s.withFlow(ctx, token, "password", func(tx pgx.Tx, a account, _ []byte) error {
		if !a.active {
			return errUnauthorized
		}
		if err := s.verifyMFA(ctx, tx, a, code); err != nil {
			return err
		}
		var err error
		session, err = createSession(ctx, tx, a.id, persistent)
		return err
	})
	return session, err
}
