package ui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	xansi "github.com/charmbracelet/x/ansi"

	"github.com/AuraStudioItalia/nyra-cli/internal/aura"
	"github.com/AuraStudioItalia/nyra-cli/internal/chat"
	"github.com/AuraStudioItalia/nyra-cli/internal/files"
)

type command struct {
	name     string
	aliases  []string
	args     string
	help     string
	needsArg bool
	run      func(a *app, arg string) tea.Cmd
}

func (c command) matches(prefix string) bool {
	prefix = strings.ToLower(prefix)
	for _, n := range append([]string{c.name}, c.aliases...) {
		if strings.HasPrefix(n, prefix) {
			return true
		}
	}
	return false
}

var commands []command

// init e non un valore iniziale: /help legge lo stesso elenco che lo contiene.
func init() {
	commands = []command{
		{name: "help", aliases: []string{"aiuto", "?"}, help: "Mostra comandi e scorciatoie", run: cmdHelp},
		{name: "clear", aliases: []string{"new", "nuova"}, help: "Pulisce lo schermo e inizia una nuova chat", run: cmdClear},
		{name: "chats", aliases: []string{"resume", "cronologia"}, args: "[ricerca]", help: "Sfoglia, riprendi, fissa o elimina le tue chat", run: cmdChats},
		{name: "temp", aliases: []string{"temporanea"}, help: "Inizia una chat temporanea, che non viene salvata", run: cmdTemp},
		{name: "retry", aliases: []string{"rigenera"}, help: "Rigenera l'ultima risposta", run: cmdRetry},
		{name: "compact", aliases: []string{"chat-compact"}, help: "Chiede a Nyra di riassumere la chat nei punti principali", run: cmdCompact},
		{name: "model", aliases: []string{"modello"}, args: "[nome]", help: "Cambia il modello", run: cmdModel},
		{name: "temperature", aliases: []string{"creativita"}, args: "[0-1]", help: "Mostra o cambia la creatività delle risposte", run: cmdTemperature},
		{name: "web", aliases: []string{"cerca"}, help: "Attiva o disattiva la ricerca web", run: cmdWeb},
		{name: "commands", aliases: []string{"comandi"}, help: "Permette o impedisce a Nyra di proporre comandi", run: cmdCommands},
		{name: "instructions", aliases: []string{"istruzioni"}, args: "[testo|reset]", help: "Mostra o cambia le istruzioni personali", run: cmdInstructions},
		{name: "memory", aliases: []string{"memoria"}, args: "[add testo|rm n|clear]", help: "Gestisce ciò che Nyra ricorda di te", run: cmdMemory},
		{name: "attach", aliases: []string{"allega"}, args: "<file>", help: "Allega un file al prossimo messaggio", needsArg: true, run: cmdAttach},
		{name: "detach", aliases: []string{"stacca"}, help: "Rimuove gli allegati in attesa", run: cmdDetach},
		{name: "files", aliases: []string{"file"}, help: "Elenca i file generati in questa chat", run: cmdFiles},
		{name: "save", aliases: []string{"salva"}, args: "[n] [percorso]", help: "Salva un file generato da Nyra", run: cmdSave},
		{name: "docs", args: "[n]", help: "Salva un file generato in Aura Docs", run: cmdDocs},
		{name: "copy", aliases: []string{"copia"}, help: "Copia l'ultima risposta", run: cmdCopy},
		{name: "export", aliases: []string{"esporta"}, args: "[percorso]", help: "Esporta la chat in Markdown", run: cmdExport},
		{name: "pin", aliases: []string{"fissa"}, help: "Fissa la chat in cima all'elenco, o la toglie", run: cmdPin},
		{name: "delete", aliases: []string{"elimina"}, help: "Elimina la chat corrente", run: cmdDelete},
		{name: "account", aliases: []string{"whoami"}, help: "Mostra l'account Aura in uso", run: cmdAccount},
		{name: "status", aliases: []string{"stato"}, help: "Controlla lo stato di Nyra e della sessione", run: cmdStatus},
		{name: "open", aliases: []string{"apri"}, help: "Apre Nyra nel browser", run: cmdOpen},
		{name: "dona", aliases: []string{"donate"}, help: "Sostieni lo sviluppo gratuito di Nyra", run: cmdDonate},
		{name: "update", aliases: []string{"aggiorna"}, help: "Scarica l'ultima versione di Nyra CLI", run: cmdUpdate},
		{name: "restart", aliases: []string{"riavvia"}, help: "Riavvia Nyra e riprende la chat", run: cmdRestart},
		{name: "login", aliases: []string{"accedi"}, help: "Accede con un altro account Aura", run: func(a *app, _ string) tea.Cmd { return a.leave(ExitLogin) }},
		{name: "logout", help: "Esce dall'account su questo computer", run: cmdLogout},
		{name: "exit", aliases: []string{"quit", "esci"}, help: "Chiude Nyra", run: func(a *app, _ string) tea.Cmd { return a.leave(ExitQuit) }},
	}
}

