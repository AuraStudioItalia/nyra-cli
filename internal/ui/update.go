package ui

import (
	"context"
	"time"

	tea "charm.land/bubbletea/v2"
)

// checkUpdate cerca una nuova versione senza occupare l'interfaccia. Se GitHub non
// risponde non si segnala nulla: ci si riprova al prossimo avvio.
func (a *app) checkUpdate() tea.Cmd {
	u := a.o.Update
	if u == nil {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		latest, err := u.Check(ctx)
		if err != nil || latest == "" {
			return nil
		}
		// Può arrivare durante un'altra operazione: non deve usare la sessione
		return apply(func(a *app) tea.Cmd {
			a.latest = latest
			if a.greeted && a.installed == "" {
				a.announce()
			}
			return nil
		})
	}
}

// updateHint è il promemoria sull'aggiornamento, vuoto se non c'è nulla da fare.
func (a *app) updateHint() string {
	switch {
	case a.installed != "":
		return a.installed + " installata: /restart"
	case a.latest != "":
		return a.latest + " disponibile: /update"
	}
	return ""
}

func (a *app) announce() {
	if h := a.updateHint(); h != "" {
		a.print(a.wrap(a.th.accent.Render("  ↑ Nyra CLI "+h)) + "\n")
	}
}

func cmdUpdate(a *app, _ string) tea.Cmd {
	if a.installed != "" {
		a.announce()
		return nil
	}
	u := a.o.Update
	return a.start("Scarico l'aggiornamento", func(ctx context.Context) apply {
		version, err := u.Update(ctx)
		return func(a *app) tea.Cmd {
			switch {
			case err != nil:
				a.fail(err)
			case version == "":
				a.latest = ""
				a.ok("Nyra è già aggiornata.")
			default:
				a.installed = version
				a.ok("Nyra " + version + " è installata. Scrivi /restart per usarla subito.")
			}
			return nil
		}
	})
}

func cmdRestart(a *app, _ string) tea.Cmd {
	if c := a.s.Chat; c.Temp && len(c.Msgs) > 0 {
		a.confirm = &confirm{"Riavviando si perde questa chat temporanea. Continuare?", func() tea.Cmd { return a.leave(ExitRestart) }}
		return nil
	}
	return a.leave(ExitRestart)
}
