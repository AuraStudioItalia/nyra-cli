package aura

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"
)

// ErrNotFound: il documento richiesto non esiste.
var ErrNotFound = errors.New("documento non trovato")

// Fields sono i campi di un documento, con tipi Go: string, bool, int64, float64,
// time.Time, []any, map[string]any e nil.
type Fields map[string]any

// Doc è un documento Firestore.
type Doc struct {
	ID     string
	Fields Fields
}

// Firestore è un client minimo della REST API, autenticato come l'utente:
// valgono le stesse regole di sicurezza delle app web.
type Firestore struct {
	ep   Endpoints
	auth *Auth
	http *http.Client
}

func NewFirestore(ep Endpoints, auth *Auth) *Firestore {
	return &Firestore{ep: ep, auth: auth, http: newHTTPClient(30 * time.Second)}
}

type wireDoc struct {
	Name   string                    `json:"name,omitempty"`
	Fields map[string]map[string]any `json:"fields"`
}

func (d wireDoc) doc() Doc {
	out := Doc{ID: path.Base(d.Name), Fields: Fields{}}
	for k, v := range d.Fields {
		out.Fields[k] = decodeValue(v)
	}
	return out
}

// Get legge un documento.
func (f *Firestore) Get(ctx context.Context, docPath string) (Doc, error) {
	var d wireDoc
	if err := f.do(ctx, http.MethodGet, docPath, nil, nil, &d); err != nil {
		return Doc{}, err
	}
	return d.doc(), nil
}

// List legge tutta una collezione. Con mask si scaricano solo i campi indicati.
func (f *Firestore) List(ctx context.Context, collection, orderBy string, mask ...string) ([]Doc, error) {
	q := url.Values{"pageSize": {"300"}}
	if orderBy != "" {
		q.Set("orderBy", orderBy)
	}
	for _, m := range mask {
		q.Add("mask.fieldPaths", m)
	}
	var out []Doc
	for {
		var page struct {
			Documents     []wireDoc `json:"documents"`
			NextPageToken string    `json:"nextPageToken"`
		}
		if err := f.do(ctx, http.MethodGet, collection, q, nil, &page); err != nil {
			return nil, err
		}
		for _, d := range page.Documents {
			out = append(out, d.doc())
		}
		if page.NextPageToken == "" {
			return out, nil
		}
		q.Set("pageToken", page.NextPageToken)
	}
}

// Set scrive un documento sostituendolo per intero, come setDoc().
func (f *Firestore) Set(ctx context.Context, docPath string, fields Fields) error {
	return f.do(ctx, http.MethodPatch, docPath, nil, encodeDoc(fields), nil)
}

// Merge aggiorna solo i campi indicati, come setDoc(..., { merge: true }).
func (f *Firestore) Merge(ctx context.Context, docPath string, fields Fields) error {
	q := url.Values{}
	for k := range fields {
		q.Add("updateMask.fieldPaths", k)
	}
	return f.do(ctx, http.MethodPatch, docPath, q, encodeDoc(fields), nil)
}

// Add crea un documento con ID automatico e lo restituisce.
func (f *Firestore) Add(ctx context.Context, collection string, fields Fields) (string, error) {
	var d wireDoc
	if err := f.do(ctx, http.MethodPost, collection, nil, encodeDoc(fields), &d); err != nil {
		return "", err
	}
	return path.Base(d.Name), nil
}

// Delete elimina un documento.
func (f *Firestore) Delete(ctx context.Context, docPath string) error {
	return f.do(ctx, http.MethodDelete, docPath, nil, nil, nil)
}

