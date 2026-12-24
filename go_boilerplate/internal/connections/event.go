package connections

import (
	"encoding/json"
	"errors"
	"fmt"
)

type Event struct {
	Type    string          `json:"type"`
	Payload json.RawMessage `json:"payload"`
}

type EventHandler func(event Event, c *Client) error

const (
	EventNewCategory = "newcategory"
	EventOtp         = "otp"
	EventError       = "error"

	RoomBase  = "base"
	RoomAdmin = "admin"
)

// SendNewCategoryHandler lets an admin announce a category to everyone else.
func SendNewCategoryHandler(event Event, sender *Client) error {
	if !sender.manager.inRoom(sender, RoomAdmin) {
		return errors.New("only admins can announce categories")
	}

	outgoing := Event{Type: EventNewCategory, Payload: event.Payload}
	// match runs under the manager's lock, so reading room is safe.
	sender.manager.broadcast(outgoing, func(c *Client) bool { return c.room != RoomAdmin })
	return nil
}

type SendOtp struct {
	OTP string `json:"otp"`
}

func SendOtpHandler(event Event, client *Client) error {
	var payload SendOtp
	if err := json.Unmarshal(event.Payload, &payload); err != nil {
		return fmt.Errorf("bad payload in request: %v", err)
	}

	// Verify OTP is existing
	if !client.manager.otps.VerifyOTP(payload.OTP) {
		return fmt.Errorf("unauthorized bad otp in request")
	}

	client.manager.setRoom(client, RoomAdmin)
	return nil
}
