// security_test.go
package helpers

import (
	"bytes"
	"encoding/base64"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
	"testing/iotest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	nonceBytes = 16
	nonceChars = 24 // base64 of 16 bytes, including "=="
)

func decodeNonce(t *testing.T, nonce string) []byte {
	t.Helper()
	require.Len(t, nonce, nonceChars)
	decoded, err := base64.StdEncoding.Strict().DecodeString(nonce)
	require.NoError(t, err)
	require.Len(t, decoded, nonceBytes)
	return decoded
}

func TestGenerateNonce_Format(t *testing.T) {
	t.Parallel()
	nonce, err := GenerateNonce()
	require.NoError(t, err)
	decodeNonce(t, nonce)
	assert.True(t, strings.HasSuffix(nonce, "=="))
}

// A smoke test for stuck bytes or bits, not a proof of randomness.
func TestGenerateNonce_EveryBitVaries(t *testing.T) {
	t.Parallel()
	var sawOne, sawZero [nonceBytes]byte

	for range 1000 {
		nonce, err := GenerateNonce()
		require.NoError(t, err)
		for i, b := range decodeNonce(t, nonce) {
			sawOne[i] |= b
			sawZero[i] |= ^b
		}
	}

	all := bytes.Repeat([]byte{0xff}, nonceBytes)
	assert.Equal(t, all, sawOne[:], "some bit was never 1")
	assert.Equal(t, all, sawZero[:], "some bit was never 0")
}

func TestGenerateNonce_ConcurrentUniqueness(t *testing.T) {
	t.Parallel()
	const goroutines, calls = 100, 1000

	var (
		wg   sync.WaitGroup
		mu   sync.Mutex
		seen = make(map[string]struct{}, goroutines*calls)
	)
	for range goroutines {
		wg.Go(func() {
			for range calls {
				nonce, err := GenerateNonce()
				if !assert.NoError(t, err) {
					return
				}
				mu.Lock()
				seen[nonce] = struct{}{}
				mu.Unlock()
			}
		})
	}
	wg.Wait()

	assert.Len(t, seen, goroutines*calls)
}

func TestGenerateNonceWithReader(t *testing.T) {
	t.Parallel()
	input := []byte("0123456789abcdef")
	want := base64.StdEncoding.EncodeToString(input)

	tests := []struct {
		name    string
		reader  io.Reader
		want    string
		wantErr error
	}{
		{name: "exact input", reader: bytes.NewReader(input), want: want},
		{name: "one byte per read", reader: iotest.OneByteReader(bytes.NewReader(input)), want: want},
		{name: "data with EOF", reader: iotest.DataErrReader(bytes.NewReader(input)), want: want},
		{name: "empty", reader: bytes.NewReader(nil), wantErr: io.EOF},
		{name: "short", reader: bytes.NewReader(input[:15]), wantErr: io.ErrUnexpectedEOF},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := generateNonceWithReader(tt.reader)
			assert.ErrorIs(t, err, tt.wantErr)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestGenerateNonceWithReader_PropagatesError(t *testing.T) {
	t.Parallel()
	sentinel := errors.New("mock read error")

	got, err := generateNonceWithReader(iotest.ErrReader(sentinel))

	assert.ErrorIs(t, err, sentinel)
	assert.Empty(t, got)
}

func TestGenerateNonceWithReader_ConsumesExactly16Bytes(t *testing.T) {
	t.Parallel()
	r := bytes.NewReader(make([]byte, 40))
	_, err := generateNonceWithReader(r)
	require.NoError(t, err)
	assert.Equal(t, 40-nonceBytes, r.Len())
}

func BenchmarkGenerateNonce(b *testing.B) {
	b.Run("Single", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if _, err := GenerateNonce(); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("Parallel", func(b *testing.B) {
		b.ReportAllocs()
		b.RunParallel(func(pb *testing.PB) {
			for pb.Next() {
				_, _ = GenerateNonce()
			}
		})
	})
}
