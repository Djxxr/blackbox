package web

import (
	"bytes"
	"io/fs"
	"net/http"

	"blackbox/internal/language"
)

// page serves the window in the chosen language right away, so the scripts know it before the first sentence.
func page(ui fs.FS) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		content, err := fs.ReadFile(ui, "index.html")
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		content = bytes.Replace(content, []byte(`<html lang="en">`), []byte(`<html lang="`+language.Code()+`">`), 1)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(content)
	}
}

func dictionary(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Write(language.Dictionary())
}
