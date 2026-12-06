package services

import (
	"context"
	"sync"
	"time"

	"betelite-go/config"
	"betelite-go/db"
	"betelite-go/ws"
)

// Admin watch list: admins star players and get a phone alert when one of
// them opens the app.

const watchAlertGap = 15 * time.Minute // one "is online" alert per player per 15 min

var (
	watchMu   sync.Mutex
	watchLast = map[string]time.Time{}
)

// OnUserOnline runs when a player opens the app on their first device.
func OnUserOnline(uid string) {
	if db.Pool == nil || uid == "" {
		return
	}
	watchMu.Lock()
	if t, ok := watchLast[uid]; ok && time.Since(t) < watchAlertGap {
		watchMu.Unlock()
		return
	}
	watchLast[uid] = time.Now()
	if len(watchLast) > 20000 {
		for k, t := range watchLast {
			if time.Since(t) > watchAlertGap {
				delete(watchLast, k)
			}
		}
	}
	watchMu.Unlock()

	ctx := context.Background()
	// Still an admin (or the owner)? Removed admins stop getting alerts.
	rows, err := db.Pool.Query(ctx, `SELECT w.admin_id FROM admin_watch w JOIN users a ON a.id = w.admin_id
		WHERE w.user_id = $1 AND w.admin_id <> $1
		  AND (EXISTS (SELECT 1 FROM admin_roles r WHERE r.user_id = w.admin_id) OR (a.email <> '' AND LOWER(a.email) = LOWER($2)))`, uid, config.Cfg.AdminEmail)
	if err != nil {
		return
	}
	var admins []string
	for rows.Next() {
		var a string
		if rows.Scan(&a) == nil {
			admins = append(admins, a)
		}
	}
	rows.Close()
	if len(admins) == 0 {
		return
	}
	name := Username(ctx, uid)
	for _, a := range admins {
		Notify(a, "watch_online", name+" is online", name+" just opened CrestArena.", "/admin/users/"+uid, map[string]any{"userId": uid})
	}
}

// SetWatch stars or un-stars a player for an admin.
func SetWatch(ctx context.Context, admin, uid string, on bool) error {
	if admin == uid {
		return userErr(400, "That's you")
	}
	if !on {
		_, err := db.Pool.Exec(ctx, "DELETE FROM admin_watch WHERE admin_id = $1 AND user_id = $2", admin, uid)
		return err
	}
	var n int
	db.Pool.QueryRow(ctx, "SELECT COUNT(*) FROM admin_watch WHERE admin_id = $1", admin).Scan(&n)
	if n >= 200 {
		return userErr(400, "Your watch list is full (200 players)")
	}
	tag, err := db.Pool.Exec(ctx, "INSERT INTO admin_watch (admin_id, user_id) SELECT $1, id FROM users WHERE id = $2 ON CONFLICT DO NOTHING", admin, uid)
	if err == nil && tag.RowsAffected() == 0 {
		var exists bool
		db.Pool.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM users WHERE id = $1)", uid).Scan(&exists)
		if !exists {
			return userErr(404, "Player not found")
		}
	}
	return err
}

type WatchedPlayer struct {
	UserID   string `json:"userId"`
	Username string `json:"username"`
	Online   bool   `json:"online"`
}

// WatchList: the admin's starred players, online ones first.
func WatchList(ctx context.Context, admin string) ([]WatchedPlayer, error) {
	rows, err := db.Pool.Query(ctx, `SELECT u.id, COALESCE(u.username,'') FROM admin_watch w JOIN users u ON u.id = w.user_id
		WHERE w.admin_id = $1 ORDER BY w.created_at DESC`, admin)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []WatchedPlayer{}
	ids := []string{}
	for rows.Next() {
		var p WatchedPlayer
		if rows.Scan(&p.UserID, &p.Username) == nil {
			out = append(out, p)
			ids = append(ids, p.UserID)
		}
	}
	online := OnlineAmong(ids)
	on, off := []WatchedPlayer{}, []WatchedPlayer{}
	for _, p := range out {
		p.Online = online[p.UserID]
		if p.Online {
			on = append(on, p)
		} else {
			off = append(off, p)
		}
	}
	return append(on, off...), rows.Err()
}

// IsWatching: has this admin starred this player?
func IsWatching(ctx context.Context, admin, uid string) bool {
	var ok bool
	db.Pool.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM admin_watch WHERE admin_id = $1 AND user_id = $2)", admin, uid).Scan(&ok)
	return ok
}

// OnlinePlayers: how many signed-in players have the app open.
func OnlinePlayers() int {
	if Hub == nil {
		return 0
	}
	return len(Hub.Online())
}

// SendTestPush sends a strong test notification to the player's own devices.
func SendTestPush(uid string, admin bool) {
	time.Sleep(10 * time.Second) // time to lock the phone and see it arrive
	p := map[string]any{"title": "Test notification", "body": "Notifications are working on this phone. 🎮", "url": "/", "tag": "test_push", "kind": "chat", "line": "CrestArena: notifications are working"}
	if admin {
		p["level"] = "admin"
	}
	res := sendPush(uid, p)
	if Hub != nil {
		ws.SendEvent(Hub, uid, "push_test", res)
	}
}
