package connections

import (
	"net/http/httptest"
	"testing"

	"github.com/__username__/go_boilerplate/cmd/boot"
	"github.com/stretchr/testify/assert"
)

// Not parallel: changes the configured URL.
func TestCheckOrigin(t *testing.T) {
	t.Cleanup(func() { boot.Environment.URL = appURL })

	for _, tc := range []struct {
		name, app, origin string
		want              bool
	}{
		{"exact", appURL, appURL, true},
		{"trailing slash in config", appURL + "/", appURL, true},
		{"host case", appURL, "https://APP.test", true},
		{"with port", "http://localhost:8080", "http://localhost:8080", true},
		{"wrong port", "http://localhost:8080", "http://localhost:3000", false},
		{"wrong scheme", appURL, "http://app.test", false},
		{"subdomain", appURL, "https://evil.app.test", false},
		{"suffix trick", appURL, "https://app.test.evil.test", false},
		{"missing", appURL, "", false},
		{"null", appURL, "null", false},
		{"malformed", appURL, "://", false},
		{"unconfigured", "", "", false},
	} {
		boot.Environment.URL = tc.app
		r := httptest.NewRequest("GET", "/ws", nil)
		if tc.origin != "" {
			r.Header.Set("Origin", tc.origin)
		}
		assert.Equal(t, tc.want, checkOrigin(r), tc.name)
	}
}

func TestDefaultSettings(t *testing.T) {
	assert.Less(t, defaultPingInterval, defaultPongWait)
	assert.Positive(t, defaultWriteWait)
	assert.LessOrEqual(t, maxClientsPerIP, maxClients)
}
