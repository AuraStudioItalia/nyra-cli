package ui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	xansi "github.com/charmbracelet/x/ansi"
	"golang.org/x/term"

	"github.com/AuraStudioItalia/nyra-cli/internal/aura"
	"github.com/AuraStudioItalia/nyra-cli/internal/chat"
	"github.com/AuraStudioItalia/nyra-cli/internal/files"
	"github.com/AuraStudioItalia/nyra-cli/internal/update"
)

// Options configura l'avvio dell'interfaccia.
type Options struct {
	Auth    *aura.Auth
	Nyra    *aura.Nyra
	Session *chat.Session
	Update  *update.Updater

	Prompt   string // messaggio da inviare subito
	Continue bool   // riprende l'ultima chat
	Resume   string // riprende la chat con questo ID
	Pick     bool   // apre l'elenco delle chat
	Temp     bool   // chat temporanea
	Model    string // modello solo per questa sessione
	Web      bool   // ricerca web attiva
}

// Exit dice a chi ha avviato l'interfaccia perché si è chiusa.
type Exit int

const (
	ExitQuit    Exit = iota
	ExitLogin        // l'utente vuole accedere (di nuovo)
	ExitLogout       // l'utente ha chiuso la sessione
	ExitRestart      // l'utente vuole riavviare Nyra
)

// clearTerminal pulisce lo schermo all'apertura e alla chiusura. Gli a capo spostano
// prima ciò che c'era nella cronologia del terminale, dove si ritrova scorrendo in alto.
func clearTerminal() {
	if _, h, err := term.GetSize(int(os.Stdout.Fd())); err == nil {
		fmt.Print(strings.Repeat("\n", h) + "\x1b[H\x1b[2J")
	}
}

// Run avvia l'interfaccia e ritorna quando l'utente esce.
func Run(o Options) (Exit, error) {
	dark := lipgloss.HasDarkBackground(os.Stdin, os.Stdout)
	clearTerminal()
	m, err := tea.NewProgram(newApp(o, dark)).Run()
	clearTerminal()
	if a, ok := m.(*app); ok {
		if a.cancel != nil {
			a.cancel()
		}
		return a.exit, err
	}
	return ExitQuit, err
}

// apply è il risultato di un'operazione in background, eseguito nel ciclo principale.
type apply func(*app) tea.Cmd

type (
	tickMsg    struct{ op int }
	printedMsg struct{}
)

type output struct {
	clear bool
	text  string
}

type confirm struct {
	question string
	yes      func() tea.Cmd
}

// stream è il testo in arrivo, scritto dalla goroutine della richiesta.
type stream struct {
	mu  sync.Mutex
	raw strings.Builder
}

func (s *stream) add(d string) { s.mu.Lock(); s.raw.WriteString(d); s.mu.Unlock() }
func (s *stream) text() string { s.mu.Lock(); defer s.mu.Unlock(); return s.raw.String() }

type app struct {
	o  Options
	s  *chat.Session
	th theme
	md markdown
	ta textarea.Model

	width, height int

	// Finché busy è valorizzato la sessione appartiene all'operazione in background:
	// né Update né View devono leggerla.
	busy    string
	cancel  context.CancelFunc
	live    *stream
	op      int // numero dell'operazione, per ignorare i tick di quelle concluse
	started time.Time
	frame   int
	liveOut string
	liveLen int
	nextAt  time.Time

	queue    []output // testo da stampare sopra l'interfaccia, in ordine
	printing bool

	picker  *picker
	confirm *confirm
	menu    []suggestion
	menuPos int
	menuOff string // testo per cui il menu è stato chiuso con Esc

	approval *approval // comando in attesa di conferma
	runner   *runner   // comando approvato, parte quando la stampa è finita
	notes    []aura.Attachment

	attachments []aura.Attachment
	history     []string
	histPos     int
	draft       string
	notice      string
	status      string

	latest    string // nuova versione disponibile
	installed string // versione installata con /update, in uso dal prossimo avvio
	greeted   bool   // il benvenuto è già stato stampato

	ctrlC time.Time
	quit  bool
	exit  Exit
}

