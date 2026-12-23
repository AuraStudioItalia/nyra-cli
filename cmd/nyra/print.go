package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"golang.org/x/term"

	"github.com/AuraStudioItalia/nyra-cli/internal/aura"
	"github.com/AuraStudioItalia/nyra-cli/internal/chat"
	"github.com/AuraStudioItalia/nyra-cli/internal/files"
)

// printer scrive la risposta man mano che arriva, senza i tag.
type printer struct {
	w       io.Writer
	raw     strings.Builder
	written string
}

func (p *printer) add(d string) {
	p.raw.WriteString(d)
	p.show(strings.TrimLeft(chat.Sanitize(chat.Visible(p.raw.String())), "\n\t "))
}

func (p *printer) show(s string) {
	if rest, ok := strings.CutPrefix(s, p.written); ok {
		fmt.Fprint(p.w, rest)
		p.written = s
	}
}

// finish aggiunge ciò che era rimasto nascosto in attesa di un tag mai completato.
func (p *printer) finish(reply string) {
	p.show(reply)
	if p.written != "" {
		fmt.Fprintln(p.w)
	}
}

// printMode risponde a un solo messaggio: la risposta va sullo standard output,
// tutto il resto sullo standard error.
func printMode(ctx context.Context, c *client, o options) error {
	if c.auth.Current() == nil {
		return aura.ErrNotLoggedIn
	}
	// Le @ valgono solo nel messaggio scritto dall'utente, mai nel testo ricevuto da una pipe
	attached, err := files.LoadAll(append(append([]string{}, o.files...), files.Mentions(o.prompt)...))
	if err != nil {
		return err
	}
	text := o.prompt
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		piped, err := files.ReadText(os.Stdin)
		if err != nil {
			return err
		}
		if piped = strings.TrimSpace(piped); piped != "" {
			text = strings.TrimSpace(text + "\n\n" + piped)
		}
	}
	if text == "" && len(attached) == 0 {
		return errors.New("manca il messaggio: nyra -p \"messaggio\"")
	}

	s := c.session
	if err := s.Load(ctx); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if errors.Is(err, aura.ErrSessionExpired) {
			return aura.ErrSessionExpired
		}
		fmt.Fprintln(os.Stderr, "nyra: impostazioni non caricate:", chat.Sanitize(err.Error()))
	}
	if o.model != "" {
		s.Prefs.ModelID = o.model
	}
	s.WebSearch = s.WebSearch || o.web
	// Negli script la chat non si salva, a meno che non venga chiesto
	s.New(!o.save)
	id := o.resume
	if o.cont {
		list, err := c.store.Chats(ctx)
		if err != nil {
			return err
		}
		if len(list) == 0 {
			return errors.New("non ci sono chat da riprendere")
		}
		last := list[0]
		for _, ch := range list {
			if ch.TS.After(last.TS) {
				last = ch
			}
		}
		id = last.ID
	}
	if id != "" {
		if err := s.Open(ctx, id); err != nil {
			return err
		}
	}

	p := &printer{w: os.Stdout}
	if o.json {
		p.w = io.Discard
	}
	out := s.Send(ctx, text, attached, p.add)
	p.finish(out.Reply)

	saved := []string{}
	for _, f := range out.Files {
		if o.outputDir == "" {
			fmt.Fprintf(os.Stderr, "nyra: file generato e non salvato: %s (usa --output-dir)\n", files.SafeName(f))
			continue
		}
		path, err := files.Save(f, strings.TrimRight(o.outputDir, "/")+"/", c.auth.Current().UID)
		if err != nil {
			return fmt.Errorf("salvataggio di %s: %w", files.SafeName(f), err)
		}
		saved = append(saved, path)
		fmt.Fprintln(os.Stderr, "nyra: salvato "+path)
	}
	if out.SaveErr != nil {
		fmt.Fprintln(os.Stderr, "nyra: chat non sincronizzata:", chat.Sanitize(out.SaveErr.Error()))
	}
	if out.Interrupted {
		return context.Canceled
	}
	if out.Err != nil {
		return out.Err
	}
	if o.json {
		res := map[string]any{"reply": out.Reply, "model": s.Prefs.ModelID, "files": saved}
		if !s.Chat.Temp {
			res["chat_id"] = s.Chat.ID
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetEscapeHTML(false)
		return enc.Encode(res)
	}
	return nil
}
