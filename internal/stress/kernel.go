// Package stress mocno obciąża komputer i sprawdza, czy ten się nie myli.
//
// Sprawny komputer na to samo pytanie zawsze daje tę samą odpowiedź. Każda różnica to błąd CPU albo RAM-u,
// nawet gdy nic się przy tym nie zawiesza. Obciążenie działa w osobnym procesie, więc zawsze da się je przerwać.
package stress

import (
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"math"
	"math/bits"
)

const (
	lanes  = 48
	offset = -1.9 // przy tej wartości x*x+c skacze chaotycznie po przedziale od -2 do 2

	squareRounds = 12_000_000
	mixRounds    = 9_000_000
	hashSize     = 1 << 20
	hashRounds   = 24
)

// kernels to różne rodzaje pracy, bo niestabilny CPU często myli się tylko w jednym z nich.
var kernels = []struct {
	name string
	run  func(scratch []byte) uint64
}{
	{"AVX i FMA", heavySquares},
	{"liczby całkowite", mix},
	{"SHA i pamięć podręczna", hash},
}

func start() (state [lanes]float64, offsets [4]float64) {
	for i := range state {
		state[i] = float64(i+1) / (lanes + 1.5)
	}
	for i := range offsets {
		offsets[i] = offset
	}
	return state, offsets
}

func heavySquares([]byte) uint64 {
	state, offsets := start()
	if vectors {
		squares(&state, &offsets, squareRounds)
	} else {
		plainSquares(&state, &offsets, squareRounds/16)
	}
	return fold(&state)
}

func plainSquares(state *[lanes]float64, offsets *[4]float64, rounds int) {
	for range rounds {
		for i, x := range state {
			state[i] = math.FMA(x, x, offsets[i%4])
		}
	}
}

func fold(state *[lanes]float64) uint64 {
	sum := uint64(0)
	for _, value := range state {
		sum = bits.RotateLeft64(sum, 7) ^ math.Float64bits(value)
	}
	return sum
}

func mix([]byte) uint64 {
	a, b, c, d := uint64(0x9e3779b97f4a7c15), uint64(0xbf58476d1ce4e5b9), uint64(0x94d049bb133111eb), uint64(1)
	for range mixRounds {
		high, low := bits.Mul64(a^d, b|1)
		a = bits.RotateLeft64(low, 23) + c
		c = high ^ bits.RotateLeft64(c, 41)
		b += a ^ c>>7
		d = d*0xd1342543de82ef95 + 1
	}
	return a ^ b ^ c ^ d
}

// hash potrzebuje bufora wielkości hashSize. Mieści się on w L2 i L3, więc te też są w użyciu.
func hash(data []byte) uint64 {
	for i := range data {
		data[i] = byte(i * 7)
	}
	var sum [sha256.Size]byte
	for range hashRounds {
		sum = sha256.Sum256(data)
		copy(data, sum[:])
		for i := 0; i+8 <= len(data); i += 64 {
			binary.LittleEndian.PutUint64(data[i:], binary.LittleEndian.Uint64(data[i:])*0x9e3779b97f4a7c15+uint64(sum[i%32]))
		}
	}
	return binary.LittleEndian.Uint64(sum[:])
}

// Check szybko sprawdza, czy obliczenia działają na tym procesorze i dwa razy dają to samo.
func Check() error {
	scratch := make([]byte, hashSize)
	for _, kernel := range kernels {
		if kernel.run(scratch) != kernel.run(scratch) {
			return errors.New(kernel.name + ": dwa różne wyniki")
		}
	}
	return nil
}
