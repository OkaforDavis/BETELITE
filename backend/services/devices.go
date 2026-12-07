package services

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"net/url"
	"strings"
	"sync"
	"time"

	"firebase.google.com/go/v4/messaging"
	"github.com/gofiber/websocket/v2"

	"betelite-go/db"
)

// The CrestArena Android app (downloaded from crestarena.com, not Google
// Play) gets notifications two ways:
//   - "fcm": Google's free Firebase Cloud Messaging, which wakes the phone
//     even when the app is closed. Used on phones with Google services.
//   - "socket": a backup for phones without Google services. The app keeps
//     its own connection open to /ws/device?key=… and we send the same
//     notifications down it.

var fcmClient *messaging.Client

// SetFCM is called at startup once Firebase is ready.
func SetFCM(c *messaging.Client) { fcmClient = c }

const maxDevicesPerUser = 12 // rows: an install has a token and a key

// RegisterDevice saves an app's FCM token, or (kind "socket") creates the key
// the app's backup connection uses. Every install also gets a private key it
// uses to answer notifications (reply to a chat, "I'm ready") without the
// website being open; it is returned for both kinds.
func RegisterDevice(ctx context.Context, uid, kind, token string) (string, error) {
	if db.Pool == nil {
		return "", userErr(503, "Not available right now")
	}
	switch kind {
	case "fcm":
		if len(token) < 20 || len(token) > 4096 {
			return "", userErr(400, "Invalid device token")
		}
	case "socket":
		b := make([]byte, 24)
		rand.Read(b)
		token = "dk_" + hex.EncodeToString(b)
	default:
		return "", userErr(400, "Unknown device type")
	}
	if _, err := db.Pool.Exec(ctx, `INSERT INTO device_tokens (token, user_id, kind) VALUES ($1, $2, $3)
		ON CONFLICT (token) DO UPDATE SET user_id = EXCLUDED.user_id, last_seen = NOW()`, token, uid, kind); err != nil {
		return "", err
	}
	// Keep the newest few per player (old phones, reinstalls).
	db.Pool.Exec(ctx, `DELETE FROM device_tokens WHERE user_id = $1 AND token NOT IN (
		SELECT token FROM device_tokens WHERE user_id = $1 ORDER BY last_seen DESC LIMIT $2)`, uid, maxDevicesPerUser)
	if kind == "socket" {
		return token, nil
	}
	// FCM installs get a separate key (kind "key") for notification actions.
	b := make([]byte, 24)
	rand.Read(b)
	key := "dk_" + hex.EncodeToString(b)
	if _, err := db.Pool.Exec(ctx, "INSERT INTO device_tokens (token, user_id, kind) VALUES ($1, $2, 'key')", key, uid); err != nil {
		return "", err
	}
	return key, nil
}

// RemoveDevice forgets a device (on sign-out).
func RemoveDevice(ctx context.Context, uid, token string) {
	if db.Pool != nil {
		db.Pool.Exec(ctx, "DELETE FROM device_tokens WHERE token = $1 AND user_id = $2", token, uid)
	}
}

func appDevices(ctx context.Context, uid string) (fcm []string, sockets int) {
	if db.Pool == nil {
		return nil, 0
	}
	rows, err := db.Pool.Query(ctx, "SELECT token, kind FROM device_tokens WHERE user_id = $1", uid)
	if err != nil {
		return nil, 0
	}
	defer rows.Close()
	for rows.Next() {
		var t, k string
		if rows.Scan(&t, &k) == nil {
			switch k {
			case "fcm":
				fcm = append(fcm, t)
			case "socket":
				sockets++
			}
		}
	}
	return
}

// sendToApp sends a notification to the player's Android app installs.
func sendToApp(ctx context.Context, uid string, payload map[string]any, res *PushResult) {
	fcm, sockets := appDevices(ctx, uid)
	if len(fcm) == 0 && sockets == 0 {
		return
	}
	data := map[string]string{}
	for k, v := range payload {
		if s, ok := v.(string); ok {
			data[k] = s
		} else if v != nil {
			data[k] = fmt.Sprint(v)
		}
	}
	res.Devices += len(fcm)
	if len(fcm) > 0 && fcmClient == nil {
		res.Errors = append(res.Errors, "app notifications are not set up on the server")
	}
	ttl := 24 * time.Hour
	for _, tok := range fcm {
		if fcmClient == nil {
			break
		}
		// Data-only + high priority: the app builds the notification itself
		// (own sound, buzz and grouping) even when it is closed.
		_, err := fcmClient.Send(ctx, &messaging.Message{Token: tok, Data: data,
			Android: &messaging.AndroidConfig{Priority: "high", TTL: &ttl}})
		switch {
		case err == nil:
			res.Delivered++
		case messaging.IsUnregistered(err) || messaging.IsInvalidArgument(err):
			db.Pool.Exec(ctx, "DELETE FROM device_tokens WHERE token = $1", tok)
			res.Errors = append(res.Errors, "an old app install was removed")
		default:
			log.Printf("[PUSH] FCM send to %s failed: %v", uid, err)
			res.Errors = append(res.Errors, "Google's delivery service refused it")
		}
	}
	if sockets > 0 {
		res.Devices += sockets
		b, _ := json.Marshal(payload)
		res.Delivered += deviceSockets.send(uid, b)
	}
}

