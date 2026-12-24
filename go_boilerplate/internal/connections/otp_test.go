package connections

import (
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestRetentionMap_SingleUse(t *testing.T) {
	rm := NewRetentionMap(time.Minute)
	key := rm.NewOTP().Key

	assert.True(t, rm.VerifyOTP(key))
	assert.False(t, rm.VerifyOTP(key))
	assert.False(t, rm.VerifyOTP("unknown"))
	assert.False(t, rm.VerifyOTP(""))
}

func TestRetentionMap_UniqueKeys(t *testing.T) {
	rm := NewRetentionMap(time.Minute)
	seen := map[string]bool{}
	for range 1000 {
		key := rm.NewOTP().Key
		assert.GreaterOrEqual(t, len(key), 26) // at least 128 bits
		assert.False(t, seen[key])
		seen[key] = true
	}
}

// synctest uses a fake clock, so expiry is exact and instant.
func TestRetentionMap_Expiry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rm := NewRetentionMap(5 * time.Second)
		onTime, late := rm.NewOTP().Key, rm.NewOTP().Key

		time.Sleep(5 * time.Second)
		assert.True(t, rm.VerifyOTP(onTime))

		time.Sleep(time.Nanosecond)
		assert.False(t, rm.VerifyOTP(late))
	})
}

func TestRetentionMap_NewOTPPurgesExpired(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rm := NewRetentionMap(time.Second)
		rm.NewOTP()
		rm.NewOTP()
		time.Sleep(2 * time.Second)

		rm.NewOTP()

		assert.Len(t, rm.otps, 1)
	})
}

func TestRetentionMap_OnlyOneWinner(t *testing.T) {
	rm := NewRetentionMap(time.Minute)
	key := rm.NewOTP().Key
	var wins atomic.Int32
	var wg sync.WaitGroup

	for range 100 {
		wg.Go(func() {
			if rm.VerifyOTP(key) {
				wins.Add(1)
			}
		})
	}
	wg.Wait()

	assert.EqualValues(t, 1, wins.Load())
}
