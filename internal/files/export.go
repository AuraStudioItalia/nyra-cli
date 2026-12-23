package files

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/go-pdf/fpdf"

	"github.com/AuraStudioItalia/nyra-cli/internal/aura"
	"github.com/AuraStudioItalia/nyra-cli/internal/chat"
)

// Save scrive un file generato da Nyra e restituisce il percorso usato. dest può
// essere vuoto (cartella corrente), una cartella o un percorso completo. Un file già
// esistente non viene mai sovrascritto: si aggiunge un numero al nome.
func Save(fb chat.FileBlock, dest, uid string) (string, error) {
	data, err := Render(fb, uid)
	if err != nil {
		return "", err
	}
	return Write(dest, SafeName(fb), data)
}

// Write salva data in dest senza sovrascrivere nulla.
func Write(dest, name string, data []byte) (string, error) {
	path := ExpandHome(dest)
	info, err := os.Stat(path)
	isDir := err == nil && info.IsDir()
	if path == "" || isDir || strings.HasSuffix(dest, "/") || strings.HasSuffix(dest, string(filepath.Separator)) {
		if path != "" && !isDir {
			if err := os.MkdirAll(path, 0o755); err != nil {
				return "", err
			}
		}
		path = filepath.Join(path, name)
	}
	ext := filepath.Ext(path)
	stem := strings.TrimSuffix(path, ext)
	for i := 0; i < 1000; i++ {
		if i > 0 {
			path = fmt.Sprintf("%s (%d)%s", stem, i, ext)
		}
		// O_EXCL: la verifica e la creazione sono un'unica operazione
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		_, werr := f.Write(data)
		return path, errors.Join(werr, f.Close())
	}
	return "", fmt.Errorf("troppi file con lo stesso nome: %s", path)
}

var badNameChars = regexp.MustCompile(`[<>:"|?*\x00-\x1f]`)

