package identity

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
)

const sessionCookie = "pennyos_session"

type endpoint func(http.ResponseWriter, *http.Request) error
type signedEndpoint func(http.ResponseWriter, *http.Request, principal) error

func (s *Service) Handler() *chi.Mux {
	router := chi.NewRouter()
	router.Use(s.csrf.Handler)
	router.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			next.ServeHTTP(w, r)
		})
	})

	router.Post("/auth/setup/start", s.rate(s.setupStart))
	router.Post("/auth/setup/finish", s.rate(s.setupFinish))
	router.Post("/auth/password/start", s.rate(s.passwordStart))
	router.Post("/auth/password/finish", s.rate(s.passwordFinish))
	router.Post("/auth/recovery", s.rate(s.recoveryStart))
	router.Post("/auth/passkeys/login/start", s.rate(s.passkeyLoginStart))
	router.Post("/auth/passkeys/login/finish", s.rate(s.passkeyLoginFinish))

	router.Get("/workspace", s.signed(s.workspaceView))
	router.Get("/workspaces", s.signed(s.listWorkspaces))
	router.Post("/workspaces", s.signed(s.createWorkspace))
	router.Get("/workspaces/{workspaceId}", s.signed(s.workspaceView))
	router.Put("/workspaces/{workspaceId}/features/{feature}", s.signed(s.configureFeature))
	router.Post("/auth/logout-all", s.signed(s.logoutAll))
	router.Post("/auth/logout", s.signed(s.logout))
	router.Post("/auth/reauth/password", s.rate(s.protected(s.passwordReauth)))
	router.Post("/auth/reauth/passkey/start", s.rate(s.protected(s.passkeyReauthStart)))
	router.Post("/auth/reauth/passkey/finish", s.rate(s.protected(s.passkeyReauthFinish)))
	router.Post("/auth/password/change", s.rate(s.protected(s.passwordChange)))
	router.Post("/auth/mfa/start", s.rate(s.protected(s.mfaStart)))
	router.Post("/auth/mfa/finish", s.rate(s.protected(s.mfaFinish)))
	router.Post("/auth/recovery/codes", s.signed(s.recoveryRotate))
	router.Get("/auth/passkeys", s.signed(s.passkeyList))
	router.Post("/auth/passkeys/enroll/start", s.rate(s.protected(s.passkeyEnrollStart)))
	router.Post("/auth/passkeys/enroll/finish", s.rate(s.protected(s.passkeyEnrollFinish)))
	router.Delete("/auth/passkeys/{id}", s.signed(s.passkeyRemove))

	router.Get("/workspaces/{workspaceId}/connections", s.signed(s.connectionList))
	router.Post("/workspaces/{workspaceId}/connections", s.signed(s.connectionCreate))
	router.Get("/workspaces/{workspaceId}/connections/{id}", s.signed(s.connectionRead))
	router.Post("/workspaces/{workspaceId}/connections/{id}/fixture-read", s.signed(s.connectionFixtureRead))
	router.Post("/workspaces/{workspaceId}/connections/{id}/rotate", s.signed(s.connectionRotate))
	router.Delete("/workspaces/{workspaceId}/connections/{id}", s.signed(s.connectionRevoke))
	return router
}

func serveEndpoint(run endpoint) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := run(w, r); err != nil {
			WriteError(w, err)
		}
	}
}

// WriteError returns the public authentication failure or a generic service error.
func WriteError(w http.ResponseWriter, err error) {
	status, code := http.StatusServiceUnavailable, "unavailable"
	switch {
	case errors.Is(err, errConflict):
		status, code = http.StatusConflict, "conflict"
	case errors.Is(err, errInvalid):
		status, code = http.StatusBadRequest, "invalid_request"
	case errors.Is(err, errUnauthorized):
		status, code = http.StatusUnauthorized, "authentication_required"
	case errors.Is(err, errForbidden):
		status, code = http.StatusForbidden, "workspace_access_denied"
	case errors.Is(err, errFresh):
		status, code = http.StatusForbidden, "fresh_authentication_required"
	case errors.Is(err, errNotFound):
		status, code = http.StatusNotFound, "not_found"
	case errors.Is(err, errThrottled):
		status, code = http.StatusTooManyRequests, "try_again_later"
		w.Header().Set("Retry-After", "300")
	}
	writeJSON(w, status, struct {
		Code string `json:"code"`
	}{code})
}

func readJSON[T any](w http.ResponseWriter, r *http.Request) (T, error) {
	var value T
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		return value, errInvalid
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&value); err != nil {
		return value, errInvalid
	}
	if err := dec.Decode(new(json.RawMessage)); !errors.Is(err, io.EOF) {
		return value, errInvalid
	}
	return value, nil
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func (s *Service) rate(run endpoint) http.HandlerFunc {
	return serveEndpoint(func(w http.ResponseWriter, r *http.Request) error {
		host, _, err := net.SplitHostPort(r.RemoteAddr)
		if err != nil {
			host = r.RemoteAddr
		}
		if err := s.limit(r.Context(), "address", host, 90); err != nil {
			return err
		}
		return run(w, r)
	})
}

