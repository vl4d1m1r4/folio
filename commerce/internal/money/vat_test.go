package money_test

import (
	"testing"

	"folio-commerce/internal/money"
)

func TestVATFromGross(t *testing.T) {
	cases := []struct {
		gross int64
		rate  int
		want  int64
	}{
		{118000, 1800, 18000},
		{100, 1800, 15},
		{1000, 500, 48},
		{0, 1800, 0},
		{5000, 0, 0},
		{-100, 1800, -15},
		// Exact halves (100 % VAT is gross/2) round away from zero.
		{3, 10000, 2},
		{5, 10000, 3},
		{-3, 10000, -2},
		{-5, 10000, -3},
	}
	for _, c := range cases {
		if got := money.VATFromGross(c.gross, c.rate); got != c.want {
			t.Errorf("VATFromGross(%d, %d) = %d, want %d", c.gross, c.rate, got, c.want)
		}
	}
}
