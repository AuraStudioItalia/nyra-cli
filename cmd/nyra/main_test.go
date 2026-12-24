package main

import (
	"strings"
	"testing"

	"github.com/AuraStudioItalia/nyra-cli/internal/aura"
	"github.com/AuraStudioItalia/nyra-cli/internal/chat"
	"github.com/AuraStudioItalia/nyra-cli/internal/fakeaura"
)

func TestParse(t *testing.T) {
	o, err := parse([]string{"ciao", "-p", "-m", "gemma", "mondo", "--file=a", "-f", "b", "--", "-x"})
	if err != nil || !o.print || o.prompt != "ciao mondo -x" || o.model != "google/gemma-4-31b-it" || strings.Join(o.files, ",") != "a,b" {
		t.Errorf("%+v %v", o, err)
	}
	if o, err = parse([]string{"-r", "c1798000000123"}); err != nil || o.resume != "c1798000000123" || o.pick {
		t.Errorf("%+v %v", o, err)
	}
	if o, err = parse([]string{"-r"}); err != nil || !o.pick {
		t.Errorf("%+v %v", o, err)
	}
	for _, bad := range []string{"--boh", "-m", "-m inesistente", "-t -c", "--json", "-p -r", "-c -r c1798000000123"} {
		if _, err := parse(strings.Fields(bad)); err == nil {
			t.Errorf("%q accettato", bad)
		}
	}
}

func TestPrinterNonPerdeTesto(t *testing.T) {
	for in, want := range map[string]string{
		"\nCiao [FILE:md:a.md] x [/FILE] fine [MEMORY: y]": "Ciao  fine\n",
		"Ecco:\n[FILE:md:a.md] mai chiuso":                 "Ecco:\n[FILE:md:a.md] mai chiuso\n",
		"un array si apre con [":                           "un array si apre con [\n",
	} {
		s := fakeaura.New(t)
		s.Nyra = fakeaura.Reply(in)
		a, _ := s.Login(t)
		c := chat.NewSession(chat.NewStore(aura.NewFirestore(s.Endpoints, a), a), aura.NewNyra(s.Endpoints, a))
		c.New(true)
		var out strings.Builder
		p := &printer{w: &out}
		p.finish(c.Send(t.Context(), "x", nil, p.add).Reply)
		if out.String() != want {
			t.Errorf("%q → %q, atteso %q", in, out.String(), want)
		}
	}
}

// Gli argomenti del riavvio devono essere riletti da parse senza diventare un messaggio.
func TestRestartArgs(t *testing.T) {
	msgs := []chat.Message{{Role: "user", Content: "ciao"}}
	const id = "c1798000000123"
	for _, m := range aura.Models {
		for _, c := range []struct {
			chat   chat.Chat
			resume string
		}{
			{chat.Chat{ID: id}, ""},
			{chat.Chat{ID: id, Msgs: msgs}, id},
			{chat.Chat{ID: "t1798000000123", Temp: true, Msgs: msgs}, ""},
		} {
			for _, on := range []bool{true, false} {
				s := &chat.Session{Chat: &c.chat, WebSearch: on, Prefs: chat.Prefs{ModelID: m.ID}}
				model := ""
				if on {
					model = m.ID
				}
				args := restartArgs(s, on)
				o, err := parse(args)
				if err != nil || o.prompt != "" || o.pick || o.resume != c.resume || o.temp != c.chat.Temp || o.model != model || o.web != on {
					t.Errorf("%q: %+v %v", args, o, err)
				}
			}
		}
	}
}
