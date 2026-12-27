package stress

func cpuid(leaf, sub uint32) (a, b, c, d uint32)

func xgetbv() uint32

//go:noescape
func squares(state *[lanes]float64, offset *[4]float64, rounds int)

// vectors says whether the processor and system know AVX with FMA. Without them a slower version in Go runs.
var vectors = func() bool {
	const fma, saved, avx, both = 1 << 12, 1 << 27, 1 << 28, 6
	_, _, features, _ := cpuid(1, 0)
	return features&(fma|saved|avx) == fma|saved|avx && xgetbv()&both == both
}()
