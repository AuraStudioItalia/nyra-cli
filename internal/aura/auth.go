package aura

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

var (
	// ErrNotLoggedIn: nessuna sessione salvata.
	ErrNotLoggedIn = errors.New("non hai effettuato l'accesso: usa «nyra login»")
	// ErrSessionExpired: la sessione salvata non è più valida.
	ErrSessionExpired = errors.New("sessione scaduta: accedi di nuovo con «nyra login»")
)

// refreshMargin: il token si rinnova un po' prima della scadenza reale.
const refreshMargin = 2 * time.Minute

// Session è ciò che resta su disco dopo l'accesso. La password non viene mai salvata.
type Session struct {
	UID          string    `json:"uid"`
	Email        string    `json:"email"`
	IDToken      string    `json:"id_token"`
	RefreshToken string    `json:"refresh_token"`
	ExpiresAt    time.Time `json:"expires_at"`
}

// Auth gestisce l'accesso all'account Aura e fornisce ID token sempre validi.
type Auth struct {
	ep   Endpoints
	http *http.Client
	path string

	mu   sync.Mutex
	sess *Session
}

// ConfigDir è la cartella dei dati di Nyra CLI.
func ConfigDir() (string, error) {
	if d := os.Getenv("NYRA_CONFIG_DIR"); d != "" {
		return d, nil
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "nyra"), nil
}

// NewAuth carica l'eventuale sessione salvata in dir.
func NewAuth(ep Endpoints, dir string) (*Auth, error) {
	a := &Auth{ep: ep, http: newHTTPClient(30 * time.Second), path: filepath.Join(dir, "session.json")}
	data, err := os.ReadFile(a.path)
	if errors.Is(err, os.ErrNotExist) {
		return a, nil
	}
	if err != nil {
		return nil, fmt.Errorf("lettura della sessione: %w", err)
	}
	var s Session
	// Un file rovinato equivale a non aver effettuato l'accesso
	if json.Unmarshal(data, &s) == nil && s.UID != "" && s.RefreshToken != "" {
		a.sess = &s
	}
	return a, nil
}

// Current restituisce una copia della sessione, oppure nil.
func (a *Auth) Current() *Session {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.sess == nil {
		return nil
	}
	s := *a.sess
	return &s
}

// Login accede con email e password, come la pagina account.aurastudioitalia.it.
func (a *Auth) Login(ctx context.Context, email, password string) (*Session, error) {
	body, _ := json.Marshal(map[string]any{
		"email": strings.TrimSpace(email), "password": password, "returnSecureToken": true,
	})
	var res struct {
		IDToken              string `json:"idToken"`
		RefreshToken         string `json:"refreshToken"`
		MFAPendingCredential string `json:"mfaPendingCredential"`
	}
	err := a.post(ctx, a.ep.Identity+"/accounts:signInWithPassword", "application/json", body, &res)
	if err != nil {
		return nil, err
	}
	if res.IDToken == "" && res.MFAPendingCredential != "" {
		return nil, errors.New("questo account usa la verifica in due passaggi, non ancora supportata da Nyra CLI")
	}
	s, verified, err := sessionFromToken(res.IDToken, res.RefreshToken)
	if err != nil {
		return nil, err
	}
	// Stessa regola del login centrale di Aura
	if !verified {
		return nil, errors.New("verifica la tua email prima di entrare: apri il link che ti abbiamo inviato e riprova")
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.save(s); err != nil {
		return nil, err
	}
	a.sess = s
	c := *s
	return &c, nil
}

// Logout elimina la sessione salvata su questo computer.
func (a *Auth) Logout() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.sess = nil
	if err := os.Remove(a.path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("eliminazione della sessione: %w", err)
	}
	return nil
}

// Token restituisce un ID token valido, rinnovandolo se sta per scadere.
func (a *Auth) Token(ctx context.Context) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.sess == nil {
		return "", ErrNotLoggedIn
	}
	if time.Until(a.sess.ExpiresAt) > refreshMargin {
		return a.sess.IDToken, nil
	}
	return a.refresh(ctx)
}

// Renew rinnova il token rifiutato da un servizio, a meno che non sia già stato sostituito.
func (a *Auth) Renew(ctx context.Context, rejected string) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.sess == nil {
		return "", ErrNotLoggedIn
	}
	if a.sess.IDToken != rejected {
		return a.sess.IDToken, nil
	}
	return a.refresh(ctx)
}

