package controllers

import (
	"errors"

	"net/http"
	"time"

	//===
	"bytes"
	"context"
	"strconv"
	"strings"

	"log/slog"

	"github.com/__username__/go_boilerplate/internal/database"

	"github.com/__username__/go_boilerplate/internal/repository"
	"github.com/__username__/go_boilerplate/views/components"
	"github.com/google/uuid"

	===//

	"github.com/__username__/go_boilerplate/internal/config"
	"github.com/__username__/go_boilerplate/internal/enums"
	"github.com/__username__/go_boilerplate/internal/httperr"

	"github.com/__username__/go_boilerplate/internal/helpers"

	"github.com/__username__/go_boilerplate/views"

	"github.com/labstack/echo/v4"
)

func Examples() echo.HandlerFunc {
	return func(c echo.Context) error {
		data := config.GetDefaultSite(c.Request(), c.Path())

		data.CSRF = c.Get("csrf").(string)
		data.Nonce = c.Get("nonce").(string)

		html := helpers.MustRenderHTML(c.Request().Context(), views.Examples(data))

		return c.Blob(http.StatusOK, "text/html; charset=utf-8", html)
	}
}

//===
func FetchAllUsers() echo.HandlerFunc {
	return func(c echo.Context) error {
		herr := httperr.New("fetching users", "FetchAllUsers", c.Response().Header().Get(echo.HeaderXRequestID))
		repo := repository.New(database.Pool())

		users, err := repo.GetAllUsers(context.Background())

		if err != nil {
			return herr.HandleEchoPage(http.StatusInternalServerError, err)
		}

		csrf := c.Get("csrf").(string)

		html := helpers.MustRenderHTML(c.Request().Context(), components.UsersList(users, csrf))

		return c.Blob(http.StatusOK, "text/html; charset=utf-8", html)

	}
}

func AddNewUser() echo.HandlerFunc {
	return func(c echo.Context) error {
		herr := httperr.New("creating user", "AddNewUser", c.Response().Header().Get(echo.HeaderXRequestID))

		repo := repository.New(database.Pool())

		username := c.FormValue("username")
		email := c.FormValue("email")

		user, err := repo.CreateUser(context.Background(), repository.CreateUserParams{
			ID:       uuid.New(),
			Username: username,
			Email:    email,
		})

		if err != nil {
			return herr.Handle(c.Response(), http.StatusInternalServerError, err)
		}

		userCount, err := repo.CountUsers(context.Background())
		if err != nil {
			return herr.Handle(c.Response(), http.StatusInternalServerError, err)
		}

		csrf := c.Get("csrf").(string)

		html := helpers.MustRenderHTML(c.Request().Context(), components.UserItem(user.ID, user.Username, user.Email, csrf))
		html = append(html, helpers.MustRenderHTML(c.Request().Context(), components.UserCountPartial(strconv.FormatInt(int64(int(userCount)), 10), true))...)
		html = append(html, helpers.MustRenderHTML(c.Request().Context(), components.EmptyUserMessage(userCount == 0, true))...)

		return c.Blob(http.StatusOK, "text/html; charset=utf-8", html)
	}
}

func ToggeleUserEmail() echo.HandlerFunc {
	return func(c echo.Context) error {
		herr := httperr.New("toggeling user email", "ToggeleUserEmail", c.Response().Header().Get(echo.HeaderXRequestID))
		repo := repository.New(database.Pool())

		id := c.Param("id")
		slog.Debug("ID: " + id)
		uid, err := uuid.Parse(id)

		if err != nil {
			return herr.Handle(c.Response(), http.StatusInternalServerError, err)
		}

		user, err := repo.GetUserByID(context.Background(), uid)

		if err != nil {
			return herr.Handle(c.Response(), http.StatusInternalServerError, err)
		}
		var newEmail string
		if strings.Contains(user.Email, ".dev") {
			newEmail = strings.Replace(user.Email, ".dev", ".com", 1)
		} else {
			newEmail = strings.Replace(user.Email, ".com", ".dev", 1)
		}

		slog.Debug("New email: " + newEmail)

		updatedUser, err := repo.UpdateUserEmail(context.Background(), repository.UpdateUserEmailParams{
			ID:    user.ID,
			Email: newEmail,
		})

		if err != nil {
			return herr.Handle(c.Response(), http.StatusInternalServerError, err)
		}

		html := helpers.MustRenderHTML(c.Request().Context(), components.EmailPartial(updatedUser.ID.String(), updatedUser.Email))

		return c.Blob(http.StatusOK, "text/html; charset=utf-8", html)

	}
}

func DeleteUser() echo.HandlerFunc {
	return func(c echo.Context) error {
		herr := httperr.New("deleting user", "DeleteUser", c.Response().Header().Get(echo.HeaderXRequestID))
		repo := repository.New(database.Pool())

		id := c.Param("id")
		uid, err := uuid.Parse(id)

		slog.Debug("ID: " + id)

		if err != nil {
			return herr.Handle(c.Response(), http.StatusInternalServerError, err)
		}

		rows, err := repo.DeleteUser(context.Background(), uid)

		if err != nil {
			return herr.Handle(c.Response(), http.StatusInternalServerError, err)
		}
		if rows == 0 {
			return herr.Handle(c.Response(), http.StatusNotFound, err)
		}

		userCount, err := repo.CountUsers(context.Background())
		if err != nil {
			return herr.Handle(c.Response(), http.StatusInternalServerError, err)
		}

		// Build response with multiple fragments
		var buf bytes.Buffer

		// 1. Main response: empty div to remove the deleted user from DOM
		// This targets the hx-target specified in the delete button
		buf.WriteString("") // Empty response removes the element

		// 2. OOB: Update user count
		buf.Write(helpers.MustRenderHTML(c.Request().Context(), components.UserCountPartial(strconv.Itoa(int(userCount)), true)))

		// 3. OOB: Show empty message if no users left
		buf.Write(helpers.MustRenderHTML(c.Request().Context(), components.EmptyUserMessage(userCount == 0, true)))

		return c.Blob(http.StatusOK, "text/html; charset=utf-8", buf.Bytes())
	}
}

===//

func BelowFormError() echo.HandlerFunc {
	return func(c echo.Context) error {
		herr := httperr.New("error below form", "BelowFormError", c.Response().Header().Get(echo.HeaderXRequestID))
		return herr.HandleOnForm(c.Response(), http.StatusBadRequest, errors.New("error below form"), enums.Boxes.BELOW, new(time.Second*20))
	}
}

func ReplaceFormError() echo.HandlerFunc {
	return func(c echo.Context) error {
		herr := httperr.New("replace form error", "ReplaceFormError", c.Response().Header().Get(echo.HeaderXRequestID))
		return herr.HandleOnForm(c.Response(), http.StatusBadRequest, errors.New("error in form replace"), enums.Boxes.REPLACE, nil)
	}
}

func ToastFormError() echo.HandlerFunc {
	return func(c echo.Context) error {
		herr := httperr.New("toast form error", "ToastFormError", c.Response().Header().Get(echo.HeaderXRequestID))
		return herr.Handle(c.Response(), http.StatusBadRequest, errors.New("error in form toast"))
	}
}
