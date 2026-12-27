// Package problem zapisuje kłopoty z odczytem do dziennika programu, każdy tylko raz.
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