// refresh va chiamata con a.mu già acquisito.
func (a *Auth) refresh(ctx context.Context) (string, error) {
	form := url.Values{"grant_type": {"refresh_token"}, "refresh_token": {a.sess.RefreshToken}}
	var res struct {
		IDToken      string `json:"id_token"`
		RefreshToken string `json:"refresh_token"`
	}
	err := a.post(ctx, a.ep.SecureToken+"/token", "application/x-www-form-urlencoded", []byte(form.Encode()), &res)
	if err != nil {
		return "", err
	}
	if res.RefreshToken == "" {
		res.RefreshToken = a.sess.RefreshToken
	}
	s, _, err := sessionFromToken(res.IDToken, res.RefreshToken)
	if err != nil {
		return "", err
	}
	a.sess = s
	// Se il disco non è scrivibile il token resta comunque utilizzabile in memoria
	_ = a.save(s)
	return s.IDToken, nil
}

func (a *Auth) save(s *Session) error {
	dir := filepath.Dir(a.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("creazione di %s: %w", dir, err)
	}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	// CreateTemp usa già i permessi 0600
	tmp, err := os.CreateTemp(dir, "session-*.tmp")
	if err != nil {
		return fmt.Errorf("salvataggio della sessione: %w", err)
	}
	defer os.Remove(tmp.Name())
	_, werr := tmp.Write(data)
	if err := errors.Join(werr, tmp.Close()); err != nil {
		return fmt.Errorf("salvataggio della sessione: %w", err)
	}
	if err := os.Rename(tmp.Name(), a.path); err != nil {
		return fmt.Errorf("salvataggio della sessione: %w", err)
	}
	return nil
}

func (a *Auth) post(ctx context.Context, endpoint, contentType string, body []byte, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint+"?key="+webAPIKey, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("User-Agent", userAgent())
	res, err := a.http.Do(req)
	if err != nil {
		return networkError("account Aura", err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return networkError("account Aura", err)
	}
	if res.StatusCode != http.StatusOK {
		return authError(res.StatusCode, data)
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("risposta non valida dal servizio account: %w", err)
	}
	return nil
}

func authError(status int, data []byte) error {
	var e struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	_ = json.Unmarshal(data, &e)
	// Alcuni codici hanno un dettaglio in coda: "CODICE : spiegazione"
	code, _, _ := strings.Cut(e.Error.Message, " ")
	switch code {
	case "INVALID_LOGIN_CREDENTIALS", "INVALID_PASSWORD", "EMAIL_NOT_FOUND":
		return errors.New("email o password non corretti")
	case "INVALID_EMAIL":
		return errors.New("l'email non è valida")
	case "MISSING_PASSWORD":
		return errors.New("inserisci la password")
	case "USER_DISABLED":
		return errors.New("questo account è stato disabilitato")
	case "TOO_MANY_ATTEMPTS_TRY_LATER":
		return errors.New("troppi tentativi: riprova più tardi")
	case "TOKEN_EXPIRED", "INVALID_REFRESH_TOKEN", "USER_NOT_FOUND", "MISSING_REFRESH_TOKEN", "INVALID_GRANT_TYPE":
		return ErrSessionExpired
	case "":
		return fmt.Errorf("servizio account non disponibile (HTTP %d)", status)
	}
	return fmt.Errorf("errore del servizio account: %s", code)
}

// sessionFromToken legge i dati dell'utente dall'ID token. La firma non si verifica qui:
// il token arriva da Google via HTTPS e a controllarlo sono i server che lo ricevono.
func sessionFromToken(idToken, refreshToken string) (*Session, bool, error) {
	bad := errors.New("il servizio account ha restituito un token non valido")
	parts := strings.Split(idToken, ".")
	if len(parts) != 3 || refreshToken == "" {
		return nil, false, bad
	}
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "="))
	if err != nil {
		return nil, false, bad
	}
	var c struct {
		Sub           string      `json:"sub"`
		Email         string      `json:"email"`
		EmailVerified bool        `json:"email_verified"`
		Exp           json.Number `json:"exp"`
	}
	if json.Unmarshal(raw, &c) != nil || c.Sub == "" {
		return nil, false, bad
	}
	exp, err := strconv.ParseFloat(c.Exp.String(), 64)
	if err != nil {
		return nil, false, bad
	}
	return &Session{
		UID: c.Sub, Email: c.Email, IDToken: idToken, RefreshToken: refreshToken,
		ExpiresAt: time.Unix(int64(exp), 0),
	}, c.EmailVerified, nil
}

func networkError(service string, err error) error {
	if errors.Is(err, context.Canceled) {
		return err
	}
	// url.Error ripete l'indirizzo completo, inutile per chi legge
	var ue *url.Error
	if errors.As(err, &ue) {
		err = ue.Err
	}
	return fmt.Errorf("%s non raggiungibile, controlla la connessione (%w)", service, err)
}
