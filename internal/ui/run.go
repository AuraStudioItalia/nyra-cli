package ui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	xansi "github.com/charmbracelet/x/ansi"

	"github.com/AuraStudioItalia/nyra-cli/internal/aura"
	"github.com/AuraStudioItalia/nyra-cli/internal/chat"
)

// approval è la richiesta di eseguire un comando proposto da Nyra.
type approval struct {
	command string
	yes     bool // voce selezionata; quella iniziale è "Non eseguire"
	since   time.Time
}

// riskyRe serve solo ad attirare l'attenzione: la protezione è la conferma, non questo elenco.
var riskyRe = regexp.MustCompile(`(?i)\b(sudo|doas|su|rm|dd|mkfs\S*|shred|chmod|chown|kill|pkill|killall|shutdown|reboot|remove-item)\b|\|\s*(sudo\s+)?(ba|z|da|fi)?sh\b|>\s*/dev/|push\s.*(--force|-f\b)|reset\s+--hard|clean\s+-\w*f`)

func workingDir() string {
	d, err := os.Getwd()
	if err != nil {
		return "(sconosciuta)"
	}
	return chat.OneLine(d)
}

// propose mostra il comando per intero e chiede se eseguirlo.
func (a *app) propose(o chat.Outcome) {
	if o.Ambiguous {
		a.warn("Non è chiaro dove finisca il comando proposto (contiene altri blocchi di codice): non verrà eseguito.")
		a.note("Il comando non è stato eseguito: il blocco conteneva o precedeva righe con tre apici inversi, quindi non era chiaro dove finisse. Riproponilo senza.")
		return
	}
	if o.Command == "" {
		return
	}
	if !chat.SafeCommand(o.Command) {
		a.warn("Nyra ha proposto un comando con caratteri invisibili o di controllo: non verrà eseguito.")
		a.note("Il comando è stato rifiutato perché conteneva caratteri non ammessi. Non è stato eseguito.")
		return
	}
	var b strings.Builder
	b.WriteString(a.th.selected.Render("  Nyra vuole eseguire un comando") + a.th.dim.Render(" in "+workingDir()) + "\n")
	rows, wrapped := commandRows(o.Command, max(10, a.width-6))
	for _, r := range rows {
		b.WriteString(a.th.accent.Render("  "+r.gutter+" ") + r.text + "\n")
	}
	if wrapped {
		b.WriteString(a.th.dim.Render("  ("+gutterWrap+" = la riga continua)") + "\n")
	}
	if riskyRe.MatchString(o.Command) {
		b.WriteString(a.th.red.Render("  ! Può modificare il sistema o eliminare dati: controllalo bene.") + "\n")
	}
	if o.Commands > 1 {
		b.WriteString(a.th.dim.Render(fmt.Sprintf("  Nyra ne ha proposti %d: si valuta solo il primo.", o.Commands)) + "\n")
		a.note("È stato considerato solo il primo comando della risposta; gli altri non sono stati eseguiti.")
	}
	a.print(b.String())
	a.approval = &approval{command: o.Command, since: time.Now()}
}

const (
	gutterLine = "│"
	gutterWrap = "┆"
)

type commandRow struct{ gutter, text string }

// commandRows divide il comando in righe senza perdere spazi e distinguendo quelle
// spezzate dai veri a capo: chi approva deve vedere esattamente ciò che si esegue.
func commandRows(cmd string, width int) (rows []commandRow, wrapped bool) {
	for _, line := range strings.Split(strings.ReplaceAll(cmd, "\t", "    "), "\n") {
		gutter := gutterLine
		for _, part := range strings.Split(xansi.Hardwrap(line, width, true), "\n") {
			rows = append(rows, commandRow{gutter, part})
			wrapped = wrapped || gutter == gutterWrap
			gutter = gutterWrap
		}
	}
	return rows, wrapped
}

// note prepara un'informazione per Nyra, inviata con il prossimo messaggio.
func (a *app) note(text string) {
	a.notes = append(a.notes, aura.Attachment{Name: "stato-comando.txt", Type: "text/plain", Content: text})
}

func (a *app) approvalKey(name string) {
	// Un tasto già premuto mentre appariva la richiesta non è una risposta. Anche dopo,
	// contano solo frecce, Invio ed Esc: una lettera scritta di fretta non approva nulla.
	if time.Since(a.approval.since) < 500*time.Millisecond {
		return
	}
	switch name {
	case "up", "down", "tab":
		a.approval.yes = !a.approval.yes
	case "esc", "ctrl+c", "enter":
		p := a.approval
		a.approval = nil
		if name == "enter" && p.yes {
			a.runner = &runner{command: p.command}
			return
		}
		a.note("L'utente non ha autorizzato il comando, che non è stato eseguito.")
		a.info("⎿ Comando non eseguito.")
	}
}

func (a *app) approvalView() string {
	option := func(selected bool, label string) string {
		if selected {
			return a.th.selected.Render("❯ " + label)
		}
		return "  " + label
	}
	help := "↑↓ scegli · invio conferma · l'output verrà inviato a Nyra"
	return option(!a.approval.yes, "Non eseguire") + "\n" + option(a.approval.yes, "Esegui") + "\n" +
		a.th.dim.Render(xansi.Truncate(help, a.width-1, "…"))
}