// ── Backup connection for phones without Google services ─────────────

type devConn struct {
	conn *websocket.Conn
	send chan []byte
}

type devHub struct {
	mu sync.Mutex
	m  map[string]map[*devConn]bool
}

var deviceSockets = &devHub{m: map[string]map[*devConn]bool{}}

func (h *devHub) add(uid string, c *devConn) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.m[uid] == nil {
		h.m[uid] = map[*devConn]bool{}
	}
	h.m[uid][c] = true
}

func (h *devHub) remove(uid string, c *devConn) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.m[uid], c)
	if len(h.m[uid]) == 0 {
		delete(h.m, uid)
	}
}

// send queues a message to the player's connected app installs and returns
// how many got it.
func (h *devHub) send(uid string, b []byte) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	n := 0
	for c := range h.m[uid] {
		select {
		case c.send <- b:
			n++
		default:
		}
	}
	return n
}

// DeviceUser returns the player a backup-connection key belongs to.
func DeviceUser(ctx context.Context, key string) string {
	if db.Pool == nil || len(key) < 10 {
		return ""
	}
	var uid string
	db.Pool.QueryRow(ctx, "UPDATE device_tokens SET last_seen = NOW() WHERE token = $1 AND kind IN ('socket', 'key') RETURNING user_id", key).Scan(&uid)
	return uid
}

// DeviceAct runs a notification button tapped in the Android app: "reply"
// sends text to the chat the notification came from, "ready" tells the match
// opponent you're ready. url is the notification's link.
func DeviceAct(ctx context.Context, key, action, link, text string) error {
	uid := DeviceUser(ctx, key)
	if uid == "" {
		return userErr(401, "This phone is signed out. Open CrestArena and sign in again.")
	}
	u, err := url.Parse(link)
	if err != nil {
		return userErr(400, "Unknown chat")
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) != 2 {
		return userErr(400, "Unknown chat")
	}
	switch {
	case action == "ready" && parts[0] == "match":
		_, err = PingOpponent(ctx, parts[1], uid)
	case action == "reply" && parts[0] == "messages":
		_, err = SendDM(ctx, uid, parts[1], text)
	case action == "reply" && parts[0] == "tournaments":
		_, err = SendCupChat(ctx, parts[1], uid, false, text)
	case action == "reply" && parts[0] == "match":
		_, err = SendChat(ctx, parts[1], uid, text)
	default:
		return userErr(400, "Unknown chat")
	}
	return err
}

// ServeDeviceSocket runs one app's backup connection until it drops.
func ServeDeviceSocket(c *websocket.Conn) {
	uid := DeviceUser(context.Background(), c.Query("key"))
	if uid == "" {
		c.WriteMessage(websocket.CloseMessage, websocket.FormatCloseMessage(4001, "unknown device"))
		c.Close()
		return
	}
	dc := &devConn{conn: c, send: make(chan []byte, 32)}
	deviceSockets.add(uid, dc)
	defer deviceSockets.remove(uid, dc)
	done := make(chan struct{})
	go func() {
		ping := time.NewTicker(25 * time.Second)
		defer ping.Stop()
		for {
			select {
			case b := <-dc.send:
				c.SetWriteDeadline(time.Now().Add(10 * time.Second))
				if c.WriteMessage(websocket.TextMessage, b) != nil {
					c.Close()
					return
				}
			case <-ping.C:
				c.SetWriteDeadline(time.Now().Add(10 * time.Second))
				if c.WriteMessage(websocket.PingMessage, nil) != nil {
					c.Close()
					return
				}
			case <-done:
				return
			}
		}
	}()
	c.SetReadDeadline(time.Now().Add(90 * time.Second))
	c.SetPongHandler(func(string) error { c.SetReadDeadline(time.Now().Add(90 * time.Second)); return nil })
	for {
		if _, _, err := c.ReadMessage(); err != nil {
			break
		}
		c.SetReadDeadline(time.Now().Add(90 * time.Second))
	}
	close(done)
}
