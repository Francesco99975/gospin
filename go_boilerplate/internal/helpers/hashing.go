package helpers

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"strings"

	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/bcrypt"
)

func BcryptHashPassword(password string) (string, error) {
	bytes, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	return string(bytes), err
}

func BcryptCheckPasswordHash(password, hash string) bool {
	if len(password) > 72 {
		return false
	}
	err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(password))
	return err == nil
}

const (
	argon2Time    uint32 = 3
	argon2Memory  uint32 = 64 * 1024 // 64 MiB
	argon2Threads uint8  = 2
	argon2KeyLen  uint32 = 32
	saltLength           = 16

	// Limits for stored hashes. Raise these before raising the defaults above.
	maxArgon2Memory uint32 = 256 * 1024 // 256 MiB
	maxArgon2Time   uint32 = 10
	minHashLength          = 16
	maxHashLength          = 64
)

func HashPassword(password string) (string, error) {
	salt := make([]byte, saltLength)

	if _, err := rand.Read(salt); err != nil {
		return "", err
	}

	hash := argon2.IDKey(
		[]byte(password),
		salt,
		argon2Time,
		argon2Memory,
		argon2Threads,
		argon2KeyLen,
	)

	b64 := base64.RawStdEncoding

	encoded := fmt.Sprintf(
		"$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version,
		argon2Memory,
		argon2Time,
		argon2Threads,
		b64.EncodeToString(salt),
		b64.EncodeToString(hash),
	)

	return encoded, nil
}

// CheckPasswordHash verifies argon2id hashes, and older bcrypt ones.
func CheckPasswordHash(password, encodedHash string) bool {
	if strings.HasPrefix(encodedHash, "$2") {
		return BcryptCheckPasswordHash(password, encodedHash)
	}

	parts := strings.Split(encodedHash, "$")

	if len(parts) != 6 || parts[0] != "" || parts[1] != "argon2id" {
		return false
	}

	if parts[2] != fmt.Sprintf("v=%d", argon2.Version) {
		return false
	}

	var memory uint32
	var iterations uint32
	var parallelism uint8

	if _, err := fmt.Sscanf(
		parts[3],
		"m=%d,t=%d,p=%d",
		&memory,
		&iterations,
		&parallelism,
	); err != nil {
		return false
	}

	// Sscanf ignores trailing text, so require the canonical form.
	if parts[3] != fmt.Sprintf("m=%d,t=%d,p=%d", memory, iterations, parallelism) {
		return false
	}
	// argon2.IDKey panics on zero values, and large ones exhaust the server.
	if iterations < 1 || iterations > maxArgon2Time || parallelism < 1 || memory > maxArgon2Memory {
		return false
	}

	b64 := base64.RawStdEncoding

	salt, err := b64.DecodeString(parts[4])
	if err != nil || len(salt) < 8 {
		return false
	}

	hash, err := b64.DecodeString(parts[5])
	if err != nil || len(hash) < minHashLength || len(hash) > maxHashLength {
		return false
	}

	comparisonHash := argon2.IDKey(
		[]byte(password),
		salt,
		iterations,
		memory,
		parallelism,
		uint32(len(hash)),
	)

	return subtle.ConstantTimeCompare(hash, comparisonHash) == 1
}
