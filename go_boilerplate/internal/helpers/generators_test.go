// generators_test.go
package helpers

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/__username__/go_boilerplate/internal/enums"
	"github.com/google/uuid"
	"golang.org/x/crypto/blake2b"
)

var (
	errCollision = errors.New("collision")
	errFatal     = errors.New("database down")
)

func isCollisionErr(err error) bool { return errors.Is(err, errCollision) }

// failUUIDRandom makes the uuid package's random source fail.
// Tests using it must not call t.Parallel: the source is global.
func failUUIDRandom(t *testing.T) error {
	t.Helper()
	want := errors.New("entropy unavailable")
	uuid.SetRand(iotest.ErrReader(want))
	t.Cleanup(func() { uuid.SetRand(nil) })
	return want
}

// --- retry wrappers ---

func TestGenerateProofUUID(t *testing.T) {
	variants := []struct {
		name    string
		version uuid.Version
		gen     func(func(error) bool, func(uuid.UUID) error) (uuid.UUID, error)
	}{
		{"v4", 4, GenerateProofUUIDV4},
		{"v7", 7, GenerateProofUUIDV7},
	}
	cases := []struct {
		name      string
		results   []error // returned by successive attempts
		wantErr   error
		exhausted bool
	}{
		{name: "first try", results: []error{nil}},
		{name: "one collision", results: []error{errCollision, nil}},
		{name: "two collisions", results: []error{errCollision, errCollision, nil}},
		{name: "exhausted", results: []error{errCollision, errCollision, errCollision}, exhausted: true},
		{name: "fatal", results: []error{errFatal}, wantErr: errFatal},
		{name: "fatal after collision", results: []error{errCollision, errFatal}, wantErr: errFatal},
	}

	for _, v := range variants {
		for _, tc := range cases {
			t.Run(v.name+"/"+tc.name, func(t *testing.T) {
				var tried []uuid.UUID
				id, err := v.gen(isCollisionErr, func(id uuid.UUID) error {
					if len(tried) == len(tc.results) {
						t.Fatal("too many attempts")
					}
					if id.Version() != v.version || id.Variant() != uuid.RFC4122 {
						t.Errorf("bad uuid %s", id)
					}
					if slices.Contains(tried, id) {
						t.Error("uuid reused on retry")
					}
					tried = append(tried, id)
					return tc.results[len(tried)-1]
				})

				if len(tried) != len(tc.results) {
					t.Errorf("attempts = %d, want %d", len(tried), len(tc.results))
				}
				switch {
				case tc.wantErr != nil:
					if !errors.Is(err, tc.wantErr) || id != uuid.Nil {
						t.Errorf("got (%s, %v), want (nil uuid, %v)", id, err, tc.wantErr)
					}
				case tc.exhausted:
					if err == nil || id != uuid.Nil || !strings.Contains(err.Error(), "after 3 attempts") {
						t.Errorf("got (%s, %v), want exhaustion", id, err)
					}
				default:
					if err != nil || id != tried[len(tried)-1] {
						t.Errorf("got (%s, %v), want last attempted uuid", id, err)
					}
				}
			})
		}
	}
}

func TestGenerateProofUUIDV7_RandomFailure(t *testing.T) {
	want := failUUIDRandom(t)
	id, err := GenerateProofUUIDV7(isCollisionErr, func(uuid.UUID) error {
		t.Error("attempt must not run")
		return nil
	})
	if !errors.Is(err, want) || id != uuid.Nil {
		t.Errorf("got (%s, %v)", id, err)
	}
}

// --- UUIDv7 + MRN ---

func TestGenerateProofUUIDv7WithMRN(t *testing.T) {
	errUUID := errors.New("uuid taken")
	errMRN := errors.New("mrn taken")
	classify := func(err error) enums.CollisionKind {
		switch {
		case errors.Is(err, errUUID):
			return enums.UUIDCollision
		case errors.Is(err, errMRN):
			return enums.MRNCollision
		}
		var other enums.CollisionKind = -1
		return other
	}

	cases := []struct {
		name    string
		results []error
		widths  []int // MRN width expected on each attempt
		wantErr error
		fail    bool
	}{
		{name: "first try", results: []error{nil}, widths: []int{3}},
		{name: "uuid collision keeps width", results: []error{errUUID, nil}, widths: []int{3, 3}},
		{name: "mrn collision widens", results: []error{errMRN, errMRN, nil}, widths: []int{3, 4, 5}},
		{name: "mixed", results: []error{errMRN, errUUID, nil}, widths: []int{3, 4, 4}},
		{name: "exhausted", results: []error{errMRN, errMRN, errMRN, errMRN, errMRN}, widths: []int{3, 4, 5, 6, 7}, fail: true},
		{name: "fatal", results: []error{errFatal}, widths: []int{3}, wantErr: errFatal, fail: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var ids []uuid.UUID
			var mrns []string
			id, mrn, err := GenerateProofUUIDv7WithMRN(classify, func(id uuid.UUID, mrn string) error {
				n := len(ids)
				if n == len(tc.results) {
					t.Fatal("too many attempts")
				}
				if id.Version() != 7 {
					t.Errorf("version = %d", id.Version())
				}
				if slices.Contains(ids, id) {
					t.Error("uuid reused on retry")
				}
				// Assumes DeriveMRN is deterministic.
				want, derr := DeriveMRN(id, tc.widths[n], "PT-")
				if derr != nil || mrn != want || !VerifyMRN(mrn, "PT-") {
					t.Errorf("attempt %d: mrn %q, want %q (%v)", n, mrn, want, derr)
				}
				ids, mrns = append(ids, id), append(mrns, mrn)
				return tc.results[n]
			})

			if len(ids) != len(tc.results) {
				t.Fatalf("attempts = %d, want %d", len(ids), len(tc.results))
			}
			if tc.fail {
				if err == nil || id != uuid.Nil || mrn != "" {
					t.Errorf("got (%s, %q, %v), want failure", id, mrn, err)
				}
				if tc.wantErr != nil && !errors.Is(err, tc.wantErr) {
					t.Errorf("err = %v, want %v", err, tc.wantErr)
				}
				return
			}
			if err != nil || id != ids[len(ids)-1] || mrn != mrns[len(mrns)-1] {
				t.Errorf("got (%s, %q, %v), want last attempt", id, mrn, err)
			}
		})
	}
}

