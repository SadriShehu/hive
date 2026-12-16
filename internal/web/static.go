package web

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"io/fs"
	"net/http"
	"os"
	"path"
	"strings"
)

//go:embed static
var embedded embed.FS

var contentTypes = map[string]string{
	".html":        "text/html; charset=utf-8",
	".css":         "text/css; charset=utf-8",
	".js":          "text/javascript; charset=utf-8",
	".mjs":         "text/javascript; charset=utf-8",
	".json":        "application/json",
	".webmanifest": "application/manifest+json",
	".png":         "image/png",
	".svg":         "image/svg+xml",
	".ico":         "image/x-icon",
}

type Assets struct {
	files fs.FS
}

func NewAssets(devDir string) Assets {
	if devDir != "" {
		return Assets{files: os.DirFS(devDir)}
	}
	files, err := fs.Sub(embedded, "static")
	if err != nil {
		panic(err)
	}
	return Assets{files: files}
}

func Static(devDir string) http.Handler { return NewAssets(devDir).Handler() }

func Index() []byte { return NewAssets("").Index() }

func PairPage() []byte { return NewAssets("").PairPage() }

func (a Assets) Index() []byte { return a.read("index.html") }

func (a Assets) PairPage() []byte { return a.read("pair.html") }

func (a Assets) read(name string) []byte {
	content, err := fs.ReadFile(a.files, name)
	if err != nil {
		return nil
	}
	return content
}

func (a Assets) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		name, ok := assetName(r.URL.Path)
		if !ok {
			http.NotFound(w, r)
			return
		}
		a.serve(w, r, name)
	})
}

func assetName(urlPath string) (string, bool) {
	var name string
	switch {
	case urlPath == "/manifest.webmanifest":
		name = "manifest.webmanifest"
	case strings.HasPrefix(urlPath, "/icons/"):
		name = strings.TrimPrefix(urlPath, "/")
	case strings.HasPrefix(urlPath, "/static/"):
		name = strings.TrimPrefix(urlPath, "/static/")
	default:
		return "", false
	}
	if !fs.ValidPath(name) || name == "." {
		return "", false
	}
	if _, known := contentTypes[path.Ext(name)]; !known {
		return "", false
	}
	return name, true
}

func (a Assets) serve(w http.ResponseWriter, r *http.Request, name string) {
	content, err := fs.ReadFile(a.files, name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	tag := etag(content)
	header := w.Header()
	header.Set("Content-Type", contentTypes[path.Ext(name)])
	header.Set("ETag", tag)
	header.Set("Cache-Control", "no-cache")
	if r.Header.Get("If-None-Match") == tag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	if r.Method == http.MethodHead {
		return
	}
	w.Write(content)
}

func etag(content []byte) string {
	sum := sha256.Sum256(content)
	return `"` + hex.EncodeToString(sum[:8]) + `"`
}
