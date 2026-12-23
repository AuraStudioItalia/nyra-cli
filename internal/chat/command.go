package chat

import (
	"regexp"
	"strings"
	"unicode"
)

// Un comando proposto da Nyra è un blocco di codice con un linguaggio dedicato: i
// normali blocchi bash sono solo spiegazioni e l'app web lo mostra come codice.
var runRe = regexp.MustCompile("(?ms)^[ \t]*```nyra-run[ \t]*\n(.*?)\n[ \t]*```[ \t]*$")

var fenceRe = regexp.MustCompile("(?m)^[ \t]*```")

// proposed restituisce il primo comando della risposta e quanti ne contiene in
// tutto. I blocchi dentro i file generati e quelli non chiusi non contano.
// ambiguous segnala che il comando potrebbe contenere a sua volta dei ```, per
// esempio perché scrive un README: il blocco finirebbe troppo presto e si
// eseguirebbe un comando troncato.
func proposed(reply string) (cmd string, n int, ambiguous bool) {
	text := stripFiles(strings.ReplaceAll(reply, "\r\n", "\n"))
	m := runRe.FindAllStringSubmatch(text, -1)
	if len(m) == 0 {
		return "", 0, false
	}
	after := text[runRe.FindStringIndex(text)[1]:]
	if fenceRe.MatchString(m[0][1]) || fenceRe.MatchString(stripCommands(after)) {
		return "", len(m), true
	}
	return strings.TrimSpace(m[0][1]), len(m), false
}

func stripCommands(s string) string { return runRe.ReplaceAllString(s, "") }

// SafeCommand dice se il comando mostrato è esattamente quello che verrebbe
// eseguito: niente caratteri di controllo, invisibili o che invertono il testo.
func SafeCommand(cmd string) bool {
	return cmd != "" && Sanitize(cmd) == cmd &&
		!strings.ContainsFunc(cmd, func(r rune) bool { return unicode.Is(unicode.Cf, r) || r == unicode.ReplacementChar })
}
