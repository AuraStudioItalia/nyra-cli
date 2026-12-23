package aura_test

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/AuraStudioItalia/nyra-cli/internal/aura"
	"github.com/AuraStudioItalia/nyra-cli/internal/fakeaura"
)

func TestLoginSalvaSoloIToken(t *testing.T) {
	s := fakeaura.New(t)
	_, dir := s.Login(t)
	path := filepath.Join(dir, "session.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "giusta") {
		t.Error("la password è finita su disco")
	}
	if info, _ := os.Stat(path); runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("permessi %v, attesi 0600", info.Mode().Perm())
	}
	again, _ := aura.NewAuth(s.Endpoints, dir)
	if sess := again.Current(); sess == nil || sess.UID != fakeaura.UID {
		t.Errorf("sessione non ricaricata: %+v", sess)
	}
	if err := again.Logout(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Error("il logout non ha eliminato la sessione")
	}
}

func TestLoginRifiutato(t *testing.T) {
	s := fakeaura.New(t)
	a, _ := aura.NewAuth(s.Endpoints, t.TempDir())
	if _, err := a.Login(t.Context(), "x@example.com", "sbagliata"); err == nil || !strings.Contains(err.Error(), "non corretti") {
		t.Errorf("errore inatteso: %v", err)
	}
	s.Verified = false
	if _, err := a.Login(t.Context(), "x@example.com", "giusta"); err == nil || !strings.Contains(err.Error(), "verifica la tua email") {
		t.Errorf("email non verificata accettata: %v", err)
	}
	if a.Current() != nil {
		t.Error("sessione creata nonostante l'errore")
	}
}

func TestTokenRinnovato(t *testing.T) {
	s := fakeaura.New(t)
	s.TokenLife = time.Minute // sotto il margine: va rinnovato subito
	a, _ := s.Login(t)
	old := a.Current().IDToken
	s.TokenLife = time.Hour
	tok, err := a.Token(t.Context())
	if err != nil || tok == old {
		t.Fatalf("token non rinnovato (%v)", err)
	}
	if again, _ := a.Token(t.Context()); again != tok {
		t.Error("token valido rinnovato senza motivo")
	}
}

func stream(t *testing.T, s *fakeaura.Server, r aura.Request) (string, aura.Reply, error) {
	a, _ := s.Login(t)
	var got strings.Builder
	rep, err := aura.NewNyra(s.Endpoints, a).Stream(t.Context(), r, func(d string) { got.WriteString(d) })
	return got.String(), rep, err
}

func TestStream(t *testing.T) {
	s := fakeaura.New(t)
	// L'evento finale supera di molto i 64 KB
	long := strings.Repeat("perché ", 40_000) + "fine"
	s.Nyra = func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fakeaura.Event(w, map[string]any{"delta": long})
		fakeaura.Event(w, map[string]any{"done": true, "reply": long, "meta": map[string]any{"model": "m"}})
	}
	s.Reject = 1 // il primo tentativo riceve 401: si rinnova il token e si riprova
	got, rep, err := stream(t, s, aura.Request{Message: "ciao", Temperature: 0})
	if err != nil || got != long || rep.Text != long || rep.Model != "m" {
		t.Fatalf("risposta sbagliata: %d byte, %v", len(got), err)
	}
	req := s.Requests[0]
	if temp, ok := req["temperature"]; !ok || temp != 0.0 {
		t.Errorf("la temperatura 0 va inviata, non omessa: %v", temp)
	}
	if req["stream"] != true || req["message"] != "ciao" {
		t.Errorf("richiesta sbagliata: %v", req)
	}
	if o := s.Headers[0].Get("Origin"); o != "" {
		t.Errorf("Origin inviato: %q", o)
	}
}

func TestStreamErrori(t *testing.T) {
	sse := func(events ...map[string]any) func(http.ResponseWriter, *http.Request) {
		return func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/event-stream")
			for _, e := range events {
				fakeaura.Event(w, e)
			}
		}
	}
	s := fakeaura.New(t)

	s.Nyra = sse(map[string]any{"delta": "a"}, map[string]any{"error": "guasto"})
	if got, _, err := stream(t, s, aura.Request{Message: "x"}); got != "a" || err == nil || err.Error() != "guasto" {
		t.Errorf("errore a metà: %q %v", got, err)
	}
	s.Nyra = sse(map[string]any{"delta": "a"})
	if _, _, err := stream(t, s, aura.Request{Message: "x"}); !errors.Is(err, aura.ErrIncomplete) {
		t.Errorf("chiusura anticipata: %v", err)
	}
	s.Nyra = func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(400)
		_, _ = w.Write([]byte(`{"error":"Modello non ammesso.","allowedModels":["a","b"]}`))
	}
	if _, _, err := stream(t, s, aura.Request{Message: "x"}); err == nil || !strings.Contains(err.Error(), "a, b") {
		t.Errorf("errore JSON: %v", err)
	}
	s.Nyra = func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"reply":"intera","meta":{"model":"m"}}`))
	}
	if got, rep, err := stream(t, s, aura.Request{Message: "x"}); err != nil || got != "intera" || rep.Text != "intera" {
		t.Errorf("risposta senza streaming: %q %v", got, err)
	}
	s.Reject = 2
	if _, _, err := stream(t, s, aura.Request{Message: "x"}); !errors.Is(err, aura.ErrSessionExpired) {
		t.Errorf("doppio 401: %v", err)
	}
}

func TestFirestore(t *testing.T) {
	s := fakeaura.New(t)
	a, _ := s.Login(t)
	fs := aura.NewFirestore(s.Endpoints, a)
	ctx := context.Background()
	in := aura.Fields{"s": "à", "b": true, "i": int64(1798000000123), "f": 0.3, "l": []any{map[string]any{"k": "v"}}, "vuota": []any{}}
	if err := fs.Set(ctx, "c/uno", in); err != nil {
		t.Fatal(err)
	}
	if err := fs.Merge(ctx, "c/uno", aura.Fields{"s": "nuovo"}); err != nil {
		t.Fatal(err)
	}
	d, err := fs.Get(ctx, "c/uno")
	if err != nil {
		t.Fatal(err)
	}
	f := d.Fields
	list, _ := f["l"].([]any)
	if f.Str("s") != "nuovo" || !f.Bool("b") || f.Int("i") != 1798000000123 || f["f"] != 0.3 || len(list) != 1 {
		t.Errorf("campi sbagliati: %v", f)
	}
	if n, ok := (aura.Fields{"t": int64(1)}).Float("t"); !ok || n != 1 {
		t.Error("un numero intero va letto anche come decimale")
	}
	_ = fs.Set(ctx, "c/due", in)
	if docs, err := fs.List(ctx, "c", ""); err != nil || len(docs) != 2 {
		t.Errorf("paginazione: %d documenti, %v", len(docs), err)
	}
	if _, err := fs.Get(ctx, "c/tre"); !errors.Is(err, aura.ErrNotFound) {
		t.Errorf("documento mancante: %v", err)
	}
	if err := fs.Delete(ctx, "c/../segreto"); err == nil {
		t.Error("percorso con .. accettato")
	}
}

func TestIndirizziSoloSicuri(t *testing.T) {
	for v, ok := range map[string]bool{
		"https://nyra.example": true, "http://localhost:8787": true, "http://127.0.0.1:1": true,
		"http://nyra.example": false, "ftp://x": false, "nyra": false,
	} {
		t.Setenv("NYRA_API_URL", v)
		if _, err := aura.EndpointsFromEnv(); (err == nil) != ok {
			t.Errorf("%s: %v", v, err)
		}
	}
}
