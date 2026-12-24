package connections

import (
	"crypto/rand"
	"sync"
	"time"
)

type OTP struct {
	Key     string
	Created time.Time
}

type RetentionMap struct {
	mu   sync.Mutex
	ttl  time.Duration
	otps map[string]OTP
}

// NewRetentionMap creates a map whose OTPs expire after ttl.
func NewRetentionMap(ttl time.Duration) *RetentionMap {
	return &RetentionMap{ttl: ttl, otps: make(map[string]OTP)}
}

// NewOTP creates and adds a new OTP, and drops expired ones.
func (rm *RetentionMap) NewOTP() OTP {
	o := OTP{Key: rand.Text(), Created: time.Now()}

	rm.mu.Lock()
	defer rm.mu.Unlock()

	for key, otp := range rm.otps {
		if time.Since(otp.Created) > rm.ttl {
			delete(rm.otps, key)
		}
	}
	rm.otps[o.Key] = o
	return o
}

// VerifyOTP reports whether the OTP exists and has not expired.
// It can be used only once.
func (rm *RetentionMap) VerifyOTP(key string) bool {
	rm.mu.Lock()
	defer rm.mu.Unlock()

	otp, ok := rm.otps[key]
	delete(rm.otps, key)
	return ok && time.Since(otp.Created) <= rm.ttl
}
