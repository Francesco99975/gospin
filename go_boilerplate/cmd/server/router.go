package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/prometheus/client_golang/prometheus/promhttp"

	"github.com/__username__/go_boilerplate/cmd/boot"
	"github.com/__username__/go_boilerplate/internal/api"
	"github.com/__username__/go_boilerplate/internal/config"
	"github.com/__username__/go_boilerplate/internal/enums"
	"github.com/__username__/go_boilerplate/internal/helpers"

	//--
	"github.com/__username__/go_boilerplate/internal/connections"
	--//

	"github.com/__username__/go_boilerplate/internal/controllers"
	"github.com/__username__/go_boilerplate/internal/middlewares"
	"github.com/__username__/go_boilerplate/views"

	"github.com/labstack/echo/v4"
	"github.com/labstack/echo/v4/middleware"
)

func createRouter(ctx context.Context) *echo.Echo {
	e := echo.New()
	e.IPExtractor = echo.ExtractIPFromXFFHeader()
	e.Logger.SetOutput(io.Discard)
	e.HideBanner = true
	e.HidePort = true
	e.Use(middlewares.SlogLogger())
	e.Use(middleware.RemoveTrailingSlash())
	e.Use(middlewares.MonitoringMiddleware())
	e.Use(middlewares.RateLimiter())
	// Apply Gzip middleware, but skip it for /metrics
	e.Use(middleware.GzipWithConfig(middleware.GzipConfig{
		Level: 5,
		Skipper: func(c echo.Context) bool {
			return c.Path() == "/metrics" // Skip compression for /metrics
		},
	}))

	e.GET("/metrics", echo.WrapHandler(promhttp.Handler()), middlewares.MetricsAccessMiddleware())
	e.GET("/healthcheck", func(c echo.Context) error {
		time.Sleep(5 * time.Second)
		return c.JSON(http.StatusOK, "OK")
	})
	e.POST("/csp-violation-report", func(c echo.Context) error {
		type CSPReport struct {
			DocumentURI        string `json:"document-uri"`
			Referrer           string `json:"referrer"`
			ViolatedDirective  string `json:"violated-directive"`
			EffectiveDirective string `json:"effective-directive"`
			OriginalPolicy     string `json:"original-policy"`
			BlockedURI         string `json:"blocked-uri"`
			StatusCode         int    `json:"status-code"`
			SourceFile         string `json:"source-file"`
			LineNumber         int    `json:"line-number"`
			ColumnNumber       int    `json:"column-number"`
		}

		type CSPPayload struct {
			Report CSPReport `json:"csp-report"`
		}

		var payload CSPPayload
		if err := json.NewDecoder(c.Request().Body).Decode(&payload); err != nil {
			slog.Warn("CSP Violation Report (unparsable body)", slog.String("err", err.Error()))
			return c.NoContent(http.StatusOK)
		}

		r := payload.Report
		slog.Warn("CSP Violation",
			slog.String("blocked_uri", r.BlockedURI),
			slog.String("violated_directive", r.ViolatedDirective),
			slog.String("effective_directive", r.EffectiveDirective),
			slog.String("document_uri", r.DocumentURI),
			slog.String("source_file", r.SourceFile),
			slog.Int("line", r.LineNumber),
			slog.Int("col", r.ColumnNumber),
			slog.String("original_policy", r.OriginalPolicy),
		)

		return c.NoContent(http.StatusOK)
	})

	e.GET("/sw.js", func(c echo.Context) error {
		c.Response().Header().Set("Content-Type", "application/javascript")
		c.Response().Header().Set("Cache-Control", "no-cache")
		return c.File("./static/sw.js")
	})

	e.Static("/assets", "./static")
	e.GET("/assets/dist/*", func(c echo.Context) error {
		c.Response().Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		return c.File(filepath.Join("./static/dist", c.Param("*")))
	})

	e.GET("/sitemap.xml", func(c echo.Context) error {
		sitemap, err := config.GenerateSitemap()
		if err != nil {
			return err
		}
		return c.Blob(http.StatusOK, "application/xml", sitemap)
	})

	e.GET("/robots.txt", func(c echo.Context) error {
		var content string

		baseURL := boot.Environment.URL

		content = fmt.Sprintf(`User-agent: *
Allow: /

Sitemap: %s/sitemap.xml
`, baseURL)

		return c.Blob(200, "text/plain", []byte(content))
	})

	//--
	wsManager := connections.NewManager(ctx)

	e.GET("/ws", wsManager.ServeWS)
	--//

	web := e.Group("")

	web.Use(middlewares.SecurityHeaders())

	web.Use(middleware.CSRFWithConfig(middleware.CSRFConfig{
		TokenLookup:    "form:_csrf,header:X-CSRF-Token",
		CookieName:     "csrf_token",
		CookiePath:     "/",
		CookieHTTPOnly: true,
		CookieSecure:   boot.Environment.GoEnv == enums.Environments.PRODUCTION,
		CookieSameSite: http.SameSiteLaxMode,
		Skipper: func(c echo.Context) bool {
			// Skip CSRF for the /webhook route
			return c.Path() == "/webhook"

		},
	}))

	web.GET("/", controllers.Index())
	web.GET("/theme", controllers.Theme())
	web.GET("/examples", controllers.Examples())

	//===
	web.GET("/examples/users", controllers.FetchAllUsers())

	web.POST("/examples/users", controllers.AddNewUser())
	web.PATCH("/examples/users/:id", controllers.ToggeleUserEmail())
	web.DELETE("/examples/users/:id", controllers.DeleteUser())
	===//
	web.POST("/errors/below", controllers.BelowFormError())
	web.POST("/errors/replace", controllers.ReplaceFormError())
	web.POST("/errors/toast", controllers.ToastFormError())

	apigrp := e.Group("/api")

	apiv1 := apigrp.Group("/v1")
	apiv1.POST("/cats", api.GetCats())

	e.HTTPErrorHandler = serverErrorHandler

	return e
}
func serverErrorHandler(err error, c echo.Context) {
	// Already answered (httperr, rate limiter): don't write twice.
	if c.Response().Committed || err == nil {
		return
	}

	code := http.StatusInternalServerError
	message := http.StatusText(code)

	var he *echo.HTTPError
	if errors.As(err, &he) {
		code = he.Code
		message = fmt.Sprint(he.Message)
	} else {
		slog.Error("unhandled error", "error", err, "path", c.Request().URL.Path)
	}

	var writeErr error
	switch {
	case c.Request().Method == http.MethodHead:
		writeErr = c.NoContent(code)

	case strings.Contains(c.Request().Header.Get(echo.HeaderAccept), echo.MIMEApplicationJSON):
		writeErr = c.JSON(code, map[string]any{"error": true, "message": message, "status": code})

	default:
		data := config.GetDefaultSite(c.Request(), c.Path())
		data.Nonce, _ = c.Get("nonce").(string)
		data.CSRF, _ = c.Get("csrf").(string)

		marquee := "Client Error"
		if code >= 500 {
			marquee = "Server Error"
		}

		html, renderErr := helpers.RenderHTML(c.Request().Context(), views.Error(data, views.ErrorContentProps{
			Marquee: marquee,
			Code:    strconv.Itoa(code),
			Title:   http.StatusText(code),
			Detail:  message,
		}))
		if renderErr != nil {
			slog.Error("rendering error page", "error", renderErr)
			writeErr = c.String(code, message)
			break
		}
		writeErr = c.HTMLBlob(code, html)
	}

	if writeErr != nil {
		slog.Error("writing error response", "error", writeErr)
	}
}
