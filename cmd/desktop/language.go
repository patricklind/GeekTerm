package main

import (
	"embed"
	"encoding/json"
	"log/slog"
	"sync"
)

// The menus and the questions of the desktop in the languages other than English
// and Danish, which stand in the code. English is the key, as in the interface.
//
//go:embed lang
var langFiles embed.FS

var (
	wordsMu sync.Mutex
	wordsOf = map[string]map[string]string{}
)

// words are the texts in a language. A text that is not there is shown in English.
func words(lang string) map[string]string {
	wordsMu.Lock()
	defer wordsMu.Unlock()
	if w, ok := wordsOf[lang]; ok {
		return w
	}
	w := map[string]string{}
	b, err := langFiles.ReadFile("lang/" + lang + ".json")
	if err == nil {
		err = json.Unmarshal(b, &w)
	}
	if err != nil {
		slog.Error("read the texts of the menus", "language", lang, "error", err)
	}
	wordsOf[lang] = w
	return w
}
