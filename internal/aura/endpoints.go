// Package aura parla con i servizi Aura: account (Firebase Auth), Firestore e
// il worker di Nyra.
package aura

import (
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// Version è impostata in fase di build con -ldflags "-X ...aura.Version=v1.2.3".
var Version = "dev"

const (
	projectID = "myauraid-f03c6"

	// Chiave web di Firebase: identifica il progetto, non è un segreto. È la stessa
	// pubblicata nelle pagine Aura; l'accesso ai dati è deciso da token e regole.
	webAPIKey = "AIzaSyDsrHAtIh5bsYDHa1wz0LMcmciChAoRikU"

	defaultNyraURL = "https://api-nyra-temp-cloudflare.aurastudio-italia.workers.dev"

	AccountURL = "https://account.aurastudioitalia.it/"
	WebAppURL  = "https://nyra.aurastudioitalia.it/app/"
	DonateURL  = "https://aurastudioitalia.it/dona.html"
	DocsURL    = "https://docs.aurastudioitalia.it"
	SupportURL = "https://support.aurastudioitalia.it"
)

// Endpoints raccoglie gli indirizzi dei servizi, così test ed emulatori possono sostituirli.
type Endpoints struct {
	Identity    string // Identity Toolkit, fino a /v1
	SecureToken string // Secure Token, fino a /v1
	Firestore   string // Firestore, fino a /v1
	Nyra        string // radice del worker di Nyra
}

// EndpointsFromEnv restituisce gli indirizzi di produzione, con le eventuali
// sostituzioni per lo sviluppo lette dall'ambiente.
func EndpointsFromEnv() (Endpoints, error) {
	e := Endpoints{
		Identity:    "https://identitytoolkit.googleapis.com/v1",
		SecureToken: "https://securetoken.googleapis.com/v1",
		Firestore:   "https://firestore.googleapis.com/v1",
		Nyra:        defaultNyraURL,
	}
	if v := os.Getenv("NYRA_API_URL"); v != "" {
		if err := checkURL(v); err != nil {
			return e, fmt.Errorf("NYRA_API_URL: %w", err)
		}
		e.Nyra = strings.TrimRight(v, "/")
	}
	if h := os.Getenv("NYRA_AUTH_EMULATOR"); h != "" {
		base := "http://" + h
		if err := checkURL(base); err != nil {
			return e, fmt.Errorf("NYRA_AUTH_EMULATOR: %w", err)
		}
		e.Identity = base + "/identitytoolkit.googleapis.com/v1"
		e.SecureToken = base + "/securetoken.googleapis.com/v1"
	}
	if h := os.Getenv("NYRA_FIRESTORE_EMULATOR"); h != "" {
		base := "http://" + h
		if err := checkURL(base); err != nil {
			return e, fmt.Errorf("NYRA_FIRESTORE_EMULATOR: %w", err)
		}
		e.Firestore = base + "/v1"
	}
	return e, nil
}

// checkURL evita che il token dell'utente viaggi in chiaro: HTTP solo verso il computer locale.
func checkURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return fmt.Errorf("indirizzo non valido: %q", raw)
	}
	if u.Scheme == "https" {
		return nil
	}
	ip := net.ParseIP(u.Hostname())
	if u.Scheme == "http" && (u.Hostname() == "localhost" || (ip != nil && ip.IsLoopback())) {
		return nil
	}
	return fmt.Errorf("serve HTTPS (HTTP è ammesso solo per localhost): %q", raw)
}

func userAgent() string { return "nyra-cli/" + Version }

// newHTTPClient non imposta un timeout totale, che troncherebbe le risposte in
// streaming: la durata si governa con il context.
func newHTTPClient(headerTimeout time.Duration) *http.Client {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.ResponseHeaderTimeout = headerTimeout
	return &http.Client{Transport: t}
}
