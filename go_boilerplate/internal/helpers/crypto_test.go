package helpers

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"testing/iotest"

	"golang.org/x/crypto/chacha20poly1305"
)

// --- test utilities ---

func newKey(t testing.TB) []byte {
	t.Helper()
	key := make([]byte, chacha20poly1305.KeySize)
	if _, err := rand.Read(key); err != nil {
		t.Fatalf("generating key: %v", err)
	}
	return key
}

func mustEncrypt(t testing.TB, plaintext, key []byte) string {
	t.Helper()
	out, err := Encrypt(plaintext, key)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	return out
}

func mustDecode(t testing.TB, s string) []byte {
	t.Helper()
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		t.Fatalf("decoding base64: %v", err)
	}
	return b
}

// safeDecrypt turns a panic into a test failure, so that one bad input
// does not abort the whole test binary.
func safeDecrypt(t testing.TB, ciphertext string, key []byte) (out []byte, err error) {
	t.Helper()
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("panic: %v", r)
			t.Errorf("Decrypt(%q) panicked: %v", ciphertext, r)
		}
	}()
	return Decrypt(ciphertext, key)
}

var invalidKeys = []struct {
	name string
	key  []byte
}{
	{"nil", nil},
	{"empty", []byte{}},
	{"16 bytes", make([]byte, 16)},
	{"31 bytes", make([]byte, 31)},
	{"33 bytes", make([]byte, 33)},
	{"64 bytes", make([]byte, 64)},
}

// --- ComputeFileChecksum ---

func TestComputeFileChecksum(t *testing.T) {
	t.Parallel()

	// Known-answer vectors from the SHA-256 standard examples.
	tests := []struct {
		name string
		data []byte
		want string
	}{
		{"nil", nil, "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"},
		{"empty", []byte{}, "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"},
		{"abc", []byte("abc"), "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"},
		{
			"two blocks",
			[]byte("abcdbcdecdefdefgefghfghighijhijkijkljklmklmnlmnomnopnopq"),
			"248d6a61d20638b8e5c026930c3e6039a33ce45964ff2167f6ecedd419db06c1",
		},
		{
			"one million a",
			bytes.Repeat([]byte("a"), 1_000_000),
			"cdc76e5c9914fb9281a1c7e284d73e67f1809a48a497200e046d39ccc7112cd0",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := ComputeFileChecksum(tt.data); got != tt.want {
				t.Errorf("got %s, want %s", got, tt.want)
			}
		})
	}
}

// --- ParseBase64Key ---

func TestParseBase64Key(t *testing.T) {
	t.Parallel()

	key := bytes.Repeat([]byte{0xfb}, chacha20poly1305.KeySize)
	std := base64.StdEncoding.EncodeToString(key)

	tests := []struct {
		name    string
		input   string
		want    []byte
		wantErr bool
	}{
		{name: "32-byte key", input: std, want: key},
		{name: "trailing newline is ignored", input: std + "\n", want: key},
		{name: "embedded CRLF is ignored", input: std[:10] + "\r\n" + std[10:], want: key},
		// Documents current behaviour: key length is NOT validated here.
		{name: "empty string", input: "", want: []byte{}},
		{name: "short key accepted", input: "aGVsbG8=", want: []byte("hello")},
		{name: "not base64", input: "!!!not-base64!!!", wantErr: true},
		{name: "missing padding", input: strings.TrimRight(std, "="), wantErr: true},
		{name: "URL-safe alphabet", input: base64.URLEncoding.EncodeToString(key), wantErr: true},
		{name: "leading space", input: " " + std, wantErr: true},
		{name: "data after padding", input: std + "AAAA", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := ParseBase64Key(tt.input)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("expected error, got key %x", got)
				}
				if got != nil {
					t.Errorf("expected nil key on error, got %x", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !bytes.Equal(got, tt.want) {
				t.Errorf("got %x, want %x", got, tt.want)
			}
		})
	}
}

// --- Encrypt / Decrypt ---

