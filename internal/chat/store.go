// Package chat contiene la logica delle conversazioni con Nyra. Chat, preferenze e
// memoria stanno negli stessi documenti Firestore usati dall'app web.
package chat

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/AuraStudioItalia/nyra-cli/internal/aura"
)

const maxMemories = 30

// Message è un messaggio della conversazione.
type Message struct {
	Role    string
	Content string

	// Dati validi solo in questa sessione: come nell'app web, gli allegati non si salvano.
	attachments []aura.Attachment
}

// Chat è una conversazione.
type Chat struct {
	ID     string
	Pinned bool
	Temp   bool
	TS     time.Time
	Msgs   []Message

	regens int
}

// Title è il titolo mostrato negli elenchi.
func (c *Chat) Title() string {
	for _, m := range c.Msgs {
		if m.Role == "user" {
			return Title(m.Content)
		}
	}
	return Title("")
}

// Summary è una chat nell'elenco, senza i messaggi.
type Summary struct {
	ID     string
	Title  string
	Pinned bool
	TS     time.Time
}

// Memory è un ricordo salvato da Nyra.
type Memory struct{ ID, Text string }

// Prefs sono le preferenze di Nyra usate dalla CLI.
type Prefs struct {
	ModelID      string
	Temperature  float64
	Instructions string
	WebSearch    bool
	TempChats    bool
}

// DefaultPrefs corrisponde ai valori predefiniti dell'app web.
func DefaultPrefs() Prefs { return Prefs{ModelID: aura.Models[0].ID, Temperature: 0.7} }

// Store legge e scrive i dati di Nyra dell'utente.
type Store struct {
	fs   *aura.Firestore
	auth *aura.Auth
}

func NewStore(fs *aura.Firestore, auth *aura.Auth) *Store { return &Store{fs: fs, auth: auth} }

func (s *Store) path(rest string) (string, error) {
	sess := s.auth.Current()
	if sess == nil {
		return "", aura.ErrNotLoggedIn
	}
	return "nyra/" + sess.UID + "/" + rest, nil
}

// UserName restituisce il nome del profilo Aura.
func (s *Store) UserName(ctx context.Context) (string, error) {
	sess := s.auth.Current()
	if sess == nil {
		return "", aura.ErrNotLoggedIn
	}
	d, err := s.fs.Get(ctx, "users/"+sess.UID)
	if err != nil && !errors.Is(err, aura.ErrNotFound) {
		return "", err
	}
	return OneLine(d.Fields.Str("nome")), nil
}

// Prefs legge le preferenze; in caso di errore restituisce comunque quelle predefinite.
func (s *Store) Prefs(ctx context.Context) (Prefs, error) {
	p := DefaultPrefs()
	path, err := s.path("settings/prefs")
	if err != nil {
		return p, err
	}
	d, err := s.fs.Get(ctx, path)
	if errors.Is(err, aura.ErrNotFound) {
		return p, nil
	}
	if err != nil {
		return p, err
	}
	// GPT-5 Nano è stato ritirato: chi lo aveva scelto passa al sostituto
	if id := d.Fields.Str("modelId"); id != "" && id != "openai/gpt-5-nano" {
		p.ModelID = id
	}
	if t, ok := d.Fields.Float("temp"); ok {
		p.Temperature = min(1, max(0, t))
	}
	p.Instructions = d.Fields.Str("sp")
	p.WebSearch = d.Fields.Bool("searchDefault")
	p.TempChats = d.Fields.Bool("tempDefault")
	return p, nil
}

// SavePrefs aggiorna solo le voci indicate, senza toccare le altre preferenze dell'app web.
func (s *Store) SavePrefs(ctx context.Context, patch aura.Fields) error {
	path, err := s.path("settings/prefs")
	if err != nil {
		return err
	}
	patch["ts"] = time.Now().UnixMilli()
	return s.fs.Merge(ctx, path, patch)
}

// Chats elenca le chat dalla più recente, con quelle fissate in cima.
func (s *Store) Chats(ctx context.Context) ([]Summary, error) {
	path, err := s.path("chats")
	if err != nil {
		return nil, err
	}
	docs, err := s.fs.List(ctx, path, "ts desc", "title", "ts", "pinned")
	if err != nil {
		return nil, err
	}
	var pinned, rest []Summary
	for _, d := range docs {
		c := Summary{ID: d.ID, Title: OneLine(d.Fields.Str("title")), Pinned: d.Fields.Bool("pinned"), TS: time.UnixMilli(d.Fields.Int("ts"))}
		if c.Title == "" {
			c.Title = Title("")
		}
		if c.Pinned {
			pinned = append(pinned, c)
		} else {
			rest = append(rest, c)
		}
	}
	return append(pinned, rest...), nil
}

