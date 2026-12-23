package ui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	xansi "github.com/charmbracelet/x/ansi"

	"github.com/AuraStudioItalia/nyra-cli/internal/chat"
)

type item struct {
	title, desc, value string
}

// picker è un elenco con ricerca, usato per chat e modelli.
type picker struct {
	title  string
	items  []item
	filter string
	cursor int

	onSelect func(item) tea.Cmd
	onDelete func(item) tea.Cmd // facoltativa
	onPin    func(item) tea.Cmd // facoltativa
	deleting bool               // attende la conferma dell'eliminazione
}

func (p *picker) visible() []item {
	q := chat.Normalize(p.filter)
	if q == "" {
		return p.items
	}
	var out []item
	for _, it := range p.items {
		if strings.Contains(chat.Normalize(it.title), q) {
			out = append(out, it)
		}
	}
	return out
}

// key gestisce un tasto; done indica che l'elenco va chiuso.
func (p *picker) key(k tea.KeyPressMsg) (cmd tea.Cmd, done bool) {
	list := p.visible()
	p.cursor = max(0, min(p.cursor, len(list)-1))
	if p.deleting {
		p.deleting = false
		if s := k.String(); (s == "s" || s == "y") && len(list) > 0 {
			return p.onDelete(list[p.cursor]), false
		}
		return nil, false
	}
	switch k.String() {
	case "esc", "ctrl+c":
		return nil, true
	case "enter":
		if len(list) == 0 {
			return nil, false
		}
		return p.onSelect(list[p.cursor]), true
	case "up", "ctrl+p":
		p.cursor = max(0, p.cursor-1)
	case "down", "ctrl+n":
		p.cursor = min(max(0, len(list)-1), p.cursor+1)
	case "pgup":
		p.cursor = max(0, p.cursor-10)
	case "pgdown":
		p.cursor = min(max(0, len(list)-1), p.cursor+10)
	case "ctrl+x", "delete":
		p.deleting = p.onDelete != nil && len(list) > 0
	case "ctrl+f":
		if p.onPin != nil && len(list) > 0 {
			return p.onPin(list[p.cursor]), false
		}
	case "backspace":
		if r := []rune(p.filter); len(r) > 0 {
			p.filter, p.cursor = string(r[:len(r)-1]), 0
		}
	case "ctrl+u":
		p.filter, p.cursor = "", 0
	default:
		if k.Text != "" {
			p.filter, p.cursor = p.filter+k.Text, 0
		}
	}
	return nil, false
}

func (p *picker) remove(value string) {
	for i, it := range p.items {
		if it.value == value {
			p.items = append(p.items[:i:i], p.items[i+1:]...)
			return
		}
	}
}

func (p *picker) view(t theme, width, height int) string {
	list := p.visible()
	p.cursor = max(0, min(p.cursor, len(list)-1))
	var b strings.Builder
	b.WriteString(t.selected.Render(p.title))
	if p.filter != "" {
		b.WriteString(t.dim.Render("  cerca: ") + p.filter)
	}
	b.WriteString("\n")
	rows := max(1, min(12, height-6))
	start := max(0, min(p.cursor-rows/2, len(list)-rows))
	for i := start; i < min(len(list), start+rows); i++ {
		it := list[i]
		desc := ""
		if it.desc != "" {
			desc = "  " + it.desc
		}
		title := xansi.Truncate(it.title, max(5, width-4-xansi.StringWidth(desc)), "…")
		if i == p.cursor {
			b.WriteString(t.selected.Render("❯ "+title) + t.dim.Render(desc))
		} else {
			b.WriteString("  " + title + t.dim.Render(desc))
		}
		b.WriteString("\n")
	}
	if len(list) == 0 {
		b.WriteString(t.dim.Render("  Nessun risultato") + "\n")
	}
	if p.deleting && len(list) > 0 {
		q := fmt.Sprintf("Eliminare definitivamente «%s»? s/N", xansi.Truncate(list[p.cursor].title, 40, "…"))
		b.WriteString(t.red.Render(xansi.Truncate(q, width, "…")))
		return b.String()
	}
	help := "↑↓ scegli · invio apri · scrivi per cercare"
	if p.onPin != nil {
		help += " · ctrl+f fissa"
	}
	if p.onDelete != nil {
		help += " · ctrl+x elimina"
	}
	b.WriteString(t.dim.Render(xansi.Truncate(help+" · esc chiudi", width, "…")))
	return b.String()
}