// launch cede il terminale al comando: password, domande e Ctrl+C funzionano come sempre.
func (a *app) launch() tea.Cmd {
	r := a.runner
	a.runner = nil
	a.busy = "Eseguo il comando"
	return tea.Exec(r, func(error) tea.Msg {
		return apply(func(a *app) tea.Cmd { a.busy = ""; return a.finished(r) })
	})
}

// finished invia a Nyra il risultato. L'output è un allegato: serve alla risposta
// ma, come gli altri allegati, non viene salvato nella cronologia.
func (a *app) finished(r *runner) tea.Cmd {
	var result string
	switch {
	case r.err != nil:
		result = "Comando non avviato: " + chat.OneLine(r.err.Error())
	case r.sigint:
		a.info("⎿ Comando interrotto.")
		a.note("Il comando è stato avviato ma l'utente lo ha interrotto. Output parziale:\n" + r.out.text())
		return nil
	default:
		result = fmt.Sprintf("Comando eseguito (codice di uscita %d).", r.code)
	}
	a.info("⎿ " + result)
	att := a.notes
	a.notes = nil
	if out := r.out.text(); out != "" {
		att = append(att, aura.Attachment{Name: "output.txt", Type: "text/plain", Content: out})
	}
	return a.turn(func(ctx context.Context, onDelta func(string)) chat.Outcome {
		return a.s.Send(ctx, result, att, onDelta)
	})
}

// runner esegue un comando nella shell; implementa tea.ExecCommand.
type runner struct {
	command  string
	stdin    io.Reader
	terminal io.Writer

	out    capture
	code   int
	sigint bool  // fermato con Ctrl+C
	err    error // il comando non è partito
}

func (r *runner) SetStdin(in io.Reader)   { r.stdin = in }
func (r *runner) SetStdout(out io.Writer) { r.terminal = out }
func (r *runner) SetStderr(io.Writer)     {} // va insieme allo standard output, nell'ordine giusto

func (r *runner) Run() error {
	name, args := "sh", []string{"-c", r.command}
	if runtime.GOOS == "windows" {
		name, args = "powershell", []string{"-NoProfile", "-Command", r.command}
	}
	cmd := exec.Command(name, args...)
	cmd.Stdin = r.stdin
	w := io.MultiWriter(r.terminal, &r.out)
	cmd.Stdout, cmd.Stderr = w, w
	// Un processo lasciato in background tiene aperto l'output: non lo si aspetta
	cmd.WaitDelay = time.Second
	err := cmd.Run()
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) && !errors.Is(err, exec.ErrWaitDelay) {
		r.err = err
	}
	if cmd.ProcessState != nil {
		r.code = cmd.ProcessState.ExitCode()
		// 130 è la convenzione delle shell Unix, l'altro è STATUS_CONTROL_C_EXIT di Windows
		r.sigint = r.code == 130 || uint32(r.code) == 0xC000013A ||
			strings.HasPrefix(cmd.ProcessState.String(), "signal: interrupt")
	}
	// L'interfaccia riparte da una riga nuova, anche dopo un ^C
	if r.sigint || (r.out.last != 0 && r.out.last != '\n') {
		fmt.Fprintln(r.terminal)
	}
	fmt.Fprintln(r.terminal)
	return nil
}

const (
	captureHead = 10_000
	captureTail = 20_000
)

// capture conserva l'inizio e la fine dell'output, con memoria limitata.
type capture struct {
	head, tail []byte
	dropped    bool
	last       byte
}

func (c *capture) Write(p []byte) (int, error) {
	n := len(p)
	if n == 0 {
		return 0, nil
	}
	c.last = p[n-1]
	k := min(n, captureHead-len(c.head))
	c.head = append(c.head, p[:k]...)
	c.tail = append(c.tail, p[k:]...)
	if extra := len(c.tail) - captureTail; extra > 0 {
		c.tail = append(c.tail[:0], c.tail[extra:]...)
		c.dropped = true
	}
	return n, nil
}

// text ripulisce l'output da colori, controlli e barre di avanzamento ridisegnate.
func (c *capture) text() string {
	s := string(c.head)
	if c.dropped {
		s += "\n[...output troncato...]\n"
	}
	s = strings.ReplaceAll(xansi.Strip(strings.ToValidUTF8(s+string(c.tail), "")), "\r\n", "\n")
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		l = strings.TrimRight(l, "\r")
		lines[i] = l[strings.LastIndexByte(l, '\r')+1:]
	}
	return strings.TrimSpace(chat.Sanitize(strings.Join(lines, "\n")))
}

func cmdCommands(a *app, _ string) tea.Cmd {
	a.s.Commands = !a.s.Commands
	if a.s.Commands {
		a.ok("Nyra può proporre comandi: ognuno va approvato da te.")
	} else {
		a.ok("Nyra non proporrà più comandi in questa sessione.")
	}
	return nil
}
