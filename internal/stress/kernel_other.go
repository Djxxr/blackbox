//go:build !amd64

package stress

const vectors = false

func squares(state *[lanes]float64, offset *[4]float64, rounds int) {
	plainSquares(state, offset, rounds)
}
