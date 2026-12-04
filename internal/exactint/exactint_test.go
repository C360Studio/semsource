package exactint

import (
	"math"
	"testing"
)

// spec: fusion-gateway / Dependents are listed production first, in pages, with no cutoff
// spec: mcp-gateway-contract / code_impact pages every direct dependent, production first
func TestParse(t *testing.T) {
	for _, tc := range []struct {
		token string
		want  int64
		ok    bool
	}{
		// Integers in every JSON form.
		{"0", 0, true},
		{"-0", 0, true},
		{"25", 25, true},
		{"100", 100, true},
		{"1.0", 1, true},
		{"1e2", 100, true},
		{"1E+2", 100, true},
		{"12.50e1", 125, true},
		{"1000e-3", 1, true},
		{"0e999999999", 0, true},
		{" 7 ", 7, true},
		{"9007199254740993", 9007199254740993, true},     // 2^53+1: a float rounds it
		{"9223372036854775807", math.MaxInt64, true},     // max int64
		{"-9223372036854775808", math.MinInt64, true},    // min int64
		{"9.223372036854775807e18", math.MaxInt64, true}, // same, in exponent form
		// Not integers.
		{"100.00000000000000001", 0, false}, // a float reads 100
		{"-1e-324", 0, false},               // a float reads 0
		{"1.5", 0, false},
		{"1e-1", 0, false},
		{"1e-99999", 0, false},
		// Outside int64.
		{"9223372036854775808", 0, false},
		{"-9223372036854775809", 0, false},
		{"1e19", 0, false},
		{"1e999999999", 0, false},
		// Not JSON numbers.
		{`"5"`, 0, false},
		{"null", 0, false},
		{"true", 0, false},
		{"[]", 0, false},
		{"+1", 0, false},
		{"01", 0, false},
		{"1.", 0, false},
		{".5", 0, false},
		{"1e", 0, false},
		{"--1", 0, false},
		{"0x10", 0, false},
		{"", 0, false},
	} {
		got, ok := Parse([]byte(tc.token))
		if got != tc.want || ok != tc.ok {
			t.Errorf("Parse(%q) = %d, %v; want %d, %v", tc.token, got, ok, tc.want, tc.ok)
		}
	}
}
