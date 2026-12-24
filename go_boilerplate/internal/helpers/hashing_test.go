package helpers

import (
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"testing"

	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/bcrypt"
)

func mustHash(t testing.TB, password string) string {
	t.Helper()
	hash, err := BcryptHashPassword(password)
	if err != nil {
		t.Fatalf("BcryptHashPassword: %v", err)
	}
	return hash
}

func TestHashAndCheck(t *testing.T) {
	t.Parallel()
	tests := []struct{ name, password string }{
		{"empty", ""},
		{"simple", "password123"},
		{"spaces", "  padded  "},
		{"symbols", `!@#$%^&*()_+-=[]{};':",./<>?\`},
		{"unicode", "pässwörd-密码-🔐"},
		{"exactly 72 bytes", strings.Repeat("a", 72)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			hash := mustHash(t, tt.password)

			cost, err := bcrypt.Cost([]byte(hash))
			if err != nil {
				t.Fatalf("not a bcrypt hash: %v", err)
			}
			if cost != bcrypt.DefaultCost {
				t.Errorf("cost = %d, want %d", cost, bcrypt.DefaultCost)
			}
			if !BcryptCheckPasswordHash(tt.password, hash) {
				t.Error("correct password rejected")
			}
		})
	}
}

func TestBcryptHashPasswordIsSalted(t *testing.T) {
	t.Parallel()
	a, b := mustHash(t, "same"), mustHash(t, "same")
	if a == b {
		t.Error("identical hashes for the same password")
	}
}

func TestBcryptHashPasswordTooLong(t *testing.T) {
	t.Parallel()
	tests := []struct{ name, password string }{
		{"73 bytes", strings.Repeat("a", 73)},
		// The limit is in bytes: 19 runes here, but 76 bytes.
		{"multibyte", strings.Repeat("🔐", 19)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			hash, err := BcryptHashPassword(tt.password)
			if !errors.Is(err, bcrypt.ErrPasswordTooLong) || hash != "" {
				t.Errorf("got (%q, %v), want ErrPasswordTooLong", hash, err)
			}
		})
	}
}

func TestBcryptCheckPasswordHashRejects(t *testing.T) {
	t.Parallel()
	hash := mustHash(t, "Secret123")

	tests := []struct{ name, password, hash string }{
		{"wrong password", "Secret124", hash},
		{"different case", "secret123", hash},
		{"prefix", "Secret12", hash},
		{"suffix added", "Secret123 ", hash},
		{"empty password", "", hash},
		{"empty hash", "Secret123", ""},
		{"not a hash", "Secret123", "not-a-hash"},
		{"plaintext as hash", "Secret123", "Secret123"},
		{"truncated hash", "Secret123", hash[:len(hash)-1]},
		{"arguments swapped", hash, "Secret123"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if BcryptCheckPasswordHash(tt.password, tt.hash) {
				t.Error("accepted")
			}
		})
	}
}

// BcryptHashPassword rejects more than 72 bytes, but bcrypt's comparison silently
// ignores the extra bytes. Checking should be consistent with hashing.
func TestBcryptCheckPasswordHashRejectsOverlongPassword(t *testing.T) {
	t.Parallel()
	password := strings.Repeat("a", 72)
	if BcryptCheckPasswordHash(password+"extra", mustHash(t, password)) {
		t.Error("password longer than 72 bytes was accepted")
	}
}

func BenchmarkBcryptHashPassword(b *testing.B) {
	for b.Loop() {
		mustHash(b, "benchmark-password")
	}
}

func BenchmarkBcryptCheckPasswordHash(b *testing.B) {
	hash := mustHash(b, "benchmark-password")
	for b.Loop() {
		BcryptCheckPasswordHash("benchmark-password", hash)
	}
}

// --- argon2id ---

// encodeArgon builds a correct hash with chosen parameters.
func encodeArgon(password string, memory, iterations uint32, threads uint8, keyLen uint32) string {
	salt := []byte("0123456789abcdef")
	key := argon2.IDKey([]byte(password), salt, iterations, memory, threads, keyLen)
	b64 := base64.RawStdEncoding
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version,
		memory, iterations, threads, b64.EncodeToString(salt), b64.EncodeToString(key))
}

// safeCheck turns a panic into a test failure instead of aborting the run.
func safeCheck(t testing.TB, password, hash string) (ok bool) {
	t.Helper()
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("CheckPasswordHash(%q) panicked: %v", hash, r)
		}
	}()
	return CheckPasswordHash(password, hash)
}

func mustArgon(t testing.TB, password string) string {
	t.Helper()
	hash, err := HashPassword(password)
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	return hash
}

func TestArgonHashAndCheck(t *testing.T) {
	for name, password := range map[string]string{
		"empty":   "",
		"simple":  "password123",
		"unicode": "pässwörd-密码-🔐",
		"long":    strings.Repeat("a", 4096),
	} {
		t.Run(name, func(t *testing.T) {
			hash := mustArgon(t, password)
			if !CheckPasswordHash(password, hash) {
				t.Error("correct password rejected")
			}
			if CheckPasswordHash(password+"x", hash) {
				t.Error("wrong password accepted")
			}
		})
	}
}

// Unlike bcrypt, every byte of a long password counts.
func TestArgonNoTruncation(t *testing.T) {
	password := strings.Repeat("a", 72)
	if CheckPasswordHash(password+"extra", mustArgon(t, password)) {
		t.Error("extra bytes were ignored")
	}
}

func TestHashPasswordFormat(t *testing.T) {
	hash := mustArgon(t, "secret")
	parts := strings.Split(hash, "$")
	if len(parts) != 6 || !strings.HasPrefix(hash, "$argon2id$v=19$m=65536,t=3,p=2$") {
		t.Fatalf("unexpected format: %s", hash)
	}
	for i, want := range map[int]int{4: 16, 5: 32} {
		b, err := base64.RawStdEncoding.DecodeString(parts[i])
		if err != nil || len(b) != want {
			t.Errorf("part %d: %d bytes (%v), want %d", i, len(b), err, want)
		}
	}
	if hash == mustArgon(t, "secret") {
		t.Error("salt was reused")
	}
}

// Stored hashes must keep working if the defaults change.
func TestCheckPasswordHashUsesStoredParameters(t *testing.T) {
	if !CheckPasswordHash("secret", encodeArgon("secret", 8*1024, 1, 1, 24)) {
		t.Error("hash with other parameters rejected")
	}
}

// Users hashed before the switch to argon2id must still be able to log in.
func TestCheckPasswordHashAcceptsBcrypt(t *testing.T) {
	hash := mustHash(t, "old-password")
	if !CheckPasswordHash("old-password", hash) {
		t.Error("existing bcrypt hash rejected")
	}
	if CheckPasswordHash("wrong", hash) {
		t.Error("wrong password accepted")
	}
}

func TestCheckPasswordHashMalformed(t *testing.T) {
	valid := encodeArgon("secret", 8*1024, 1, 1, 32)
	p := strings.Split(valid, "$")
	with := func(i int, v string) string {
		c := append([]string(nil), p...)
		c[i] = v
		return strings.Join(c, "$")
	}
	for name, hash := range map[string]string{
		"empty":             "",
		"garbage":           "not-a-hash",
		"argon2i":           with(1, "argon2i"),
		"text before":       "x" + valid,
		"extra field":       valid + "$x",
		"old version":       with(2, "v=16"),
		"version no prefix": with(2, "19"),
		"bad params":        with(3, "m=a,t=1,p=1"),
		"params trailing":   with(3, p[3]+"junk"),
		"zero iterations":   with(3, "m=8192,t=0,p=1"),
		"zero parallelism":  with(3, "m=8192,t=1,p=0"),
		"parallelism > 255": with(3, "m=8192,t=1,p=256"),
		"bad salt":          with(4, "!!!"),
		"short salt":        with(4, "YWJj"),
		"bad key":           with(5, "!!!"),
		"empty key":         with(5, ""),
	} {
		t.Run(name, func(t *testing.T) {
			if safeCheck(t, "secret", hash) {
				t.Errorf("accepted %q", hash)
			}
		})
	}
}

// These are correct hashes, but verifying them costs too much or proves too little.
func TestCheckPasswordHashLimits(t *testing.T) {
	for name, hash := range map[string]string{
		"memory over 256 MiB": encodeArgon("secret", 256*1024+1, 1, 4, 32),
		"too many iterations": encodeArgon("secret", 64, 11, 1, 32),
		"4-byte key":          encodeArgon("secret", 8*1024, 1, 1, 4),
	} {
		t.Run(name, func(t *testing.T) {
			if safeCheck(t, "secret", hash) {
				t.Error("accepted")
			}
		})
	}
}

func BenchmarkHashPassword(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		mustArgon(b, "benchmark-password")
	}
}

func BenchmarkCheckPasswordHash(b *testing.B) {
	hash := mustArgon(b, "benchmark-password")
	b.ReportAllocs()
	for b.Loop() {
		CheckPasswordHash("benchmark-password", hash)
	}
}
