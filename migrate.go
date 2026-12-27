package main

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"

	"blackbox/internal/shell"
)

// Up to version 0.3 the program was called Czarna skrzynka and kept its data in another folder.
const (
	oldInstance = "dziala.json"
	oldWindow   = "okno" // the browser's profile, only a cache
)

var oldNames = map[string]string{"przebieg": "samples", "spisy": "snapshots", "zdarzenia.json": "events.json", "dziennik.txt": logFile}

// adopt stops the old version and takes over its history. It overwrites nothing,
// and when something can't be moved, leaves it in place and the program keeps working.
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
				return // two programs can't write to the same files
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
	os.Remove(old) // succeeds only when nothing is left in it
	if err := shell.AdoptAutostart(); err != nil {
		log.Printf("Autostart: %v", err)
	}
}
