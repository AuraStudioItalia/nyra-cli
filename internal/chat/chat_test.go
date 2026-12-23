package chat_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/AuraStudioItalia/nyra-cli/internal/aura"
	"github.com/AuraStudioItalia/nyra-cli/internal/chat"
	"github.com/AuraStudioItalia/nyra-cli/internal/fakeaura"
)

func session(t *testing.T, s *fakeaura.Server) *chat.Session {
	a, _ := s.Login(t)
	return chat.NewSession(chat.NewStore(aura.NewFirestore(s.Endpoints, a), a), aura.NewNyra(s.Endpoints, a))
}

func ignore(string) {}

func TestTitolo(t *testing.T) {
	for in, want := range map[string]string{
		"Come si fa la pizza napoletana in casa?": "Come si fa la pizza",
		"perché? così è!":                         "perché così è",
		"  ":                                      "Nuova Chat",
		"🎉🎉":                                      "Nuova Chat",
	} {
		if got := chat.Title(in); got != want {
			t.Errorf("Title(%q) = %q, atteso %q", in, got, want)
		}
	}
}

func TestVisibleCresceSoltanto(t *testing.T) {
	raw := "Ecco [un link](x):\n\n[FILE:md:a.md] # Uno [x] [/FILE]\n\nFatto. [MEMORY: ha un gatto] Ciao [memory: b]!"
	prev := ""
	for i := range raw + " " {
		v := chat.Visible(raw[:i])
		if !strings.HasPrefix(v, prev) {
			t.Fatalf("a %d byte %q non prosegue %q", i, v, prev)
		}
		if strings.Contains(v, "FILE") || strings.Contains(v, "MEM") || strings.Contains(v, "# Uno") {
			t.Fatalf("tag visibile: %q", v)
		}
		prev = v
	}
	if !strings.Contains(prev, "[un link](x)") || !strings.HasSuffix(prev, "!") {
		t.Errorf("testo perso: %q", prev)
	}
}

func TestSanitize(t *testing.T) {
	if got := chat.Sanitize("a\x1b]52;c;eA==\x07b\u202ec\r\n\td\u009b"); got != "a]52;c;eA==bc\n\td" {
		t.Errorf("%q", got)
	}
}

func TestSendSalvaComeLAppWeb(t *testing.T) {
	s := fakeaura.New(t)
	s.Nyra = fakeaura.Reply("Certo! [FILE:md:note.md] # Note [/FILE] [MEMORY: ha un gatto di nome Luna]")
	c := session(t, s)
	c.Chat.Pinned = true
	id := c.Chat.ID
	var live strings.Builder
	out := c.Send(t.Context(), "ricordati del mio gatto", []aura.Attachment{{Name: "a.txt", Type: "text/plain", Content: "SEGRETO"}}, func(d string) { live.WriteString(d) })
	if out.Err != nil || out.SaveErr != nil || out.Reply != "Certo!" || len(out.Files) != 1 || out.FirstFile != 1 || len(out.Remembered) != 1 {
		t.Fatalf("esito: %+v", out)
	}
	doc, _ := json.Marshal(s.Docs["nyra/"+fakeaura.UID+"/chats/"+id])
	for _, want := range []string{`"id":{"stringValue":"` + id, `"pinned":{"booleanValue":true}`, `"title":{"stringValue":"ricordati del mio gatto"}`, `"ts":{"integerValue":"`, `"role":{"stringValue":"assistant"}`, `[FILE:md:note.md]`} {
		if !strings.Contains(string(doc), want) {
			t.Errorf("manca %s in %s", want, doc)
		}
	}
	if strings.Contains(string(doc), "MEMORY") || strings.Contains(string(doc), "SEGRETO") {
		t.Errorf("tag o allegato salvati nella chat: %s", doc)
	}
	if len(c.Memories) != 1 || c.Memories[0].Text != "ha un gatto di nome Luna" {
		t.Errorf("memoria: %v", c.Memories)
	}

	// Il secondo messaggio riporta la cronologia, con il testo dell'allegato
	c.Send(t.Context(), "ancora", nil, ignore)
	history, _ := json.Marshal(s.Requests[1]["history"])
	if !strings.Contains(string(history), "SEGRETO") || !strings.Contains(string(history), "Certo!") {
		t.Errorf("cronologia: %s", history)
	}
	if len(c.Memories) != 1 {
		t.Error("ricordo duplicato")
	}
	if p, _ := s.Requests[1]["systemPrompt"].(string); !strings.Contains(p, "gatto di nome Luna") {
		t.Error("il ricordo non è nel prompt")
	}

	// Riaprendo la chat si ritrova tutto
	if err := c.Open(t.Context(), id); err != nil || len(c.Chat.Msgs) != 4 || !c.Chat.Pinned || len(c.Files()) != 2 {
		t.Errorf("chat riaperta: %+v %v", c.Chat, err)
	}
}

