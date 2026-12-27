// Package problem writes trouble with reading to the program's log, each one only once.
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
