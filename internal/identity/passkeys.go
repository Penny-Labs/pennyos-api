package identity

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/jackc/pgx/v5"
)

type passkeyUser struct {
	account
	keys []webauthn.Credential
}

func (u passkeyUser) WebAuthnID() []byte                         { return []byte(u.id) }
func (u passkeyUser) WebAuthnName() string                       { return u.email }
func (u passkeyUser) WebAuthnDisplayName() string                { return u.email }
func (u passkeyUser) WebAuthnCredentials() []webauthn.Credential { return u.keys }

func getPasskeyUser(ctx context.Context, tx pgx.Tx, a account) (passkeyUser, error) {
	rows, err := tx.Query(ctx, `SELECT credential FROM pennyos.passkeys WHERE user_id = $1::uuid`, a.id)
	if err != nil {
		return passkeyUser{}, err
	}
	defer rows.Close()
	u := passkeyUser{account: a}
	for rows.Next() {
		var c webauthn.Credential
		if err := rows.Scan(&c); err != nil {
			return passkeyUser{}, err
		}
		u.keys = append(u.keys, c)
	}
	return u, rows.Err()
}

type passkeyOptions struct {
	Token   string `json:"token"`
	Options any    `json:"options"`
}

type passkeyFlow struct {
	Session webauthn.SessionData
	Hash    []byte
}

func (s *Service) beginRegisteredPasskey(ctx context.Context, p principal, kind string) (passkeyOptions, error) {
	var result passkeyOptions
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		a, err := getAccount(ctx, tx, p.userID)
		if err != nil {
			return err
		}
		if err := requireSession(ctx, tx, p, kind == "passkey-enroll"); err != nil {
			return err
		}
		user, err := getPasskeyUser(ctx, tx, a)
		if err != nil {
			return err
		}
		var session *webauthn.SessionData
		switch kind {
		case "passkey-enroll":
			if len(user.keys) >= 20 {
				return errInvalid
			}
			result.Options, session, err = s.passkeys.BeginRegistration(user,
				webauthn.WithExclusions(webauthn.Credentials(user.keys).CredentialDescriptors()))
		case "passkey-fresh":
			if len(user.keys) == 0 {
				return errUnauthorized
			}
			result.Options, session, err = s.passkeys.BeginLogin(user, webauthn.WithUserVerification(protocol.VerificationRequired))
		default:
			return errInvalid
		}
		if err != nil {
			return err
		}
		data, err := json.Marshal(passkeyFlow{Session: *session, Hash: p.hash})
		if err != nil {
			return err
		}
		result.Token, err = createFlow(ctx, tx, a.id, kind, data, freshLifetime)
		return err
	})
	return result, err
}

func (s *Service) addPasskey(ctx context.Context, p principal, token string, response []byte) error {
	parsed, err := protocol.ParseCredentialCreationResponseBytes(response)
	if err != nil {
		return errInvalid
	}
	return s.withFlow(ctx, token, "passkey-enroll", func(tx pgx.Tx, a account, details []byte) error {
		var flow passkeyFlow
		if err := json.Unmarshal(details, &flow); err != nil {
			return err
		}
		if a.id != p.userID || !bytes.Equal(flow.Hash, p.hash) {
			return errUnauthorized
		}
		if err := requireSession(ctx, tx, p, true); err != nil {
			return err
		}
		user, err := getPasskeyUser(ctx, tx, a)
		if err != nil {
			return err
		}
		if len(user.keys) >= 20 {
			return errInvalid
		}
		cred, err := s.passkeys.CreateCredential(user, flow.Session, parsed)
		if err != nil || !cred.Flags.UserVerified {
			return errUnauthorized
		}
		result, err := tx.Exec(ctx, `INSERT INTO pennyos.passkeys (id, user_id, credential)
			VALUES ($1, $2::uuid, $3) ON CONFLICT (id) DO NOTHING`, cred.ID, a.id, cred)
		if err != nil {
			return err
		}
		if result.RowsAffected() != 1 {
			return errInvalid
		}
		return nil
	})
}

