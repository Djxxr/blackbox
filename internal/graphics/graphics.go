// Package graphics recognizes graphics cards and measures them without drivers or administrator rights.
package graphics

import (
	"cmp"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
)

// Card is one graphics card.
type Card struct {
	Name   string
	Memory uint64 // own memory in bytes; an integrated one can reserve a lot too, so by itself this decides nothing
	Inside bool   // built into the processor
	id     string // Windows: the LUID in the form in which the counter gives it; Linux: the PCI device folder
	handle uint32
}

// State is a reading from one moment. Zero means that the card doesn't give it.
type State struct {
	Load        float64 // percent
	Temperature float64 // °C
	Fan         float64 // RPM or percent, depending on the card
	FanPercent  bool
	Power       float64 // W
	Clock       float64 // MHz
	MemoryUsed  float64 // MB
	Throttled   bool    // the card slows itself down so as not to overheat
}

// strongest puts first the card that really does the graphics in games: a dedicated one always before an integrated one.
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
	// Dedicated cards whose names resemble integrated ones.
	separate = regexp.MustCompile(`nvidia|geforce|xe max|arc (pro )?[ab]\d{2,3}\b`)
	// An integrated Radeon is just "Radeon Graphics", Vega with a small number of units, a number with the letter M without RX, or Strix Halo (8060S).
	// An integrated Arc is just "Arc Graphics" or a number with T or V, e.g. 140V.
	within = regexp.MustCompile(`radeon graphics|radeon (rx )?vega (3|6|7|8|9|10|11)\b|radeon [4-9]\d0m\b|radeon 80\d0s\b|radeon r[2-7] graphics|radeon hd \d+[dg]\b|intel (u?hd |iris |graphics)|arc (pro )?(graphics|\d+[tv]\b)`)
)

// Inside recognizes a card built into the processor by its name.
func Inside(name string) bool {
	name = strings.Join(strings.Fields(marks.ReplaceAllString(strings.ToLower(name), " ")), " ")
	return !separate.MatchString(name) && within.MatchString(name)
}

var preferred atomic.Value

// Use points to the card chosen in Settings. Empty text means: choose by yourself.
func Use(name string) { preferred.Store(name) }

// Cards returns the cards from the main one.
func Cards() []Card {
	cards := slices.Clone(listed())
	name, _ := preferred.Load().(string)
	if at := slices.IndexFunc(cards, func(card Card) bool { return card.Name == name }); name != "" && at > 0 {
		chosen := cards[at]
		cards = slices.Insert(slices.Delete(cards, at, at+1), 0, chosen)
	}
	return cards
}

// Names gives the names of the cards, from the main one.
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

// loads sums the GPU Engine counter the way Task Manager does: processes together, and of the engines the busiest one.
// The name looks like this: pid_4120_luid_0x00000000_0x0000C3F1_phys_0_eng_3_engtype_3D.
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