func newApp(o Options, dark bool) *app {
	o.Session.Commands = true
	a := &app{o: o, s: o.Session, th: newTheme(dark), md: markdown{dark: dark}, width: 80, height: 24}
	a.ta = textarea.New()
	a.ta.Placeholder = "Chiedi a Nyra…  (/ comandi, @ file)"
	a.ta.ShowLineNumbers = false
	a.ta.CharLimit = 0
	a.ta.DynamicHeight = true
	a.ta.MinHeight = 1
	a.ta.MaxHeight = 10
	a.ta.MaxContentHeight = 100_000
	a.ta.KeyMap.InsertNewline = key.NewBinding(key.WithKeys("shift+enter", "alt+enter", "ctrl+j"))
	a.ta.SetPromptFunc(2, func(i textarea.PromptInfo) string {
		if i.LineNumber == 0 {
			return "❯ "
		}
		return "  "
	})
	st := textarea.DefaultStyles(dark)
	for _, s := range []*textarea.StyleState{&st.Focused, &st.Blurred} {
		s.CursorLine = lipgloss.NewStyle()
		s.Prompt = a.th.accent
		s.Placeholder = a.th.dim
	}
	a.ta.SetStyles(st)
	a.ta.SetVirtualCursor(false)
	return a
}

func (a *app) Init() tea.Cmd {
	return tea.Batch(a.ta.Focus(), a.start("Carico il tuo account", a.load), a.checkUpdate())
}

// load prepara la sessione: profilo, preferenze, memoria e l'eventuale chat da riprendere.
func (a *app) load(ctx context.Context) apply {
	err := a.s.Load(ctx)
	if ctx.Err() == nil && !errors.Is(err, aura.ErrSessionExpired) {
		if a.o.Model != "" {
			a.s.Prefs.ModelID = a.o.Model
		}
		a.s.WebSearch = a.s.WebSearch || a.o.Web
		a.s.New(a.o.Temp || a.s.Prefs.TempChats)
	}
	var openErr error
	if id := a.o.Resume; id != "" {
		openErr = a.s.Open(ctx, id)
	} else if a.o.Continue {
		var list []chat.Summary
		if list, openErr = a.s.Store.Chats(ctx); openErr == nil {
			if c := latest(list); c != nil {
				openErr = a.s.Open(ctx, c.ID)
			}
		}
	}
	return func(a *app) tea.Cmd {
		a.banner()
		a.info("♥ Nyra è gratuita: se ti è utile, sostieni lo sviluppo con una donazione. /dona")
		if errors.Is(err, aura.ErrSessionExpired) {
			a.fail(err)
			return nil
		}
		if err != nil {
			a.warn("Alcune impostazioni non sono state caricate: " + err.Error())
		}
		if openErr != nil {
			a.fail(openErr)
			return nil
		}
		a.printChat()
		if a.o.Pick {
			return runLine(a, "/chats")
		}
		if a.o.Prompt != "" {
			return a.send(a.o.Prompt)
		}
		return nil
	}
}

func latest(list []chat.Summary) *chat.Summary {
	var best *chat.Summary
	for i := range list {
		if best == nil || list[i].TS.After(best.TS) {
			best = &list[i]
		}
	}
	return best
}

// start esegue un'operazione in background; nel frattempo la sessione è sua.
func (a *app) start(label string, op func(context.Context) apply) tea.Cmd {
	ctx, cancel := context.WithCancel(context.Background())
	a.busy, a.cancel, a.started, a.frame, a.notice = label, cancel, time.Now(), 0, ""
	a.op++
	run := func() tea.Msg {
		defer cancel()
		next := op(ctx)
		return apply(func(a *app) tea.Cmd {
			a.busy, a.cancel, a.live, a.liveOut, a.liveLen = "", nil, nil, "", 0
			return next(a)
		})
	}
	return tea.Batch(run, tick(a.op))
}

func tick(op int) tea.Cmd {
	return tea.Tick(80*time.Millisecond, func(time.Time) tea.Msg { return tickMsg{op} })
}

func (a *app) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	cmd := a.update(msg)
	if a.busy == "" {
		a.syncStatus()
	}
	return a, tea.Batch(cmd, a.flush())
}

func (a *app) update(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		a.width, a.height = max(20, msg.Width), max(6, msg.Height)
		a.ta.SetWidth(a.width - 1)
		a.ta.MaxHeight = max(1, min(10, a.height/3))
		a.liveLen = -1
		return nil
	case printedMsg:
		a.printing = false
		return nil
	case tickMsg:
		if a.busy == "" || msg.op != a.op {
			return nil
		}
		a.frame++
		a.renderLive()
		return tick(a.op)
	case apply:
		return msg(a)
	case tea.KeyPressMsg:
		return a.key(msg)
	case tea.PasteMsg:
		if a.picker != nil || a.confirm != nil || a.approval != nil {
			return nil
		}
	}
	var cmd tea.Cmd
	a.ta, cmd = a.ta.Update(msg)
	a.refreshMenu()
	return cmd
}

