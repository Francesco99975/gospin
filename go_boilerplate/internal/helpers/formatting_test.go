// formatting_test.go
package helpers

import (
	"math"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCapitalize(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct{ in, want string }{
		"lowercase":       {"hello", "Hello"},
		"already capital": {"Hello", "Hello"},
		"all caps":        {"HELLO", "HELLO"},
		"rest untouched":  {"goLang", "GoLang"},
		"first word only": {"hello world", "Hello world"},
		"single letter":   {"a", "A"},
		"multibyte":       {"élixir", "Élixir"},
		"leading digit":   {"1abc", "1abc"},
		"leading space":   {" abc", " abc"},
		"no case (CJK)":   {"世界", "世界"},
		"empty":           {"", ""},
	} {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, tc.want, Capitalize(tc.in))
		})
	}
}

// Expected values are literals: building them with the same library calls as the
// code under test would let any formatting mistake pass.
func TestFormatPrice(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		price      float64
		curr, want string
	}{
		"USD":             {1234.56, "USD", "USD 1,234.56"},
		"EUR":             {999.99, "EUR", "EUR 999.99"},
		"JPY no decimals": {5000, "JPY", "JPY 5,000"},
		"negative":        {-123.45, "GBP", "GBP -123.45"},
		"zero":            {0, "USD", "USD 0.00"},
		"large":           {1_234_567.89, "USD", "USD 1,234,567.89"},
		"pads decimals":   {1234.5, "CAD", "CAD 1,234.50"},
		"lowercase code":  {1, "usd", "USD 1.00"},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := FormatPrice(tc.price, tc.curr)
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestFormatPrice_Errors(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		price float64
		curr  string
	}{
		"unknown currency": {100, "XYZ"},
		"empty currency":   {100, ""},
		"too long":         {100, "USDD"},
		"NaN":              {math.NaN(), "USD"},
		"+Inf":             {math.Inf(1), "USD"},
		"-Inf":             {math.Inf(-1), "USD"},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := FormatPrice(tc.price, tc.curr)
			assert.Error(t, err)
			assert.Empty(t, got)
		})
	}
}

func TestParseNumberString(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]int64{
		"100": 100, "123456": 123456, "25K": 25_000, "10k": 10_000,
		"1.5M": 1_500_000, "2m": 2_000_000, "3B": 3_000_000_000, "3b": 3_000_000_000,
		"2.1T": 2_100_000_000_000, "1t": 1_000_000_000_000,
		"0.5M": 500_000, ".5K": 500, "5.K": 5000, "-1.5K": -1500, "+2K": 2000, "0": 0,
		// Values that float64 multiplication gets wrong.
		"4.1M": 4_100_000, "1.001K": 1001,
		// Fractions of a unit are truncated toward zero.
		"12.34": 12, "-12.99": -12,
		"9223372036854775807": math.MaxInt64, "-9223372036854775808": math.MinInt64,
	} {
		got, err := ParseNumberString(in)
		assert.NoError(t, err, "%q", in)
		assert.Equal(t, want, got, "%q", in)
	}
}

func TestParseNumberString_Errors(t *testing.T) {
	t.Parallel()
	for _, in := range []string{
		"", "K", ".", "-", "abc", "100X", " 50 K ", "50 K", "1,000", "1.2.3", "1KK",
		"NaN", "Inf", "-infK", "1e30", "0x1p4", "1/2",
		"9223372036854775808", "10000000T",
	} {
		got, err := ParseNumberString(in)
		assert.Error(t, err, "%q", in)
		assert.Zero(t, got, "%q", in)
	}
}

func TestNormalizeFloatStrToIntStr(t *testing.T) {
	t.Parallel()
	groups := map[string]map[string]string{
		"whole amounts": {
			"100": "10000", "$100": "10000", "$100.00": "10000",
			"0": "0", "007": "700",
		},
		"english": {
			"1,234.56": "123456", "$1,234.56": "123456", "1,234": "123400",
			"1,234,567": "123456700", "$1,234,567.89": "123456789",
			".5": "50", "$.5": "50", "0.05": "5", "0.500": "50",
			"12.5": "1250", "1234.567": "123456", "1,234.567": "123456",
		},
		"european": {
			"1.234,56": "123456", "\u20ac1.234,56": "123456", "1.234": "123400",
			"1.234.567": "123456700", "1.234.567,8": "123456780",
			"12,5": "1250", "0,05": "5", "0,500": "50", ",5": "50",
			"1 234,56": "123456", "1\u00a0234,56 \u20ac": "123456",
			"1'234.56": "123456",
		},
		"negative": {
			"-100": "-10000", "-$1.25": "-125", "$-1.25": "-125",
			"($1,234.56)": "-123456", "(1.234,56 \u20ac)": "-123456",
			"\u22125": "-500", "1.234,56-": "-123456", "-0.00": "0", "(0)": "0",
		},
		"percent": {
			"25%": "2500", "12.5%": "1250", "12,5 %": "1250",
			"100%": "10000", "1.125%": "112", "-5%": "-500",
		},
		"surrounding text": {
			"$ 1,234 . 56 (US)": "123456", " 1 234 , 56 ": "123456",
			"CAD 12.50": "1250", "Rs. 500": "50000", "$5.": "500",
		},
		"no digits": {
			"": "", "$": "", "-": "", "()": "", "abc": "", "\u0661\u0662": "",
		},
	}
	for name, cases := range groups {
		t.Run(name, func(t *testing.T) {
			for in, want := range cases {
				assert.Equal(t, want, NormalizeFloatStrToIntStr(in), "%q", in)
			}
		})
	}
}

// Whatever goes in, the result must be empty or an integer.
func FuzzNormalizeFloatStrToIntStr(f *testing.F) {
	for _, s := range []string{"$1,234.56", "-.5%", "abc.5", "--1", "١٢"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, in string) {
		out := NormalizeFloatStrToIntStr(in)
		if out == "" {
			return
		}
		if _, err := strconv.ParseInt(out, 10, 64); err != nil {
			require.ErrorIs(t, err, strconv.ErrRange, "%q -> %q", in, out)
		}
	})
}

func BenchmarkCapitalize(b *testing.B) {
	for b.Loop() {
		Capitalize("benchmark this string please")
	}
}

func BenchmarkParseNumberString(b *testing.B) {
	for b.Loop() {
		_, _ = ParseNumberString("1.234M")
	}
}

func BenchmarkNormalizeFloatStrToIntStr(b *testing.B) {
	for b.Loop() {
		NormalizeFloatStrToIntStr("$1,234.56 (US)")
	}
}
