package services

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/url"
	"strings"
	"unicode/utf8"

	webpush "github.com/SherClockHolmes/webpush-go"

	"betelite-go/config"
	"betelite-go/db"
	"betelite-go/utils"
	"betelite-go/ws"
)

// Hub is the WebSocket hub used to push live updates; set at startup.
var Hub *ws.Hub

// Notify stores an in-app notification, pushes it live over WebSocket and
// sends a Web Push to the user's devices (when they allow push). url is the
// in-app route to open when the notification is tapped.
func Notify(uid, kind, title, message, url string, meta map[string]any) {
	if uid == "" {
		return
	}
	ctx := context.Background()
	id := "ntf_" + utils.GenerateBaseID()
	if meta == nil {
		meta = map[string]any{}
	}
	meta["url"] = url
	metaJSON, _ := json.Marshal(meta)

	if db.Pool != nil {
		if _, err := db.Pool.Exec(ctx,
			"INSERT INTO notifications (id, user_id, type, title, message, metadata) VALUES ($1,$2,$3,$4,$5,$6::jsonb)",
			id, uid, kind, title, message, string(metaJSON)); err != nil {
			log.Printf("[NOTIFY] store failed for %s: %v", uid, err)
		}
	}

	if Hub != nil {
		ws.SendEvent(Hub, uid, "notification", map[string]any{
			"id": id, "type": kind, "title": title, "message": message, "metadata": meta,
		})
	}

	payload := map[string]any{"title": title, "body": message, "url": url, "tag": kind, "id": id}
	if kind == "admin_review" || kind == "watch_online" {
		// Admin alerts: strongest buzz, stay on screen, and never replace each other.
		payload["level"] = "admin"
		payload["tag"] = kind + "_" + id
	}
	go sendPush(uid, payload)
}

// ChatPush buzzes each player's phone for a chat message. The app groups them:
// one notification per chat ("3 new messages") that buzzes again every time.
func ChatPush(to []string, from, title, body, url, tag string) {
	preview := body
	if utf8.RuneCountInString(preview) > 120 {
		preview = string([]rune(preview)[:120]) + "…"
	}
	for _, uid := range to {
		if uid == "" || !chatPushAllowed(tag+":"+uid) {
			continue
		}
		go sendPush(uid, map[string]any{"title": title, "body": from + ": " + preview, "line": from + ": " + preview,
			"url": url, "tag": tag, "kind": "chat"})
	}
}

// PushResult says what happened when a push was sent to one player.
type PushResult struct {
	Devices   int      `json:"devices"`   // phones/browsers signed up for notifications
	Delivered int      `json:"delivered"` // accepted by the phone's push service
	Errors    []string `json:"errors,omitempty"`
}

func sendPush(uid string, payload map[string]any) (res PushResult) {
	if db.Pool == nil {
		res.Errors = append(res.Errors, "notifications are not set up on the server")
		return
	}
	ctx := context.Background()

	var enabled bool = true
	db.Pool.QueryRow(ctx, "SELECT push_notifications FROM users WHERE id = $1", uid).Scan(&enabled)
	if !enabled {
		res.Errors = append(res.Errors, "notifications are turned off in your profile")
		return
	}

	// The Android app first (Google's delivery or the backup connection).
	sendToApp(ctx, uid, payload, &res)
	if config.Cfg.VAPIDPrivateKey == "" {
		return
	}

	body, _ := json.Marshal(payload)
	rows, err := db.Pool.Query(ctx, "SELECT endpoint, p256dh, auth FROM push_subscriptions WHERE user_id = $1", uid)
	if err != nil {
		res.Errors = append(res.Errors, "couldn't read your devices")
		return
	}
	var subs []webpush.Subscription
	for rows.Next() {
		var s webpush.Subscription
		if rows.Scan(&s.Endpoint, &s.Keys.P256dh, &s.Keys.Auth) == nil {
			subs = append(subs, s)
		}
	}
	rows.Close()
	res.Devices += len(subs)

	for _, s := range subs {
		resp, err := webpush.SendNotification(body, &s, &webpush.Options{
			Subscriber:      "mailto:" + config.Cfg.AdminEmail,
			VAPIDPublicKey:  config.Cfg.VAPIDPublicKey,
			VAPIDPrivateKey: config.Cfg.VAPIDPrivateKey,
			TTL:             60 * 60 * 24,
			Urgency:         webpush.UrgencyHigh,
		})
		if err != nil {
			log.Printf("[PUSH] send failed: %v", err)
			res.Errors = append(res.Errors, "couldn't reach the push service")
			continue
		}
		code := resp.StatusCode
		var detail []byte
		if code >= 300 {
			detail, _ = io.ReadAll(io.LimitReader(resp.Body, 300))
		}
		resp.Body.Close()
		switch {
		case code >= 200 && code < 300:
			res.Delivered++
		case code == 404 || code == 410:
			// The phone threw this sign-up away; the app signs up again next time it opens.
			db.Pool.Exec(ctx, "DELETE FROM push_subscriptions WHERE endpoint = $1", s.Endpoint)
			res.Errors = append(res.Errors, "an old device sign-up expired and was removed")
		default:
			// 403 usually means the sign-up was made with a different server key.
			log.Printf("[PUSH] %s rejected push for %s: %d %s", pushHost(s.Endpoint), uid, code, strings.TrimSpace(string(detail)))
			res.Errors = append(res.Errors, fmt.Sprintf("the push service refused it (%d)", code))
		}
	}
	return
}

func pushHost(endpoint string) string {
	if u, err := url.Parse(endpoint); err == nil {
		return u.Host
	}
	return "?"
}

// PushDevices counts the devices a player has signed up for notifications.
func PushDevices(ctx context.Context, uid string) int {
	if db.Pool == nil {
		return 0
	}
	var n int
	db.Pool.QueryRow(ctx, `SELECT (SELECT COUNT(*) FROM push_subscriptions WHERE user_id = $1)
		+ (SELECT COUNT(*) FROM device_tokens WHERE user_id = $1 AND kind IN ('fcm', 'socket'))`, uid).Scan(&n)
	return n
}
