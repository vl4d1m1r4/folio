// Package money holds integer minor-unit arithmetic helpers.
package money

// VATFromGross returns the VAT contained in a VAT-inclusive amount:
// round(gross * rate / (10000 + rate)), half away from zero, integers only.
func VATFromGross(grossMinor int64, rateBP int) int64 {
	if rateBP <= 0 || grossMinor == 0 {
		return 0
	}
	num := grossMinor * int64(rateBP)
	den := int64(10000 + rateBP)
	neg := num < 0
	if neg {
		num = -num
	}
	q := (2*num + den) / (2 * den) // floor(num/den + 1/2)
	if neg {
		return -q
	}
	return q
}
