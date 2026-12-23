package ui

import (
	"os"
	"strings"
	"testing"

	xansi "github.com/charmbracelet/x/ansi"
)

func TestIsCommand(t *testing.T) {
	for in, want := range map[string]bool{
		"/clear": true, "/CHATS luna": true, "/boh": true, "/": true,
		"/etc/hosts cos'è?": false, "ciao /clear": false,
	} {
		if got := isCommand(in); got != want {
			t.Errorf("isCommand(%q) = %v", in, got)
		}
	}
}

func TestComandiUnici(t *testing.T) {
	seen := map[string]bool{}
	for _, c := range commands {
		for _, n := range append([]string{c.name}, c.aliases...) {
			if seen[n] {
				t.Errorf("/%s definito due volte", n)
			}
			seen[n] = true
		}
	}
}

func TestSuggest(t *testing.T) {
	if s := suggest("/cle"); len(s) != 1 || s[0].value != "/clear" || !s[0].run {
		t.Errorf("%+v", s)
	}
	if s := suggest("/clear "); s != nil {
		t.Errorf("menu aperto dopo il comando: %+v", s)
	}
	t.Chdir(t.TempDir())
	_ = os.Mkdir("src", 0o700)
	_ = os.WriteFile("src/il mio.txt", nil, 0o600)
	_ = os.WriteFile(".nascosto", nil, 0o600)
	if s := suggest("vedi @"); len(s) != 1 || s[0].value != "vedi @src/" {
		t.Errorf("%+v", s)
	}
	if s := suggest("vedi @src/i"); len(s) != 1 || s[0].value != `vedi @"src/il mio.txt" ` {
		t.Errorf("%+v", s)
	}
	if s := suggest("scrivi a tizio@s"); s != nil {
		t.Errorf("email scambiata per un file: %+v", s)
	}
}

func TestMarkdownNelloSpazio(t *testing.T) {
	for _, dark := range []bool{true, false} {
		m := markdown{dark: dark}
		out := m.render("# Titolo\n\nTesto **molto** lungo "+strings.Repeat("parola ", 40)+"\n\n```go\nfunc main() {}\n```\n\n| a | b |\n|---|---|\n| 1 | 2 |", 50)
		for _, l := range strings.Split(out, "\n") {
			if w := xansi.StringWidth(l); w > 50 {
				t.Errorf("riga di %d colonne: %q", w, l)
			}
		}
		if plain := xansi.Strip(out); !strings.Contains(plain, "func main() {}") || strings.Contains(plain, "**") {
			t.Errorf("%s", plain)
		}
	}
}

// Le entità numeriche del Markdown non devono diventare sequenze di escape.
func TestEntitaInnocue(t *testing.T) {
	m := markdown{dark: true}
	in := "a &#27;]0;uno&#7; &#x1b;]0;due&#x07; &#155;31m [l](http://x/&#27;]0;tre&#7;) &#232; &amp; `&#27;` &amp;#27;]0;sei&amp;#7;\n\n<b>&#27;]0;quattro&#7;</b>\n\n```\n&#27;]0;cinque&#7;\n```"
	out := m.render(in, 80)
	for _, bad := range []string{"\x1b]0;", "uno\x07", "due\x07", "quattro\x07", "\x1b\x1b", "\u009b"} {
		if strings.Contains(out, bad) {
			t.Errorf("sequenza %q sopravvissuta: %q", bad, out)
		}
	}
	if !strings.Contains(out, "è") {
		t.Errorf("entità lecita persa: %q", out)
	}
}
