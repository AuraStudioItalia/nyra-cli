package chat

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/AuraStudioItalia/nyra-cli/internal/aura"
)

const (
	attachLabel = "[Allegato]" // stesso segnaposto dell'app web
	maxRegens   = 10
	saveTimeout = 20 * time.Second
	maxCarried  = 120_000 // caratteri di allegati riportati nella cronologia
)

// Session è una conversazione in corso. Non è sicura per l'uso concorrente: chi la
// usa non deve toccarla mentre Send o Retry sono in esecuzione.
type Session struct {
	Store *Store
	nyra  *aura.Nyra

	UserName  string
	Prefs     Prefs
	Memories  []Memory
	WebSearch bool
	Commands  bool // Nyra può proporre comandi: solo dove l'utente può approvarli
	Chat      *Chat
}

func NewSession(store *Store, nyra *aura.Nyra) *Session {
	s := &Session{Store: store, nyra: nyra, Prefs: DefaultPrefs()}
	s.New(false)
	return s
}

// Load scarica profilo, preferenze e memoria. Gli errori non impediscono di chattare,
// tranne quelli di accesso.
func (s *Session) Load(ctx context.Context) error {
	var wg sync.WaitGroup
	var errs [3]error
	wg.Go(func() { s.UserName, errs[0] = s.Store.UserName(ctx) })
	wg.Go(func() { s.Prefs, errs[1] = s.Store.Prefs(ctx) })
	wg.Go(func() { s.Memories, errs[2] = s.Store.Memories(ctx) })
	wg.Wait()
	s.WebSearch = s.Prefs.WebSearch
	return errors.Join(errs[:]...)
}

// New apre una chat vuota.
func (s *Session) New(temp bool) {
	prefix := "c"
	if temp {
		prefix = "t"
	}
	s.Chat = &Chat{ID: fmt.Sprintf("%s%d", prefix, time.Now().UnixMilli()), Temp: temp, TS: time.Now()}
}

// Open riprende una chat salvata.
func (s *Session) Open(ctx context.Context, id string) error {
	c, err := s.Store.Chat(ctx, id)
	if err == nil {
		s.Chat = c
	}
	return err
}

// Outcome è il risultato di un messaggio.
type Outcome struct {
	Reply       string      // testo da mostrare, senza tag
	Files       []FileBlock // file generati in questa risposta
	FirstFile   int         // numero del primo di questi file nella chat, da 1
	Remembered  []string    // nuovi ricordi salvati
	Command     string      // comando proposto, da eseguire solo se l'utente approva
	Commands    int         // quanti ne contiene la risposta
	Ambiguous   bool        // non si capisce dove finisce il comando: non va eseguito
	Interrupted bool        // fermata dall'utente
	Err         error       // errore di Nyra; con Reply non vuoto la risposta è parziale
	SaveErr     error       // la chat non è stata sincronizzata
}

// Send invia un messaggio con gli eventuali allegati.
func (s *Session) Send(ctx context.Context, text string, attachments []aura.Attachment, onDelta func(string)) Outcome {
	text = strings.TrimSpace(text)
	msg := Message{Role: "user", Content: text, attachments: attachments}
	if text == "" {
		msg.Content = attachLabel
	}
	s.Chat.Msgs = append(s.Chat.Msgs, msg)
	return s.run(ctx, nil, onDelta)
}

// CanRetry dice se l'ultima risposta si può rigenerare.
func (s *Session) CanRetry() error {
	msgs := s.Chat.Msgs
	if len(msgs) == 0 {
		return errors.New("non c'è ancora nessuna risposta da rigenerare")
	}
	last := msgs[len(msgs)-1]
	if last.Role == "assistant" {
		if s.Chat.regens >= maxRegens {
			return fmt.Errorf("limite di %d rigenerazioni raggiunto per questa chat", maxRegens)
		}
		if len(msgs) < 2 {
			return errors.New("non c'è un messaggio a cui rispondere")
		}
		last = msgs[len(msgs)-2]
	}
	if last.Role != "user" {
		return errors.New("non c'è un messaggio a cui rispondere")
	}
	if last.Content == attachLabel && len(last.attachments) == 0 {
		return errors.New("l'allegato non è più disponibile: invialo di nuovo")
	}
	return nil
}

// Retry rigenera l'ultima risposta, oppure riprova se l'ultimo messaggio non ne ha una.
func (s *Session) Retry(ctx context.Context, onDelta func(string)) Outcome {
	if err := s.CanRetry(); err != nil {
		return Outcome{Err: err}
	}
	var previous *Message
	if n := len(s.Chat.Msgs) - 1; s.Chat.Msgs[n].Role == "assistant" {
		s.Chat.regens++
		m := s.Chat.Msgs[n]
		previous, s.Chat.Msgs = &m, s.Chat.Msgs[:n]
	}
	return s.run(ctx, previous, onDelta)
}

