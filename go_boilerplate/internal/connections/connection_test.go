package connections

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewManager_RegistersHandlers(t *testing.T) {
	cm := newTestManager(t)
	assert.Contains(t, cm.handlers, EventOtp)
	assert.Contains(t, cm.handlers, EventNewCategory)
}

func TestRouteEvent(t *testing.T) {
	cm := newTestManager(t)
	sentinel := errors.New("boom")
	var got Event
	cm.handlers["ok"] = func(e Event, _ *Client) error { got = e; return nil }
	cm.handlers["fail"] = func(Event, *Client) error { return sentinel }

	require.NoError(t, cm.routeEvent(Event{Type: "ok"}, nil))
	assert.Equal(t, "ok", got.Type)
	assert.ErrorIs(t, cm.routeEvent(Event{Type: "fail"}, nil), sentinel)
	assert.Error(t, cm.routeEvent(Event{Type: "unknown"}, nil))
}

func TestManager_Limits(t *testing.T) {
	cm := newTestManager(t)
	add := func(ip string) bool {
		return cm.add(&Client{ip: ip, egress: make(chan Event), manager: cm})
	}

	for range maxClientsPerIP {
		require.True(t, add("1.1.1.1"))
	}
	assert.False(t, add("1.1.1.1"), "per-IP limit")

	for i := range maxClients - maxClientsPerIP {
		require.True(t, add(fmt.Sprintf("ip-%d", i)))
	}
	assert.False(t, add("2.2.2.2"), "global limit")
}

func TestManager_RemoveTwice(t *testing.T) {
	cm := newTestManager(t)
	c := fakeClient(t, cm, RoomBase, 1)

	cm.remove(c)
	assert.NotPanics(t, func() { cm.remove(c) })

	_, open := <-c.egress
	assert.False(t, open)
	assert.Zero(t, cm.count())
}

func TestManager_Broadcast(t *testing.T) {
	cm := newTestManager(t)
	a, b := fakeClient(t, cm, RoomBase, 1), fakeClient(t, cm, RoomAdmin, 1)

	cm.BroadcastEvent(Event{Type: "all"})
	assert.Len(t, received(a), 1)
	assert.Len(t, received(b), 1)

	cm.sendTo(a, Event{Type: "one"})
	assert.Len(t, received(a), 1)
	assert.Empty(t, received(b))
}

func TestManager_DropsSlowClient(t *testing.T) {
	cm := newTestManager(t)
	slow, fast := fakeClient(t, cm, RoomBase, 1), fakeClient(t, cm, RoomAdmin, 2)

	cm.BroadcastEvent(Event{Type: "1"})
	cm.BroadcastEvent(Event{Type: "2"}) // slow's queue is full

	assert.Equal(t, 1, cm.count())
	assert.Len(t, received(slow), 1)
	assert.Len(t, received(fast), 2)
}

// Run with -race: joins, leaves, broadcasts and room changes all at once.
func TestManager_Concurrency(t *testing.T) {
	cm := newTestManager(t)
	var wg sync.WaitGroup

	for i := range 100 {
		wg.Go(func() {
			c := &Client{ip: fmt.Sprint(i), egress: make(chan Event, 1), manager: cm}
			cm.add(c)
			cm.setRoom(c, RoomAdmin)
			cm.BroadcastEvent(Event{Type: "x"})
			cm.inRoom(c, RoomBase)
			cm.remove(c)
		})
	}
	wg.Wait()

	assert.Zero(t, cm.count())
}

func TestServeWS_Rejections(t *testing.T) {
	cm := newTestManager(t)
	url := newServer(t, cm)

	t.Run("plain GET", func(t *testing.T) {
		res, err := http.Get("http" + strings.TrimPrefix(url, "ws"))
		require.NoError(t, err)
		defer func() {
			err := res.Body.Close()
			panic(err)
		}()
		assert.Equal(t, http.StatusBadRequest, res.StatusCode)
	})

	t.Run("foreign origin", func(t *testing.T) {
		_, res, err := websocket.DefaultDialer.Dial(url, http.Header{"Origin": {"https://evil.test"}})
		require.Error(t, err)
		assert.Equal(t, http.StatusForbidden, res.StatusCode)
	})

	assert.Zero(t, cm.count())
}

func TestServeWS_RegistersClient(t *testing.T) {
	cm := newTestManager(t)
	dial(t, newServer(t, cm))
	waitForClients(t, cm, 1)

	cm.mu.Lock()
	defer cm.mu.Unlock()
	for c := range cm.clients {
		assert.NoError(t, uuid.Validate(c.id))
		assert.Equal(t, "127.0.0.1", c.ip)
		assert.Equal(t, RoomBase, c.room)
	}
}

func TestServeWS_PerIPLimit(t *testing.T) {
	cm := newTestManager(t)
	url := newServer(t, cm)
	for range maxClientsPerIP {
		dial(t, url)
	}

	expectClose(t, dial(t, url), websocket.CloseTryAgainLater)
}

func TestManager_ContextCancelClosesEverything(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cm := NewManager(ctx)
	url := newServer(t, cm)
	conn := dial(t, url)
	waitForClients(t, cm, 1)

	cancel()

	expectClose(t, conn, websocket.CloseNoStatusReceived)
	waitForClients(t, cm, 0)
	expectClose(t, dial(t, url), websocket.CloseTryAgainLater)
	assert.NotPanics(t, cm.Close, "Close twice")
}