// Chat legge una conversazione completa.
func (s *Store) Chat(ctx context.Context, id string) (*Chat, error) {
	path, err := s.path("chats/" + id)
	if err != nil {
		return nil, err
	}
	d, err := s.fs.Get(ctx, path)
	if errors.Is(err, aura.ErrNotFound) {
		return nil, fmt.Errorf("la chat %q non esiste più", id)
	}
	if err != nil {
		return nil, err
	}
	c := &Chat{ID: d.ID, Pinned: d.Fields.Bool("pinned"), TS: time.UnixMilli(d.Fields.Int("ts"))}
	msgs, _ := d.Fields["msgs"].([]any)
	for _, m := range msgs {
		m, _ := m.(map[string]any)
		f := aura.Fields(m)
		if role := f.Str("role"); role == "user" || role == "assistant" {
			c.Msgs = append(c.Msgs, Message{Role: role, Content: f.Str("content")})
		}
	}
	return c, nil
}

// SaveChat scrive la conversazione con lo stesso schema dell'app web.
func (s *Store) SaveChat(ctx context.Context, c *Chat) error {
	if c.Temp || len(c.Msgs) == 0 {
		return nil
	}
	path, err := s.path("chats/" + c.ID)
	if err != nil {
		return err
	}
	msgs := make([]any, len(c.Msgs))
	for i, m := range c.Msgs {
		msgs[i] = map[string]any{"role": m.Role, "content": m.Content}
	}
	return s.fs.Set(ctx, path, aura.Fields{
		"id": c.ID, "pinned": c.Pinned, "title": c.Title(), "ts": time.Now().UnixMilli(), "msgs": msgs,
	})
}

// SetPinned fissa una chat o la toglie da quelle fissate.
func (s *Store) SetPinned(ctx context.Context, id string, pinned bool) error {
	path, err := s.path("chats/" + id)
	if err != nil {
		return err
	}
	return s.fs.Merge(ctx, path, aura.Fields{"pinned": pinned})
}

// DeleteChat elimina definitivamente una chat.
func (s *Store) DeleteChat(ctx context.Context, id string) error {
	path, err := s.path("chats/" + id)
	if err != nil {
		return err
	}
	return s.fs.Delete(ctx, path)
}

// Memories elenca i ricordi, dal più recente.
func (s *Store) Memories(ctx context.Context) ([]Memory, error) {
	path, err := s.path("memory")
	if err != nil {
		return nil, err
	}
	docs, err := s.fs.List(ctx, path, "ts desc")
	if err != nil {
		return nil, err
	}
	out := make([]Memory, len(docs))
	for i, d := range docs {
		out[i] = Memory{ID: d.ID, Text: OneLine(d.Fields.Str("text"))}
	}
	return out, nil
}

func (s *Store) addMemory(ctx context.Context, text string) (Memory, error) {
	path, err := s.path("memory")
	if err != nil {
		return Memory{}, err
	}
	id, err := s.fs.Add(ctx, path, aura.Fields{"text": text, "ts": time.Now().UnixMilli()})
	return Memory{ID: id, Text: text}, err
}

func (s *Store) deleteMemory(ctx context.Context, id string) error {
	path, err := s.path("memory/" + id)
	if err != nil {
		return err
	}
	return s.fs.Delete(ctx, path)
}

// SaveToDocs crea un documento privato in Aura Docs, come il pulsante dell'app web.
func (s *Store) SaveToDocs(ctx context.Context, title, content string) error {
	sess := s.auth.Current()
	if sess == nil {
		return aura.ErrNotLoggedIn
	}
	if title == "" {
		title = "Senza titolo"
	}
	_, err := s.fs.Add(ctx, "documents", aura.Fields{
		"collaborators": map[string]any{sess.UID: "Proprietario"},
		"content":       content,
		"fontFamily":    "Poppins",
		"fontSize":      "16px",
		"isPublic":      false,
		"title":         title,
		"updatedAt":     time.Now(),
	})
	return err
}