func (a *app) key(k tea.KeyPressMsg) tea.Cmd {
	if a.quit {
		// Secondo Ctrl+C: non si aspetta più il salvataggio
		if k.String() == "ctrl+c" {
			return tea.Quit
		}
		return nil
	}
	name := k.String()
	if a.approval != nil {
		a.approvalKey(name)
		return nil
	}
	if a.runner != nil {
		return nil
	}
	if a.confirm != nil {
		c := a.confirm
		a.confirm = nil
		if name == "s" || name == "y" {
			return c.yes()
		}
		a.info("Annullato.")
		return nil
	}
	if a.picker != nil && a.busy != "" {
		// Operazione avviata dall'elenco: si può solo interrompere
		if name == "esc" || name == "ctrl+c" {
			a.cancel()
		}
		return nil
	}
	if a.picker != nil {
		p := a.picker
		cmd, done := p.key(k)
		if done && a.picker == p {
			a.picker = nil
		}
		return cmd
	}
	if name != "ctrl+c" {
		a.ctrlC = time.Time{}
	}

	switch name {
	case "ctrl+c":
		switch {
		case a.busy != "" && a.cancel != nil:
			a.cancel()
		case a.ta.Value() != "":
			a.setInput("")
		case time.Since(a.ctrlC) < 2*time.Second:
			return a.leave(ExitQuit)
		default:
			a.ctrlC = time.Now()
			a.notice = "Premi di nuovo Ctrl+C per uscire"
			return nil
		}
		a.notice = ""
		return nil
	case "ctrl+d":
		if a.ta.Value() == "" {
			return a.leave(ExitQuit)
		}
	case "ctrl+l":
		return tea.ClearScreen
	case "esc":
		if len(a.menu) > 0 {
			a.menuOff, a.menu = a.ta.Value(), nil
		} else if a.busy != "" && a.cancel != nil {
			a.cancel()
		}
		return nil
	case "tab":
		if len(a.menu) > 0 {
			a.accept()
		}
		return nil
	case "up":
		if len(a.menu) > 0 {
			a.menuPos = (a.menuPos + len(a.menu) - 1) % len(a.menu)
			return nil
		}
		if a.ta.Line() == 0 && a.ta.LineInfo().RowOffset == 0 {
			a.recall(-1)
			return nil
		}
	case "down":
		if len(a.menu) > 0 {
			a.menuPos = (a.menuPos + 1) % len(a.menu)
			return nil
		}
		if a.ta.Line() == a.ta.LineCount()-1 && a.histPos < len(a.history) {
			a.recall(1)
			return nil
		}
	case "enter":
		if len(a.menu) > 0 {
			sel := a.menu[a.menuPos]
			a.accept()
			if !sel.run {
				return nil
			}
		}
		return a.submit()
	}

	var cmd tea.Cmd
	a.ta, cmd = a.ta.Update(k)
	a.notice = ""
	a.refreshMenu()
	return cmd
}

func (a *app) setInput(s string) {
	a.ta.SetValue(s)
	a.ta.MoveToEnd()
	a.refreshMenu()
}

// accept mette nel campo la voce scelta nel menu.
func (a *app) accept() {
	a.setInput(a.menu[a.menuPos].value)
	// Una cartella completata mostra subito il suo contenuto, un comando no
	if strings.HasPrefix(a.ta.Value(), "/") {
		a.menu, a.menuOff = nil, a.ta.Value()
	}
}

func (a *app) refreshMenu() {
	v := a.ta.Value()
	if v == a.menuOff && v != "" {
		a.menu = nil
		return
	}
	a.menuOff = ""
	old := ""
	if a.menuPos < len(a.menu) {
		old = a.menu[a.menuPos].label
	}
	a.menu, a.menuPos = suggest(v), 0
	for i, s := range a.menu {
		if s.label == old {
			a.menuPos = i
		}
	}
}

// recall scorre i messaggi già inviati, conservando la bozza.
func (a *app) recall(step int) {
	pos := a.histPos + step
	if pos < 0 || pos > len(a.history) {
		return
	}
	if a.histPos == len(a.history) {
		a.draft = a.ta.Value()
	}
	a.histPos = pos
	text := a.draft
	if pos < len(a.history) {
		text = a.history[pos]
	}
	a.setInput(text)
	a.menuOff, a.menu = text, nil
}

