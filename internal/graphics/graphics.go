// Package graphics rozpoznaje karty graficzne i mierzy je bez sterowników i praw administratora.
package graphics

import (
	"cmp"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
)

// Card to jedna karta graficzna.
type Card struct {
	Name   string
	Memory uint64 // własna pamięć w bajtach; wbudowana też potrafi zarezerwować dużo, więc sama nie rozstrzyga
	Inside bool   // wbudowana w procesor
	id     string // Windows: LUID w takiej postaci, w jakiej podaje go licznik; Linux: katalog urządzenia PCI
	handle uint32
}

// State to odczyt z jednej chwili. Zero znaczy, że karta tego nie podaje.
type State struct {
	Load        float64 // procent
	Temperature float64 // °C
	Fan         float64 // RPM albo procent, zależnie od karty
	FanPercent  bool
	Power       float64 // W
	Clock       float64 // MHz
	MemoryUsed  float64 // MB
	Throttled   bool    // karta sama zwalnia, żeby się nie przegrzać
}

// strongest ustawia karty od tej, która naprawdę liczy grafikę w grach: osobna zawsze przed wbudowaną.
func strongest(cards []Card) []Card {
	order := func(card Card) int {
		if card.Inside {
			return 1
		}
		return 0
	}
	slices.SortStableFunc(cards, func(a, b Card) int {
		return cmp.Or(cmp.Compare(order(a), order(b)), cmp.Compare(b.Memory, a.Memory))
	})
	return cards
}

var (
	marks = regexp.MustCompile(`\((r|tm)\)`)
	// Osobne karty, których nazwy przypominają wbudowane.
	separate = regexp.MustCompile(`nvidia|geforce|xe max|arc (pro )?[ab]\d{2,3}\b`)
	// Wbudowany Radeon to samo „Radeon Graphics”, Vega z małą liczbą jednostek, numer z literą M bez RX albo Strix Halo (8060S).
	// Wbudowany Arc to samo „Arc Graphics” albo numer z T lub V, np. 140V.
	within = regexp.MustCompile(`radeon graphics|radeon (rx )?vega (3|6|7|8|9|10|11)\b|radeon [4-9]\d0m\b|radeon 80\d0s\b|radeon r[2-7] graphics|radeon hd \d+[dg]\b|intel (u?hd |iris |graphics)|arc (pro )?(graphics|\d+[tv]\b)`)
)

// Inside rozpoznaje kartę wbudowaną w procesor po nazwie.
func Inside(name string) bool {
	name = strings.Join(strings.Fields(marks.ReplaceAllString(strings.ToLower(name), " ")), " ")
	return !separate.MatchString(name) && within.MatchString(name)
}

var preferred atomic.Value

// Use wskazuje kartę wybraną w Settings. Pusty tekst znaczy: wybierz sam.
func Use(name string) { preferred.Store(name) }

// Cards zwraca karty od głównej.
func Cards() []Card {
	cards := slices.Clone(listed())
	name, _ := preferred.Load().(string)
	if at := slices.IndexFunc(cards, func(card Card) bool { return card.Name == name }); name != "" && at > 0 {
		chosen := cards[at]
		cards = slices.Insert(slices.Delete(cards, at, at+1), 0, chosen)
	}
	return cards
}

// Names podaje nazwy kart, od głównej.
func Names() []string {
	names := []string{}
	for _, card := range Cards() {
		names = append(names, card.Name)
	}
	return names
}

func nvidia(name string) bool {
	lower := strings.ToLower(name)
	return strings.Contains(lower, "nvidia") || strings.Contains(lower, "geforce")
}

// loads sumuje licznik GPU Engine tak jak Menedżer zadań: procesy razem, a z silników najbardziej zajęty.
// Nazwa wygląda tak: pid_4120_luid_0x00000000_0x0000C3F1_phys_0_eng_3_engtype_3D.
func loads(counters map[string]float64) map[string]float64 {
	engines := map[string]float64{}
	for name, value := range counters {
		_, rest, found := strings.Cut(name, "luid_")
		if engine, _, ok := strings.Cut(rest, "_engtype"); found && ok {
			engines[strings.ToLower(engine)] += value
		}
	}
	cards := map[string]float64{}
	for engine, value := range engines {
		card, _, _ := strings.Cut(engine, "_phys")
		cards[card] = max(cards[card], min(value, 100))
	}
	return cards
}

func luid(high int32, low uint32) string {
	hexadecimal := func(value uint32) string {
		text := strconv.FormatUint(uint64(value), 16)
		return "0x" + strings.Repeat("0", max(0, 8-len(text))) + text
	}
	return hexadecimal(uint32(high)) + "_" + hexadecimal(low)
}
