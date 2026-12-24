// Comando nyra: l'assistente AI di Aura nel terminale.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"runtime/debug"
	"strings"
	"syscall"
	"text/tabwriter"

	"golang.org/x/term"

	"github.com/AuraStudioItalia/nyra-cli/internal/aura"
	"github.com/AuraStudioItalia/nyra-cli/internal/chat"
	"github.com/AuraStudioItalia/nyra-cli/internal/ui"
	"github.com/AuraStudioItalia/nyra-cli/internal/update"
)

const usage = `Nyra CLI — l'assistente AI di Aura nel terminale

Uso:
  nyra [opzioni] ["messaggio"]      Apre la chat interattiva
  nyra -p [opzioni] "messaggio"     Stampa la risposta ed esce
  comando | nyra -p "messaggio"     Aggiunge l'output di un comando al messaggio

Comandi:
  nyra login       Accede con l'account Aura
  nyra logout      Esce dall'account su questo computer
  nyra whoami      Mostra l'account in uso
  nyra chats       Elenca le chat salvate
  nyra update      Scarica e installa l'ultima versione
  nyra version     Mostra la versione

Opzioni:
  -p, --print           Modalità non interattiva
  -c, --continue        Riprende l'ultima chat
  -r, --resume [ID]     Riprende una chat; senza ID la fa scegliere dall'elenco
  -m, --model NOME      Modello per questa sessione (es. luna, gemma)
  -w, --web             Attiva la ricerca web
  -t, --temp            Chat temporanea, che non viene salvata
  -f, --file PERCORSO   Allega un file (ripetibile, solo con -p)
  -o, --output-dir DIR  Salva qui i file generati da Nyra (solo con -p)
      --save            Salva la chat anche con -p
      --json            Risposta in JSON (solo con -p)
  -h, --help            Mostra questo aiuto

Nella chat scrivi /help per l'elenco dei comandi.
`

type options struct {
	print, cont, web, temp, save, json, help, version bool
	model, resume, outputDir                          string
	pick                                              bool
	files                                             []string
	prompt                                            string
}

func main() {
	if aura.Version == "dev" {
		// Con "go install ...@v1.2.3" la versione è nelle informazioni di build
		if info, ok := debug.ReadBuildInfo(); ok && strings.HasPrefix(info.Main.Version, "v") {
			aura.Version = info.Main.Version
		}
	}
	err := run(os.Args[1:])
	if err == nil {
		return
	}
	if errors.Is(err, context.Canceled) {
		os.Exit(130)
	}
	fmt.Fprintln(os.Stderr, "nyra: "+chat.Sanitize(err.Error()))
	os.Exit(1)
}

