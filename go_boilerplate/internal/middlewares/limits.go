package middlewares

import (
	"net/http"
	"strings"
	"time"

	"github.com/__username__/go_boilerplate/cmd/boot"
	"github.com/__username__/go_boilerplate/internal/enums"
	"github.com/__username__/go_boilerplate/internal/httperr"
	"github.com/labstack/echo/v4"
	"github.com/labstack/echo/v4/middleware"
)

// At these rates a new request is allowed within a fraction of a second, so
// this is the smallest value Retry-After can express.
const retryAfterSeconds = "1"

// RateLimiter returns a per-IP rate limiting middleware.
//
// The IP comes from c.RealIP(): set echo.IPExtractor on the server, otherwise
// clients can choose their own IP with an X-Forwarded-For header.
func RateLimiter() echo.MiddlewareFunc {
	// Production: 50 req/s per IP, bursts of 80.
	store := middleware.RateLimiterMemoryStoreConfig{Rate: 50, Burst: 80, ExpiresIn: 3 * time.Minute}
	if boot.Environment.GoEnv == enums.Environments.DEVELOPMENT {
		store = middleware.RateLimiterMemoryStoreConfig{Rate: 100, Burst: 200, ExpiresIn: time.Minute}
	}

	return middleware.RateLimiterWithConfig(middleware.RateLimiterConfig{
		Store: middleware.NewRateLimiterMemoryStoreWithConfig(store),
		IdentifierExtractor: func(c echo.Context) (string, error) {
			return c.RealIP(), nil
		},
		// Called only if the identifier cannot be determined.
		ErrorHandler: func(c echo.Context, err error) error {
			return reject(c, http.StatusForbidden, "Request could not be identified", err)
		},
		DenyHandler: func(c echo.Context, _ string, err error) error {
			c.Response().Header().Set("Retry-After", retryAfterSeconds)
			return reject(c, http.StatusTooManyRequests, "Rate limit exceeded", err)
		},
	})
}

// reject answers in the form the client can use: JSON, an HTMX toast, or an
// error page.
func reject(c echo.Context, code int, message string, err error) error {
	if strings.Contains(c.Request().Header.Get(echo.HeaderAccept), echo.MIMEApplicationJSON) {
		body := map[string]string{"error": message}
		if code == http.StatusTooManyRequests {
			body["retryIn"] = retryAfterSeconds
		}
		return c.JSON(code, body)
	}

	herr := httperr.New("request", "RateLimiter", c.Response().Header().Get(echo.HeaderXRequestID))
	if c.Request().Header.Get("HX-Request") == "true" {
		// HTMX does not swap error responses, so send a toast.
		return herr.Handle(c.Response(), code, err)
	}
	return herr.HandleEchoPage(code, err)
}