func (s *Service) requestPrincipal(r *http.Request) (principal, error) {
	cookie, err := r.Cookie(sessionCookie)
	if err != nil {
		return principal{}, errUnauthorized
	}
	p, err := s.authenticate(r.Context(), cookie.Value)
	p.workspaceID = chi.URLParam(r, "workspaceId")
	return p, err
}

func (s *Service) protected(run signedEndpoint) endpoint {
	return func(w http.ResponseWriter, r *http.Request) error {
		p, err := s.requestPrincipal(r)
		if err != nil {
			return err
		}
		return run(w, r, p)
	}
}

// WithinWorkspace authenticates the session and binds one explicit workspace
// to the transaction. Callers must publish results only after it commits.
func (s *Service) WithinWorkspace(r *http.Request, run func(pgx.Tx, string) error) error {
	p, err := s.requestPrincipal(r)
	if err != nil {
		return err
	}
	if p.workspaceID == "" {
		return errForbidden
	}
	return s.inWorkspace(r.Context(), p, false, run)
}

func (s *Service) signed(run signedEndpoint) http.HandlerFunc {
	return serveEndpoint(s.protected(run))
}

func (s *Service) session(w http.ResponseWriter, value string, persistent bool) {
	maxAge := 0
	if value == "" {
		maxAge = -1
	} else if persistent {
		maxAge = int(sessionLifetime.Seconds())
	}
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: value, Path: "/", HttpOnly: true,
		Secure: s.secureCookies, SameSite: http.SameSiteLaxMode, MaxAge: maxAge,
	})
	w.WriteHeader(http.StatusNoContent)
}

type setupInput struct {
	WorkspaceName string `json:"workspaceName"`
	Token         string `json:"token"`
	Password      string `json:"password"`
	Kind          string `json:"kind"`
}

type codeInput struct {
	Token string `json:"token"`
	Code  string `json:"code"`
}

type sessionPreference struct {
	Remember *bool `json:"remember"`
}

// Keep the previous behavior for clients that omit this option.
func (p sessionPreference) persistent() bool { return p.Remember == nil || *p.Remember }

type passwordInput struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type recoveryInput struct {
	passwordInput
	Code string `json:"code"`
}

type tokenResult struct {
	Token string `json:"token"`
}

type codesResult struct {
	RecoveryCodes []string `json:"recoveryCodes"`
}

type credentialInput struct {
	Token      string          `json:"token"`
	Credential json.RawMessage `json:"credential"`
}

func (s *Service) setupStart(w http.ResponseWriter, r *http.Request) error {
	input, err := readJSON[setupInput](w, r)
	if err != nil {
		return err
	}
	value, err := s.startSetup(r.Context(), input.Token, input.Password, input.Kind, strings.TrimSpace(input.WorkspaceName))
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, value)
	return nil
}

func (s *Service) setupFinish(w http.ResponseWriter, r *http.Request) error {
	input, err := readJSON[codeInput](w, r)
	if err != nil {
		return err
	}
	if err := s.limit(r.Context(), "setup", input.Token, 8); err != nil {
		return err
	}
	codes, err := s.finishSetup(r.Context(), input.Token, input.Code)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, codesResult{codes})
	return nil
}

func (s *Service) passwordStart(w http.ResponseWriter, r *http.Request) error {
	input, err := readJSON[passwordInput](w, r)
	if err != nil {
		return err
	}
	email, err := normalizedEmail(input.Email)
	if err != nil {
		return errUnauthorized
	}
	if err := s.limit(r.Context(), "password", email, 10); err != nil {
		return err
	}
	token, err := s.startPassword(r.Context(), email, input.Password)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, tokenResult{token})
	return nil
}

func (s *Service) passwordFinish(w http.ResponseWriter, r *http.Request) error {
	input, err := readJSON[struct {
		codeInput
		sessionPreference
	}](w, r)
	if err != nil {
		return err
	}
	if err := s.limit(r.Context(), "mfa", input.Token, 6); err != nil {
		return err
	}
	token, err := s.finishPassword(r.Context(), input.Token, input.Code, input.persistent())
	if err != nil {
		return err
	}
	s.session(w, token, input.persistent())
	return nil
}

func (s *Service) recoveryStart(w http.ResponseWriter, r *http.Request) error {
	input, err := readJSON[recoveryInput](w, r)
	if err != nil {
		return err
	}
	email, err := normalizedEmail(input.Email)
	if err != nil {
		return errUnauthorized
	}
	if err := s.limit(r.Context(), "recovery", email, 6); err != nil {
		return err
	}
	token, err := s.recoverMFA(r.Context(), email, input.Password, input.Code)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, tokenResult{token})
	return nil
}

func (s *Service) logout(w http.ResponseWriter, r *http.Request, p principal) error {
	_, err := s.db.Exec(r.Context(), `DELETE FROM pennyos.sessions WHERE token_hash = $1`, p.hash)
	if err == nil {
		s.session(w, "", false)
	}
	return err
}