func TestRoundTrip(t *testing.T) {
	t.Parallel()
	key := newKey(t)

	allBytes := make([]byte, 256)
	for i := range allBytes {
		allBytes[i] = byte(i)
	}

	tests := []struct {
		name      string
		plaintext []byte
	}{
		{"nil", nil},
		{"empty", []byte{}},
		{"single byte", []byte{0}},
		{"text", []byte("hello, world")},
		{"unicode", []byte("héllo 世界 🔐")},
		{"all byte values", allBytes},
		{"63 bytes", bytes.Repeat([]byte("x"), 63)},
		{"64 bytes", bytes.Repeat([]byte("x"), 64)},
		{"65 bytes", bytes.Repeat([]byte("x"), 65)},
		{"1 MiB", bytes.Repeat([]byte{0xab}, 1<<20)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			enc := mustEncrypt(t, tt.plaintext, key)

			wantLen := chacha20poly1305.NonceSizeX + len(tt.plaintext) + chacha20poly1305.Overhead
			if got := len(mustDecode(t, enc)); got != wantLen {
				t.Errorf("decoded length = %d, want %d", got, wantLen)
			}

			dec, err := Decrypt(enc, key)
			if err != nil {
				t.Fatalf("Decrypt: %v", err)
			}
			// bytes.Equal treats nil and empty as equal.
			if !bytes.Equal(dec, tt.plaintext) {
				t.Error("decrypted data differs from plaintext")
			}
		})
	}
}

func TestEncryptDoesNotModifyInputs(t *testing.T) {
	t.Parallel()
	key := newKey(t)
	// Spare capacity catches accidental appends into the caller's buffer.
	plaintext := append(make([]byte, 0, 128), "do not touch"...)
	keyCopy, ptCopy := bytes.Clone(key), bytes.Clone(plaintext)

	mustEncrypt(t, plaintext, key)

	if !bytes.Equal(key, keyCopy) {
		t.Error("key was modified")
	}
	if !bytes.Equal(plaintext, ptCopy) {
		t.Error("plaintext was modified")
	}
}

func TestEncryptUsesFreshNonce(t *testing.T) {
	t.Parallel()
	key := newKey(t)
	seen := make(map[string]bool)

	for range 1000 {
		raw := mustDecode(t, mustEncrypt(t, []byte("same input"), key))
		nonce := string(raw[:chacha20poly1305.NonceSizeX])
		if seen[nonce] {
			t.Fatal("nonce reused")
		}
		seen[nonce] = true
	}
}

func TestEncryptInvalidKey(t *testing.T) {
	t.Parallel()
	for _, tt := range invalidKeys {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			out, err := Encrypt([]byte("data"), tt.key)
			if err == nil {
				t.Fatal("expected error")
			}
			if out != "" {
				t.Errorf("expected empty output, got %q", out)
			}
		})
	}
}

// Not parallel: replaces the global rand.Reader.
func TestEncryptRandomSourceFailure(t *testing.T) {
	key := newKey(t)
	wantErr := errors.New("entropy unavailable")

	original := rand.Reader
	t.Cleanup(func() { rand.Reader = original })
	rand.Reader = iotest.ErrReader(wantErr)

	out, err := Encrypt([]byte("data"), key)
	if !errors.Is(err, wantErr) {
		t.Fatalf("err = %v, want %v", err, wantErr)
	}
	if out != "" {
		t.Errorf("expected empty output, got %q", out)
	}
}

// Pins the wire format, base64(nonce || ciphertext || tag) with no AAD,
// so a refactor cannot silently make stored data unreadable.
func TestDecryptWireFormat(t *testing.T) {
	t.Parallel()
	key := bytes.Repeat([]byte{0x42}, chacha20poly1305.KeySize)
	nonce := bytes.Repeat([]byte{0x24}, chacha20poly1305.NonceSizeX)
	plaintext := []byte("stable format")

	aead, err := chacha20poly1305.NewX(key)
	if err != nil {
		t.Fatal(err)
	}
	raw := aead.Seal(bytes.Clone(nonce), nonce, plaintext, nil)

	got, err := Decrypt(base64.StdEncoding.EncodeToString(raw), key)
	if err != nil {
		t.Fatalf("Decrypt: %v", err)
	}
	if !bytes.Equal(got, plaintext) {
		t.Errorf("got %q, want %q", got, plaintext)
	}
}

func TestDecryptInvalidKey(t *testing.T) {
	t.Parallel()
	enc := mustEncrypt(t, []byte("data"), newKey(t))

	for _, tt := range invalidKeys {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if out, err := Decrypt(enc, tt.key); err == nil || out != nil {
				t.Errorf("got (%q, %v), want (nil, error)", out, err)
			}
		})
	}
}