func TestGenerateProofUUIDv7WithMRN_RandomFailure(t *testing.T) {
	want := failUUIDRandom(t)
	id, mrn, err := GenerateProofUUIDv7WithMRN(nil, nil)
	if !errors.Is(err, want) || id != uuid.Nil || mrn != "" {
		t.Errorf("got (%s, %q, %v)", id, mrn, err)
	}
}

// --- bulk ---

func TestGenerateProofBulkUUIDV4_Sizes(t *testing.T) {
	for _, n := range []int{-1, 0, 1, 2, 100, 101} {
		calls := 0
		ids, err := GenerateProofBulkUUIDV4(n, isCollisionErr, func([]uuid.UUID) error { calls++; return nil })
		if n < 1 || n > 100 {
			if err == nil || ids != nil || calls != 0 {
				t.Errorf("n=%d: got (%d ids, %v, %d calls), want rejection", n, len(ids), err, calls)
			}
			continue
		}
		if err != nil || len(ids) != n || calls != 1 {
			t.Errorf("n=%d: got (%d ids, %v, %d calls)", n, len(ids), err, calls)
		}
		seen := map[uuid.UUID]bool{}
		for _, id := range ids {
			if id.Version() != 4 || seen[id] {
				t.Errorf("n=%d: bad or duplicate id %s", n, id)
			}
			seen[id] = true
		}
	}
}

func TestGenerateProofBulkUUIDV4_Errors(t *testing.T) {
	for _, tc := range []struct {
		name  string
		err   error
		calls int
	}{{"exhausted", errCollision, 3}, {"fatal", errFatal, 1}} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			ids, err := GenerateProofBulkUUIDV4(3, isCollisionErr, func([]uuid.UUID) error { calls++; return tc.err })
			if err == nil || ids != nil || calls != tc.calls {
				t.Errorf("got (%v, %v, %d calls)", ids, err, calls)
			}
		})
	}
}

// Retrying a collision with the same ids can never succeed.
func TestGenerateProofBulkUUIDV4_RegeneratesOnCollision(t *testing.T) {
	var batches [][]uuid.UUID
	_, err := GenerateProofBulkUUIDV4(3, isCollisionErr, func(ids []uuid.UUID) error {
		batches = append(batches, slices.Clone(ids))
		if len(batches) == 1 {
			return errCollision
		}
		return nil
	})
	if err != nil || len(batches) != 2 {
		t.Fatalf("err = %v, attempts = %d", err, len(batches))
	}
	if slices.Equal(batches[0], batches[1]) {
		t.Error("retry reused the colliding ids")
	}
}

// --- GenerateUniqueID ---

// Pins the derivation: first 8 bytes of SHA-256(uuid), big endian.
func TestGenerateUniqueID_Derivation(t *testing.T) {
	seed := []byte("0123456789abcdef")
	uuid.SetRand(strings.NewReader(string(seed)))
	t.Cleanup(func() { uuid.SetRand(nil) })

	u, err := uuid.NewRandomFromReader(strings.NewReader(string(seed)))
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(u[:])
	want := uint(binary.BigEndian.Uint64(sum[:8]))

	if got := GenerateUniqueID(); got != want {
		t.Errorf("got %d, want %d", got, want)
	}
}

func TestGenerateUniqueID_Uniqueness(t *testing.T) {
	n := 500_000
	if testing.Short() {
		n = 10_000
	}
	seen := make(map[uint]struct{}, n)
	for range n {
		id := GenerateUniqueID()
		if _, dup := seen[id]; dup {
			t.Fatalf("collision: %d", id)
		}
		seen[id] = struct{}{}
	}
}

// --- random strings ---

