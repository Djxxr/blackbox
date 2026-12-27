package web

import (
	"bytes"
	"io/fs"
	"net/http"

	"blackbox/internal/language"
)

// page oddaje okno od razu w wybranym języku, żeby skrypty znały go przed pierwszym zdaniem.
func page(ui fs.FS) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		content, err := fs.ReadFile(ui, "index.html")
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		if language.English() {
			content = bytes.Replace(content, []byte(`<html lang="pl">`), []byte(`<html lang="en">`), 1)
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(content)
	}
}

func dictionary(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Write(language.Dictionary)
}