func findCommand(name string) *command {
	name = strings.ToLower(name)
	for i, c := range commands {
		for _, n := range append([]string{c.name}, c.aliases...) {
			if n == name {
				return &commands[i]
			}
		}
	}
	return nil
}

// isCommand distingue i comandi dai messaggi che iniziano con un percorso, come /etc/hosts.
func isCommand(text string) bool {
	if !strings.HasPrefix(text, "/") {
		return false
	}
	name, _, _ := strings.Cut(strings.Fields(text)[0][1:], "\n")
	if findCommand(name) != nil {
		return true
	}
	if strings.Contains(name, "/") {
		return false
	}
	_, err := os.Stat("/" + name)
	return name == "" || err != nil
}

func runLine(a *app, line string) tea.Cmd {
	name := strings.Fields(line)[0]
	arg := strings.TrimSpace(line[len(name):])
	c := findCommand(name[1:])
	if c == nil {
		msg := "comando sconosciuto: " + name
		for _, x := range commands {
			if len(name) > 2 && x.matches(name[1:3]) {
				msg += " (forse /" + x.name + "?)"
				break
			}
		}
		a.fail(errors.New(msg + " · /help per l'elenco"))
		return nil
	}
	return c.run(a, arg)
}

func cmdHelp(a *app, _ string) tea.Cmd {
	var b strings.Builder
	row := func(l, r string) {
		pad := strings.Repeat(" ", max(1, 38-xansi.StringWidth(l)))
		b.WriteString("  " + a.th.accent.Render(l) + pad + a.th.dim.Render(r) + "\n")
	}
	b.WriteString(a.th.selected.Render("  Comandi") + "\n")
	for _, c := range commands {
		row(strings.TrimSpace("/"+c.name+" "+c.args), c.help)
	}
	b.WriteString("\n" + a.th.selected.Render("  Scorciatoie") + "\n")
	row("@percorso", "Allega un file (Tab completa; @\"con spazi\")")
	row("Shift+Invio, Alt+Invio, Ctrl+J", "Va a capo")
	row("↑ ↓", "Richiama i messaggi già scritti")
	row("Esc", "Interrompe la risposta")
	row("Ctrl+L", "Ridisegna l'interfaccia")
	row("Ctrl+C due volte, Ctrl+D", "Esce")
	a.print(a.wrap(b.String()))
	return nil
}

func (a *app) newChat(temp bool) {
	a.s.New(temp)
	a.attachments, a.notes = nil, nil
	a.queue = append(a.queue, output{clear: true})
	a.banner()
}

func cmdClear(a *app, _ string) tea.Cmd { a.newChat(a.s.Prefs.TempChats); return nil }

func cmdTemp(a *app, _ string) tea.Cmd {
	a.newChat(true)
	a.info("Chat temporanea: non verrà salvata né ricordata.")
	return nil
}

func when(t time.Time) string {
	now := time.Now()
	day := func(t time.Time) time.Time {
		y, m, d := t.Date()
		return time.Date(y, m, d, 12, 0, 0, 0, time.UTC)
	}
	switch days := int(day(now).Sub(day(t)).Hours() / 24); {
	case days <= 0:
		return "oggi " + t.Format("15:04")
	case days == 1:
		return "ieri " + t.Format("15:04")
	case days < 30:
		return fmt.Sprintf("%d giorni fa", days)
	}
	return t.Format("02/01/2006")
}

func chatItem(c chat.Summary) item {
	it := item{title: c.Title, desc: when(c.TS), value: c.ID}
	if c.Pinned {
		it.desc = "fissata · " + it.desc
	}
	return it
}