func (a *app) submit() tea.Cmd {
	text := strings.TrimSpace(a.ta.Value())
	if text == "" && len(a.attachments) == 0 {
		return nil
	}
	if c := findCommand(strings.TrimPrefix(text, "/")); a.busy != "" && strings.HasPrefix(text, "/") && c != nil && c.name == "exit" {
		return a.leave(ExitQuit)
	}
	if a.busy != "" {
		a.notice = "Un attimo: attendi la fine o premi Esc per interrompere"
		return nil
	}
	if text != "" && (len(a.history) == 0 || a.history[len(a.history)-1] != text) {
		a.history = append(a.history, text)
	}
	a.histPos, a.draft = len(a.history), ""
	a.setInput("")
	a.notice = ""
	if isCommand(text) {
		return runLine(a, text)
	}
	return a.send(text)
}

// send invia un messaggio con gli allegati in attesa e i file citati con @.
func (a *app) send(text string) tea.Cmd {
	loaded, err := files.LoadAll(files.Mentions(text))
	if err == nil && len(loaded)+len(a.attachments) > files.MaxFiles {
		err = fmt.Errorf("massimo %d file per messaggio", files.MaxFiles)
	}
	if err != nil {
		a.fail(err)
		a.setInput(text)
		return nil
	}
	att := append(a.attachments, loaded...)
	a.attachments = nil
	a.printUser(text, att)
	att = append(att, a.notes...)
	a.notes = nil
	return a.turn(func(ctx context.Context, onDelta func(string)) chat.Outcome {
		return a.s.Send(ctx, text, att, onDelta)
	})
}

func (a *app) turn(run func(context.Context, func(string)) chat.Outcome) tea.Cmd {
	live := &stream{}
	cmd := a.start("turn", func(ctx context.Context) apply {
		out := run(ctx, live.add)
		return func(a *app) tea.Cmd { a.printOutcome(out); a.propose(out); return nil }
	})
	a.live = live
	return cmd
}

func (a *app) leave(e Exit) tea.Cmd {
	a.quit, a.exit = true, e
	// Se Nyra sta rispondendo si esce dopo aver salvato la parte già arrivata
	if a.busy != "" && a.cancel != nil {
		a.cancel()
	}
	return nil
}

// --- stampa ---

func (a *app) print(s string) { a.queue = append(a.queue, output{text: s}) }

// flush stampa la coda un blocco alla volta: i comandi di Bubble Tea girano in
// parallelo, quindi senza attese l'ordine non sarebbe garantito.
func (a *app) flush() tea.Cmd {
	if a.printing {
		return nil
	}
	if len(a.queue) == 0 {
		if a.runner != nil && a.busy == "" {
			return a.launch()
		}
		if a.quit && a.busy == "" {
			return tea.Quit
		}
		return nil
	}
	next := a.queue[0]
	a.queue = a.queue[1:]
	a.printing = true
	done := func() tea.Msg { return printedMsg{} }
	if !next.clear {
		return tea.Sequence(tea.Println(next.text), done)
	}
	// Senza schermo alternativo tea.ClearScreen ridisegna solo l'interfaccia. La
	// pulizia vera viaggia con il testo seguente: dopo averlo scritto Bubble Tea
	// considera il cursore l'inizio dell'interfaccia, che va ridisegnata da lì.
	text := ""
	if len(a.queue) > 0 {
		text, a.queue = a.queue[0].text, a.queue[1:]
	}
	return tea.Sequence(tea.Println("\x1b[H\x1b[2J"+text), tea.ClearScreen, done)
}

func (a *app) wrap(s string) string { return xansi.Wrap(s, max(10, a.width-1), "") }

func (a *app) info(s string) { a.print(a.wrap(a.th.dim.Render("  "+s)) + "\n") }
func (a *app) ok(s string)   { a.print(a.wrap(a.th.green.Render("  ✓ ")+s) + "\n") }
func (a *app) warn(s string) { a.print(a.wrap(a.th.red.Render("  ! ")+chat.Sanitize(s)) + "\n") }

