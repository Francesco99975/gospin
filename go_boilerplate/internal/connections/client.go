package connections

import (
	"encoding/json"
	"log/slog"
	"time"

	"github.com/gorilla/websocket"
	"golang.org/x/time/rate"
)

type Client struct {
	id string

	ip string

	socket *websocket.Conn

	egress chan Event

	manager *ConnectionManager

	room string

	sauce string

	agent string
}

func (client *Client) read() {
	defer func() {
		client.manager.remove(client)
	}()

	client.socket.SetReadLimit(maxMessageSize)

	// Configure Wait time for Pong response, use Current time + pongWait
	// This has to be done here to set the first initial timer.
	if err := client.socket.SetReadDeadline(time.Now().Add(pongWait)); err != nil {
		slog.Error("error setting read deadline", slog.Any("error", err))
		return
	}

	client.socket.SetPongHandler(client.pongHandler)

	limiter := rate.NewLimiter(messagesPerSecond, messageBurst)

	badMessages := 0

	for {
		_, payload, err := client.socket.ReadMessage()
		if err != nil {
			if websocket.IsUnexpectedCloseError(err, websocket.CloseGoingAway, websocket.CloseAbnormalClosure) {
				slog.Debug("error reading message", slog.Any("error", err))
			}
			return
		}

		if !limiter.Allow() {
			slog.Warn("websocket rate limit exceeded", slog.String("id", client.id))
			return
		}

		var request Event
		err = json.Unmarshal(payload, &request)
		if err == nil {
			slog.Debug("event received", slog.String("type", request.Type), slog.Int("bytes", len(payload)))
			err = client.manager.routeEvent(request, client)
		}
		if err != nil {
			badMessages++
			slog.Warn("rejected websocket message", slog.String("id", client.id), slog.Any("error", err))
			if badMessages >= maxBadMessages {
				return
			}
			client.manager.sendTo(client, Event{Type: EventError, Payload: json.RawMessage(`{"message":"invalid request"}`)})
		}
	}
}

func (client *Client) write() {
	ticker := time.NewTicker(pingInterval)

	defer func() {
		ticker.Stop()
		client.manager.remove(client)
		// Closing the socket also makes read() return.
		if err := client.socket.Close(); err != nil {
			slog.Debug("error closing socket", slog.Any("error", err))
		}
	}()

	send := func(messageType int, data []byte) error {
		if err := client.socket.SetWriteDeadline(time.Now().Add(writeWait)); err != nil {
			return err
		}
		return client.socket.WriteMessage(messageType, data)
	}

	for {
		select {
		case message, ok := <-client.egress:
			if !ok {
				// The manager removed this client.
				if err := send(websocket.CloseMessage, nil); err != nil {
					slog.Debug("connection closed", slog.Any("error", err))
				}
				return
			}

			data, err := json.Marshal(message)
			if err != nil {
				slog.Error("error marshalling message", slog.Any("error", err))
				continue // one bad event should not end the connection
			}
			if err := send(websocket.TextMessage, data); err != nil {
				slog.Debug("error writing message", slog.Any("error", err))
				return
			}
			slog.Debug("message sent", slog.String("message", message.Type))
		case <-ticker.C:
			if err := send(websocket.PingMessage, nil); err != nil {
				slog.Debug("error writing ping", slog.Any("error", err))
				return
			}
		}
	}
}

// pongHandler is used to handle PongMessages for the Client
func (client *Client) pongHandler(pongMsg string) error {
	// Current time + Pong Wait time
	slog.Debug("pong")
	return client.socket.SetReadDeadline(time.Now().Add(pongWait))
}