func (f *Firestore) do(ctx context.Context, method, docPath string, q url.Values, body, out any) error {
	segs := strings.Split(docPath, "/")
	for i, s := range segs {
		if s == "" || s == "." || s == ".." {
			return fmt.Errorf("percorso Firestore non valido: %q", docPath)
		}
		segs[i] = url.PathEscape(s)
	}
	endpoint := fmt.Sprintf("%s/projects/%s/databases/(default)/documents/%s", f.ep.Firestore, projectID, strings.Join(segs, "/"))
	if len(q) > 0 {
		endpoint += "?" + q.Encode()
	}
	var payload []byte
	if body != nil {
		var err error
		if payload, err = json.Marshal(body); err != nil {
			return err
		}
	}
	res, err := withToken(ctx, f.auth, f.http, "Firestore", func() (*http.Request, error) {
		req, err := http.NewRequestWithContext(ctx, method, endpoint, bytes.NewReader(payload))
		if err == nil && body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		return req, err
	})
	if err != nil {
		return err
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	if err != nil {
		return networkError("Firestore", err)
	}
	switch {
	case res.StatusCode == http.StatusNotFound:
		return ErrNotFound
	case res.StatusCode == http.StatusUnauthorized:
		return ErrSessionExpired
	case res.StatusCode == http.StatusForbidden:
		return errors.New("operazione non permessa dall'account Aura")
	case res.StatusCode != http.StatusOK:
		var e struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		_ = json.Unmarshal(data, &e)
		return fmt.Errorf("errore di Firestore (HTTP %d) %s", res.StatusCode, e.Error.Message)
	}
	if out == nil {
		return nil
	}
	// UseNumber: i timestamp in millisecondi non devono passare da float64
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	if err := dec.Decode(out); err != nil {
		return fmt.Errorf("risposta non valida da Firestore: %w", err)
	}
	return nil
}

// withToken esegue la richiesta con l'ID token dell'utente e, se il servizio lo
// rifiuta, lo rinnova e riprova una volta sola.
func withToken(ctx context.Context, auth *Auth, client *http.Client, service string, build func() (*http.Request, error)) (*http.Response, error) {
	token, err := auth.Token(ctx)
	if err != nil {
		return nil, err
	}
	for attempt := 0; ; attempt++ {
		req, err := build()
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("User-Agent", userAgent())
		res, err := client.Do(req)
		if err != nil {
			return nil, networkError(service, err)
		}
		if res.StatusCode != http.StatusUnauthorized || attempt > 0 {
			return res, nil
		}
		res.Body.Close()
		if token, err = auth.Renew(ctx, token); err != nil {
			return nil, err
		}
	}
}

func encodeDoc(fields Fields) wireDoc {
	d := wireDoc{Fields: map[string]map[string]any{}}
	for k, v := range fields {
		d.Fields[k] = encodeValue(v)
	}
	return d
}

func encodeValue(v any) map[string]any {
	switch v := v.(type) {
	case nil:
		return map[string]any{"nullValue": nil}
	case string:
		return map[string]any{"stringValue": v}
	case bool:
		return map[string]any{"booleanValue": v}
	case int:
		return map[string]any{"integerValue": strconv.Itoa(v)}
	case int64:
		return map[string]any{"integerValue": strconv.FormatInt(v, 10)}
	case float64:
		return map[string]any{"doubleValue": v}
	case time.Time:
		return map[string]any{"timestampValue": v.UTC().Format(time.RFC3339Nano)}
	case []any:
		values := make([]any, len(v))
		for i, x := range v {
			values[i] = encodeValue(x)
		}
		return map[string]any{"arrayValue": map[string]any{"values": values}}
	case map[string]any:
		fields := map[string]any{}
		for k, x := range v {
			fields[k] = encodeValue(x)
		}
		return map[string]any{"mapValue": map[string]any{"fields": fields}}
	}
	panic(fmt.Sprintf("tipo non supportato da Firestore: %T", v))
}

func decodeValue(v map[string]any) any {
	for kind, x := range v {
		switch kind {
		case "integerValue":
			n, _ := strconv.ParseInt(fmt.Sprint(x), 10, 64)
			return n
		case "doubleValue":
			n, _ := strconv.ParseFloat(fmt.Sprint(x), 64)
			return n
		case "timestampValue":
			t, _ := time.Parse(time.RFC3339Nano, fmt.Sprint(x))
			return t
		case "arrayValue":
			out := []any{}
			m, _ := x.(map[string]any)
			values, _ := m["values"].([]any)
			for _, e := range values {
				if e, ok := e.(map[string]any); ok {
					out = append(out, decodeValue(e))
				}
			}
			return out
		case "mapValue":
			out := map[string]any{}
			m, _ := x.(map[string]any)
			fields, _ := m["fields"].(map[string]any)
			for k, e := range fields {
				if e, ok := e.(map[string]any); ok {
					out[k] = decodeValue(e)
				}
			}
			return out
		case "nullValue":
			return nil
		default:
			return x
		}
	}
	return nil
}

// Str, Bool, Int e Float leggono un campo tollerando valori assenti o di altro tipo:
// i documenti possono essere stati scritti da versioni diverse dell'app web.
func (f Fields) Str(k string) string { s, _ := f[k].(string); return s }
func (f Fields) Bool(k string) bool  { b, _ := f[k].(bool); return b }

func (f Fields) Float(k string) (float64, bool) {
	switch n := f[k].(type) {
	case int64:
		return float64(n), true
	case float64:
		return n, true
	}
	return 0, false
}

func (f Fields) Int(k string) int64 { n, _ := f.Float(k); return int64(n) }