func parse(args []string) (options, error) {
	var o options
	fs := flag.NewFlagSet("nyra", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	b := func(p *bool, names ...string) {
		for _, n := range names {
			fs.BoolVar(p, n, false, "")
		}
	}
	b(&o.print, "p", "print")
	b(&o.cont, "c", "continue")
	b(&o.web, "w", "web")
	b(&o.temp, "t", "temp")
	b(&o.save, "save")
	b(&o.json, "json")
	b(&o.help, "h", "help")
	b(&o.version, "v", "version")
	s := func(p *string, names ...string) {
		for _, n := range names {
			fs.StringVar(p, n, "", "")
		}
	}
	s(&o.model, "m", "model")
	s(&o.outputDir, "o", "output-dir")
	addFile := func(v string) error { o.files = append(o.files, v); return nil }
	fs.Func("f", "", addFile)
	fs.Func("file", "", addFile)

	// Le opzioni possono stare anche dopo il messaggio, a differenza del pacchetto flag
	var words []string
	for len(args) > 0 {
		if a := args[0]; a == "-r" || a == "--resume" || a == "-resume" {
			// L'ID è facoltativo: quelli di Nyra sono una lettera seguita da cifre
			args = args[1:]
			if len(args) > 0 && isChatID(args[0]) {
				o.resume, args = args[0], args[1:]
			} else {
				o.pick = true
			}
			continue
		}
		if args[0] == "--" {
			words = append(words, args[1:]...)
			break
		}
		if !strings.HasPrefix(args[0], "-") || args[0] == "-" {
			words, args = append(words, args[0]), args[1:]
			continue
		}
		// Una sola opzione alla volta, con l'eventuale valore
		n := 1
		name, _, hasValue := strings.Cut(strings.TrimLeft(args[0], "-"), "=")
		if f := fs.Lookup(name); f != nil && !hasValue {
			if bf, ok := f.Value.(interface{ IsBoolFlag() bool }); !ok || !bf.IsBoolFlag() {
				n = 2
			}
		}
		if n > len(args) {
			return o, fmt.Errorf("manca il valore di %s", args[0])
		}
		if fs.Lookup(name) == nil {
			return o, fmt.Errorf("opzione sconosciuta: %s (vedi nyra --help)", args[0])
		}
		if err := fs.Parse(args[:n]); err != nil {
			return o, fmt.Errorf("valore non valido per %s", args[0])
		}
		args = args[n:]
	}
	o.prompt = strings.TrimSpace(strings.Join(words, " "))

	switch {
	case o.cont && (o.resume != "" || o.pick):
		return o, errors.New("usa --continue oppure --resume, non entrambi")
	case o.temp && (o.cont || o.resume != "" || o.pick || o.save):
		return o, errors.New("una chat temporanea non si può riprendere né salvare")
	case !o.print && (o.json || o.save || o.outputDir != "" || len(o.files) > 0):
		return o, errors.New("--json, --save, --output-dir e --file si usano solo con --print")
	case o.print && o.pick:
		return o, errors.New("con --print indica l'ID della chat: nyra -p -r ID \"messaggio\" (vedi nyra chats)")
	}
	if o.model != "" {
		m, err := ui.FindModel(o.model)
		if err != nil {
			return o, err
		}
		o.model = m.ID
	}
	return o, nil
}

func isChatID(s string) bool {
	return len(s) > 8 && s[0] == 'c' && strings.Trim(s[1:], "0123456789") == ""
}

type client struct {
	auth    *aura.Auth
	nyra    *aura.Nyra
	session *chat.Session
	store   *chat.Store
}

func newClient() (*client, error) {
	ep, err := aura.EndpointsFromEnv()
	if err != nil {
		return nil, err
	}
	dir, err := aura.ConfigDir()
	if err != nil {
		return nil, err
	}
	auth, err := aura.NewAuth(ep, dir)
	if err != nil {
		return nil, err
	}
	c := &client{auth: auth, nyra: aura.NewNyra(ep, auth)}
	c.store = chat.NewStore(aura.NewFirestore(ep, auth), auth)
	c.session = chat.NewSession(c.store, c.nyra)
	return c, nil
}

func run(args []string) error {
	if len(args) == 1 {
		switch args[0] {
		case "help":
			fmt.Print(usage)
			return nil
		case "version":
			fmt.Println("nyra " + aura.Version)
			return nil
		case "update":
			return updateCommand()
		case "login", "logout", "whoami", "chats":
			return subcommand(args[0])
		}
	}
	o, err := parse(args)
	if err != nil {
		return err
	}
	if o.help {
		fmt.Print(usage)
		return nil
	}
	if o.version {
		fmt.Println("nyra " + aura.Version)
		return nil
	}
	c, err := newClient()
	if err != nil {
		return err
	}
	if o.print {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		return printMode(ctx, c, o)
	}
	if !term.IsTerminal(int(os.Stdin.Fd())) || !term.IsTerminal(int(os.Stdout.Fd())) {
		return errors.New("la chat interattiva richiede un terminale; negli script usa: nyra -p \"messaggio\"")
	}
	return interactive(c, o)
}

func interactive(c *client, o options) error {
	update.CleanUp()
	updater := update.New(aura.Version)
	for {
		if c.auth.Current() == nil {
			fmt.Println("Per usare Nyra accedi con il tuo account Aura.")
			if err := login(c.auth); err != nil {
				return err
			}
		}
		exit, err := ui.Run(ui.Options{
			Auth: c.auth, Nyra: c.nyra, Session: c.session, Update: updater,
			Prompt: o.prompt, Continue: o.cont, Resume: o.resume, Pick: o.pick, Temp: o.temp, Model: o.model, Web: o.web,
		})
		if err != nil {
			return err
		}
		switch exit {
		case ui.ExitLogin:
			if err := login(c.auth); err != nil {
				return err
			}
			// Sessione nuova: nulla dell'account precedente deve restare in memoria
			c.session = chat.NewSession(c.store, c.nyra)
			o = options{model: o.model}
		case ui.ExitLogout:
			fmt.Println("Sei uscito dall'account Aura.")
			return nil
		case ui.ExitRestart:
			return update.Restart(restartArgs(c.session, o.model != ""))
		default:
			if ch := c.session.Chat; !ch.Temp && len(ch.Msgs) > 0 {
				fmt.Printf("Per riprendere questa chat: nyra -r %s\n", ch.ID)
			}
			return nil
		}
	}
}

// restartArgs riporta la sessione nel nuovo processo. Gli argomenti originali non vanno
// riusati: il messaggio iniziale verrebbe inviato di nuovo.
func restartArgs(s *chat.Session, keepModel bool) []string {
	var args []string
	if s.Chat.Temp {
		args = append(args, "-t")
	} else if len(s.Chat.Msgs) > 0 && isChatID(s.Chat.ID) {
		args = append(args, "-r", s.Chat.ID)
	}
	if keepModel {
		args = append(args, "-m", s.Prefs.ModelID)
	}
	if s.WebSearch {
		args = append(args, "-w")
	}
	return args
}

// updateCommand non richiede l'accesso all'account.
func updateCommand() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	update.CleanUp()
	fmt.Println("Cerco aggiornamenti...")
	version, err := update.New(aura.Version).Update(ctx)
	if err != nil {
		return err
	}
	if version == "" {
		fmt.Println("Nyra è già aggiornata (" + aura.Version + ").")
	} else {
		fmt.Println("✓ Nyra aggiornata: " + aura.Version + " → " + version)
	}
	return nil
}

func subcommand(name string) error {
	c, err := newClient()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	switch name {
	case "login":
		stop() // la lettura della password gestisce da sé Ctrl+C
		return login(c.auth)
	case "logout":
		if c.auth.Current() == nil {
			fmt.Println("Non hai effettuato l'accesso.")
			return nil
		}
		if err := c.auth.Logout(); err != nil {
			return err
		}
		fmt.Println("Sei uscito dall'account Aura su questo computer.")
	case "whoami":
		sess := c.auth.Current()
		if sess == nil {
			return aura.ErrNotLoggedIn
		}
		name, err := c.store.UserName(ctx)
		if err != nil {
			return err
		}
		fmt.Println(strings.TrimSpace(name + " <" + chat.OneLine(sess.Email) + ">"))
	case "chats":
		list, err := c.store.Chats(ctx)
		if err != nil {
			return err
		}
		w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
		for _, ch := range list {
			pin := ""
			if ch.Pinned {
				pin = "fissata"
			}
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", ch.ID, ch.TS.Format("02/01/2006 15:04"), ch.Title, pin)
		}
		return w.Flush()
	}
	return nil
}
