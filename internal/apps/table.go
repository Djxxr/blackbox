package apps

import (
	"strings"
	"unicode"
)

// parseTable czyta tabelę, którą winget rysuje dla ludzi. Nazwy kolumn zależą od języka systemu,
// więc liczy się tylko to, gdzie każda się zaczyna. Winget nie ma dla tych danych formatu dla programów.
func parseTable(text string) [][]string {
	var rows [][]string
	var starts []int
	previous := ""
	for line := range strings.SplitSeq(text, "\n") {
		line = strings.TrimRight(line, "\r")
		if at := strings.LastIndexByte(line, '\r'); at >= 0 { // przed tabelą bywa animacja czekania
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
				starts = nil // pod tabelą stoi zdanie z podsumowaniem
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

// cut tnie wiersz w miejscach, w których zaczynają się kolumny.
func cut(line string, starts []int) []string {
	cells := make([]strings.Builder, len(starts))
	at, column := 0, 0
	previous := ' '
	for _, letter := range line {
		for column+1 < len(starts) && at >= starts[column+1] {
			if previous != ' ' { // tekst przechodzi przez granicę, więc to nie jest wiersz tej tabeli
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

// width to szerokość znaku na ekranie. Chińskie i japońskie zajmują dwa miejsca.
func width(letter rune) int {
	switch {
	case unicode.Is(unicode.Mn, letter):
		return 0
	case unicode.In(letter, unicode.Han, unicode.Hangul, unicode.Hiragana, unicode.Katakana), letter >= 0xff01 && letter <= 0xff60, letter >= 0x1f300 && letter <= 0x1faff:
		return 2
	}
	return 1
}