const (
	base54Chars   = "abcdefghkmnpqrstuvwxyzABCDEFGHJKMNPQRSTUVWXYZ123456789"
	codeChars     = "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	passwordChars = "abcdefghkmnpqrstuvwxyzABCDEFGHKMNPQRSTUVWXYZ12356789!@#$&"
)

// checkUniform runs a chi-square test. The limit is set far out in the tail,
// so a correct generator should practically never fail.
func checkUniform(t *testing.T, sample, charset string, limit float64) {
	t.Helper()
	counts := map[rune]int{}
	for _, r := range sample {
		if !strings.ContainsRune(charset, r) {
			t.Fatalf("unexpected character %q", r)
		}
		counts[r]++
	}
	expected := float64(len(sample)) / float64(len(charset))
	chi := 0.0
	for _, r := range charset {
		d := float64(counts[r]) - expected
		chi += d * d / expected
	}
	if chi > limit {
		t.Errorf("distribution is biased: chi-square %.1f > %.0f", chi, limit)
	}
}

func TestRandomStringGenerators(t *testing.T) {
	for _, g := range []struct {
		name, charset string
		gen           func(int) (string, error)
		limit         float64
	}{
		{"base54", base54Chars, GenerateBase54Token, 140},
		{"secureCode", codeChars, generateSecureCode, 110},
		{"password", passwordChars, GenerateSecurePassword, 145},
	} {
		t.Run(g.name, func(t *testing.T) {
			for _, n := range []int{1, 10, 64, 1024} {
				s, err := g.gen(n)
				if err != nil || len(s) != n || strings.Trim(s, g.charset) != "" {
					t.Errorf("length %d: got (%q, %v)", n, s, err)
				}
			}
			a, _ := g.gen(32)
			b, _ := g.gen(32)
			if a == b {
				t.Error("two calls returned the same string")
			}
			sample, err := g.gen(200_000)
			if err != nil {
				t.Fatal(err)
			}
			checkUniform(t, sample, g.charset, g.limit)
		})
	}
}

func TestGenerateSecurePassword_InvalidLength(t *testing.T) {
	for _, n := range []int{0, -1} {
		if s, err := GenerateSecurePassword(n); err == nil || s != "" {
			t.Errorf("length %d: got (%q, %v)", n, s, err)
		}
	}
}

func TestGenerateBase54Token_Lengths(t *testing.T) {
	if s, err := GenerateBase54Token(0); err != nil || s != "" {
		t.Errorf("zero: got (%q, %v)", s, err)
	}
	t.Run("negative returns error", func(t *testing.T) {
		defer func() {
			if r := recover(); r != nil {
				t.Errorf("panicked: %v", r)
			}
		}()
		if _, err := GenerateBase54Token(-1); err == nil {
			t.Error("expected error")
		}
	})
}

// --- backup codes ---

func TestGenerateBackupCodes(t *testing.T) {
	for _, n := range []int{0, 4, 5, 8, 10, 12, 13} {
		in := make([]uuid.UUID, n)
		for i := range in {
			in[i] = uuid.New()
		}
		got, err := GenerateBackupCodes(in)
		if n < 5 || n > 12 {
			if err == nil || got != nil {
				t.Errorf("n=%d: want rejection, got (%v, %v)", n, got, err)
			}
			continue
		}
		if err != nil {
			t.Fatalf("n=%d: %v", n, err)
		}
		if !slices.Equal(got.IDs, in) || len(got.Plain) != n || len(got.Hashed) != n {
			t.Fatalf("n=%d: mismatched result", n)
		}
		seen := map[string]bool{}
		for i, p := range got.Plain {
			sum := blake2b.Sum512([]byte(p))
			if len(p) != 10 || strings.Trim(p, codeChars) != "" || seen[p] {
				t.Errorf("bad or duplicate code %q", p)
			}
			if got.Hashed[i] != hex.EncodeToString(sum[:]) {
				t.Errorf("hash %d does not match its code", i)
			}
			seen[p] = true
		}
		original := got.IDs[0]
		in[0] = uuid.Nil
		if got.IDs[0] != original {
			t.Error("IDs alias the input slice")
		}
	}
}

func TestFormatCode(t *testing.T) {
	for in, want := range map[string]string{
		"":             "",
		"A":            "A",
		"ABCD":         "ABCD",
		"ABCDE":        "ABCD-E",
		"ABCDEFGH":     "ABCD-EFGH",
		"ABCDEFGHIJ":   "ABCD-EFGH-IJ",
		"ABCDEFGHIJKL": "ABCD-EFGH-IJKL",
	} {
		if got := FormatCode(in); got != want {
			t.Errorf("FormatCode(%q) = %q, want %q", in, got, want)
		}
	}
}

// --- benchmarks ---

func BenchmarkGenerateUniqueID(b *testing.B) {
	for b.Loop() {
		GenerateUniqueID()
	}
}

func BenchmarkGenerateBackupCodes(b *testing.B) {
	ids := make([]uuid.UUID, 10)
	for b.Loop() {
		if _, err := GenerateBackupCodes(ids); err != nil {
			b.Fatal(err)
		}
	}
}