func cmdChats(a *app, arg string) tea.Cmd {
	return a.start("Carico le chat", func(ctx context.Context) apply {
		list, err := a.s.Store.Chats(ctx)
		return func(a *app) tea.Cmd {
			if err != nil {
				a.fail(err)
				return nil
			}
			if len(list) == 0 {
				a.info("Non hai ancora chat salvate.")
				return nil
			}
			p := &picker{title: "Le tue chat", filter: arg, onSelect: a.openChat}
			pinned := map[string]bool{}
			for _, c := range list {
				p.items = append(p.items, chatItem(c))
				pinned[c.ID] = c.Pinned
			}
			p.onDelete = func(it item) tea.Cmd { return a.deleteChat(it.value, p) }
			p.onPin = func(it item) tea.Cmd {
				return a.start("Aggiorno la chat", func(ctx context.Context) apply {
					err := a.s.Store.SetPinned(ctx, it.value, !pinned[it.value])
					return func(a *app) tea.Cmd {
						if err != nil {
							a.fail(err)
							return nil
						}
						pinned[it.value] = !pinned[it.value]
						if a.s.Chat.ID == it.value {
							a.s.Chat.Pinned = pinned[it.value]
						}
						for i, c := range list {
							if c.ID == it.value {
								c.Pinned = pinned[it.value]
								for j := range p.items {
									if p.items[j].value == it.value {
										p.items[j] = chatItem(c)
									}
								}
								list[i] = c
							}
						}
						return nil
					}
				})
			}
			a.picker = p
			return nil
		}
	})
}

func (a *app) openChat(it item) tea.Cmd {
	return a.start("Apro la chat", func(ctx context.Context) apply {
		err := a.s.Open(ctx, it.value)
		return func(a *app) tea.Cmd {
			if err != nil {
				a.fail(err)
				return nil
			}
			a.notes = nil
			a.queue = append(a.queue, output{clear: true})
			a.printChat()
			return nil
		}
	})
}

// deleteChat elimina una chat; p è l'elenco aperto, se c'è.
func (a *app) deleteChat(id string, p *picker) tea.Cmd {
	return a.start("Elimino la chat", func(ctx context.Context) apply {
		err := a.s.Store.DeleteChat(ctx, id)
		return func(a *app) tea.Cmd {
			if err != nil {
				a.fail(err)
				return nil
			}
			if p != nil {
				p.remove(id)
			}
			// Continuare la chat eliminata la ricreerebbe: se ne apre una nuova
			if a.s.Chat.ID == id {
				a.newChat(a.s.Prefs.TempChats)
			}
			a.ok("Chat eliminata.")
			return nil
		}
	})
}

func cmdDelete(a *app, _ string) tea.Cmd {
	if len(a.s.Chat.Msgs) == 0 {
		a.info("La chat corrente è vuota. Per eliminarne un'altra usa /chats.")
		return nil
	}
	if a.s.Chat.Temp {
		a.newChat(a.s.Prefs.TempChats)
		return nil
	}
	id := a.s.Chat.ID
	a.confirm = &confirm{"Eliminare definitivamente questa chat, anche dall'app web?", func() tea.Cmd { return a.deleteChat(id, nil) }}
	return nil
}

func cmdPin(a *app, _ string) tea.Cmd {
	if a.s.Chat.Temp || len(a.s.Chat.Msgs) == 0 {
		a.info("Si possono fissare solo le chat salvate.")
		return nil
	}
	return a.start("Aggiorno la chat", func(ctx context.Context) apply {
		c := a.s.Chat
		c.Pinned = !c.Pinned
		err := a.s.Store.SaveChat(ctx, c)
		if err != nil {
			c.Pinned = !c.Pinned
		}
		return func(a *app) tea.Cmd {
			if err != nil {
				a.fail(err)
			} else if c.Pinned {
				a.ok("Chat fissata in cima all'elenco.")
			} else {
				a.ok("Chat tolta da quelle fissate.")
			}
			return nil
		}
	})
}

func cmdRetry(a *app, _ string) tea.Cmd {
	if err := a.s.CanRetry(); err != nil {
		a.fail(err)
		return nil
	}
	return a.turn(a.s.Retry)
}

func cmdCompact(a *app, _ string) tea.Cmd {
	if len(a.s.Chat.Msgs) == 0 {
		a.info("Non c'è ancora nulla da riassumere.")
		return nil
	}
	return a.send("/chat-compact")
}

