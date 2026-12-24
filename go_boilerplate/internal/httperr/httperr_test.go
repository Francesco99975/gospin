package httperr

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/__username__/go_boilerplate/internal/enums"
	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var errBoom = errors.New("db password is hunter2")

const reason = "the username is taken"

func newErr() *HttpErrorMessage { return New("creating post", "CreatePost", "req-1") }

type handlerFunc func(h *HttpErrorMessage, why string, w http.ResponseWriter, code int, err error) error

// handlers runs each response-writing method, with or without a why override.
var handlers = map[string]handlerFunc{
	"toast": func(h *HttpErrorMessage, why string, w http.ResponseWriter, code int, err error) error {
		if why != "" {
			return h.Why(why).Handle(w, code, err)
		}
		return h.Handle(w, code, err)
	},
	"form": func(h *HttpErrorMessage, why string, w http.ResponseWriter, code int, err error) error {
		var box enums.Box
		d := 2 * time.Second
		if why != "" {
			return h.Why(why).HandleOnForm(w, code, err, box, &d)
		}
		return h.HandleOnForm(w, code, err, box, nil)
	},
	"json": func(h *HttpErrorMessage, why string, w http.ResponseWriter, code int, err error) error {
		if why != "" {
			return h.Why(why).HandleJSON(w, code, err)
		}
		return h.HandleJSON(w, code, err)
	},
}

// visible is everything the client receives.
func visible(rec *httptest.ResponseRecorder) string {
	return rec.Body.String() + fmt.Sprint(rec.Header())
}

func TestResponses(t *testing.T) {
	for name, run := range handlers {
		t.Run(name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			err := run(newErr(), "", rec, http.StatusConflict, errBoom)

			assert.Same(t, errBoom, err)
			assert.Equal(t, http.StatusConflict, rec.Code)
			assert.Contains(t, visible(rec), "creating post failed")
			assert.Contains(t, visible(rec), clientMessages[http.StatusConflict].why)
			assert.NotContains(t, visible(rec), "hunter2", "internal error leaked")
		})
		t.Run(name+" with why", func(t *testing.T) {
			h, rec := newErr(), httptest.NewRecorder()
			_ = run(h, reason, rec, http.StatusConflict, errBoom)
			assert.Contains(t, visible(rec), reason)
			assert.NotContains(t, visible(rec), clientMessages[http.StatusConflict].why)

			// The override must not stick to the parent.
			next := httptest.NewRecorder()
			_ = run(h, "", next, http.StatusConflict, errBoom)
			assert.NotContains(t, visible(next), reason)
		})
	}
}

func TestHandleJSON_Body(t *testing.T) {
	for _, id := range []string{"req-1", ""} {
		rec := httptest.NewRecorder()
		_ = New("x", "y", id).HandleJSON(rec, http.StatusNotFound, errBoom)

		assert.Equal(t, "application/json", rec.Header().Get("Content-Type"))
		var body JSONErrorResponse
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
		assert.Equal(t, JSONErrorResponse{
			Code:      404,
			Message:   "x failed, the requested resource could not be found. verify the resource identifier and try again.",
			RequestID: id,
		}, body)
		assert.Equal(t, id != "", strings.Contains(rec.Body.String(), "request_id"))
	}
}

func TestBuildMessage(t *testing.T) {
	h := newErr()
	for code, want := range map[int]errorDescriptor{
		400: clientMessages[400], 429: clientMessages[429], 418: defaultClientMessage,
		500: serverMessages[500], 504: serverMessages[504], 599: defaultServerMessage,
	} {
		assert.Equal(t, "creating post failed, "+want.why+". "+want.remedy+".", h.buildMessage(code, ""), "%d", code)
	}
}

func TestBuildMessage_NoDoublePeriod(t *testing.T) {
	assert.NotContains(t, newErr().buildMessage(400, "the name is taken."), "..")
}

func TestHandleEchoPage(t *testing.T) {
	for name, tc := range map[string]struct {
		run  func() error
		want string
	}{
		"default":  {func() error { return newErr().HandleEchoPage(404, errBoom) }, clientMessages[404].why},
		"with why": {func() error { return newErr().Why(reason).HandleEchoPage(404, errBoom) }, reason},
	} {
		t.Run(name, func(t *testing.T) {
			var he *echo.HTTPError
			require.ErrorAs(t, tc.run(), &he)
			assert.Equal(t, 404, he.Code)
			assert.Contains(t, fmt.Sprint(he.Message), tc.want)
			assert.NotContains(t, fmt.Sprint(he.Message), "hunter2")
			assert.ErrorIs(t, he, errBoom, "cause was dropped")
		})
	}
}

// Echo must not add a second body after one has been written.
func TestNoDoubleWriteThroughEcho(t *testing.T) {
	e := echo.New()
	e.GET("/", func(c echo.Context) error {
		return newErr().HandleJSON(c.Response(), 409, errBoom)
	})
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))

	assert.Equal(t, 409, rec.Code)
	var body JSONErrorResponse
	assert.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body), "body: %s", rec.Body)
}

type brokenWriter struct{ *httptest.ResponseRecorder }

var errWrite = errors.New("connection reset")

func (brokenWriter) Write([]byte) (int, error) { return 0, errWrite }

func TestWriteFailureIsReturned(t *testing.T) {
	for _, name := range []string{"form", "json"} {
		err := handlers[name](newErr(), "", brokenWriter{httptest.NewRecorder()}, 400, errBoom)
		assert.ErrorIs(t, err, errWrite, name)
	}
}

func TestLogging(t *testing.T) {
	old := slog.Default()
	t.Cleanup(func() { slog.SetDefault(old) })

	for code, level := range map[int]string{400: "WARN", 499: "WARN", 500: "ERROR", 503: "ERROR"} {
		var buf bytes.Buffer
		slog.SetDefault(slog.New(slog.NewJSONHandler(&buf, nil)))
		newErr().log(code, errBoom)

		var entry map[string]any
		require.NoError(t, json.Unmarshal(buf.Bytes(), &entry))
		assert.Equal(t, level, entry["level"], "%d", code)
		for k, v := range map[string]any{
			"action": "creating post", "origin": "CreatePost", "request_id": "req-1",
			"status": float64(code), "error": errBoom.Error(),
		} {
			assert.Equal(t, v, entry[k], k)
		}
	}
}
