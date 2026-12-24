package connections

import (
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/__username__/go_boilerplate/cmd/boot"
	"github.com/gorilla/websocket"
)

const (
	socketBufferSize = 1024
	maxMessageSize   = 4096 // bytes in one incoming message
	egressQueueSize  = 64   // outgoing events buffered per client
	maxBadMessages   = 5

	maxClients      = 1000
	maxClientsPerIP = 10

	// Incoming messages allowed per client.
	messagesPerSecond = 10
	messageBurst      = 20
)

var (
	pongWait = 60 * time.Second
	// writeWait is how long a single write may take.
	writeWait = 10 * time.Second
	// pingInterval has to be less than pongWait, We cant multiply by 0.9 to get 90% of time
	// Because that can make decimals, so instead *9 / 10 to get 90%
	// The reason why it has to be less than PingFrequency is because otherwise it will send a new Ping before getting response
	pingInterval = (pongWait * 9) / 10
)

// checkOrigin accepts only pages served from the app's own URL.
func checkOrigin(r *http.Request) bool {
	origin, err := url.Parse(r.Header.Get("Origin"))
	if err != nil {
		return false
	}
	app, err := url.Parse(boot.Environment.URL)
	if err != nil || app.Host == "" {
		return false
	}
	return origin.Scheme == app.Scheme && strings.EqualFold(origin.Host, app.Host)
}

var upgrader = websocket.Upgrader{CheckOrigin: checkOrigin, ReadBufferSize: socketBufferSize, WriteBufferSize: socketBufferSize}