func (s *Service) beginPasskeyLogin(ctx context.Context) (passkeyOptions, error) {
	opts, challenge, err := s.passkeys.BeginDiscoverableLogin(webauthn.WithUserVerification(protocol.VerificationRequired))
	if err != nil {
		return passkeyOptions{}, err
	}
	state, err := json.Marshal(challenge)
	if err != nil {
		return passkeyOptions{}, err
	}
	token := rand.Text()
	_, err = s.db.Exec(ctx, `INSERT INTO pennyos.auth_flows (token_hash, kind, details, expires_at)
		VALUES ($1, 'passkey-login', $2, now() + interval '5 minutes')`, digest(token), state)
	return passkeyOptions{Token: token, Options: opts}, err
}

func (s *Service) finishPasskeyLogin(ctx context.Context, token string, response []byte, persistent bool) (string, error) {
	parsed, err := protocol.ParseCredentialRequestResponseBytes(response)
	if err != nil {
		return "", errInvalid
	}
	var session string
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var userID string
		err := tx.QueryRow(ctx, `SELECT user_id::text FROM pennyos.passkeys WHERE id = $1`, parsed.RawID).Scan(&userID)
		if err != nil {
			return deniedIfMissing(err)
		}
		a, err := getAccount(ctx, tx, userID)
		if err != nil {
			return err
		}
		if !a.active {
			return errUnauthorized
		}
		var state []byte
		err = tx.QueryRow(ctx, `DELETE FROM pennyos.auth_flows
			WHERE token_hash = $1 AND kind = 'passkey-login' AND expires_at > now() RETURNING details`, digest(token)).Scan(&state)
		if err != nil {
			return deniedIfMissing(err)
		}
		var flow webauthn.SessionData
		if err := json.Unmarshal(state, &flow); err != nil {
			return err
		}
		user, err := getPasskeyUser(ctx, tx, a)
		if err != nil {
			return err
		}
		_, cred, err := s.passkeys.ValidatePasskeyLogin(func(_, _ []byte) (webauthn.User, error) {
			return user, nil
		}, flow, parsed)
		if err != nil {
			return errUnauthorized
		}
		if err := storeAssertion(ctx, tx, a.id, cred); err != nil {
			return err
		}
		session, err = createSession(ctx, tx, a.id, persistent)
		return err
	})
	return session, err
}

func storeAssertion(ctx context.Context, tx pgx.Tx, user string, cred *webauthn.Credential) error {
	if !cred.Flags.UserVerified || cred.Authenticator.CloneWarning {
		return errUnauthorized
	}
	result, err := tx.Exec(ctx, `UPDATE pennyos.passkeys SET credential = $1
		WHERE id = $2 AND user_id = $3::uuid`, cred, cred.ID, user)
	if err != nil {
		return err
	}
	if result.RowsAffected() != 1 {
		return errUnauthorized
	}
	return nil
}

func (s *Service) freshPasskey(ctx context.Context, p principal, token string, response []byte) (string, error) {
	parsed, err := protocol.ParseCredentialRequestResponseBytes(response)
	if err != nil {
		return "", errInvalid
	}
	var session string
	err = s.withFlow(ctx, token, "passkey-fresh", func(tx pgx.Tx, a account, payload []byte) error {
		var flow passkeyFlow
		if err := json.Unmarshal(payload, &flow); err != nil {
			return err
		}
		if p.userID != a.id || !bytes.Equal(p.hash, flow.Hash) {
			return errUnauthorized
		}
		user, err := getPasskeyUser(ctx, tx, a)
		if err != nil {
			return err
		}
		cred, err := s.passkeys.ValidateLogin(user, flow.Session, parsed)
		if err != nil {
			return errUnauthorized
		}
		if err := storeAssertion(ctx, tx, a.id, cred); err != nil {
			return err
		}
		session, err = refreshSession(ctx, tx, p)
		return err
	})
	return session, err
}

func (s *Service) removePasskey(ctx context.Context, p principal, id []byte) error {
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if _, err := getAccount(ctx, tx, p.userID); err != nil {
			return err
		}
		if err := requireSession(ctx, tx, p, true); err != nil {
			return err
		}
		result, err := tx.Exec(ctx, `DELETE FROM pennyos.passkeys WHERE id = $1 AND user_id = $2::uuid`, id, p.userID)
		if err != nil {
			return err
		}
		if result.RowsAffected() == 0 {
			return errNotFound
		}
		return nil
	})
}
