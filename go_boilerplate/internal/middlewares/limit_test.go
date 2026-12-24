package middlewares

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/__username__/go_boilerplate/cmd/boot"
	"github.com/__username__/go_boilerplate/internal/enums"
	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Tests change the global environment, so none of them call t.Parallel.
func newServer(t *testing.T, env enums.Environment) *echo.Echo {
	t.Helper()
	old := boot.Environment.GoEnv
	boot.Environment.GoEnv = env
	t.Cleanup(func() { boot.Environment.GoEnv = old })

	e := echo.New()
	e.IPExtractor = echo.ExtractIPFromXFFHeader() // as in production, behind a proxy
	e.Use(RateLimiter())
	e.GET("/", func(c echo.Context) error { return c.String(http.StatusOK, "ok") })
	return e
}

func get(e *echo.Echo, ip string, headers map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = ip + ":5678"
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	return rec
}

// exhaust sends requests without pausing until one is denied. It returns that
// response and the number allowed first.
func exhaust(t *testing.T, e *echo.Echo, ip string, headers map[string]string) (*httptest.ResponseRecorder, int) {
	t.Helper()
	for allowed := range 1000 {
		if rec := get(e, ip, headers); rec.Code != http.StatusOK {
			return rec, allowed
		}
	}
	t.Fatal("never limited")
	return nil, 0
}

var jsonClient = map[string]string{"Accept": "application/json"}

func TestRateLimiter_Limits(t *testing.T) {
	for _, tc := range []struct {
		env   enums.Environment
		burst int
	}{
		{enums.Environments.PRODUCTION, 80},
		{enums.Environments.DEVELOPMENT, 200},
		{"staging", 80}, // anything unknown gets the strict limits
	} {
		t.Run(string(tc.env), func(t *testing.T) {
			rec, allowed := exhaust(t, newServer(t, tc.env), "203.0.113.1", jsonClient)

			assert.Equal(t, http.StatusTooManyRequests, rec.Code)
			// Some tokens refill while the loop runs, so allow a margin.
			assert.GreaterOrEqual(t, allowed, tc.burst)
			assert.Less(t, allowed, tc.burst+60)
		})
	}
}

func TestRateLimiter_JSONResponse(t *testing.T) {
	rec, _ := exhaust(t, newServer(t, enums.Environments.PRODUCTION), "203.0.113.1", jsonClient)

	assert.Equal(t, "1", rec.Header().Get("Retry-After"))
	var body map[string]string
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	assert.Equal(t, map[string]string{"error": "Rate limit exceeded", "retryIn": "1"}, body)
}

func TestRateLimiter_HTMLResponses(t *testing.T) {
	for name, headers := range map[string]map[string]string{
		"browser": {"Accept": "text/html"},
		"htmx":    {"Accept": "text/html", "HX-Request": "true"},
	} {
		t.Run(name, func(t *testing.T) {
			rec, _ := exhaust(t, newServer(t, enums.Environments.PRODUCTION), "203.0.113.1", headers)

			assert.Equal(t, http.StatusTooManyRequests, rec.Code)
			assert.Equal(t, "1", rec.Header().Get("Retry-After"))
			assert.Equal(t, name == "htmx", rec.Header().Get("HX-Trigger") != "", "toast")
		})
	}
}

func TestRateLimiter_PerIP(t *testing.T) {
	e := newServer(t, enums.Environments.PRODUCTION)
	exhaust(t, e, "203.0.113.1", jsonClient)

	assert.Equal(t, http.StatusOK, get(e, "203.0.113.2", jsonClient).Code)
}

func TestRateLimiter_Recovers(t *testing.T) {
	e := newServer(t, enums.Environments.PRODUCTION)
	exhaust(t, e, "203.0.113.1", jsonClient)
	time.Sleep(100 * time.Millisecond)

	assert.Equal(t, http.StatusOK, get(e, "203.0.113.1", jsonClient).Code)
}

// A new fake X-Forwarded-For on each request must not reset the limit.
func TestRateLimiter_SpoofedHeader(t *testing.T) {
	e := newServer(t, enums.Environments.PRODUCTION)

	for i := range 1000 {
		spoofed := map[string]string{"X-Forwarded-For": fmt.Sprintf("198.51.%d.%d", i/250, i%250)}
		if get(e, "203.0.113.1", spoofed).Code == http.StatusTooManyRequests {
			return
		}
	}
	t.Fatal("limit bypassed with X-Forwarded-For")
}