func TestDecryptWrongKey(t *testing.T) {
	t.Parallel()
	enc := mustEncrypt(t, []byte("secret"), newKey(t))

	if out, err := Decrypt(enc, newKey(t)); err == nil || out != nil {
		t.Errorf("got (%q, %v), want (nil, error)", out, err)
	}
}

func TestDecryptDetectsTampering(t *testing.T) {
	t.Parallel()
	key := newKey(t)
	raw := mustDecode(t, mustEncrypt(t, []byte("authenticated message"), key))

	// Covers every byte of the nonce, ciphertext and tag.
	for i := range raw {
		tampered := bytes.Clone(raw)
		tampered[i] ^= 0x01
		if _, err := Decrypt(base64.StdEncoding.EncodeToString(tampered), key); err == nil {
			t.Errorf("flipped byte %d was not detected", i)
		}
	}

	extended := append(bytes.Clone(raw), 0)
	if _, err := Decrypt(base64.StdEncoding.EncodeToString(extended), key); err == nil {
		t.Error("appended byte was not detected")
	}
}

func TestDecryptInvalidBase64(t *testing.T) {
	t.Parallel()
	key := newKey(t)

	for _, input := range []string{"!!!", "abc", "ab=c", "-_-_"} {
		if out, err := Decrypt(input, key); err == nil || out != nil {
			t.Errorf("Decrypt(%q) = (%q, %v), want (nil, error)", input, out, err)
		}
	}
}

// Every truncation of a valid message must return an error, never panic.
func TestDecryptTruncated(t *testing.T) {
	t.Parallel()
	key := newKey(t)
	raw := mustDecode(t, mustEncrypt(t, []byte("some plaintext"), key))

	for n := range len(raw) {
		t.Run(fmt.Sprintf("%d bytes", n), func(t *testing.T) {
			out, err := safeDecrypt(t, base64.StdEncoding.EncodeToString(raw[:n]), key)
			if err == nil || out != nil {
				t.Errorf("got (%q, %v), want (nil, error)", out, err)
			}
		})
	}
}

func TestConcurrentUse(t *testing.T) {
	t.Parallel()
	key := newKey(t)
	var wg sync.WaitGroup

	for i := range 50 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			want := []byte(fmt.Sprintf("message %d", i))
			enc, err := Encrypt(want, key)
			if err != nil {
				t.Errorf("Encrypt: %v", err)
				return
			}
			got, err := Decrypt(enc, key)
			if err != nil || !bytes.Equal(got, want) {
				t.Errorf("Decrypt = (%q, %v), want %q", got, err, want)
			}
		}()
	}
	wg.Wait()
}

// --- fuzzing ---

func FuzzRoundTrip(f *testing.F) {
	key := newKey(f)
	f.Add([]byte(""))
	f.Add([]byte("hello"))

	f.Fuzz(func(t *testing.T, plaintext []byte) {
		got, err := Decrypt(mustEncrypt(t, plaintext, key), key)
		if err != nil {
			t.Fatalf("Decrypt: %v", err)
		}
		if !bytes.Equal(got, plaintext) {
			t.Fatal("round trip mismatch")
		}
	})
}

func FuzzDecryptArbitraryInput(f *testing.F) {
	key := newKey(f)
	f.Add("")
	f.Add("AAAA")
	f.Add("not base64")
	f.Add(base64.StdEncoding.EncodeToString(make([]byte, 64)))

	f.Fuzz(func(t *testing.T, input string) {
		if _, err := safeDecrypt(t, input, key); err == nil {
			t.Errorf("forged input %q was accepted", input)
		}
	})
}

// --- benchmarks ---

func BenchmarkEncrypt(b *testing.B) {
	key, data := newKey(b), make([]byte, 64<<10)
	b.SetBytes(int64(len(data)))
	for b.Loop() {
		mustEncrypt(b, data, key)
	}
}

func BenchmarkDecrypt(b *testing.B) {
	key, data := newKey(b), make([]byte, 64<<10)
	enc := mustEncrypt(b, data, key)
	b.SetBytes(int64(len(data)))
	for b.Loop() {
		if _, err := Decrypt(enc, key); err != nil {
			b.Fatal(err)
		}
	}
}
