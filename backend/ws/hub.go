package ws

import (
	"sync"
	"time"
)

type Hub struct {
	// Registered clients.
	Clients map[*Client]bool

	// Rooms for multiplexing (e.g., "match:123", "user:uid")
	Rooms map[string]map[*Client]bool

	// Register requests from the clients.
	Register chan *Client

	// Unregister requests from clients.
	Unregister chan *Client

	// Room join/leave channels
	Join  chan *RoomAction
	Leave chan *RoomAction

	mu sync.RWMutex
}

type RoomAction struct {
	Client *Client
	Room   string
}

func NewHub() *Hub {
	return &Hub{
		Clients:    make(map[*Client]bool),
		Rooms:      make(map[string]map[*Client]bool),
		Register:   make(chan *Client),
		Unregister: make(chan *Client),
		Join:       make(chan *RoomAction),
		Leave:      make(chan *RoomAction),
	}
}

func (h *Hub) Run() {
	for {
		select {
		case client := <-h.Register:
			h.mu.Lock()
			h.Clients[client] = true
			h.mu.Unlock()
		case client := <-h.Unregister:
			h.mu.Lock()
			if _, ok := h.Clients[client]; ok {
				delete(h.Clients, client)
				close(client.Send)
				// Remove from all rooms
				for room, clients := range h.Rooms {
					if _, ok := clients[client]; ok {
						delete(clients, client)
						if len(clients) == 0 {
							delete(h.Rooms, room)
						}
					}
				}
			}
			h.mu.Unlock()
		case action := <-h.Join:
			h.mu.Lock()
			if h.Rooms[action.Room] == nil {
				h.Rooms[action.Room] = make(map[*Client]bool)
			}
			h.Rooms[action.Room][action.Client] = true
			h.mu.Unlock()
		case action := <-h.Leave:
			h.mu.Lock()
			if clients, ok := h.Rooms[action.Room]; ok {
				delete(clients, action.Client)
				if len(clients) == 0 {
					delete(h.Rooms, action.Room)
				}
			}
			h.mu.Unlock()
		}
	}
}

// JoinRoom adds a client to a room
func (h *Hub) JoinRoom(client *Client, room string) {
	h.Join <- &RoomAction{Client: client, Room: room}
}

// InRoom reports whether the client has joined the room.
func (h *Hub) InRoom(client *Client, room string) bool {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.Rooms[room][client]
}

// LeaveRoom removes a client from a room
func (h *Hub) LeaveRoom(client *Client, room string) {
	h.Leave <- &RoomAction{Client: client, Room: room}
}

// BroadcastToRoom sends a message to all clients in a specific room
func (h *Hub) BroadcastToRoom(room string, data []byte) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	if clients, ok := h.Rooms[room]; ok {
		for client := range clients {
			h.trySend(client, data)
		}
	}
}

// BroadcastAll sends a message to all connected clients
func (h *Hub) BroadcastAll(data []byte) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	for client := range h.Clients {
		h.trySend(client, data)
	}
}

// trySend queues data for a client without blocking. A client whose buffer is
// full is handed to the Run loop for removal; maps are only mutated (and Send
// only closed) there, under the write lock, so this is safe under RLock.
func (h *Hub) trySend(client *Client, data []byte) {
	select {
	case client.Send <- data:
	default:
		go func() { h.Unregister <- client }()
	}
}

// SendToUser sends a message to a specific user by UID (if they joined user:uid room)
func (h *Hub) SendToUser(uid string, data []byte) {
	h.BroadcastToRoom("user:"+uid, data)
}

func (h *Hub) OnlineCount() int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.Clients)
}

// IsOnline reports whether the user has the app open on any device.
func (h *Hub) IsOnline(uid string) bool {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.Rooms["user:"+uid]) > 0
}

// OnlineEntry is one signed-in player with the app open.
type OnlineEntry struct {
	UID     string    `json:"userId"`
	Path    string    `json:"path"`
	Device  string    `json:"device"`
	Since   time.Time `json:"since"`
	Devices int       `json:"devices"`
}

// Online lists signed-in players with the app open (one entry per player,
// showing their most recent page).
func (h *Hub) Online() []OnlineEntry {
	h.mu.RLock()
	defer h.mu.RUnlock()
	byUID := map[string]*OnlineEntry{}
	for c := range h.Clients {
		if c.UID == "" {
			continue
		}
		e := byUID[c.UID]
		if e == nil {
			e = &OnlineEntry{UID: c.UID, Path: c.Path, Device: c.Device, Since: c.Since}
			byUID[c.UID] = e
		}
		e.Devices++
		if !c.Since.IsZero() && (e.Since.IsZero() || c.Since.Before(e.Since)) {
			e.Since = c.Since
		}
		if c.Path != "" {
			e.Path, e.Device = c.Path, c.Device
		}
	}
	out := make([]OnlineEntry, 0, len(byUID))
	for _, e := range byUID {
		out = append(out, *e)
	}
	return out
}

// OnlineAmong returns which of the given players have the app open.
func (h *Hub) OnlineAmong(ids []string) map[string]bool {
	h.mu.RLock()
	defer h.mu.RUnlock()
	out := map[string]bool{}
	for _, id := range ids {
		if len(h.Rooms["user:"+id]) > 0 {
			out[id] = true
		}
	}
	return out
}