// savePrefs scrive le preferenze sull'account, così valgono anche nell'app web.
func (a *app) savePrefs(patch aura.Fields, done string) tea.Cmd {
	return a.start("Salvo le preferenze", func(ctx context.Context) apply {
		err := a.s.Store.SavePrefs(ctx, patch)
		return func(a *app) tea.Cmd {
			if err != nil {
				a.warn("Preferenza valida solo per questa sessione: " + err.Error())
			} else {
				a.ok(done)
			}
			return nil
		}
	})
}

func (a *app) setModel(m aura.Model) tea.Cmd {
	a.s.Prefs.ModelID = m.ID
	return a.savePrefs(aura.Fields{"modelId": m.ID, "modelName": m.Name}, "Modello: "+m.Name)
}

func cmdModel(a *app, arg string) tea.Cmd {
	if arg != "" {
		m, err := FindModel(arg)
		if err != nil {
			a.fail(err)
			return nil
		}
		return a.setModel(m)
	}
	p := &picker{title: "Scegli il modello"}
	for i, m := range aura.Models {
		it := item{title: m.Name, desc: m.ID, value: m.ID}
		if m.ID == a.s.Prefs.ModelID {
			it.desc += " · in uso"
			p.cursor = i
		}
		p.items = append(p.items, it)
	}
	p.onSelect = func(it item) tea.Cmd { return a.setModel(aura.Model{ID: it.value, Name: it.title}) }
	a.picker = p
	return nil
}

// FindModel cerca un modello per ID o per parte del nome.
func FindModel(q string) (aura.Model, error) {
	var names []string
	for _, m := range aura.Models {
		if m.ID == q || strings.Contains(chat.Normalize(m.ID+" "+m.Name), chat.Normalize(q)) {
			return m, nil
		}
		names = append(names, m.ID)
	}
	return aura.Model{}, fmt.Errorf("modello %q non disponibile. Modelli: %s", q, strings.Join(names, ", "))
}

func cmdTemperature(a *app, arg string) tea.Cmd {
	if arg == "" {
		a.info(fmt.Sprintf("Creatività: %.1f (da 0 = precisa a 1 = creativa). Per cambiarla: /temperature 0.5", a.s.Prefs.Temperature))
		return nil
	}
	t, err := strconv.ParseFloat(strings.Replace(arg, ",", ".", 1), 64)
	if err != nil || !(t >= 0 && t <= 1) {
		a.fail(errors.New("la creatività va da 0 a 1, per esempio /temperature 0.5"))
		return nil
	}
	a.s.Prefs.Temperature = t
	return a.savePrefs(aura.Fields{"temp": t}, fmt.Sprintf("Creatività: %g", t))
}

func cmdWeb(a *app, _ string) tea.Cmd {
	a.s.WebSearch = !a.s.WebSearch
	if a.s.WebSearch {
		a.ok("Ricerca web richiesta per i prossimi messaggi.")
	} else {
		a.ok("Ricerca web disattivata.")
	}
	return nil
}

func cmdInstructions(a *app, arg string) tea.Cmd {
	switch strings.ToLower(arg) {
	case "":
		if a.s.Prefs.Instructions == "" {
			a.info("Nessuna istruzione personale. Per aggiungerla: /instructions rispondi sempre in modo breve")
		} else {
			a.info("Istruzioni personali (/instructions reset per toglierle):")
			a.print(a.wrap("  "+chat.Sanitize(a.s.Prefs.Instructions)) + "\n")
		}
		return nil
	case "reset":
		a.s.Prefs.Instructions = ""
		return a.savePrefs(aura.Fields{"sp": ""}, "Istruzioni personali rimosse.")
	}
	a.s.Prefs.Instructions = arg
	return a.savePrefs(aura.Fields{"sp": arg}, "Istruzioni personali aggiornate.")
}

