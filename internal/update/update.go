// Package update cerca le nuove versioni nelle release di GitHub e le installa.
package update

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const (
	releasesURL = "https://github.com/AuraStudioItalia/nyra-cli/releases"
	maxBinary   = 300 << 20
	maxSums     = 1 << 20
	sourceBuild = "main" // versione dei programmi compilati da install.sh
)

// Solo le versioni pubblicate: quelle dei programmi compilati da sé hanno un suffisso.
var versionRe = regexp.MustCompile(`^v(\d{1,9})\.(\d{1,9})\.(\d{1,9})$`)

// Updater aggiorna il programma in esecuzione.
type Updater struct {
	current string
	base    string // pagina delle release
	target  string // file da sostituire; vuoto = il programma in esecuzione
	http    *http.Client
}

func New(current string) *Updater {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.ResponseHeaderTimeout = 30 * time.Second
	return &Updater{current: current, base: releasesURL, http: &http.Client{
		Transport: t,
		CheckRedirect: func(r *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return errors.New("troppi reindirizzamenti")
			}
			if via[0].URL.Scheme == "https" && r.URL.Scheme != "https" {
				return errors.New("reindirizzamento non sicuro")
			}
			return nil
		},
	}}
}

// Check restituisce la nuova versione, o "" se non c'è nulla da segnalare.
// I programmi compilati da sé non ricevono avvisi.
func (u *Updater) Check(ctx context.Context) (string, error) {
	if !versionRe.MatchString(u.current) {
		return "", nil
	}
	latest, err := u.latest(ctx)
	if err != nil || !newer(latest, u.current) {
		return "", err
	}
	return latest, nil
}

// Update installa l'ultima versione. Restituisce "" se è già in uso.
func (u *Updater) Update(ctx context.Context) (string, error) {
	if u.current != sourceBuild && !versionRe.MatchString(u.current) {
		return "", fmt.Errorf("questa copia (%s) è compilata dai sorgenti: aggiornala con git pull e go build", u.current)
	}
	latest, err := u.latest(ctx)
	if err != nil {
		return "", err
	}
	if u.current != sourceBuild && !newer(latest, u.current) {
		return "", nil
	}
	if err := u.install(ctx, latest); err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", err
	}
	return latest, nil
}

func newer(a, b string) bool {
	x, y := versionRe.FindStringSubmatch(a), versionRe.FindStringSubmatch(b)
	if x == nil || y == nil {
		return false
	}
	for i := 1; i < len(x); i++ {
		m, _ := strconv.Atoi(x[i])
		n, _ := strconv.Atoi(y[i])
		if m != n {
			return m > n
		}
	}
	return false
}

// latest legge la versione dal reindirizzamento di /releases/latest: a differenza
// dell'API di GitHub non ha un limite di 60 richieste all'ora.
func (u *Updater) latest(ctx context.Context) (string, error) {
	req, err := u.request(ctx, http.MethodHead, u.base+"/latest")
	if err != nil {
		return "", err
	}
	c := *u.http
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	res, err := c.Do(req)
	if err != nil {
		return "", fmt.Errorf("impossibile contattare GitHub: %w", err)
	}
	res.Body.Close()
	loc, err := res.Location()
	if err != nil {
		return "", fmt.Errorf("GitHub non ha indicato l'ultima versione (HTTP %d)", res.StatusCode)
	}
	tag := path.Base(loc.Path)
	if !versionRe.MatchString(tag) {
		return "", errors.New("GitHub non ha indicato una versione valida")
	}
	return tag, nil
}

func (u *Updater) request(ctx context.Context, method, url string) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, method, url, nil)
	if err == nil {
		req.Header.Set("User-Agent", "nyra-cli/"+u.current)
	}
	return req, err
}

