package connections

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEvent_JSON(t *testing.T) {
	const wire = `{"type":"newcategory","payload":{"name":"a"}}`
	var ev Event
	require.NoError(t, json.Unmarshal([]byte(wire), &ev))

	out, err := json.Marshal(ev)
	require.NoError(t, err)
	assert.JSONEq(t, wire, string(out))
}

func TestSendOtpHandler(t *testing.T) {
	for name, payload := range map[string]string{
		"missing": "", "not JSON": "{", "wrong type": `{"otp":1}`,
		"empty": `{}`, "unknown": `{"otp":"nope"}`,
	} {
		t.Run(name, func(t *testing.T) {
			c := fakeClient(t, newTestManager(t), RoomBase, 1)
			assert.Error(t, SendOtpHandler(Event{Payload: json.RawMessage(payload)}, c))
			assert.Equal(t, RoomBase, c.room)
		})
	}

	t.Run("valid, then reused", func(t *testing.T) {
		cm := newTestManager(t)
		first, second := fakeClient(t, cm, RoomBase, 1), fakeClient(t, cm, RoomBase+"2", 1)
		ev := Event{Payload: json.RawMessage(`{"otp":"` + cm.GenerateNewOtp() + `"}`)}

		require.NoError(t, SendOtpHandler(ev, first))
		assert.Equal(t, RoomAdmin, first.room)

		assert.Error(t, SendOtpHandler(ev, second))
		assert.NotEqual(t, RoomAdmin, second.room)
	})
}

func TestSendNewCategoryHandler(t *testing.T) {
	cm := newTestManager(t)
	user := fakeClient(t, cm, RoomBase, 1)
	admin := fakeClient(t, cm, RoomAdmin, 1)
	ev := Event{Type: "ignored", Payload: json.RawMessage(`{"name":"a"}`)}

	assert.Error(t, SendNewCategoryHandler(ev, user))
	assert.Empty(t, received(user))
	assert.Empty(t, received(admin))

	require.NoError(t, SendNewCategoryHandler(ev, admin))
	assert.Equal(t, []Event{{Type: EventNewCategory, Payload: ev.Payload}}, received(user))
	assert.Empty(t, received(admin), "admins are not notified")
}
