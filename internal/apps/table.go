package apps

import (
	"strings"
	"unicode"
)

// parseTable reads the table winget draws for people. Column names depend on the system language,
// so only the place where each one starts counts. Winget has no machine format for this data.
func parseTable(text string) [][]string {
	var rows [][]string
	var starts []int
	previous := ""
	for line := range strings.SplitSeq(text, "\n") {
		line = strings.TrimRight(line, "\r")
		if at := strings.LastIndexByte(line, '\r'); at >= 0 { // a waiting animation may come before the table
			line = line[at+1:]
		}
		switch {
		case isRuler(line):
			starts = columns(previous)
		case starts == nil:
		case strings.TrimSpace(line) == "":
			starts = nil
		default:
			if row := cut(line, starts); row != nil {
				rows = append(rows, row)
			} else {
				starts = nil // a summary sentence stands below the table
			}
		}
		previous = line
	}
	return rows
}

func isRuler(line string) bool {
	line = strings.TrimSpace(line)
	return len(line) > 10 && strings.Trim(line, "-") == ""
}

func columns(header string) []int {
	var starts []int
	at, gap := 0, true
	for _, letter := range header {
		if letter == ' ' {
			gap = true
		} else if gap {
			starts = append(starts, at)
			gap = false
		}
		at += width(letter)
	}
	return starts
}

// cut splits a row where the columns start.
func cut(line string, starts []int) []string {
	cells := make([]strings.Builder, len(starts))
	at, column := 0, 0
	previous := ' '
	for _, letter := range line {
		for column+1 < len(starts) && at >= starts[column+1] {
			if previous != ' ' { // the text crosses a boundary, so this isn't a row of this table
				return nil
			}
			column++
		}
		cells[column].WriteRune(letter)
		at += width(letter)
		previous = letter
	}
	row := make([]string, len(starts))
	for i := range cells {
		row[i] = strings.TrimSpace(cells[i].String())
	}
	return row
}

// width is how wide a character is on the screen. Chinese and Japanese ones take two places.
func width(letter rune) int {
	switch {
	case unicode.Is(unicode.Mn, letter):
		return 0
	case unicode.In(letter, unicode.Han, unicode.Hangul, unicode.Hiragana, unicode.Katakana), letter >= 0xff01 && letter <= 0xff60, letter >= 0x1f300 && letter <= 0x1faff:
		return 2
	}
	return 1
}