func TestAllegatiPassatiLimitati(t *testing.T) {
	s := fakeaura.New(t)
	c := session(t, s)
	for _, name := range []string{"vecchio", "nuovo"} {
		c.Send(t.Context(), name, []aura.Attachment{{Name: name, Type: "text/plain", Content: strings.Repeat(name[:1], 70_000)}}, ignore)
	}
	c.Send(t.Context(), "x", nil, ignore)
	h, _ := json.Marshal(s.Requests[2]["history"])
	if strings.Contains(string(h), "vvvv") || !strings.Contains(string(h), "nnnn") || !strings.Contains(string(h), "non più disponibile: vecchio") {
		t.Errorf("limite non rispettato: %d byte", len(h))
	}
}

func TestChatTemporanea(t *testing.T) {
	s := fakeaura.New(t)
	s.Nyra = fakeaura.Reply("ok [MEMORY: segreto personale]")
	c := session(t, s)
	c.New(true)
	if out := c.Send(t.Context(), "x", nil, ignore); out.Err != nil || out.Reply != "ok" {
		t.Fatalf("%+v", out)
	}
	if len(s.Docs) != 0 {
		t.Errorf("chat temporanea salvata: %v", s.Docs)
	}
}

func TestRetry(t *testing.T) {
	s := fakeaura.New(t)
	c := session(t, s)
	if c.CanRetry() == nil {
		t.Error("retry permesso su una chat vuota")
	}
	c.Send(t.Context(), "domanda", nil, ignore)

	// Se la nuova risposta fallisce resta quella di prima
	s.Nyra = func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(502)
		_, _ = w.Write([]byte(`{"error":"giù"}`))
	}
	if out := c.Retry(t.Context(), ignore); out.Err == nil || c.LastReply() != "Ciao!" {
		t.Errorf("risposta precedente persa: %q", c.LastReply())
	}
	s.Nyra = fakeaura.Reply("nuova")
	if out := c.Retry(t.Context(), ignore); out.Err != nil || len(c.Chat.Msgs) != 2 || c.LastReply() != "nuova" {
		t.Errorf("messaggi: %+v", c.Chat.Msgs)
	}
	if h, _ := s.Requests[len(s.Requests)-1]["history"].([]any); len(h) != 0 {
		t.Errorf("la risposta scartata è rimasta nella cronologia: %v", h)
	}
}

func TestInterruzioneTieneIlTesto(t *testing.T) {
	s := fakeaura.New(t)
	ctx, cancel := context.WithCancel(t.Context())
	s.Nyra = func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fakeaura.Event(w, map[string]any{"delta": "metà [FILE:md:x.md] non fin"})
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}
	c := session(t, s)
	out := c.Send(ctx, "x", nil, func(string) { cancel() })
	if !out.Interrupted || out.Err != nil || out.SaveErr != nil || out.Reply != "metà" {
		t.Errorf("%+v", out)
	}
	if len(s.Docs) != 1 {
		t.Error("la risposta parziale non è stata salvata")
	}
}

func TestPreferenze(t *testing.T) {
	s := fakeaura.New(t)
	path := "nyra/" + fakeaura.UID + "/settings/prefs"
	s.Docs[path] = map[string]any{
		"temp": map[string]any{"integerValue": "1"}, "modelId": map[string]any{"stringValue": "openai/gpt-5-nano"},
		"adxAutoSave": map[string]any{"booleanValue": true},
	}
	c := session(t, s)
	if err := c.Load(t.Context()); err != nil {
		t.Fatal(err)
	}
	if c.Prefs.Temperature != 1 || c.Prefs.ModelID != "openai/gpt-6-luna" {
		t.Errorf("%+v", c.Prefs)
	}
	if err := c.Store.SavePrefs(t.Context(), aura.Fields{"temp": 0.2}); err != nil {
		t.Fatal(err)
	}
	if s.Docs[path]["adxAutoSave"] == nil {
		t.Error("le altre preferenze dell'app web sono andate perse")
	}
}
