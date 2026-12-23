package chat

import (
	"regexp"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// FileBlock è un file generato da Nyra: [FILE:estensione:nome] ... [/FILE].
type FileBlock struct{ Ext, Name, Content string }

var (
	fileRe   = regexp.MustCompile(`(?is)\[FILE:(\w+):([^\]\n]+)\](.*?)\[/FILE\]`)
	memoryRe = regexp.MustCompile(`(?i)\[MEMORY:\s*(.+?)\]`)
	titleRe  = regexp.MustCompile(`[^\w\s\x{00C0}-\x{017E}]`)
	nonWord  = regexp.MustCompile(`[^\w\s]`)
)

// Sanitize toglie i caratteri di controllo: il testo che arriva dalla rete non deve
// poter inviare sequenze di escape al terminale né invertire la direzione del testo.
func Sanitize(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\t':
			return r
		case unicode.IsControl(r), r >= 0x202A && r <= 0x202E, r >= 0x2066 && r <= 0x2069:
			return -1
		}
		return r
	}, s)
}

// OneLine riduce un testo a una sola riga sicura, per titoli ed elenchi.
func OneLine(s string) string { return strings.Join(strings.Fields(Sanitize(s)), " ") }

// Files estrae i file generati contenuti in una risposta.
func Files(s string) []FileBlock {
	var out []FileBlock
	for _, m := range fileRe.FindAllStringSubmatch(s, -1) {
		out = append(out, FileBlock{Ext: strings.ToLower(m[1]), Name: OneLine(m[2]), Content: strings.TrimSpace(m[3])})
	}
	return out
}

func stripFiles(s string) string  { return fileRe.ReplaceAllString(s, "") }
func stripMemory(s string) string { return memoryRe.ReplaceAllString(s, "") }

func memories(s string) []string {
	var out []string
	for _, m := range memoryRe.FindAllStringSubmatch(s, -1) {
		text := strings.TrimSpace(m[1])
		if text != "" && !similarToAny(text, out) {
			out = append(out, text)
		}
	}
	return out
}

// Visible è la parte di risposta da mostrare: senza tag completi e senza quelli
// ancora in arrivo. Al crescere di raw il risultato si allunga soltanto, quindi si
// può scrivere un pezzo alla volta.
func Visible(raw string) string {
	return strings.TrimRight(hideIncomplete(stripFiles(stripMemory(raw))), " \t\n")
}

func hideIncomplete(s string) string {
	up := asciiUpper(s)
	for _, tag := range []struct{ open, close string }{{"[MEMORY:", "]"}, {"[FILE:", "[/FILE]"}} {
		if i := strings.LastIndex(up, tag.open); i >= 0 && !strings.Contains(up[i:], tag.close) {
			s, up = s[:i], up[:i]
		}
	}
	// In coda può esserci l'inizio di un tag spezzato tra due pezzi, come "[MEM"
	if i := strings.LastIndexByte(up, '['); i >= 0 {
		if strings.HasPrefix("[MEMORY:", up[i:]) || strings.HasPrefix("[FILE:", up[i:]) {
			s = s[:i]
		}
	}
	return s
}

// asciiUpper mantiene la lunghezza in byte, a differenza di strings.ToUpper.
func asciiUpper(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'a' && c <= 'z' {
			b[i] = c - 32
		}
	}
	return string(b)
}

// Title ricava il titolo dal primo messaggio, con la stessa regola dell'app web.
func Title(text string) string {
	words := strings.Fields(titleRe.ReplaceAllString(text, " "))
	if len(words) == 0 {
		return "Nuova Chat"
	}
	return strings.Join(words[:min(5, len(words))], " ")
}

// Normalize semplifica un testo per ricerche e confronti: minuscole, niente accenti né simboli.
func Normalize(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Mn, r) {
			return -1
		}
		return r
	}, norm.NFD.String(strings.ToLower(s)))
	return strings.Join(strings.Fields(nonWord.ReplaceAllString(s, " ")), " ")
}

// similarToAny usa gli stessi criteri dell'app web per non salvare ricordi doppi.
func similarToAny(text string, list []string) bool {
	n := Normalize(text)
	if n == "" {
		return true
	}
	for _, other := range list {
		o := Normalize(other)
		if o == n || (len(o) > 8 && (strings.Contains(o, n) || strings.Contains(n, o))) || jaccard(o, n) >= 0.6 {
			return true
		}
	}
	return false
}

func jaccard(a, b string) float64 {
	set := map[string]int{}
	for _, w := range strings.Fields(a) {
		set[w] |= 1
	}
	for _, w := range strings.Fields(b) {
		set[w] |= 2
	}
	both := 0
	for _, v := range set {
		if v == 3 {
			both++
		}
	}
	if len(set) == 0 {
		return 0
	}
	return float64(both) / float64(len(set))
}
