// Package fakeaura simula i servizi Aura per i test: account, Firestore e worker.
package fakeaura

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/AuraStudioItalia/nyra-cli/internal/aura"
)

const UID = "utente1"

// Server registra ciò che riceve e risponde come configurato.
type Server struct {
	Endpoints aura.Endpoints

	mu       sync.Mutex
	Docs     map[string]map[string]any // percorso → campi nel formato REST
	Requests []map[string]any          // corpi ricevuti da /nyra
	Headers  []http.Header
	Queries  []string // query delle scritture su Firestore

	Verified  bool
	TokenLife time.Duration
	Reject    int                                          // quante richieste a /nyra rifiutare con 401
	Nyra      func(w http.ResponseWriter, r *http.Request) // risposta di /nyra
	tokens    int
	added     int
}

func New(t *testing.T) *Server {
	s := &Server{Docs: map[string]map[string]any{}, Verified: true, TokenLife: time.Hour, Nyra: Reply("Ciao!")}
	srv := httptest.NewServer(s)
	t.Cleanup(srv.Close)
	s.Endpoints = aura.Endpoints{Identity: srv.URL + "/id", SecureToken: srv.URL + "/st", Firestore: srv.URL + "/fs", Nyra: srv.URL}
	return s
}

// Reply risponde in streaming, un carattere alla volta per spezzare anche i tag.
func Reply(text string) func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
		for _, r := range text {
			Event(w, map[string]any{"delta": string(r)})
		}
		Event(w, map[string]any{"done": true, "reply": strings.TrimSpace(text), "meta": map[string]any{"model": "m"}})
	}
}

func Event(w io.Writer, v any) {
	data, _ := json.Marshal(v)
	fmt.Fprintf(w, "data: %s\n\n", data)
}

func (s *Server) token() string {
	s.tokens++
	claims, _ := json.Marshal(map[string]any{
		"sub": UID, "email": "utente@example.com", "email_verified": s.Verified,
		"exp": time.Now().Add(s.TokenLife).Unix(), "n": s.tokens,
	})
	return "e30." + base64.RawURLEncoding.EncodeToString(claims) + ".firma"
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	body, _ := io.ReadAll(r.Body)
	reply := func(status int, v any) { w.WriteHeader(status); _ = json.NewEncoder(w).Encode(v) }
	fail := func(code string) { reply(400, map[string]any{"error": map[string]any{"message": code}}) }

	switch {
	case r.URL.Path == "/id/accounts:signInWithPassword":
		var in map[string]any
		_ = json.Unmarshal(body, &in)
		if in["password"] != "giusta" {
			fail("INVALID_LOGIN_CREDENTIALS")
			return
		}
		reply(200, map[string]any{"idToken": s.token(), "refreshToken": "rinnovo", "expiresIn": "3600"})
	case r.URL.Path == "/st/token":
		if !strings.Contains(string(body), "refresh_token=rinnovo") {
			fail("INVALID_REFRESH_TOKEN")
			return
		}
		reply(200, map[string]any{"id_token": s.token(), "refresh_token": "rinnovo", "expires_in": "3600"})
	case !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer e30."):
		reply(401, map[string]any{"error": "token"})
	case r.URL.Path == "/nyra":
		if s.Reject > 0 {
			s.Reject--
			reply(401, map[string]any{"error": "token"})
			return
		}
		var in map[string]any
		_ = json.Unmarshal(body, &in)
		s.Requests = append(s.Requests, in)
		s.Headers = append(s.Headers, r.Header)
		s.Nyra(w, r)
	default:
		s.firestore(w, r, body, reply)
	}
}

const docsRoot = "/fs/projects/myauraid-f03c6/databases/(default)/documents/"

func (s *Server) firestore(w http.ResponseWriter, r *http.Request, body []byte, reply func(int, any)) {
	path := strings.TrimPrefix(r.URL.Path, docsRoot)
	doc := func(p string) map[string]any { return map[string]any{"name": "x/documents/" + p, "fields": s.Docs[p]} }
	var in struct {
		Fields map[string]any `json:"fields"`
	}
	_ = json.Unmarshal(body, &in)
	switch r.Method {
	case http.MethodGet:
		if strings.Count(path, "/")%2 == 1 {
			if _, ok := s.Docs[path]; !ok {
				reply(404, map[string]any{})
				return
			}
			reply(200, doc(path))
			return
		}
		// Una pagina per documento, per verificare che vengano lette tutte
		var list []string
		for p := range s.Docs {
			if rest, ok := strings.CutPrefix(p, path+"/"); ok && !strings.Contains(rest, "/") {
				list = append(list, p)
			}
		}
		page := 0
		fmt.Sscan(r.URL.Query().Get("pageToken"), &page)
		sort.Strings(list)
		out := map[string]any{}
		if page < len(list) {
			out["documents"] = []any{doc(list[page])}
			if page+1 < len(list) {
				out["nextPageToken"] = fmt.Sprint(page + 1)
			}
		}
		reply(200, out)
	case http.MethodPatch:
		s.Queries = append(s.Queries, r.URL.RawQuery)
		mask := r.URL.Query()["updateMask.fieldPaths"]
		if len(mask) == 0 || s.Docs[path] == nil {
			s.Docs[path] = in.Fields
		}
		for _, k := range mask {
			s.Docs[path][k] = in.Fields[k]
		}
		reply(200, doc(path))
	case http.MethodPost:
		s.added++
		p := fmt.Sprintf("%s/auto%d", path, s.added)
		s.Docs[p] = in.Fields
		reply(200, doc(p))
	case http.MethodDelete:
		delete(s.Docs, path)
		reply(200, map[string]any{})
	}
}

// Login crea un client già autenticato, con la sessione in una cartella temporanea.
func (s *Server) Login(t *testing.T) (*aura.Auth, string) {
	t.Helper()
	dir := t.TempDir()
	a, err := aura.NewAuth(s.Endpoints, dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Login(t.Context(), "utente@example.com", "giusta"); err != nil {
		t.Fatal(err)
	}
	return a, dir
}