func (s *Service) passwordReauth(w http.ResponseWriter, r *http.Request, p principal) error {
	input, err := readJSON[struct {
		Password string `json:"password"`
		Code     string `json:"code"`
	}](w, r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	if err := s.limit(ctx, "reauth", p.userID, 8); err != nil {
		return err
	}
	var token string
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		a, err := getAccount(ctx, tx, p.userID)
		if err != nil {
			return err
		}
		if err := s.verifyPassword(ctx, input.Password, a.passwordHash); err != nil {
			return err
		}
		if err := s.verifyMFA(ctx, tx, a, input.Code); err != nil {
			return err
		}
		token, err = refreshSession(ctx, tx, p)
		return err
	})
	if err == nil {
		s.session(w, token, p.persistent)
	}
	return err
}

func (s *Service) passkeyLoginStart(w http.ResponseWriter, r *http.Request) error {
	options, err := s.beginPasskeyLogin(r.Context())
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, options)
	return nil
}

func (s *Service) passkeyLoginFinish(w http.ResponseWriter, r *http.Request) error {
	input, err := readJSON[struct {
		credentialInput
		sessionPreference
	}](w, r)
	if err != nil {
		return err
	}
	token, err := s.finishPasskeyLogin(r.Context(), input.Token, input.Credential, input.persistent())
	if err == nil {
		s.session(w, token, input.persistent())
	}
	return err
}

func (s *Service) passkeyEnrollStart(w http.ResponseWriter, r *http.Request, p principal) error {
	return s.passkeyStart(w, r, p, "passkey-enroll")
}

func (s *Service) passkeyReauthStart(w http.ResponseWriter, r *http.Request, p principal) error {
	return s.passkeyStart(w, r, p, "passkey-fresh")
}

func (s *Service) passkeyStart(w http.ResponseWriter, r *http.Request, p principal, kind string) error {
	options, err := s.beginRegisteredPasskey(r.Context(), p, kind)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, options)
	return nil
}

func (s *Service) passkeyEnrollFinish(w http.ResponseWriter, r *http.Request, p principal) error {
	input, err := readJSON[credentialInput](w, r)
	if err != nil {
		return err
	}
	if err := s.addPasskey(r.Context(), p, input.Token, input.Credential); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Service) passkeyReauthFinish(w http.ResponseWriter, r *http.Request, p principal) error {
	input, err := readJSON[credentialInput](w, r)
	if err != nil {
		return err
	}
	token, err := s.freshPasskey(r.Context(), p, input.Token, input.Credential)
	if err == nil {
		s.session(w, token, p.persistent)
	}
	return err
}

func (s *Service) passkeyList(w http.ResponseWriter, r *http.Request, p principal) error {
	rows, err := s.db.Query(r.Context(), `SELECT id FROM pennyos.passkeys WHERE user_id = $1::uuid ORDER BY id`, p.userID)
	if err != nil {
		return err
	}
	defer rows.Close()
	keys := []string{}
	for rows.Next() {
		var id []byte
		if err := rows.Scan(&id); err != nil {
			return err
		}
		keys = append(keys, base64.RawURLEncoding.EncodeToString(id))
	}
	if err := rows.Err(); err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, keys)
	return nil
}

func (s *Service) passkeyRemove(w http.ResponseWriter, r *http.Request, p principal) error {
	id, err := base64.RawURLEncoding.DecodeString(chi.URLParam(r, "id"))
	if err != nil || len(id) == 0 {
		return errInvalid
	}
	if err := s.removePasskey(r.Context(), p, id); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Service) workspaceView(w http.ResponseWriter, r *http.Request, p principal) error {
	result, err := s.workspace(r.Context(), p)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, result)
	return nil
}

func (s *Service) connectionList(w http.ResponseWriter, r *http.Request, p principal) error {
	result, err := s.listConnections(r.Context(), p)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, result)
	return nil
}

func (s *Service) connectionRead(w http.ResponseWriter, r *http.Request, p principal) error {
	result, err := s.connection(r.Context(), p, chi.URLParam(r, "id"))
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, result)
	return nil
}

func (s *Service) connectionCreate(w http.ResponseWriter, r *http.Request, p principal) error {
	input, err := readJSON[struct {
		Label string `json:"label"`
	}](w, r)
	if err != nil {
		return err
	}
	label := strings.TrimSpace(input.Label)
	if label == "" || len(label) > 120 {
		return errInvalid
	}
	result, err := s.createConnection(r.Context(), p, label)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, result)
	return nil
}

func (s *Service) connectionRotate(w http.ResponseWriter, r *http.Request, p principal) error {
	return s.connectionChange(w, r, p, false)
}

func (s *Service) connectionRevoke(w http.ResponseWriter, r *http.Request, p principal) error {
	return s.connectionChange(w, r, p, true)
}

func (s *Service) connectionChange(w http.ResponseWriter, r *http.Request, p principal, revoke bool) error {
	if err := s.modifyConnection(r.Context(), p, chi.URLParam(r, "id"), revoke); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Service) connectionFixtureRead(w http.ResponseWriter, r *http.Request, p principal) error {
	ctx := r.Context()
	intent, err := s.newReadIntent(ctx, p, chi.URLParam(r, "id"))
	if err != nil {
		return err
	}
	if err := s.executeFixtureRead(ctx, intent); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
