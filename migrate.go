package main

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"

	"blackbox/internal/shell"
)

const (
	oldInstance = "dziala.json"
	oldWindow   = "okno"
)

var oldNames = map[string]string{"przebieg": "samples", "spisy": "snapshots", "zdarzenia.json": "events.json", "dziennik.txt": logFile}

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
				log.Printf("Old version: %v", err)
				return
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
			log.Printf("%s wasn't moved: %v", source, err)
		}
	}
	os.RemoveAll(filepath.Join(old, oldWindow))
	os.Remove(old)
	if err := shell.AdoptAutostart(); err != nil {
		log.Printf("Autostart: %v", err)
	}
}
