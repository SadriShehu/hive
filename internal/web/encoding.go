package web

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"
)

type negotiated struct {
	http.ResponseWriter
	gzip bool
}

func (n *negotiated) Unwrap() http.ResponseWriter { return n.ResponseWriter }

func withEncoding(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(&negotiated{ResponseWriter: w, gzip: asksForGzip(r.Header.Get("Accept-Encoding"))}, r)
	})
}

func asksForGzip(accepted string) bool {
	for _, offer := range strings.Split(accepted, ",") {
		name, params, _ := strings.Cut(strings.TrimSpace(offer), ";")
		if !strings.EqualFold(strings.TrimSpace(name), "gzip") {
			continue
		}
		quality := strings.TrimPrefix(strings.ReplaceAll(strings.ToLower(params), " ", ""), "q=")
		return strings.Trim(quality, "0.") != "" || quality == ""
	}
	return false
}

func acceptsGzip(w http.ResponseWriter) bool {
	n, ok := w.(*negotiated)
	return ok && n.gzip
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	var plain bytes.Buffer
	json.NewEncoder(&plain).Encode(body)
	header := w.Header()
	header.Set("Content-Type", "application/json; charset=utf-8")
	header.Set("Cache-Control", "no-store")
	header.Add("Vary", "Accept-Encoding")
	if !acceptsGzip(w) || plain.Len() <= compressAbove {
		w.WriteHeader(status)
		w.Write(plain.Bytes())
		return
	}
	header.Set("Content-Encoding", "gzip")
	w.WriteHeader(status)
	packed := gzip.NewWriter(w)
	packed.Write(plain.Bytes())
	packed.Close()
}

type eventWriter struct {
	wire   *http.ResponseController
	out    io.Writer
	packed *gzip.Writer
	within time.Duration
}

func newEventWriter(w http.ResponseWriter, within time.Duration) *eventWriter {
	e := &eventWriter{wire: http.NewResponseController(w), out: w, within: within}
	header := w.Header()
	header.Add("Vary", "Accept-Encoding")
	if acceptsGzip(w) {
		header.Set("Content-Encoding", "gzip")
		e.packed = gzip.NewWriter(w)
		e.out = e.packed
	}
	w.WriteHeader(http.StatusOK)
	return e
}

func (e *eventWriter) allowOneMoreWrite() error {
	return e.wire.SetWriteDeadline(time.Now().Add(e.within))
}

func (e *eventWriter) finish() {
	if e.allowOneMoreWrite() == nil && e.packed != nil {
		e.packed.Close()
	}
}

func (e *eventWriter) send(event []byte) error {
	if err := e.allowOneMoreWrite(); err != nil {
		return err
	}
	if _, err := e.out.Write(event); err != nil {
		return err
	}
	if e.packed != nil {
		if err := e.packed.Flush(); err != nil {
			return err
		}
	}
	return e.wire.Flush()
}
