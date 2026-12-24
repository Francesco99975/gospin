package connections

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestClient_BadMessages(t *testing.T) {
	for name, message := range map[string]string{
		"not JSON":     "junk",
		"unknown type": `{"type":"nope"}`,
		"no type":      `{}`,
		"bad OTP":      `{"type":"otp","payload":{"otp":"wrong"}}`,
	} {
		t.Run(name, func(t *testing.T) {
			conn := dial(t, newServer(t, newTestManager(t)))
			for range maxBadMessages - 1 {
				send(t, conn, message)
				ev := nextEvent(t, conn)
				assert.Equal(t, EventError, ev.Type)
				assert.JSONEq(t, `{"message":"invalid request"}`, string(ev.Payload))
			}
			send(t, conn, message)
			expectClose(t, conn, websocket.CloseNoStatusReceived)
		})
	}
}

func TestClient_OversizedMessage(t *testing.T) {
	cm := newTestManager(t)
	conn := dial(t, newServer(t, cm))

	send(t, conn, strings.Repeat("x", maxMessageSize+1))

	expectClose(t, conn, websocket.CloseMessageTooBig)
	waitForClients(t, cm, 0)
}

func TestClient_RateLimit(t *testing.T) {
	cm := newTestManager(t)
	conn := dial(t, newServer(t, cm))
	// Become admin so that valid messages produce no error replies.
	send(t, conn, `{"type":"otp","payload":{"otp":"`+cm.GenerateNewOtp()+`"}}`)

	for range messageBurst * 2 {
		if conn.WriteMessage(websocket.TextMessage, []byte(`{"type":"newcategory"}`)) != nil {
			break
		}
	}

	waitForClients(t, cm, 0)
}

func TestClient_PeerDisconnect(t *testing.T) {
	cm := newTestManager(t)
	conn := dial(t, newServer(t, cm))
	waitForClients(t, cm, 1)

	require.NoError(t, conn.Close())

	waitForClients(t, cm, 0)
}

func TestClient_Heartbeat(t *testing.T) {
	t.Run("answering pings keeps the connection", func(t *testing.T) {
		cm := newTestManager(t)
		conn := dial(t, newServer(t, cm))
		go func() { // reading is what makes gorilla answer pings
			for {
				if _, _, err := conn.ReadMessage(); err != nil {
					return
				}
			}
		}()

		time.Sleep(pongWait + 500*time.Millisecond)
		assert.Equal(t, 1, cm.count())
	})

	t.Run("silent peer is dropped", func(t *testing.T) {
		cm := newTestManager(t)
		dial(t, newServer(t, cm)) // never reads, so never sends a pong
		waitForClients(t, cm, 1)

		waitForClients(t, cm, 0)
	})
}

func TestClient_UnencodableEventIsSkipped(t *testing.T) {
	cm := newTestManager(t)
	conn := dial(t, newServer(t, cm))
	waitForClients(t, cm, 1)

	cm.BroadcastEvent(Event{Type: "broken", Payload: json.RawMessage("{")})
	cm.BroadcastEvent(Event{Type: "fine"})

	assert.Equal(t, "fine", nextEvent(t, conn).Type)
}
