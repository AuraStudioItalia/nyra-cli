// Package files prepara gli allegati per Nyra e salva su disco i file che genera.
package files

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/ledongthuc/pdf"
	_ "golang.org/x/image/bmp"
	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp"

	"github.com/AuraStudioItalia/nyra-cli/internal/aura"
)

// Stessi limiti dell'app web.
const (
	MaxFiles     = 5
	maxText      = 120_000 // caratteri
	maxImageSide = 1600
	maxImageRaw  = 1_500_000 // byte oltre i quali l'immagine si ricomprime
)

const (
	maxFileSize = 50 << 20
	maxPixels   = 100_000_000 // protegge dalle immagini che si espandono enormemente in memoria
)

// Load legge un file e lo converte nel formato accettato dal worker.
func Load(path string) (aura.Attachment, error) {
	path = ExpandHome(path)
	name := filepath.Base(path)
	fail := func(format string, a ...any) (aura.Attachment, error) {
		return aura.Attachment{}, fmt.Errorf("«%s»: %w", name, fmt.Errorf(format, a...))
	}
	info, err := os.Stat(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return fail("file non trovato")
	case err != nil:
		return fail("impossibile leggerlo (%w)", err)
	case !info.Mode().IsRegular():
		return fail("si possono allegare solo file, non cartelle")
	case info.Size() > maxFileSize:
		return fail("troppo grande (massimo %d MB)", maxFileSize>>20)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return fail("impossibile leggerlo (%w)", err)
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return fail("il file è vuoto")
	}

	kind := http.DetectContentType(data)
	switch {
	case strings.HasPrefix(kind, "image/"):
		mime, out, err := prepareImage(data, kind)
		if err != nil {
			return fail("%w", err)
		}
		url := "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(out)
		return aura.Attachment{Name: name, Type: mime, Content: url}, nil
	case kind == "application/pdf":
		text, err := pdfText(data)
		if err != nil {
			return fail("impossibile leggere il PDF (%w)", err)
		}
		if strings.TrimSpace(text) == "" {
			return fail("non contiene testo leggibile (forse è una scansione)")
		}
		return aura.Attachment{Name: name, Type: "text/plain", Content: truncate(text)}, nil
	case utf8.Valid(data) && bytes.IndexByte(data, 0) < 0:
		return aura.Attachment{Name: name, Type: "text/plain", Content: truncate(string(data))}, nil
	}
	return fail("formato non supportato: usa immagini, PDF o file di testo UTF-8")
}

func truncate(s string) string {
	if utf8.RuneCountInString(s) <= maxText {
		return s
	}
	return string([]rune(s)[:maxText]) + "\n[...contenuto troncato perché troppo lungo]"
}

func pdfText(data []byte) (text string, err error) {
	// La libreria va in panic su alcuni PDF malformati
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("file danneggiato: %v", r)
		}
	}()
	r, err := pdf.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return "", err
	}
	var b strings.Builder
	for i := 1; i <= r.NumPage() && b.Len() < maxText*4; i++ {
		p := r.Page(i)
		if p.V.IsNull() {
			continue
		}
		t, err := p.GetPlainText(nil)
		if err != nil {
			return "", err
		}
		b.WriteString(t + "\n\n")
	}
	return b.String(), nil
}

// prepareImage riduce le immagini troppo grandi, come fa l'app web prima dell'invio.
func prepareImage(data []byte, mime string) (string, []byte, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return "", nil, errors.New("immagine non supportata: usa PNG, JPEG, GIF, WebP o BMP")
	}
	small := max(cfg.Width, cfg.Height) <= maxImageSide && len(data) < maxImageRaw
	if mime == "image/gif" || (small && mime != "image/bmp") {
		return mime, data, nil
	}
	if cfg.Width*cfg.Height > maxPixels {
		return "", nil, errors.New("immagine troppo grande")
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return "", nil, fmt.Errorf("immagine danneggiata (%w)", err)
	}
	scale := min(1, float64(maxImageSide)/float64(max(cfg.Width, cfg.Height)))
	w, h := max(1, int(float64(cfg.Width)*scale+.5)), max(1, int(float64(cfg.Height)*scale+.5))
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	// Il JPEG non ha trasparenza: lo sfondo diventa bianco
	draw.Draw(dst, dst.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), src, src.Bounds(), xdraw.Over, nil)

	var out bytes.Buffer
	// Ricomprimendo si perde l'EXIF, quindi la rotazione va applicata ai pixel
	if err := jpeg.Encode(&out, orient(dst, exifOrientation(data)), &jpeg.Options{Quality: 86}); err != nil {
		return "", nil, err
	}
	return "image/jpeg", out.Bytes(), nil
}

// ExpandHome sostituisce la ~ iniziale con la cartella personale.
func ExpandHome(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, p[1:])
		}
	}
	return p
}

var mentionRe = regexp.MustCompile(`(?:^|\s)@(?:"([^"\n]+)"|(\S+))`)

// Mentions trova i file citati con @percorso o @"percorso con spazi". Le @ che non
// corrispondono a un file esistente restano testo normale.
func Mentions(text string) []string {
	var out []string
	seen := map[string]bool{}
	for _, m := range mentionRe.FindAllStringSubmatch(text, -1) {
		candidates := []string{m[1]}
		if m[1] == "" {
			// "guarda @main.go, poi..." cita main.go, non "main.go,"
			candidates = []string{m[2], strings.TrimRight(m[2], ".,;:!?)»\"'")}
		}
		for _, p := range candidates {
			if info, err := os.Stat(ExpandHome(p)); p != "" && err == nil && info.Mode().IsRegular() {
				if !seen[p] {
					seen[p] = true
					out = append(out, p)
				}
				break
			}
		}
	}
	return out
}

// LoadAll carica più file, rispettando il limite per messaggio.
func LoadAll(paths []string) ([]aura.Attachment, error) {
	if len(paths) > MaxFiles {
		return nil, fmt.Errorf("massimo %d file per messaggio", MaxFiles)
	}
	var out []aura.Attachment
	for _, p := range paths {
		a, err := Load(p)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, nil
}

// ReadText legge un flusso di testo, per esempio lo standard input.
func ReadText(r io.Reader) (string, error) {
	data, err := io.ReadAll(io.LimitReader(r, maxFileSize))
	if err != nil {
		return "", err
	}
	if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		return "", errors.New("lo standard input deve contenere testo UTF-8")
	}
	return truncate(string(data)), nil
}
