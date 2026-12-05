package api

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
)

type errorBody struct {
	Error errorDetail `json:"error"`
}

type errorDetail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// writeJSON encodes v with Cache-Control: no-store.
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

// writeError writes the standard error envelope.
func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, errorBody{Error: errorDetail{Code: code, Message: message}})
}

// splitSourcePath extracts the source id and the decoded relative path from
// a request to prefix + "{source}/{path...}". It works on the escaped path so
// that names containing "%" or encoded slashes round-trip correctly.
func splitSourcePath(r *http.Request, prefix string) (sourceID, rel string, ok bool) {
	p := r.URL.EscapedPath()
	rest, found := strings.CutPrefix(p, prefix)
	if !found {
		return "", "", false
	}
	src, path, _ := strings.Cut(rest, "/")
	src, err := url.PathUnescape(src)
	if err != nil || src == "" {
		return "", "", false
	}
	rel, err = url.PathUnescape(path)
	if err != nil {
		return "", "", false
	}
	return src, rel, true
}

// decodeJSON reads a small JSON body into v.
func decodeJSON(r *http.Request, v any) error {
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20))
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}
