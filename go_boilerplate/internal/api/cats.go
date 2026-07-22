package api

import (
	"net/http"

	"github.com/__username__/go_boilerplate/internal/httperr"
	"github.com/__username__/go_boilerplate/internal/models"
	"github.com/labstack/echo/v4"
)

func GetCats() echo.HandlerFunc {
	return func(c echo.Context) error {
		herr := httperr.New("fetching cats", "GetCats", c.Response().Header().Get(echo.HeaderXRequestID))
		cats, err := models.GetCats()
		if err != nil {
			return herr.HandleJSON(c.Response(), http.StatusInternalServerError, err)
		}

		return c.JSON(http.StatusOK, cats)
	}
}