func (u *Updater) get(ctx context.Context, url string) (io.ReadCloser, error) {
	req, err := u.request(ctx, http.MethodGet, url)
	if err != nil {
		return nil, err
	}
	res, err := u.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("download non riuscito: %w", err)
	}
	if res.StatusCode != http.StatusOK {
		res.Body.Close()
		return nil, fmt.Errorf("download non riuscito: %s (HTTP %d)", path.Base(url), res.StatusCode)
	}
	return res.Body, nil
}

func assetName() string {
	name := "nyra-" + runtime.GOOS + "-" + runtime.GOARCH
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return name
}

// checksum legge da checksums.txt l'impronta attesa del file.
func (u *Updater) checksum(ctx context.Context, dir, asset string) (string, error) {
	body, err := u.get(ctx, dir+"/checksums.txt")
	if err != nil {
		return "", err
	}
	defer body.Close()
	sc := bufio.NewScanner(io.LimitReader(body, maxSums))
	for sc.Scan() {
		if f := strings.Fields(sc.Text()); len(f) == 2 && strings.TrimPrefix(f[1], "*") == asset {
			return strings.ToLower(f[0]), nil
		}
	}
	if err := sc.Err(); err != nil {
		return "", fmt.Errorf("download non riuscito: %w", err)
	}
	return "", fmt.Errorf("la release non contiene un programma per questo sistema (%s/%s)", runtime.GOOS, runtime.GOARCH)
}

// install prepara il nuovo programma accanto a quello in uso e lo sostituisce solo
// dopo averlo verificato e provato: un errore lascia tutto com'era.
func (u *Updater) install(ctx context.Context, version string) error {
	target := u.target
	if target == "" {
		var err error
		if target, err = executable(); err != nil {
			return err
		}
	}
	// Non latest/download: una release pubblicata nel frattempo mescolerebbe i file
	dir, asset := u.base+"/download/"+version, assetName()
	want, err := u.checksum(ctx, dir, asset)
	if err != nil {
		return err
	}

	pattern := ".nyra-new-*"
	if runtime.GOOS == "windows" {
		pattern += ".exe"
	}
	tmp, err := os.CreateTemp(filepath.Dir(target), pattern)
	if err != nil {
		return writeError(target, err)
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()

	body, err := u.get(ctx, dir+"/"+asset)
	if err != nil {
		return err
	}
	defer body.Close()
	sum := sha256.New()
	if _, err := io.Copy(io.MultiWriter(tmp, sum), io.LimitReader(body, maxBinary)); err != nil {
		return fmt.Errorf("download non riuscito: %w", err)
	}
	if hex.EncodeToString(sum.Sum(nil)) != want {
		return errors.New("il file scaricato non supera la verifica: Nyra non è stata modificata")
	}
	if err := errors.Join(tmp.Sync(), tmp.Close(), os.Chmod(tmp.Name(), 0o755)); err != nil {
		return writeError(target, err)
	}
	out, err := exec.CommandContext(ctx, tmp.Name(), "version").Output()
	if err != nil {
		return fmt.Errorf("la nuova versione non si avvia su questo sistema: %w", err)
	}
	if strings.TrimSpace(string(out)) != "nyra "+version {
		return errors.New("il programma scaricato non è la versione attesa: Nyra non è stata modificata")
	}
	if err := replace(tmp.Name(), target); err != nil {
		return writeError(target, err)
	}
	return nil
}

// executable è il file del programma, seguendo i collegamenti come ~/.local/bin/nyra.
func executable() (string, error) {
	p, err := os.Executable()
	if err == nil {
		p, err = filepath.EvalSymlinks(p)
	}
	if err != nil {
		return "", fmt.Errorf("impossibile trovare il programma nyra: %w", err)
	}
	return p, nil
}

func writeError(target string, err error) error {
	if errors.Is(err, fs.ErrPermission) {
		return fmt.Errorf("non hai i permessi per modificare %s: aggiorna Nyra nel modo in cui l'hai installata", target)
	}
	return fmt.Errorf("impossibile sostituire %s: %w", target, err)
}