func cmdMemory(a *app, arg string) tea.Cmd {
	action, rest, _ := strings.Cut(arg, " ")
	rest = strings.TrimSpace(rest)
	switch strings.ToLower(action) {
	case "":
		if len(a.s.Memories) == 0 {
			a.info("Nyra non ha ancora ricordi. Chiedile di ricordare qualcosa, oppure usa /memory add.")
			return nil
		}
		var b strings.Builder
		for i, m := range a.s.Memories {
			b.WriteString(fmt.Sprintf("  %s %s\n", a.th.accent.Render(fmt.Sprintf("%2d.", i+1)), m.Text))
		}
		a.print(a.wrap(b.String()))
		return nil
	case "add", "aggiungi":
		if rest == "" {
			a.fail(errors.New("scrivi cosa ricordare: /memory add ho un gatto di nome Luna"))
			return nil
		}
		return a.start("Salvo il ricordo", func(ctx context.Context) apply {
			added, err := a.s.Remember(ctx, rest)
			return func(a *app) tea.Cmd {
				switch {
				case err != nil:
					a.fail(err)
				case added:
					a.ok("Nyra lo ricorderà.")
				default:
					a.info("Nyra ricorda già qualcosa di molto simile.")
				}
				return nil
			}
		})
	case "rm", "remove", "rimuovi":
		n, err := strconv.Atoi(rest)
		if err != nil || n < 1 || n > len(a.s.Memories) {
			a.fail(errors.New("indica il numero del ricordo mostrato da /memory, per esempio /memory rm 2"))
			return nil
		}
		return a.start("Elimino il ricordo", func(ctx context.Context) apply {
			err := a.s.Forget(ctx, n-1)
			return func(a *app) tea.Cmd {
				if err != nil {
					a.fail(err)
				} else {
					a.ok("Ricordo eliminato.")
				}
				return nil
			}
		})
	case "clear", "svuota":
		if len(a.s.Memories) == 0 {
			a.info("La memoria è già vuota.")
			return nil
		}
		a.confirm = &confirm{fmt.Sprintf("Cancellare tutta la memoria di Nyra (%d ricordi)?", len(a.s.Memories)), func() tea.Cmd {
			return a.start("Svuoto la memoria", func(ctx context.Context) apply {
				var err error
				for len(a.s.Memories) > 0 && err == nil {
					err = a.s.Forget(ctx, len(a.s.Memories)-1)
				}
				return func(a *app) tea.Cmd {
					if err != nil {
						a.fail(err)
					} else {
						a.ok("Memoria cancellata.")
					}
					return nil
				}
			})
		}}
		return nil
	}
	a.fail(errors.New("uso: /memory, /memory add <testo>, /memory rm <numero>, /memory clear"))
	return nil
}

func cmdAttach(a *app, arg string) tea.Cmd {
	arg = strings.Trim(strings.TrimPrefix(arg, "@"), `"'`)
	if arg == "" {
		a.fail(errors.New("indica il file da allegare: /attach appunti.pdf"))
		return nil
	}
	if len(a.attachments) >= files.MaxFiles {
		a.fail(fmt.Errorf("massimo %d file per messaggio", files.MaxFiles))
		return nil
	}
	f, err := files.Load(arg)
	if err != nil {
		a.fail(err)
		return nil
	}
	a.attachments = append(a.attachments, f)
	a.ok("Allegato al prossimo messaggio: " + chat.OneLine(f.Name))
	return nil
}

func cmdDetach(a *app, _ string) tea.Cmd {
	a.attachments = nil
	a.ok("Nessun allegato in attesa.")
	return nil
}

func cmdFiles(a *app, _ string) tea.Cmd {
	list := a.s.Files()
	if len(list) == 0 {
		a.info("Nyra non ha ancora generato file in questa chat.")
		return nil
	}
	a.printFiles(list, 1)
	return nil
}

// pickFile interpreta "[n] [resto]"; senza numero vale l'ultimo file generato.
func (a *app) pickFile(arg string) (chat.FileBlock, string, error) {
	list := a.s.Files()
	if len(list) == 0 {
		return chat.FileBlock{}, "", errors.New("nessun file generato in questa chat. Per salvare la conversazione usa /export")
	}
	first, rest, _ := strings.Cut(arg, " ")
	n, err := strconv.Atoi(first)
	if err != nil {
		return list[len(list)-1], arg, nil
	}
	if n < 1 || n > len(list) {
		return chat.FileBlock{}, "", fmt.Errorf("il file %d non esiste: /files per l'elenco", n)
	}
	return list[n-1], strings.TrimSpace(rest), nil
}

func (a *app) saved(path string, err error) {
	if err != nil {
		a.fail(fmt.Errorf("salvataggio non riuscito: %w", err))
		return
	}
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	a.ok("Salvato in " + path)
}