// run risponde all'ultimo messaggio della chat. Se non arriva nulla rimette previous.
func (s *Session) run(ctx context.Context, previous *Message, onDelta func(string)) Outcome {
	c := s.Chat
	last := c.Msgs[len(c.Msgs)-1]
	req := aura.Request{
		History:      history(c.Msgs[:len(c.Msgs)-1]),
		Files:        last.attachments,
		Model:        s.Prefs.ModelID,
		Temperature:  s.Prefs.Temperature,
		SystemPrompt: s.systemPrompt(),
		WebSearch:    s.WebSearch,
	}
	if last.Content != attachLabel {
		req.Message = last.Content
	}

	var received strings.Builder
	reply, err := s.nyra.Stream(ctx, req, func(d string) {
		received.WriteString(d)
		onDelta(d)
	})
	raw := reply.Text
	if raw == "" {
		raw = received.String()
	}
	var out Outcome
	if ctx.Err() != nil {
		out.Interrupted, err = true, nil
	}
	out.Err = err
	// Se la risposta si è fermata a metà si tiene il testo arrivato, senza tag aperti
	if out.Interrupted || err != nil {
		raw = hideIncomplete(raw)
	} else if strings.TrimSpace(raw) == "" {
		out.Err = errors.New("Nyra ha restituito una risposta vuota")
	}
	content := strings.TrimSpace(stripMemory(raw))

	if content == "" {
		if previous != nil {
			c.Msgs = append(c.Msgs, *previous)
		}
	} else {
		out.FirstFile = len(s.Files()) + 1
		c.Msgs = append(c.Msgs, Message{Role: "assistant", Content: content})
		out.Files = Files(content)
		text := stripFiles(content)
		// Una risposta incompleta può contenere un comando troncato: non si propone mai
		if s.Commands && !out.Interrupted && out.Err == nil {
			out.Command, out.Commands, out.Ambiguous = proposed(content)
			if out.Commands > 0 && !out.Ambiguous {
				text = stripCommands(strings.ReplaceAll(text, "\r\n", "\n"))
			}
		}
		out.Reply = Sanitize(strings.TrimSpace(text))
	}
	if c.Temp {
		return out
	}

	// Il salvataggio va concluso anche se l'utente ha interrotto la risposta
	sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), saveTimeout)
	defer cancel()
	out.SaveErr = s.Store.SaveChat(sctx, c)
	for _, m := range memories(raw) {
		if ok, err := s.Remember(sctx, m); ok && err == nil {
			out.Remembered = append(out.Remembered, OneLine(m))
		}
	}
	return out
}

// history prepara i messaggi precedenti. Il worker accetta solo testo: gli allegati
// testuali di questa sessione si riportano nel messaggio, così Nyra li ricorda. Vale
// un limite complessivo, a favore dei più recenti, perché si inviano a ogni messaggio.
func history(msgs []Message) []aura.Turn {
	out := make([]aura.Turn, len(msgs))
	budget := maxCarried
	for i := len(msgs) - 1; i >= 0; i-- {
		m := msgs[i]
		content := m.Content
		for _, a := range m.attachments {
			size := utf8.RuneCountInString(a.Content)
			if !strings.HasPrefix(a.Type, "text/") {
				content += fmt.Sprintf("\n\n[Immagine allegata: %s]", a.Name)
			} else if size > budget {
				content += fmt.Sprintf("\n\n[File allegato in precedenza, contenuto non più disponibile: %s]", a.Name)
			} else {
				budget -= size
				content += fmt.Sprintf("\n\n--- Inizio Contenuto File: %s ---\n%s\n--- Fine Contenuto File ---", a.Name, a.Content)
			}
		}
		out[i] = aura.Turn{Role: m.Role, Content: content}
	}
	return out
}

// Files elenca tutti i file generati nella chat corrente.
func (s *Session) Files() []FileBlock {
	var out []FileBlock
	for _, m := range s.Chat.Msgs {
		if m.Role == "assistant" {
			out = append(out, Files(m.Content)...)
		}
	}
	return out
}

// LastReply è l'ultima risposta di Nyra, senza file.
func (s *Session) LastReply() string {
	for i := len(s.Chat.Msgs) - 1; i >= 0; i-- {
		if m := s.Chat.Msgs[i]; m.Role == "assistant" {
			return m.Display()
		}
	}
	return ""
}

// Display è il testo del messaggio pronto da mostrare.
func (m Message) Display() string {
	if m.Role == "assistant" {
		return Sanitize(strings.TrimSpace(stripFiles(m.Content)))
	}
	return Sanitize(m.Content)
}

// Remember salva un ricordo e dice se era davvero nuovo.
func (s *Session) Remember(ctx context.Context, text string) (bool, error) {
	text = OneLine(text)
	known := make([]string, len(s.Memories))
	for i, m := range s.Memories {
		known[i] = m.Text
	}
	if similarToAny(text, known) {
		return false, nil
	}
	// Come nell'app web: oltre il limite si perde il ricordo più vecchio
	if len(s.Memories) >= maxMemories {
		if err := s.Forget(ctx, len(s.Memories)-1); err != nil {
			return false, err
		}
	}
	m, err := s.Store.addMemory(ctx, text)
	if err != nil {
		return false, err
	}
	s.Memories = append([]Memory{m}, s.Memories...)
	return true, nil
}

// Forget elimina il ricordo in posizione i.
func (s *Session) Forget(ctx context.Context, i int) error {
	if err := s.Store.deleteMemory(ctx, s.Memories[i].ID); err != nil {
		return err
	}
	s.Memories = append(s.Memories[:i:i], s.Memories[i+1:]...)
	return nil
}

// Markdown esporta la conversazione corrente.
func (s *Session) Markdown() string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n", s.Chat.Title())
	for _, m := range s.Chat.Msgs {
		who := "Tu"
		if m.Role == "assistant" {
			who = "Nyra"
		}
		fmt.Fprintf(&b, "\n## %s\n\n%s\n", who, m.Display())
		if m.Role == "assistant" {
			for _, f := range Files(m.Content) {
				fmt.Fprintf(&b, "\n> File generato: %s\n", f.Name)
			}
		}
	}
	return b.String()
}
