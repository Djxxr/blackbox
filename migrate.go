package main

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"

	"blackbox/internal/shell"
)

// Do wersji 0.3 program nazywał się Czarna skrzynka i trzymał dane w innym katalogu.
const (
	oldInstance = "dziala.json"
	oldWindow   = "okno" // profil przeglądarki, sama pamięć podręczna
)

var oldNames = map[string]string{"przebieg": "samples", "spisy": "snapshots", "zdarzenia.json": "events.json", "dziennik.txt": logFile}

// adopt zatrzymuje starą wersję i przejmuje jej historię. Niczego nie nadpisuje,
// a gdy czegoś nie da się przenieść, zostawia to na miejscu i program działa dalej.
func adopt(directory string) {
	old := shell.OldDirectory()
	if old == directory {
		return
	}
	if _, err := os.Stat(old); err != nil {
		return
	}
	card := filepath.Join(old, oldInstance)
	if content, err := os.ReadFile(card); err == nil {
		var running instance
		if json.Unmarshal(content, &running) == nil {
			if err := running.stop(card); err != nil {
				log.Printf("Stara wersja: %v", err)
				return // dwa programy nie mogą pisać do tych samych plików
			}
		}
		os.Remove(card)
	}
	for from, to := range oldNames {
		source, target := filepath.Join(old, from), filepath.Join(directory, to)
		if _, err := os.Stat(target); err == nil {
			continue
		}
		if err := os.Rename(source, target); err != nil && !os.IsNotExist(err) {
			log.Printf("Nie przeniesiono %s: %v", source, err)
		}
	}
	os.RemoveAll(filepath.Join(old, oldWindow))
	os.Remove(old) // uda się tylko wtedy, gdy nic w nim nie zostało
	if err := shell.AdoptAutostart(); err != nil {
		log.Printf("Autostart: %v", err)
	}
}