func cmdSave(a *app, arg string) tea.Cmd {
	fb, dest, err := a.pickFile(arg)
	if err != nil {
		a.fail(err)
		return nil
	}
	uid := ""
	if s := a.o.Auth.Current(); s != nil {
		uid = s.UID
	}
	a.saved(files.Save(fb, strings.Trim(dest, `"'`), uid))
	return nil
}

func cmdDocs(a *app, arg string) tea.Cmd {
	fb, _, err := a.pickFile(arg)
	if err != nil {
		a.fail(err)
		return nil
	}
	return a.start("Salvo in Aura Docs", func(ctx context.Context) apply {
		err := a.s.Store.SaveToDocs(ctx, files.DocTitle(fb), fb.Content)
		return func(a *app) tea.Cmd {
			if err != nil {
				a.fail(err)
			} else {
				a.ok("Documento salvato in Aura Docs: " + aura.DocsURL)
			}
			return nil
		}
	})
}

func cmdCopy(a *app, _ string) tea.Cmd {
	text := a.s.LastReply()
	if text == "" {
		a.info("Non c'è ancora nessuna risposta da copiare.")
		return nil
	}
	a.ok("Risposta copiata negli appunti.")
	return copyText(text)
}

func cmdExport(a *app, arg string) tea.Cmd {
	if len(a.s.Chat.Msgs) == 0 {
		a.info("La chat è vuota.")
		return nil
	}
	name := files.SafeName(chat.FileBlock{Ext: "md", Name: "Nyra - " + a.s.Chat.Title() + ".md"})
	a.saved(files.Write(strings.Trim(arg, `"'`), name, []byte(a.s.Markdown())))
	return nil
}

func cmdAccount(a *app, _ string) tea.Cmd {
	sess := a.o.Auth.Current()
	if sess == nil {
		a.fail(aura.ErrNotLoggedIn)
		return nil
	}
	name := a.s.UserName
	if name == "" {
		name = "(senza nome)"
	}
	a.print(fmt.Sprintf("  %s %s\n  %s\n", a.th.accent.Render(name), a.th.dim.Render("<"+chat.OneLine(sess.Email)+">"),
		a.th.dim.Render("Impostazioni: "+aura.AccountURL+"settings/")))
	return nil
}

func cmdStatus(a *app, _ string) tea.Cmd {
	return a.start("Controllo i servizi", func(ctx context.Context) apply {
		version, nyraErr := a.o.Nyra.Health(ctx)
		_, authErr := a.o.Auth.Token(ctx)
		return func(a *app) tea.Cmd {
			if nyraErr != nil {
				a.fail(nyraErr)
			} else {
				a.ok("Nyra è attiva (API " + chat.OneLine(version) + ")")
			}
			if authErr != nil {
				a.fail(authErr)
			} else {
				a.ok("Sessione Aura valida")
			}
			a.info(fmt.Sprintf("Modello %s · creatività %.1f · %d ricordi · %d messaggi in questa chat",
				aura.ModelName(a.s.Prefs.ModelID), a.s.Prefs.Temperature, len(a.s.Memories), len(a.s.Chat.Msgs)))
			return nil
		}
	})
}

func cmdOpen(a *app, _ string) tea.Cmd {
	if err := openURL(aura.WebAppURL); err != nil {
		a.info("Apri nel browser: " + aura.WebAppURL)
	} else {
		a.ok("Aperto nel browser: " + aura.WebAppURL)
	}
	return nil
}

func cmdDonate(a *app, _ string) tea.Cmd {
	a.info("♥ Nyra è gratuita per tutti. Proprio per questo ti chiediamo per favore di donare, se puoi: ci aiuti a portare avanti lo sviluppo gratuito. Grazie!")
	if err := openURL(aura.DonateURL); err != nil {
		a.info("Apri nel browser: " + aura.DonateURL)
	} else {
		a.ok("Aperto nel browser: " + aura.DonateURL)
	}
	return nil
}

func cmdLogout(a *app, _ string) tea.Cmd {
	a.confirm = &confirm{"Uscire dall'account Aura su questo computer?", func() tea.Cmd {
		if err := a.o.Auth.Logout(); err != nil {
			a.fail(err)
			return nil
		}
		return a.leave(ExitLogout)
	}}
	return nil
}