func (a *app) fail(err error) {
	s := chat.Sanitize(err.Error())
	if errors.Is(err, aura.ErrSessionExpired) || errors.Is(err, aura.ErrNotLoggedIn) {
		s = "Sessione scaduta o assente: usa /login per accedere di nuovo."
	} else if errors.Is(err, context.Canceled) {
		s = "Operazione annullata."
	}
	a.print(a.wrap(a.th.red.Render("  ✗ "+capitalize(s))) + "\n")
}

func capitalize(s string) string {
	r := []rune(s)
	if len(r) == 0 {
		return s
	}
	return strings.ToUpper(string(r[0])) + string(r[1:])
}

func (a *app) banner() {
	who := a.s.UserName
	if sess := a.o.Auth.Current(); sess != nil {
		if who == "" {
			who = sess.Email
		}
	}
	line := a.th.gradientText("✦ Nyra") + a.th.dim.Render(" CLI "+aura.Version)
	hello := "Ciao!"
	if who != "" {
		hello = "Ciao, " + who + "!"
	}
	a.print("\n" + a.wrap("  "+line+"\n  "+a.th.text.Render(hello)+a.th.dim.Render(" Scrivi un messaggio oppure /help per i comandi.")) + "\n")
	a.greeted = true
	a.announce()
}

func (a *app) printUser(text string, att []aura.Attachment) {
	var b strings.Builder
	if text != "" {
		// Lo spazio in più evita che lo sfondo finisca attaccato al testo
		lines := strings.Split(xansi.Wrap(strings.ReplaceAll(chat.Sanitize(text), "\t", "    "), max(10, a.width-5), ""), "\n")
		for i, l := range lines {
			mark := "  "
			if i == 0 {
				mark = "❯ "
			}
			b.WriteString(a.th.user.Render(mark+l+" ") + "\n")
		}
	}
	for _, f := range att {
		b.WriteString(a.th.dim.Render("  ⎿ allegato: "+chat.OneLine(f.Name)) + "\n")
	}
	a.print(b.String())
}

func (a *app) replyText(text string) string {
	body := a.md.render(text, a.width)
	return a.th.accent.Render("✦") + strings.TrimPrefix(body, " ")
}

func (a *app) printOutcome(o chat.Outcome) {
	if o.Reply != "" {
		a.print(a.replyText(o.Reply) + "\n")
	}
	a.printFiles(o.Files, o.FirstFile)
	if o.Interrupted {
		a.info("⎿ Risposta interrotta. /retry per riprovare.")
	}
	if o.Err != nil {
		a.fail(o.Err)
		if o.Reply != "" {
			a.info("La risposta è incompleta: /retry per rigenerarla.")
		}
	}
	for _, m := range o.Remembered {
		a.info("⎿ Nyra ricorderà: " + m)
	}
	if o.SaveErr != nil {
		a.warn("Chat non sincronizzata: " + o.SaveErr.Error())
	}
}

func (a *app) printFiles(list []chat.FileBlock, first int) {
	if len(list) == 0 {
		return
	}
	var b strings.Builder
	for i, f := range list {
		n := first + i
		b.WriteString(fmt.Sprintf("  %s %s", a.th.accent.Render(fmt.Sprintf("[%d]", n)), files.SafeName(f)) +
			a.th.dim.Render(fmt.Sprintf("  /save %d per salvarlo · /docs %d per Aura Docs", n, n)) + "\n")
	}
	a.print(a.wrap(b.String()))
}

// printChat ristampa la fine della conversazione appena ripresa.
func (a *app) printChat() {
	const last = 20
	msgs := a.s.Chat.Msgs
	if len(msgs) == 0 {
		return
	}
	a.info("Chat: " + a.s.Chat.Title())
	files, skip := 0, max(0, len(msgs)-last)
	if skip > 0 {
		a.info(fmt.Sprintf("… %d messaggi precedenti (/export per averli tutti)", skip))
	}
	for i, m := range msgs {
		generated := []chat.FileBlock(nil)
		if m.Role == "assistant" {
			generated = chat.Files(m.Content)
		}
		if i >= skip {
			if m.Role == "user" {
				a.printUser(m.Content, nil)
			} else {
				if t := m.Display(); t != "" {
					a.print(a.replyText(t) + "\n")
				}
				a.printFiles(generated, files+1)
			}
		}
		files += len(generated)
	}
}

// --- disegno ---

