package ws

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// recv returns the next chat_message the client got, or "" after a short wait.
func recv(c *Client) string {
	for {
		select {
		case b := <-c.Send:
			if strings.Contains(string(b), `"chat_message"`) {
				return string(b)
			}
		case <-time.After(150 * time.Millisecond):
			return ""
		}
	}
}

func chat(h *Hub, c *Client, room string) {
	d, _ := json.Marshal(map[string]string{"room": room, "message": "hi"})
	c.LastChat = time.Time{}
	HandleMessage(h, c, WSMessage{Event: "chat_message", Data: d})
}

func TestChatOnlyIntoJoinedRooms(t *testing.T) {
	h := NewHub()
	go h.Run()
	CanChat = nil
	alice := &Client{Hub: h, UID: "alice", Send: make(chan []byte, 16)}
	bob := &Client{Hub: h, UID: "bob", Send: make(chan []byte, 16)}
	h.Register <- alice
	h.Register <- bob
	h.JoinRoom(alice, "global")
	h.JoinRoom(bob, "global")
	h.JoinRoom(bob, "room:stream:1")
	time.Sleep(50 * time.Millisecond)

	chat(h, alice, "") // no more "message everyone"
	if got := recv(bob); got != "" {
		t.Fatalf("global chat should be dropped, bob got %s", got)
	}
	chat(h, alice, "stream:1") // alice hasn't opened this stream
	if got := recv(bob); got != "" {
		t.Fatalf("chat into a room the sender hasn't joined should be dropped, got %s", got)
	}
	h.JoinRoom(alice, "room:stream:1")
	time.Sleep(50 * time.Millisecond)
	chat(h, alice, "stream:1")
	if got := recv(bob); got == "" {
		t.Fatal("chat in a joined room should arrive")
	}

	CanChat = func(uid, room string) string { return "muted" }
	defer func() { CanChat = nil }()
	chat(h, alice, "stream:1")
	if got := recv(bob); got != "" {
		t.Fatalf("muted player's chat should be dropped, got %s", got)
	}
}
