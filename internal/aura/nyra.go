package aura

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Model è un modello offerto da Nyra.
type Model struct{ ID, Name string }

// Models: gli stessi dell'app web, il primo è quello predefinito. L'elenco che fa
// fede è quello del worker, che rifiuta gli altri con un 400.
var Models = []Model{
	{"openai/gpt-6-luna", "GPT-6 Luna"},
	{"google/gemma-4-31b-it", "Gemma 4 (31B)"},
}

// ModelName restituisce il nome leggibile di un modello.
func ModelName(id string) string {
	for _, m := range Models {
		if m.ID == id {
			return m.Name
		}
	}
	return id
}

// Turn è un messaggio della cronologia inviata al worker.
type Turn struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// Attachment è un allegato nel formato del worker: testo semplice oppure immagine come data URL.
type Attachment struct {
	Name    string `json:"name"`
	Type    string `json:"type"`
	Content string `json:"content"`
}

// Request è il corpo di POST /nyra.
type Request struct {
	Message      string       `json:"message"`
	History      []Turn       `json:"history"`
	Files        []Attachment `json:"files,omitempty"`
	Model        string       `json:"model,omitempty"`
	Temperature  float64      `json:"temperature"` // senza omitempty: 0 è un valore valido
	SystemPrompt string       `json:"systemPrompt,omitempty"`
	WebSearch    bool         `json:"webSearch,omitempty"`
	Stream       bool         `json:"stream"`
}

// Reply è la risposta completa.
type Reply struct {
	Text  string
	Model string
}

// APIError è un errore restituito dal worker prima dell'inizio della risposta.
type APIError struct {
	Status        int
	Message       string
	AllowedModels []string
}

func (e *APIError) Error() string {
	if len(e.AllowedModels) > 0 {
		return e.Message + " Modelli disponibili: " + strings.Join(e.AllowedModels, ", ")
	}
	return e.Message
}

// ErrIncomplete: la connessione si è chiusa prima dell'evento finale.
var ErrIncomplete = errors.New("connessione interrotta prima della fine della risposta")

// Nyra è il client del worker.
type Nyra struct {
	ep   Endpoints
	auth *Auth
	http *http.Client
}

func NewNyra(ep Endpoints, auth *Auth) *Nyra {
	// Il worker risponde solo dopo OpenRouter, che può metterci un po'
	return &Nyra{ep: ep, auth: auth, http: newHTTPClient(2 * time.Minute)}
}

// Stream invia il messaggio e chiama onDelta per ogni pezzo di risposta. Se la
// risposta si interrompe, l'errore è accompagnato dal testo già passato a onDelta.
func (n *Nyra) Stream(ctx context.Context, r Request, onDelta func(string)) (Reply, error) {
	r.Stream = true
	if r.History == nil {
		r.History = []Turn{}
	}
	body, err := json.Marshal(r)
	if err != nil {
		return Reply{}, err
	}
	// Nessun header Origin: il worker lo usa solo per i browser, per le altre app decide il token
	res, err := withToken(ctx, n.auth, n.http, "Nyra", func() (*http.Request, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, n.ep.Nyra+"/nyra", bytes.NewReader(body))
		if err == nil {
			req.Header.Set("Content-Type", "application/json")
		}
		return req, err
	})
	if err != nil {
		return Reply{}, err
	}
	defer res.Body.Close()

	if res.StatusCode != http.StatusOK {
		return Reply{}, workerError(res)
	}
	if strings.Contains(res.Header.Get("Content-Type"), "text/event-stream") {
		return readStream(ctx, res.Body, onDelta)
	}
	// Risposta intera in JSON, prevista dall'API per i client senza streaming
	var e event
	if err := json.NewDecoder(res.Body).Decode(&e); err != nil {
		return Reply{}, fmt.Errorf("risposta non valida da Nyra: %w", err)
	}
	if e.Error != "" {
		return Reply{}, errors.New(e.Error)
	}
	onDelta(e.Reply)
	return Reply{Text: e.Reply, Model: e.Meta.Model}, nil
}

type event struct {
	Delta string `json:"delta"`
	Done  bool   `json:"done"`
	Reply string `json:"reply"`
	Error string `json:"error"`
	Meta  struct {
		Model string `json:"model"`
	} `json:"meta"`
}

func readStream(ctx context.Context, body io.Reader, onDelta func(string)) (Reply, error) {
	// bufio.Reader e non Scanner: l'evento finale contiene risposta e cronologia
	// complete, quindi una sola riga può superare qualsiasi limite fisso.
	r := bufio.NewReader(body)
	for {
		line, err := r.ReadString('\n')
		if data, ok := strings.CutPrefix(strings.TrimRight(line, "\r\n"), "data:"); ok {
			var e event
			if json.Unmarshal([]byte(strings.TrimSpace(data)), &e) == nil {
				switch {
				case e.Error != "":
					return Reply{}, errors.New(e.Error)
				case e.Done:
					return Reply{Text: e.Reply, Model: e.Meta.Model}, nil
				case e.Delta != "":
					onDelta(e.Delta)
				}
			}
		}
		if err != nil {
			if ctx.Err() != nil {
				return Reply{}, ctx.Err()
			}
			return Reply{}, ErrIncomplete
		}
	}
}

func workerError(res *http.Response) error {
	data, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if res.StatusCode == http.StatusUnauthorized {
		return ErrSessionExpired
	}
	var e struct {
		Error         string   `json:"error"`
		AllowedModels []string `json:"allowedModels"`
	}
	_ = json.Unmarshal(data, &e)
	if e.Error == "" {
		e.Error = fmt.Sprintf("Errore del server (HTTP %d).", res.StatusCode)
	}
	return &APIError{Status: res.StatusCode, Message: e.Error, AllowedModels: e.AllowedModels}
}

// Health interroga il controllo di funzionamento del worker e ne restituisce la versione.
func (n *Nyra) Health(ctx context.Context) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, n.ep.Nyra+"/", nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", userAgent())
	res, err := n.http.Do(req)
	if err != nil {
		return "", networkError("Nyra", err)
	}
	defer res.Body.Close()
	var h struct{ Status, Version string }
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&h); err != nil || h.Status != "ok" {
		return "", fmt.Errorf("Nyra non è disponibile (HTTP %d)", res.StatusCode)
	}
	return h.Version, nil
}
