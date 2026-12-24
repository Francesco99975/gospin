package helpers

import (
	"errors"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// Letters, digits and dashes, starting with a letter.
var safeMRN = regexp.MustCompile(`^[A-Z][A-Z0-9-]*$`)

func mustMRN(t testing.TB, id uuid.UUID, width int) string {
	t.Helper()
	m, err := DeriveMRN(id, width, "PT-")
	if err != nil {
		t.Fatalf("DeriveMRN: %v", err)
	}
	return m
}

func TestDeriveMRN_Format(t *testing.T) {
	id := uuid.Must(uuid.NewV7())
	for width := 1; width <= 12; width++ {
		m := mustMRN(t, id, width)
		if len(m) != len("PT-")+8+1+width+1 {
			t.Errorf("width %d: bad length %q", width, m)
		}
		if m != mustMRN(t, id, width) {
			t.Error("not deterministic")
		}
		if got, ok := NormalizeMRN(m, "PT-"); !ok || got != m {
			t.Errorf("own output not canonical: %q -> %q", m, got)
		}
	}
}

func TestDeriveMRN_URLAndSelectorSafe(t *testing.T) {
	for range 10_000 {
		m := mustMRN(t, uuid.Must(uuid.NewV7()), DefaultRandChars)
		if !safeMRN.MatchString(m) {
			t.Fatalf("unsafe characters: %q", m)
		}
		if url.PathEscape(m) != m || url.QueryEscape(m) != m {
			t.Fatalf("needs URL escaping: %q", m)
		}
	}
}

func TestDeriveMRN_InvalidArguments(t *testing.T) {
	for _, w := range []int{-1, 0, 13} {
		if _, err := DeriveMRN(uuid.Nil, w, "PT-"); !errors.Is(err, ErrInvalidRandChars) {
			t.Errorf("width %d: err = %v", w, err)
		}
	}
	for _, p := range []string{"", "PT", "pt-", "1P-", "P T-", "PT/", "PT%-", "PT#-", "P-T-"} {
		if _, err := DeriveMRN(uuid.Nil, 3, p); !errors.Is(err, ErrInvalidPrefix) {
			t.Errorf("prefix %q: err = %v", p, err)
		}
	}
}

func TestDeriveMRN_SortsByTime(t *testing.T) {
	var got []string
	for i := range 100 {
		var id uuid.UUID
		id[4] = byte(i) // advances the timestamp by 256 ms per step
		got = append(got, mustMRN(t, id, 3))
	}
	if !slices.IsSorted(got) {
		t.Error("MRNs are not in time order")
	}
}

func TestNormalizeMRN_Input(t *testing.T) {
	m := mustMRN(t, uuid.Nil, 3) // all zeros
	aliased := " " + strings.ToLower(strings.ReplaceAll(m, "0", "o")) + "\n"
	if got, ok := NormalizeMRN(aliased, "PT-"); !ok || got != m {
		t.Errorf("NormalizeMRN(%q) = (%q, %v), want %q", aliased, got, ok, m)
	}

	for _, bad := range []string{
		"", "PT-", m[3:], "XX-" + m[3:],
		strings.Replace(m, "-0", "-U", 1), m[:11] + m[12:], "PT-00000000-" + strings.Repeat("0", 14),
	} {
		if VerifyMRN(bad, "PT-") {
			t.Errorf("accepted %q", bad)
		}
	}
}

// Exhaustive over positions, at minimum and maximum width.
func TestVerifyMRN_DetectsTypos(t *testing.T) {
	for _, width := range []int{1, 3, 12} {
		for range 50 {
			m := mustMRN(t, uuid.Must(uuid.NewV7()), width)
			var positions []int
			for i := 3; i < len(m); i++ {
				if m[i] != '-' {
					positions = append(positions, i)
				}
			}
			for _, i := range positions {
				for _, c := range []byte(alphabet) {
					b := []byte(m)
					b[i] = c
					if c != m[i] && VerifyMRN(string(b), "PT-") {
						t.Fatalf("substitution accepted: %s -> %s", m, b)
					}
				}
				for _, j := range positions {
					b := []byte(m)
					b[i], b[j] = b[j], b[i]
					if string(b) != m && VerifyMRN(string(b), "PT-") {
						t.Fatalf("swap accepted: %s -> %s", m, b)
					}
				}
			}
		}
	}
}

func FuzzNormalizeMRN(f *testing.F) {
	f.Add("PT-00000000-0000")
	f.Add("pt-oooooooo-ilo0")
	f.Fuzz(func(t *testing.T, in string) {
		got, ok := NormalizeMRN(in, "PT-")
		if !ok {
			return
		}
		if !safeMRN.MatchString(got) {
			t.Fatalf("unsafe canonical form %q", got)
		}
		if again, ok := NormalizeMRN(got, "PT-"); !ok || again != got {
			t.Fatalf("not idempotent: %q -> %q", got, again)
		}
	})
}
