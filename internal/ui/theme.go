// Package ui è l'interfaccia interattiva di Nyra nel terminale.
package ui

import (
	"image/color"
	"regexp"
	"strings"

	"charm.land/glamour/v2"
	"charm.land/glamour/v2/ansi"
	"charm.land/glamour/v2/styles"
	"charm.land/lipgloss/v2"
	xansi "github.com/charmbracelet/x/ansi"
)

// theme usa i colori dell'app web, nelle varianti per sfondo scuro e chiaro.
type theme struct {
	accent, dim, text, red, green lipgloss.Style
	user, selected, rule          lipgloss.Style
	gradient                      []color.Color
	dark                          bool
}

func newTheme(dark bool) theme {
	pick := lipgloss.LightDark(dark)
	c := func(light, dark string) lipgloss.Style {
		return lipgloss.NewStyle().Foreground(pick(lipgloss.Color(light), lipgloss.Color(dark)))
	}
	return theme{
		accent:   c("#6b5bdf", "#8b7bff"),
		dim:      c("#6f6f7a", "#8a8a96"),
		text:     c("#1c1c22", "#ececf1"),
		red:      c("#c0392b", "#ff8c85"),
		green:    c("#1e8449", "#7fe0a8"),
		rule:     c("#c9c4ee", "#4a4470"),
		user:     c("#1c1c22", "#ececf1").Background(pick(lipgloss.Color("#eceaf8"), lipgloss.Color("#25232f"))),
		selected: c("#5a4dd0", "#b6a6ff").Bold(true),
		gradient: []color.Color{lipgloss.Color("#8b7bff"), lipgloss.Color("#c26bff"), lipgloss.Color("#5ec8ff")},
		dark:     dark,
	}
}

func (t theme) gradientText(s string) string {
	runes := []rune(s)
	colors := lipgloss.Blend1D(max(2, len(runes)), t.gradient...)
	var b strings.Builder
	for i, r := range runes {
		b.WriteString(lipgloss.NewStyle().Foreground(colors[i]).Bold(true).Render(string(r)))
	}
	return b.String()
}

const maxTextWidth = 100

// markdown disegna le risposte di Nyra, ricreando il renderer solo se cambia la larghezza.
type markdown struct {
	dark  bool
	width int
	r     *glamour.TermRenderer
}

func (m *markdown) render(text string, termWidth int) string {
	const indent = 2
	width := max(10, min(termWidth-indent-1, maxTextWidth))
	if m.r == nil || m.width != width {
		r, err := glamour.NewTermRenderer(glamour.WithStyles(markdownStyle(m.dark)), glamour.WithWordWrap(width))
		if err != nil {
			return text
		}
		m.r, m.width = r, width
	}
	out, err := m.r.Render(text)
	if err != nil {
		out = xansi.Wrap(text, width, "")
	}
	lines := strings.Split(strings.Trim(safeANSI(out), "\n"), "\n")
	// Le righe vuote ai bordi contengono spazi e colori, quindi Trim non basta
	blank := func(s string) bool { return strings.TrimSpace(xansi.Strip(s)) == "" }
	for len(lines) > 0 && blank(lines[0]) {
		lines = lines[1:]
	}
	for len(lines) > 0 && blank(lines[len(lines)-1]) {
		lines = lines[:len(lines)-1]
	}
	for i, l := range lines {
		// Senza gli spazi di riempimento, restringere la finestra non spezza le righe
		plain := xansi.Strip(l)
		lines[i] = strings.Repeat(" ", indent) + xansi.Truncate(l, xansi.StringWidth(strings.TrimRight(plain, " ")), "")
	}
	return strings.Join(lines, "\n")
}

// Colori (SGR) e link (OSC 8) prodotti dal renderer, oppure un carattere di controllo.
var ansiRe = regexp.MustCompile(`\x1b\[[0-9;:]*m|\x1b\]8;[^\x00-\x1f\x7f-\x{9f}]*(?:\x07|\x1b\\)|[\x00-\x08\x0b-\x1f\x7f-\x{9f}\x{202a}-\x{202e}\x{2066}-\x{2069}]`)

// safeANSI lascia passare solo colori e link. Ripulire il Markdown in ingresso non
// basta: il renderer trasforma entità come &#27; in veri caratteri di escape.
func safeANSI(s string) string {
	return ansiRe.ReplaceAllStringFunc(s, func(m string) string {
		// Le sequenze ammesse iniziano con ESC e proseguono; il resto è un solo carattere
		if len(m) > 1 && m[0] == 0x1b {
			return m
		}
		return ""
	})
}

func markdownStyle(dark bool) ansi.StyleConfig {
	s, heading, code := styles.LightStyleConfig, "#5a4dd0", "#8a3ffc"
	if dark {
		s, heading, code = styles.DarkStyleConfig, "#b6a6ff", "#c9a6ff"
	}
	zero, empty := uint(0), ""
	s.Document.Margin = &zero
	s.Document.Color = nil // colore del testo del terminale
	s.Heading.Color = &heading
	s.H1.Color, s.H1.BackgroundColor = &heading, nil
	s.H1.Prefix, s.H1.Suffix = "# ", empty
	s.Code.Color, s.Code.BackgroundColor = &code, nil
	s.Code.Prefix, s.Code.Suffix = empty, empty
	s.CodeBlock.Margin = &zero
	return s
}
