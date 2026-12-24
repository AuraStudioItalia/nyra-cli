package update

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestNewer(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"v1.0.10", "v1.0.9", true}, {"v1.0.9", "v1.0.10", false}, {"v1.0.1", "v1.0.1", false},
		{"v2.0.0", "v1.9.9", true}, {"v1.0.2", "dev", false}, {"v1.0.3", "v1.0.2-0.20261223030810-8a5e1d5", false},
	} {
		if got := newer(c.a, c.b); got != c.want {
			t.Errorf("newer(%s, %s) = %v", c.a, c.b, got)
		}
	}
}

// release simula GitHub; il "programma" è uno script che stampa la versione indicata.
func release(t *testing.T, tag, prints, sum string) string {
	bin := "#!/bin/sh\necho nyra " + prints + "\n"
	if sum == "" {
		sum = fmt.Sprintf("%x", sha256.Sum256([]byte(bin)))
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/latest", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/tag/"+tag, http.StatusFound)
	})
	mux.HandleFunc("/download/"+tag+"/checksums.txt", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, "000  nyra-altro\n%s  %s\n", sum, assetName())
	})
	mux.HandleFunc("/download/"+tag+"/"+assetName(), func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(bin))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv.URL
}

func TestCheck(t *testing.T) {
	for current, want := range map[string]string{
		"v1.0.9": "v1.0.10", "v1.0.10": "", "v1.1.0": "", "dev": "", "main": "", "v1.0.2-0.20261223030810-8a5e1d5+dirty": "",
	} {
		u := New(current)
		u.base = release(t, "v1.0.10", "v1.0.10", "")
		if got, err := u.Check(t.Context()); err != nil || got != want {
			t.Errorf("%s: %q %v", current, got, err)
		}
	}
	u := New("v1.0.0")
	u.base = release(t, "beta;rm", "x", "")
	if got, err := u.Check(t.Context()); err == nil || got != "" {
		t.Errorf("tag non valido accettato: %q", got)
	}
}

func TestUpdate(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("il programma di prova è uno script sh")
	}
	for name, c := range map[string]struct {
		current, prints, sum string
		want                 string
		fails                bool
	}{
		"nuova versione":      {current: "v1.0.9", prints: "v1.0.10", want: "v1.0.10"},
		"compilata da script": {current: "main", prints: "v1.0.10", want: "v1.0.10"},
		"già aggiornata":      {current: "v1.0.10", prints: "v1.0.10"},
		"compilata da sé":     {current: "dev", prints: "v1.0.10", fails: true},
		"impronta sbagliata":  {current: "v1.0.9", prints: "v1.0.10", sum: "abc", fails: true},
		"versione sbagliata":  {current: "v1.0.9", prints: "v9.9.9", fails: true},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			u := New(c.current)
			u.base, u.target = release(t, "v1.0.10", c.prints, c.sum), filepath.Join(dir, "nyra")
			if err := os.WriteFile(u.target, []byte("vecchio"), 0o755); err != nil {
				t.Fatal(err)
			}
			got, err := u.Update(t.Context())
			if got != c.want || (err != nil) != c.fails {
				t.Fatalf("%q %v", got, err)
			}
			data, _ := os.ReadFile(u.target)
			if replaced := string(data) != "vecchio"; replaced != (c.want != "") {
				t.Errorf("contenuto inatteso: %q", data)
			}
			if st, _ := os.Stat(u.target); st.Mode().Perm() != 0o755 {
				t.Errorf("permessi %v", st.Mode())
			}
			if entries, _ := os.ReadDir(dir); len(entries) != 1 {
				t.Errorf("file temporanei rimasti: %v", entries)
			}
		})
	}
}
