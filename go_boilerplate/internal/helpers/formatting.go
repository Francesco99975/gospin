package helpers

import (
	"errors"
	"fmt"
	"math"
	"math/big"
	"regexp"
	"strings"
	"unicode"

	"golang.org/x/text/currency"
	"golang.org/x/text/language"
	"golang.org/x/text/message"
)

func Capitalize(s string) string {
	if len(s) == 0 {
		return s
	}

	// Convert string to []rune to handle multi-byte UTF-8 characters correctly
	runes := []rune(s)
	first := unicode.ToUpper(runes[0])
	return string(first) + string(runes[1:])
}

func FormatPrice(price float64, curr string) (string, error) {
	if math.IsNaN(price) || math.IsInf(price, 0) {
		return "", fmt.Errorf("invalid price: %v", price)
	}
	p := message.NewPrinter(language.English)
	cur, err := currency.ParseISO(curr)
	if err != nil {
		return "", fmt.Errorf("failed to parse currency: %w", err)
	}
	return p.Sprintf("%v", cur.Amount(price)), nil
}

// Plain decimals only: no exponents, hex, NaN or Inf.
var decimalPattern = regexp.MustCompile(`^[+-]?(\d+(\.\d*)?|\.\d+)$`)

var multipliers = map[byte]int64{
	'K': 1e3, 'k': 1e3,
	'M': 1e6, 'm': 1e6,
	'B': 1e9, 'b': 1e9,
	'T': 1e12, 't': 1e12,
}

// ParseNumberString parses values such as "25K" or "1.5M". Fractions of a unit
// are truncated toward zero.
func ParseNumberString(input string) (int64, error) {
	if len(input) == 0 {
		return 0, errors.New("empty string")
	}

	numStr := input
	multiplier, hasSuffix := multipliers[input[len(input)-1]]
	if hasSuffix {
		numStr = input[:len(input)-1]
	} else {
		multiplier = 1
	}

	if !decimalPattern.MatchString(numStr) {
		return 0, fmt.Errorf("invalid number format: %q", input)
	}

	num, ok := new(big.Rat).SetString(numStr)
	if !ok {
		return 0, fmt.Errorf("invalid number format: %q", input)
	}
	num.Mul(num, new(big.Rat).SetInt64(multiplier))

	result := new(big.Int).Quo(num.Num(), num.Denom())
	if !result.IsInt64() {
		return 0, fmt.Errorf("number out of range: %q", input)
	}
	return result.Int64(), nil
}

// asciiDigits drops everything except 0-9.
func asciiDigits(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, s)
}

// A digit inside parentheses marks an accounting negative; "(US)" does not.
var parenthesized = regexp.MustCompile(`\([^()]*[0-9][^()]*\)`)

// NormalizeFloatStrToIntStr converts an amount to its integer value in cents
// (hundredths). A percentage converts to basis points the same way. It returns
// "" if the input has no digits.
//
// Negatives may be written "-5", "5-" or "(5)". Both 1,234.56 and 1.234,56 are
// accepted:
//   - if '.' and ',' both appear, the last one is the decimal separator;
//   - a separator that appears more than once groups thousands;
//   - a single separator groups thousands only if it looks like it: 1 to 3
//     digits (not starting with 0) before it and exactly 3 after it. So "1,234"
//     is 1234, while "0,500" and "12,5" are decimals. Percentages never group.
//
// Decimals beyond two places are truncated.
func NormalizeFloatStrToIntStr(number string) string {
	first := strings.IndexFunc(number, isASCIIDigit)
	if first < 0 {
		return ""
	}
	last := strings.LastIndexFunc(number, isASCIIDigit)

	trimmed := strings.TrimSpace(number)
	negative := strings.ContainsAny(number[:first], "-\u2212") ||
		strings.HasSuffix(trimmed, "-") ||
		parenthesized.MatchString(number)

	// Keep a leading separator (".5"), but not the dot of "Rs. 500".
	start := first
	if first > 0 && (number[first-1] == '.' || number[first-1] == ',') &&
		(first == 1 || !unicode.IsLetter(rune(number[first-2]))) {
		start--
	}

	// Only digits and separators matter from here on.
	core := strings.Map(func(r rune) rune {
		if isASCIIDigit(r) || r == '.' || r == ',' {
			return r
		}
		return -1
	}, number[start:last+1])

	integer, decimal := core, ""
	if i := strings.LastIndexAny(core, ".,"); i >= 0 {
		before, after := core[:i], core[i+1:]
		other := ","
		if core[i] == ',' {
			other = "."
		}
		repeated := strings.IndexByte(before, core[i]) >= 0
		mixed := strings.Contains(before, other)
		grouping := !strings.Contains(number, "%") && len(after) == 3 &&
			len(before) >= 1 && len(before) <= 3 && before[0] != '0'

		if mixed || (!repeated && !grouping) {
			integer, decimal = before, after
		}
	}

	cents := strings.TrimLeft(asciiDigits(integer)+(decimal + "00")[:2], "0")
	switch {
	case cents == "":
		return "0"
	case negative:
		return "-" + cents
	default:
		return cents
	}
}

func isASCIIDigit(r rune) bool { return r >= '0' && r <= '9' }
