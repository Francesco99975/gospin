package controllers

import (
	"net/http"

	"github.com/__username__/go_boilerplate/internal/config"
	"github.com/__username__/go_boilerplate/internal/helpers"
	"github.com/__username__/go_boilerplate/views"
	"github.com/labstack/echo/v4"
)

func Theme() echo.HandlerFunc {
	return func(c echo.Context) error {
		data := config.GetDefaultSite(c.Request(), c.Path())

		data.CSRF = c.Get("csrf").(string)
		data.Nonce = c.Get("nonce").(string)

		html := helpers.MustRenderHTML(c.Request().Context(), views.Theme(data))

		return c.Blob(http.StatusOK, "text/html; charset=utf-8", html)
	}
}
