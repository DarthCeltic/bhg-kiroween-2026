package ui

import (
	"embed"
	"io/fs"
	"net/http"
)

//go:embed static/commitments static/continuity
var staticFiles embed.FS

// Handler serves the two separately built applications from the BHG binary.
func Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		if len(query) == 0 {
			query.Set("view", "workbench")
		}
		http.Redirect(w, r, "/commitments/?"+query.Encode(), http.StatusFound)
	})
	mux.Handle("/commitments/", fileServer("/commitments/", "static/commitments"))
	mux.Handle("/continuity/", fileServer("/continuity/", "static/continuity"))
	return mux
}

func fileServer(prefix, directory string) http.Handler {
	files, err := fs.Sub(staticFiles, directory)
	if err != nil {
		panic(err)
	}
	return http.StripPrefix(prefix, http.FileServer(http.FS(files)))
}
