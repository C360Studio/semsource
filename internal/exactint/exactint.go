// Package exactint reads a JSON number token as an exact int64, without the
// float64 round trip encoding/json and the MCP SDK apply to untyped numbers: a
// float reads 100.00000000000000001 as 100, -1e-324 as 0 and 2^53+1 as 2^53.
package exactint

import (
	"strconv"
	"strings"
)

// maxExponentDigits bounds the exponent read: any exponent with more digits
// puts a non-zero value outside int64 or makes it fractional, so the work stays
// bounded for a token like 1e999999999.
const maxExponentDigits = 4

// Parse returns the integer a JSON number token denotes exactly, and false when
// raw is not a JSON number, denotes a non-integer, or lies outside int64. An
// integral token in any JSON form (1, 1.0, 1e2, -0) is accepted, as JSON Schema
// counts it an integer.
func Parse(raw []byte) (int64, bool) {
	s := strings.TrimSpace(string(raw))
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	mant, exp, hasExp := strings.Cut(strings.ToLower(s), "e")
	intPart, frac, hasFrac := strings.Cut(mant, ".")
	if !digitsOnly(intPart) || (len(intPart) > 1 && intPart[0] == '0') ||
		(hasFrac && !digitsOnly(frac)) || (hasExp && !validExponent(exp)) {
		return 0, false
	}
	// value = digits × 10^shift
	digits := strings.TrimLeft(intPart+frac, "0")
	if digits == "" {
		return 0, true // a zero, signed or not
	}
	shift := -len(frac)
	if hasExp {
		e := strings.TrimPrefix(exp, "+")
		eneg := strings.HasPrefix(e, "-")
		e = strings.TrimLeft(strings.TrimPrefix(e, "-"), "0")
		if len(e) > maxExponentDigits {
			return 0, false // non-zero: out of range or fractional
		}
		n, _ := strconv.Atoi("0" + e)
		if eneg {
			n = -n
		}
		shift += n
	}
	for shift < 0 && strings.HasSuffix(digits, "0") {
		digits = digits[:len(digits)-1]
		shift++
	}
	if shift < 0 || len(digits)+shift > 19 {
		return 0, false // fractional, or more digits than any int64
	}
	if neg {
		digits = "-" + digits
	}
	v, err := strconv.ParseInt(digits+strings.Repeat("0", shift), 10, 64)
	if err != nil {
		return 0, false
	}
	return v, true
}

func digitsOnly(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func validExponent(e string) bool {
	if strings.HasPrefix(e, "+") || strings.HasPrefix(e, "-") {
		e = e[1:]
	}
	return digitsOnly(e)
}
