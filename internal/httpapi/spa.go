package httpapi

import (
	"errors"
	"io/fs"
	"net/http"
	"strings"
)

// NewSPAHandler serves built frontend assets and falls back to index.html for
// client-side routes.
func NewSPAHandler(assets fs.FS) http.Handler {
	return spaHandler{
		assets: assets,
		files:  http.FileServerFS(assets),
	}
}

type spaHandler struct {
	assets fs.FS
	files  http.Handler
}

func (h spaHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
		return
	}

	requestedFile := strings.TrimPrefix(r.URL.Path, "/")
	if requestedFile != "" {
		info, err := fs.Stat(h.assets, requestedFile)
		if err == nil && !info.IsDir() {
			h.files.ServeHTTP(w, r)
			return
		}
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
			return
		}
	}

	http.ServeFileFS(w, r, h.assets, "index.html")
}
