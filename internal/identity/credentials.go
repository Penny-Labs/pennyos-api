package identity

import (
	"bytes"
	"encoding/json"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/pquerna/otp/totp"
)

func (s *Service) passwordChange(w http.ResponseWriter, r *http.Request, p principal) error {
	input, err := readJSON[struct {
		Password string `json:"password"`
	}](w, r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	hash, err := s.makePassword(ctx, input.Password)
	if err != nil {
		return err
	}
	var token string
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if _, err := getAccount(ctx, tx, p.userID); err != nil {
			return err
		}
		if err := requireSession(ctx, tx, p, true); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE pennyos.users SET password_hash = $1 WHERE id = $2::uuid`, hash, p.userID); err != nil {
			return err
		}
		if err := revokeCredentials(ctx, tx, p.userID); err != nil {
			return err
		}
		token, err = createSession(ctx, tx, p.userID, p.persistent)
		return err
	})
	if err == nil {
		s.session(w, token, p.persistent)
	}
	return err
}

type mfaChange struct {
	SessionHash []byte
	Secret      string
}

func (s *Service) mfaStart(w http.ResponseWriter, r *http.Request, p principal) error {
	ctx := r.Context()
	var result setupResult
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		a, err := getAccount(ctx, tx, p.userID)
		if err != nil {
			return err
		}
		if err := requireSession(ctx, tx, p, true); err != nil {
			return err
		}
		key, err := totp.Generate(totp.GenerateOpts{Issuer: "PennyOS", AccountName: a.email, SecretSize: 20})
		if err != nil {
			return err
		}
		state, err := json.Marshal(mfaChange{SessionHash: p.hash, Secret: key.Secret()})
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM pennyos.auth_flows WHERE user_id = $1::uuid AND kind = 'mfa-change'`, a.id); err != nil {
			return err
		}
		result.TOTPURI = key.URL()
		result.SetupToken, err = createFlow(ctx, tx, a.id, "mfa-change", s.seal("mfa-change:"+a.id, state), freshLifetime)
		return err
	})
	if err == nil {
		writeJSON(w, http.StatusOK, result)
	}
	return err
}

func (s *Service) mfaFinish(w http.ResponseWriter, r *http.Request, p principal) error {
	input, err := readJSON[codeInput](w, r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	if err := s.limit(ctx, "mfa-change", p.userID, 8); err != nil {
		return err
	}
	var token string
	err = s.withFlow(ctx, input.Token, "mfa-change", func(tx pgx.Tx, a account, payload []byte) error {
		raw, err := s.open("mfa-change:"+a.id, payload)
		if err != nil {
			return err
		}
		var change mfaChange
		if err := json.Unmarshal(raw, &change); err != nil {
			return err
		}
		if a.id != p.userID || !bytes.Equal(change.SessionHash, p.hash) {
			return errUnauthorized
		}
		if err := requireSession(ctx, tx, p, true); err != nil {
			return err
		}
		step, err := matchingTOTPStep(change.Secret, input.Code, -1, s.now())
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE pennyos.users SET totp_secret = $1, totp_counter = $2 WHERE id = $3::uuid`,
			s.seal("totp:"+a.id, []byte(change.Secret)), step, a.id); err != nil {
			return err
		}
		if err := revokeCredentials(ctx, tx, a.id); err != nil {
			return err
		}
		token, err = createSession(ctx, tx, a.id, p.persistent)
		return err
	})
	if err == nil {
		s.session(w, token, p.persistent)
	}
	return err
}

func (s *Service) recoveryRotate(w http.ResponseWriter, r *http.Request, p principal) error {
	ctx := r.Context()
	var codes []string
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if _, err := getAccount(ctx, tx, p.userID); err != nil {
			return err
		}
		if err := requireSession(ctx, tx, p, true); err != nil {
			return err
		}
		var err error
		codes, err = issueRecoveryCodes(ctx, tx, p.userID)
		return err
	})
	if err == nil {
		writeJSON(w, http.StatusOK, codesResult{codes})
	}
	return err
}
