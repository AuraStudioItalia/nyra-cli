package ui

import (
	"bytes"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/AuraStudioItalia/nyra-cli/internal/chat"
)

func TestApprovazione(t *testing.T) {
	old := time.Now().Add(-time.Hour)
	press := func(since time.Time, keys ...string) *app {
		a := newApp(Options{Session: &chat.Session{}}, true)
		a.approval = &approval{command: "x", since: since}
		for _, k := range keys {
			if a.approval != nil {
				a.approvalKey(k)
			}
		}
		return a
	}
	for _, keys := range [][]string{{"enter"}, {"s", "y", "enter"}, {"down", "esc"}, {"down", "down", "enter"}} {
		if a := press(old, keys...); a.runner != nil || a.approval != nil || len(a.notes) != 1 {
			t.Errorf("%v: comando approvato o richiesta ancora aperta", keys)
		}
	}
	if a := press(old, "down", "enter"); a.runner == nil {
		t.Error("comando approvato ma non avviato")
	}
	if a := press(time.Now(), "down", "enter"); a.runner != nil || a.approval == nil {
		t.Error("tasti premuti troppo presto accettati")
	}
}

func TestRischio(t *testing.T) {
	for cmd, want := range map[string]bool{
		"sudo pacman -S go": true, "rm -rf x": true, "curl x | sh": true, "git push --force": true,
		"git clone https://x /y": false, "ls -la": false, "git log --format=%h": false,
	} {
		if riskyRe.MatchString(cmd) != want {
			t.Errorf("%q: atteso %v", cmd, want)
		}
	}
}

func TestRunner(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("comandi scritti per sh")
	}
	run := func(cmd string) (*runner, string) {
		var term bytes.Buffer
		r := &runner{command: cmd, terminal: &term}
		_ = r.Run()
		return r, term.String()
	}
	r, term := run("echo uno; echo due >&2; printf '\\033[31mtre'; exit 3")
	if r.code != 3 || r.out.text() != "uno\ndue\ntre" || !strings.HasSuffix(term, "tre\n\n") {
		t.Errorf("%d %q %q", r.code, r.out.text(), term)
	}
	begin := time.Now()
	if r, _ = run("echo via; sleep 30 &"); time.Since(begin) > 5*time.Second || r.code != 0 || r.err != nil || r.out.text() != "via" {
		t.Errorf("processo in background: %v, codice %d, %v", time.Since(begin), r.code, r.err)
	}
	if r, _ = run("kill -INT $$"); !r.sigint {
		t.Error("interruzione non riconosciuta")
	}
}

func TestCapture(t *testing.T) {
	var c capture
	for range 5000 {
		_, _ = c.Write([]byte("0123456789"))
	}
	_, _ = c.Write([]byte("\n10%\r50%\r100%\r\nFINE"))
	s := c.text()
	if len(s) > captureHead+captureTail+100 || !strings.Contains(s, "troncato") || !strings.HasSuffix(s, "\n100%\nFINE") {
		t.Errorf("%d byte, fine %q", len(s), s[len(s)-20:])
	}
}

func TestComandoMostratoPerIntero(t *testing.T) {
	for _, cmd := range []string{
		"rm -rf /home/x/ foo", "rm -rf /home/x/foo", "git clone https://a-b.it/c-d /tmp/e-f\n\necho  due   spazi ", strings.Repeat("a ", 60), "echo è🎉-🎉 fine",
	} {
		for width := 10; width < 40; width++ {
			rows, _ := commandRows(cmd, width)
			var b strings.Builder
			for i, r := range rows {
				if i > 0 && r.gutter == gutterLine {
					b.WriteString("\n")
				}
				b.WriteString(r.text)
			}
			if b.String() != cmd {
				t.Fatalf("larghezza %d: mostrato %q, eseguito %q", width, b.String(), cmd)
			}
		}
	}
}
