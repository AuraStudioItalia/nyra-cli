package files

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AuraStudioItalia/nyra-cli/internal/chat"
)

func write(t *testing.T, name string, data []byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestNomiSicuri(t *testing.T) {
	for _, c := range []struct{ ext, name, want string }{
		{"md", "note.md", "note.md"}, {"md", "note", "note.md"}, {"txt", "../../.bashrc", "bashrc.txt"},
		{"sh", `C:\Users\x\avvio.sh`, "avvio.sh"}, {"py", ".profile", "profile"}, {"txt", "/", "nyra.txt"}, {"txt", "a:b?.txt", "a_b_.txt"},
	} {
		if got := SafeName(chat.FileBlock{Ext: c.ext, Name: c.name}); got != c.want {
			t.Errorf("SafeName(%q) = %q, atteso %q", c.name, got, c.want)
		}
	}
}

func TestSalvataggioSenzaSovrascrivere(t *testing.T) {
	dir := t.TempDir()
	fb := chat.FileBlock{Ext: "md", Name: "a.md", Content: "uno"}
	first, err := Save(fb, dir, "")
	if err != nil {
		t.Fatal(err)
	}
	fb.Content = "due"
	second, err := Save(fb, first, "")
	if err != nil || filepath.Base(second) != "a (1).md" {
		t.Fatalf("%s %v", second, err)
	}
	if data, _ := os.ReadFile(first); string(data) != "uno\n" {
		t.Errorf("file sovrascritto: %q", data)
	}
	if p, err := Save(fb, filepath.Join(dir, "nuova")+"/", ""); err != nil || filepath.Base(filepath.Dir(p)) != "nuova" {
		t.Errorf("cartella nuova: %s %v", p, err)
	}
}

const doc = "# Titolo\n\nTesto **grassetto** e `codice` con perché, € e 🎉\n\n---\n- voce *uno*\n* * *\n```go\nx := 1 < 2\n```\n"

func TestDocumenti(t *testing.T) {
	data, err := Render(chat.FileBlock{Ext: "docx", Content: doc}, "")
	if err != nil {
		t.Fatal(err)
	}
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil || len(z.File) != 3 {
		t.Fatalf("docx non valido: %v", err)
	}
	f, _ := z.Open("word/document.xml")
	var xml bytes.Buffer
	_, _ = xml.ReadFrom(f)
	for _, want := range []string{">Titolo<", "Testo grassetto e codice", "• voce uno", "x := 1 &lt; 2"} {
		if !strings.Contains(xml.String(), want) {
			t.Errorf("manca %q", want)
		}
	}

	// Il PDF creato si rilegge con lo stesso lettore usato per gli allegati
	data, err = Render(chat.FileBlock{Ext: "pdf", Content: doc}, "")
	if err != nil {
		t.Fatal(err)
	}
	a, err := Load(write(t, "x.pdf", data))
	if err != nil || a.Type != "text/plain" || !strings.Contains(a.Content, "Titolo") || !strings.Contains(a.Content, "grassetto") {
		t.Errorf("pdf: %q %v", a.Content, err)
	}

	data, err = Render(chat.FileBlock{Ext: "adxe", Name: "Piano.adxe", Content: "a\n\nb"}, "u1")
	if err != nil || !strings.Contains(string(data), `"title": "Piano"`) || strings.Count(string(data), `"paragraph"`) != 2 {
		t.Errorf("adxe: %s %v", data, err)
	}
}

func TestAllegati(t *testing.T) {
	a, err := Load(write(t, "main.go", []byte("package main // è")))
	if err != nil || a.Type != "text/plain" || a.Content != "package main // è" {
		t.Errorf("%+v %v", a, err)
	}
	long, _ := Load(write(t, "l.txt", []byte(strings.Repeat("è", maxText+5))))
	if !strings.Contains(long.Content, "troncato") || strings.Count(long.Content, "è") != maxText {
		t.Errorf("troncamento sbagliato: %d", strings.Count(long.Content, "è"))
	}
	for name, data := range map[string][]byte{"vuoto.txt": nil, "bin": {1, 0, 2, 0xff}, "rotto.pdf": []byte("%PDF-1.4\nrotto")} {
		if _, err := Load(write(t, name, data)); err == nil {
			t.Errorf("%s accettato", name)
		}
	}
	if _, err := Load(t.TempDir()); err == nil {
		t.Error("cartella accettata")
	}
}

func TestImmagini(t *testing.T) {
	var small, big bytes.Buffer
	_ = png.Encode(&small, image.NewRGBA(image.Rect(0, 0, 10, 10)))
	_ = png.Encode(&big, image.NewRGBA(image.Rect(0, 0, 3200, 100)))
	a, err := Load(write(t, "s.png", small.Bytes()))
	if err != nil || a.Content != "data:image/png;base64,"+base64.StdEncoding.EncodeToString(small.Bytes()) {
		t.Errorf("immagine piccola alterata: %v", err)
	}
	a, err = Load(write(t, "b.png", big.Bytes()))
	if err != nil || a.Type != "image/jpeg" {
		t.Fatalf("%s %v", a.Type, err)
	}
	raw, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(a.Content, "data:image/jpeg;base64,"))
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(raw))
	if err != nil || cfg.Width != 1600 || cfg.Height != 50 {
		t.Errorf("%dx%d %v", cfg.Width, cfg.Height, err)
	}
}

func TestOrientamento(t *testing.T) {
	exif := []byte("\xff\xd8\xff\xe1\x00\x22Exif\x00\x00MM\x00*\x00\x00\x00\x08\x00\x01\x01\x12\x00\x03\x00\x00\x00\x01\x00\x06\x00\x00\x00\x00\x00\x00")
	if got := exifOrientation(exif); got != 6 {
		t.Errorf("orientamento %d, atteso 6", got)
	}
	if exifOrientation(exif[:20]) != 1 {
		t.Error("EXIF troncato non gestito")
	}
	img := image.NewRGBA(image.Rect(0, 0, 2, 1))
	red := color.RGBA{255, 0, 0, 255}
	img.SetRGBA(0, 0, red)
	// 6 = ruotare di 90° in senso orario: il pixel a sinistra finisce in alto
	if r := orient(img, 6); r.Rect.Dx() != 1 || r.Rect.Dy() != 2 || r.RGBAAt(0, 0) != red {
		t.Error("rotazione sbagliata")
	}
}

func TestMentions(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	for _, n := range []string{"a.go", "con spazi.txt"} {
		_ = os.WriteFile(n, []byte("x"), 0o600)
	}
	got := Mentions(`guarda @a.go, @"con spazi.txt" e @a.go; scrivi a tizio@a.go o @nessuno`)
	if strings.Join(got, "|") != "a.go|con spazi.txt" {
		t.Errorf("%q", got)
	}
}
