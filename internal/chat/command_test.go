package chat_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/AuraStudioItalia/nyra-cli/internal/chat"
	"github.com/AuraStudioItalia/nyra-cli/internal/fakeaura"
)

func TestComandoProposto(t *testing.T) {
	for _, c := range []struct {
		name, reply, want string
		n                 int
	}{
		{"semplice", "Clono:\n\n```nyra-run\ngit clone x /y\n```", "git clone x /y", 1},
		{"più righe, CRLF", "Ok\r\n```nyra-run\r\nuno\r\ndue\r\n```\r\n", "uno\ndue", 1},
		{"due blocchi", "```nyra-run\na\n```\npoi\n```nyra-run\nb\n```", "a", 2},
		{"non chiuso", "```nyra-run\nrm -rf /home/x", "", 0},
		{"bash normale", "```bash\nrm -rf /\n```", "", 0},
		{"dentro un file", "[FILE:md:a.md]\n```nyra-run\nrm x\n```\n[/FILE]", "", 0},
		{"vuoto", "```nyra-run\n\n```", "", 1},
	} {
		s := fakeaura.New(t)
		s.Nyra = fakeaura.Reply(c.reply)
		sess := session(t, s)
		sess.Commands = true
		out := sess.Send(t.Context(), "x", nil, ignore)
		if out.Command != c.want || out.Commands != c.n {
			t.Errorf("%s: %q (%d)", c.name, out.Command, out.Commands)
		}
		if c.n > 0 && strings.Contains(out.Reply, "nyra-run") {
			t.Errorf("%s: blocco rimasto nel testo: %q", c.name, out.Reply)
		}

		// Senza qualcuno che approvi (modalità -p) non si propone nulla e il testo resta intero
		sess = session(t, s)
		if out := sess.Send(t.Context(), "x", nil, ignore); out.Command != "" || strings.Contains(c.reply, "```nyra-run") && len(out.Files) == 0 && !strings.Contains(out.Reply, "nyra-run") {
			t.Errorf("%s senza comandi: %+v", c.name, out)
		}
	}
}

func TestComandoAmbiguo(t *testing.T) {
	for reply, want := range map[string]bool{
		"```nyra-run\ncat > /x/README.md <<'EOF'\n```bash\nnpm i\n```\nEOF\n```": true,
		"```nyra-run\ncat > /x/README.md <<'EOF'\n```\nnpm i\n```\nEOF\n```":     true,
		"```nyra-run\ncat > /x/README.md <<'EOF'\n```bash\nnpm i\n```\nEOF":      true,
		"```bash\nesempio\n```\n```nyra-run\nls\n```\nDimmi com'è andata":        false,
	} {
		s := fakeaura.New(t)
		s.Nyra = fakeaura.Reply(reply)
		sess := session(t, s)
		sess.Commands = true
		out := sess.Send(t.Context(), "x", nil, ignore)
		if out.Ambiguous != want || (out.Command == "") != want {
			t.Errorf("%q: ambiguo %v, comando %q", reply, out.Ambiguous, out.Command)
		}
	}
}

func TestComandoDaRispostaIncompleta(t *testing.T) {
	s := fakeaura.New(t)
	s.Nyra = func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fakeaura.Event(w, map[string]any{"delta": "```nyra-run\nrm -rf x\n```\n"})
	}
	sess := session(t, s)
	sess.Commands = true
	if out := sess.Send(t.Context(), "x", nil, ignore); out.Err == nil || out.Command != "" {
		t.Errorf("%+v", out)
	}
}

func TestPromptComandi(t *testing.T) {
	s := fakeaura.New(t)
	sess := session(t, s)
	sess.Send(t.Context(), "x", nil, ignore)
	sess.Commands = true
	sess.Send(t.Context(), "x", nil, ignore)
	off, _ := s.Requests[0]["systemPrompt"].(string)
	on, _ := s.Requests[1]["systemPrompt"].(string)
	if strings.Contains(off, "nyra-run") || !strings.Contains(off, "Non puoi eseguire") || !strings.Contains(on, "nyra-run") || strings.Contains(on, "Non puoi eseguire") {
		t.Error("il prompt non rispetta l'impostazione dei comandi")
	}
}

func TestSafeCommand(t *testing.T) {
	for cmd, want := range map[string]bool{
		"git clone x": true, "a\n\tb è": true, "": false, "a\x1b[8mb": false, "a\rb": false, "a\u202eb": false, "a\u200bb": false,
	} {
		if chat.SafeCommand(cmd) != want {
			t.Errorf("SafeCommand(%q) = %v", cmd, !want)
		}
	}
}