func (a *app) syncStatus() {
	parts := []string{aura.ModelName(a.s.Prefs.ModelID)}
	if a.s.WebSearch {
		parts = append(parts, "ricerca web")
	}
	if a.s.Chat.Temp {
		parts = append(parts, "chat temporanea")
	}
	if n := len(a.attachments); n == 1 {
		parts = append(parts, "1 allegato")
	} else if n > 1 {
		parts = append(parts, fmt.Sprintf("%d allegati", n))
	}
	if h := a.updateHint(); h != "" {
		parts = append(parts, h)
	}
	a.status = strings.Join(parts, " · ")
}

// renderLive aggiorna l'anteprima della risposta. Se disegnarla costa tempo, la
// frequenza si riduce da sola.
func (a *app) renderLive() {
	if a.live == nil || time.Now().Before(a.nextAt) {
		return
	}
	raw := a.live.text()
	if len(raw) == a.liveLen {
		return
	}
	begin := time.Now()
	a.liveLen = len(raw)
	a.liveOut = ""
	if text := chat.Sanitize(chat.Visible(raw)); text != "" {
		a.liveOut = a.replyText(text)
	}
	a.nextAt = time.Now().Add(3 * time.Since(begin))
}

var (
	spinner = []string{"✦", "✧", "✶", "✧"}
	phrases = []string{"Ci sto pensando", "Un attimo solo", "Sto scrivendo la risposta", "Ancora un secondo", "Sto organizzando le idee"}
)

func (a *app) busyLine() string {
	label := a.busy
	elapsed := time.Since(a.started)
	if label == "turn" {
		label = phrases[int(elapsed/(4*time.Second))%len(phrases)]
	}
	s := a.th.accent.Render(spinner[a.frame/3%len(spinner)]+" "+label+"…") +
		a.th.dim.Render(fmt.Sprintf(" (%ds · esc per interrompere)", int(elapsed.Seconds())))
	return xansi.Truncate(s, a.width-1, "…")
}

func (a *app) View() tea.View {
	if a.quit {
		return tea.NewView("")
	}
	rule := a.th.rule.Render(strings.Repeat("─", a.width-1))

	var below string
	switch {
	case a.approval != nil:
		below = a.approvalView()
	case a.confirm != nil:
		below = a.th.red.Render(xansi.Truncate(a.confirm.question+" s/N", a.width-1, "…"))
	case a.picker != nil && a.busy == "":
		below = a.picker.view(a.th, a.width-1, a.height)
	default:
		below = a.footer()
	}

	var above string
	if a.busy != "" {
		above = a.busyLine() + "\n"
		if a.liveOut != "" {
			// Un'interfaccia più alta del terminale verrebbe tagliata: si mostra la fine
			lines := strings.Split(a.liveOut, "\n")
			room := max(1, a.height-a.ta.Height()-lipgloss.Height(below)-6)
			if len(lines) > room {
				lines = lines[len(lines)-room:]
			}
			above = strings.Join(lines, "\n") + "\n\n" + above
		}
	}

	if a.busy == "" && (a.picker != nil || a.confirm != nil || a.approval != nil) {
		return tea.NewView(rule + "\n" + below)
	}
	top := above + rule + "\n"
	v := tea.NewView(top + a.ta.View() + "\n" + rule + "\n" + below)
	if c := a.ta.Cursor(); c != nil {
		c.Y += strings.Count(top, "\n")
		v.Cursor = c
	}
	return v
}

func (a *app) footer() string {
	w := a.width - 1
	if len(a.menu) == 0 {
		if a.notice != "" {
			return a.th.accent.Render(xansi.Truncate("  "+a.notice, w, "…"))
		}
		return a.th.dim.Render(xansi.Truncate("  "+a.status, w, "…"))
	}
	labelW := 0
	for _, s := range a.menu {
		labelW = max(labelW, xansi.StringWidth(s.label))
	}
	labelW = min(labelW, max(10, w*2/3))
	rows := min(menuRows, max(1, a.height/3))
	start := max(0, min(a.menuPos-rows/2, len(a.menu)-rows))
	var lines []string
	for i := start; i < min(len(a.menu), start+rows); i++ {
		s := a.menu[i]
		label := xansi.Truncate(s.label, labelW, "…")
		label += strings.Repeat(" ", labelW-xansi.StringWidth(label))
		if i == a.menuPos {
			label = a.th.selected.Render("❯ " + label)
		} else {
			label = "  " + label
		}
		lines = append(lines, xansi.Truncate(label+a.th.dim.Render("  "+s.desc), w, "…"))
	}
	return strings.Join(lines, "\n")
}
