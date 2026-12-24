package connections

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"github.com/labstack/echo/v4"
)

type ConnectionManager struct {
	mu       sync.Mutex // guards clients and every Client.room
	clients  map[*Client]bool
	handlers map[string]EventHandler
	// otps is a map of allowed OTP to accept connections from
	otps   *RetentionMap
	closed bool
}

func (cm *ConnectionManager) GenerateNewOtp() string {
	return cm.otps.NewOTP().Key
}

func NewManager(ctx context.Context) *ConnectionManager {
	cm := &ConnectionManager{
		clients:  make(map[*Client]bool),
		handlers: make(map[string]EventHandler),
		otps:     NewRetentionMap(5 * time.Second),
	}

	cm.setupEventHandlers()

	context.AfterFunc(ctx, cm.Close)

	return cm
}

// setupEventHandlers configures and adds all handlers
func (m *ConnectionManager) setupEventHandlers() {
	m.handlers[EventOtp] = SendOtpHandler
	m.handlers[EventNewCategory] = SendNewCategoryHandler
}

// routeEvent is used to make sure the correct event goes into the correct handler
func (m *ConnectionManager) routeEvent(event Event, c *Client) error {
	// Check if Handler is present in Map
	if handler, ok := m.handlers[event.Type]; ok {
		// Execute the handler and return any err
		if err := handler(event, c); err != nil {
			return err
		}
		return nil
	} else {
		return errors.New("this event type is not supported")
	}
}

// add registers a client, unless a connection limit has been reached.
func (cm *ConnectionManager) add(c *Client) bool {
	cm.mu.Lock()
	defer cm.mu.Unlock()

	if cm.closed || len(cm.clients) >= maxClients {
		return false
	}
	sameIP := 0
	for other := range cm.clients {
		if other.ip == c.ip {
			sameIP++
		}
	}
	if sameIP >= maxClientsPerIP {
		return false
	}

	cm.clients[c] = true
	return true
}

// Close disconnects every client and refuses new ones.
func (cm *ConnectionManager) Close() {
	cm.mu.Lock()
	defer cm.mu.Unlock()

	cm.closed = true
	for client := range cm.clients {
		cm.removeLocked(client)
	}
}

func (cm *ConnectionManager) inRoom(c *Client, room string) bool {
	cm.mu.Lock()
	defer cm.mu.Unlock()
	return c.room == room
}

// sendTo queues an event for one client.
func (cm *ConnectionManager) sendTo(c *Client, event Event) {
	cm.broadcast(event, func(other *Client) bool { return other == c })
}

// remove is safe to call more than once.
func (cm *ConnectionManager) remove(c *Client) {
	cm.mu.Lock()
	defer cm.mu.Unlock()
	cm.removeLocked(c)
}

// removeLocked is the only place that closes egress. cm.mu must be held.
func (cm *ConnectionManager) removeLocked(c *Client) {
	if cm.clients[c] {
		delete(cm.clients, c)
		close(c.egress)
	}
}

func (cm *ConnectionManager) setRoom(c *Client, room string) {
	cm.mu.Lock()
	defer cm.mu.Unlock()
	c.room = room
}

// broadcast sends to every client accepted by match, or to all if match is nil.
func (cm *ConnectionManager) broadcast(event Event, match func(*Client) bool) {
	cm.mu.Lock()
	defer cm.mu.Unlock()

	for client := range cm.clients {
		if match != nil && !match(client) {
			continue
		}
		select {
		case client.egress <- event:
		default: // queue full: drop the slow client instead of blocking everyone
			cm.removeLocked(client)
		}
	}
}

func (cm *ConnectionManager) BroadcastEvent(event Event) {
	cm.broadcast(event, nil)
}

func (cm *ConnectionManager) ServeWS(c echo.Context) error {
	socket, err := upgrader.Upgrade(c.Response(), c.Request(), nil)
	if err != nil {
		// Upgrade has already sent the HTTP error response.
		slog.Warn("websocket upgrade failed", slog.Any("error", err))
		return nil
	}

	client := &Client{
		id:      uuid.NewString(),
		ip:      c.RealIP(),
		socket:  socket,
		egress:  make(chan Event, egressQueueSize),
		manager: cm,
		room:    RoomBase,
		sauce:   c.Request().Header.Get("Referer"),
		agent:   c.Request().Header.Get("User-Agent"),
	}

	slog.Info("New Connection", slog.String("id", client.id), slog.String("ip", client.ip), slog.String("sauce", client.sauce), slog.String("agent", client.agent))

	if !cm.add(client) {
		slog.Warn("websocket connection limit reached", slog.String("ip", client.ip))
		msg := websocket.FormatCloseMessage(websocket.CloseTryAgainLater, "server unavailable")
		_ = socket.WriteControl(websocket.CloseMessage, msg, time.Now().Add(time.Second))
		_ = socket.Close()
		return nil
	}

	go client.read()

	go client.write()

	return nil
}
