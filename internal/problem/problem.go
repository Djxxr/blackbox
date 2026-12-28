// Package problem logs each read error once.
package problem

import (
	"log"
	"sync"
)

var seen sync.Map

func Log(what string, err error) {
	if _, known := seen.LoadOrStore(what+err.Error(), true); !known {
		log.Printf("%s: %v", what, err)
	}
}
