package connections

import (
	"encoding/json"
	"log/slog"
	"time"

	"github.com/gorilla/websocket"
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
		client.manager.disconnect <- client
	}()

	client.socket.SetReadLimit(messageBufferSize)

	// Configure Wait time for Pong response, use Current time + pongWait
	// This has to be done here to set the first initial timer.
	if err := client.socket.SetReadDeadline(time.Now().Add(pongWait)); err != nil {
		slog.Error("error setting read deadline", slog.Any("error", err))
		return
	}

	client.socket.SetPongHandler(client.pongHandler)

	for {
		_, payload, err := client.socket.ReadMessage()
		slog.Debug("message received", slog.String("payload", string(payload)))
		if err != nil {
			if websocket.IsUnexpectedCloseError(err, websocket.CloseGoingAway, websocket.CloseAbnormalClosure) {
				slog.Debug("error reading message", slog.Any("error", err))
			}
			return
		}

		var request Event
		if err := json.Unmarshal(payload, &request); err != nil {
			slog.Error("error marshalling message", slog.Any("error", err))
			return // Breaking the connection here might be harsh xD
		}

		slog.Debug("event received", slog.Any("request", request))

		if err := client.manager.routeEvent(request, client); err != nil {
			slog.Error("error routing event", slog.Any("error", err))
			return
		}
	}
}

func (client *Client) write() {
	ticker := time.NewTicker(pingInterval)

	defer func() {
		ticker.Stop()
		client.manager.disconnect <- client
	}()

	for {
		select {
		case message, ok := <-client.egress:
			// Ok will be false Incase the egress channel is closed
			if !ok {
				// Manager has closed this connection channel, so communicate that to frontend
				if err := client.socket.WriteMessage(websocket.CloseMessage, nil); err != nil {
					// Log that the connection is closed and the reason
					slog.Info("connection closed", slog.Any("error", err))

				}
				// Return to close the goroutine
				return
			}

			data, err := json.Marshal(message)
			if err != nil {
				slog.Error("error marshalling message", slog.Any("error", err))
				return // closes the connection, should we really
			}
			// Write a Regular text message to the connection
			if err := client.socket.WriteMessage(websocket.TextMessage, data); err != nil {
				slog.Error("error writing message", slog.Any("error", err))
			}
			slog.Debug("message sent", slog.String("message", message.Type))
		case <-ticker.C:
			slog.Debug("ping")
			// Send the Ping
			if err := client.socket.WriteMessage(websocket.PingMessage, []byte{}); err != nil {
				slog.Error("error writing message", slog.Any("error", err))
				return // return to break this goroutine triggeing cleanup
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