// SafeName ricava un nome sicuro: è il modello a sceglierlo, quindi niente
// percorsi, file nascosti o caratteri non ammessi.
func SafeName(fb chat.FileBlock) string {
	name := fb.Name[strings.LastIndexAny(fb.Name, `/\`)+1:]
	name = strings.TrimSpace(strings.TrimLeft(badNameChars.ReplaceAllString(name, "_"), ". "))
	if name == "" {
		name = "nyra"
	}
	switch fb.Ext {
	case "txt", "md", "pdf", "docx", "adxe":
		if !strings.HasSuffix(strings.ToLower(name), "."+fb.Ext) {
			name += "." + fb.Ext
		}
	}
	return name
}

// Render converte il contenuto nel formato indicato dall'estensione.
func Render(fb chat.FileBlock, uid string) ([]byte, error) {
	switch fb.Ext {
	case "pdf":
		return renderPDF(fb.Content)
	case "docx":
		return renderDocx(fb.Content)
	case "adxe":
		return renderAdxe(fb, uid)
	}
	return []byte(fb.Content + "\n"), nil
}

// renderAdxe usa il formato di Aura Docs.
func renderAdxe(fb chat.FileBlock, uid string) ([]byte, error) {
	if uid == "" {
		uid = "nyra"
	}
	blocks := []any{}
	for _, line := range strings.Split(strings.ReplaceAll(fb.Content, "\r\n", "\n"), "\n") {
		if strings.TrimSpace(line) == "" {
			blocks = append(blocks, map[string]any{"type": "blank"})
			continue
		}
		blocks = append(blocks, map[string]any{
			"type": "paragraph", "text": line,
			"inline": []any{map[string]any{"t": "text", "text": line}},
		})
	}
	return json.MarshalIndent(map[string]any{
		"adx_format":  "adxe",
		"adx_version": 1,
		"meta": map[string]any{
			"title":       DocTitle(fb),
			"exported_at": time.Now().UTC().Format("2006-01-02T15:04:05.000Z"),
			"exported_by": uid,
			"font_family": "Poppins",
			"font_size":   "16px",
			"app":         "Aura Docs",
			"app_url":     aura.DocsURL,
		},
		"content_md":     fb.Content,
		"content_blocks": blocks,
	}, "", "  ")
}

// DocTitle è il titolo del documento: il nome del file senza estensione.
func DocTitle(fb chat.FileBlock) string {
	name := SafeName(fb)
	return strings.TrimSuffix(name, filepath.Ext(name))
}

type docLine struct {
	kind  string // "h", "li", "code" o "p"
	level int
	text  string
}

var (
	headingRe = regexp.MustCompile(`^\s*(#{1,6})\s+(.*)$`)
	ruleRe    = regexp.MustCompile(`^\s*(?:(?:-\s*){3,}|(?:\*\s*){3,}|(?:_\s*){3,})$`)
	itemRe    = regexp.MustCompile(`^\s*[-*+]\s+(.*)$`)
	boldRe    = regexp.MustCompile(`\*\*(.+?)\*\*`)
	italicRe  = regexp.MustCompile(`(^|\W)\*(\S[^*]*?)\*`)
	codeRe    = regexp.MustCompile("`([^`]+)`")
	linkRe    = regexp.MustCompile(`\[([^\]]+)\]\(([^)]+)\)`)
)

// docLines semplifica il Markdown per PDF e Word, così nel file non restano # e **.
func docLines(content string) []docLine {
	strip := func(s string) string {
		s = boldRe.ReplaceAllString(s, "$1")
		s = italicRe.ReplaceAllString(s, "$1$2")
		s = codeRe.ReplaceAllString(s, "$1")
		return linkRe.ReplaceAllString(s, "$1 ($2)")
	}
	var out []docLine
	code := false
	for _, line := range strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			code = !code
			continue
		}
		if code {
			out = append(out, docLine{kind: "code", text: line})
		} else if m := headingRe.FindStringSubmatch(line); m != nil {
			out = append(out, docLine{kind: "h", level: len(m[1]), text: strip(m[2])})
		} else if ruleRe.MatchString(line) {
			out = append(out, docLine{kind: "p"})
		} else if m := itemRe.FindStringSubmatch(line); m != nil {
			out = append(out, docLine{kind: "li", text: strip(m[1])})
		} else {
			out = append(out, docLine{kind: "p", text: strip(line)})
		}
	}
	return out
}

func headingSize(level int, sizes [3]float64, other float64) float64 {
	if level <= len(sizes) {
		return sizes[level-1]
	}
	return other
}

func renderPDF(content string) ([]byte, error) {
	const margin = 48.0
	doc := fpdf.New("P", "pt", "A4", "")
	doc.SetMargins(margin, 56, margin)
	doc.SetAutoPageBreak(true, 56)
	doc.AddPage()
	// I font standard dei PDF coprono solo il latino: il resto (emoji comprese) si toglie
	encode := doc.UnicodeTranslatorFromDescriptor("")
	clean := strings.NewReplacer("\t", "    ", "→", "->", "←", "<-", "≥", ">=", "≤", "<=", "≠", "!=")
	latin := func(s string) string {
		return encode(strings.Map(func(r rune) rune {
			if (r >= 0x20 && r <= 0x7E) || (r >= 0xA0 && r <= 0xFF) || strings.ContainsRune("€‘’“”–—…•™", r) {
				return r
			}
			return -1
		}, clean.Replace(s)))
	}
	width, _ := doc.GetPageSize()
	width -= 2 * margin
	for _, l := range docLines(content) {
		size, font, style, indent := 11.0, "Helvetica", "", 0.0
		switch l.kind {
		case "h":
			size, style = headingSize(l.level, [3]float64{20, 16, 14}, 12), "B"
			if doc.GetY() > 60 {
				doc.Ln(8)
			}
		case "code":
			size, font = 9.5, "Courier"
		case "li":
			indent = 14
		}
		doc.SetFont(font, style, size)
		text := latin(l.text)
		if strings.TrimSpace(text) == "" {
			doc.Ln(size * 1.4)
			continue
		}
		if l.kind == "li" {
			doc.CellFormat(indent, size*1.4, encode("•"), "", 0, "L", false, 0, "")
		}
		doc.SetLeftMargin(margin + indent)
		doc.MultiCell(width-indent, size*1.4, text, "", "L", false)
		doc.SetLeftMargin(margin)
		doc.SetX(margin)
	}
	var out bytes.Buffer
	if err := doc.Output(&out); err != nil {
		return nil, fmt.Errorf("creazione del PDF: %w", err)
	}
	return out.Bytes(), nil
}

func renderDocx(content string) ([]byte, error) {
	const header = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n"
	var body strings.Builder
	for _, l := range docLines(content) {
		size, props, para, text := 22.0, "", "", l.text
		switch l.kind {
		case "h":
			size, props = headingSize(l.level, [3]float64{36, 30, 26}, 24), "<w:b/>"
		case "code":
			props = `<w:rFonts w:ascii="Courier New" w:hAnsi="Courier New"/>`
		case "li":
			para, text = `<w:pPr><w:ind w:left="360" w:hanging="240"/></w:pPr>`, "• "+l.text
		}
		var esc bytes.Buffer
		if err := xml.EscapeText(&esc, []byte(text)); err != nil {
			return nil, err
		}
		fmt.Fprintf(&body, `<w:p>%s<w:r><w:rPr>%s<w:sz w:val="%.0f"/></w:rPr><w:t xml:space="preserve">%s</w:t></w:r></w:p>`, para, props, size, esc.String())
	}
	parts := []struct{ name, data string }{
		{"[Content_Types].xml", header + `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/></Types>`},
		{"_rels/.rels", header + `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/></Relationships>`},
		{"word/document.xml", header + `<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body>` + body.String() + `<w:sectPr><w:pgSz w:w="11906" w:h="16838"/><w:pgMar w:top="1417" w:right="1417" w:bottom="1417" w:left="1417"/></w:sectPr></w:body></w:document>`},
	}
	var out bytes.Buffer
	z := zip.NewWriter(&out)
	for _, p := range parts {
		w, err := z.Create(p.name)
		if err != nil {
			return nil, err
		}
		if _, err := w.Write([]byte(p.data)); err != nil {
			return nil, err
		}
	}
	if err := z.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
