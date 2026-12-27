package probe

import (
	_ "embed"
	"strconv"
	"strings"
	"sync"
)

// Plik robi tools/boards.py. Ma własną licencję, zapisaną w pierwszych wierszach.
//
//go:embed boards.txt
var boardsFile string

// input to jedno wejście układu: które, przez ile pomnożyć i jak je nazwać.
type input struct {
	index  int
	factor float64
	name   string
}

type layout struct{ volts, degrees, turns []input }

// boards to opisy płyt według nazwy wielkimi literami.
var boards = sync.OnceValue(func() map[string]layout { return parseBoards(boardsFile) })

func parseBoards(text string) map[string]layout {
	found := map[string]layout{}
	var names []string
	var current layout
	keep := func() {
		for _, name := range names {
			if _, taken := found[name]; !taken {
				found[name] = current
			}
		}
	}
	for line := range strings.Lines(text) {
		line = strings.TrimSpace(line)
		if list, ok := strings.CutPrefix(line, "= "); ok {
			keep()
			names, current = strings.Split(strings.ToUpper(list), " | "), layout{}
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 3 || fields[0] == "#" {
			continue
		}
		index, err := strconv.Atoi(fields[1])
		if err != nil {
			continue
		}
		if fields[0] == "v" {
			if factor, err := strconv.ParseFloat(fields[2], 64); err == nil && len(fields) > 3 {
				current.volts = append(current.volts, input{index, factor, strings.Join(fields[3:], " ")})
			}
			continue
		}
		own := input{index, 1, strings.Join(fields[2:], " ")}
		if fields[0] == "t" {
			current.degrees = append(current.degrees, own)
		} else {
			current.turns = append(current.turns, own)
		}
	}
	keep()
	return found
}
