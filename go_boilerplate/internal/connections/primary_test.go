package connections

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/__username__/go_boilerplate/cmd/boot"
	"github.com/gorilla/websocket"
	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const appURL = "https://app.test"

// The production timings, saved before they are shortened.
var defaultPongWait, defaultPingInterval, defaultWriteWait = pongWait, pingInterval, writeWait

// Globals are set once, before any goroutine starts, so tests never race on them.
func TestMain(m *testing.M) {
	boot.Environment.URL = appURL
	pongWait, pingInterval, writeWait = 2*time.Second, 100*time.Millisecond, time.Second
	os.Exit(m.Run())
}

func newTestManager(t *testing.T) *ConnectionManager {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	return NewManager(ctx)
}

// fakeClient is registered without a socket, to test the manager and handlers.
func fakeClient(t *testing.T, cm *ConnectionManager, room string, queue int) *Client {
	t.Helper()
	c := &Client{ip: room + t.Name(), egress: make(chan Event, queue), manager: cm, room: room}
	require.True(t, cm.add(c))
	return c
}

// received returns the queued events without blocking.
func received(c *Client) (events []Event) {
	for {
		select {
		case ev, ok := <-c.egress:
			if !ok {
				return events
			}
			events = append(events, ev)
		default:
			return events
		}
	}
}

func (cm *ConnectionManager) count() int {
	cm.mu.Lock()
	defer cm.mu.Unlock()
	return len(cm.clients)
}

func newServer(t *testing.T, cm *ConnectionManager) string {
	t.Helper()
	e := echo.New()
	e.GET("/ws", cm.ServeWS)
	s := httptest.NewServer(e)
	t.Cleanup(s.Close)
	t.Cleanup(cm.Close)
	return "ws" + strings.TrimPrefix(s.URL, "http") + "/ws"
}

func dial(t *testing.T, url string) *websocket.Conn {
	t.Helper()
	conn, _, err := websocket.DefaultDialer.Dial(url, http.Header{"Origin": {appURL}})
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	require.NoError(t, conn.SetReadDeadline(time.Now().Add(5*time.Second)))
	return conn
}

func send(t *testing.T, conn *websocket.Conn, message string) {
	t.Helper()
	require.NoError(t, conn.WriteMessage(websocket.TextMessage, []byte(message)))
}

func nextEvent(t *testing.T, conn *websocket.Conn) Event {
	t.Helper()
	var ev Event
	require.NoError(t, conn.ReadJSON(&ev))
	return ev
}

// expectClose reads until the connection ends and checks the close code.
func expectClose(t *testing.T, conn *websocket.Conn, code int) {
	t.Helper()
	for {
		if _, _, err := conn.ReadMessage(); err != nil {
			assert.True(t, websocket.IsCloseError(err, code), "got %v", err)
			return
		}
	}
}

func waitForClients(t *testing.T, cm *ConnectionManager, want int) {
	t.Helper()
	require.Eventually(t, func() bool { return cm.count() == want }, 5*time.Second, 10*time.Millisecond)
}
