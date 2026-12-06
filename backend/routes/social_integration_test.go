package routes

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"

	"betelite-go/config"
	"betelite-go/db"
	"betelite-go/services"
	"betelite-go/ws"
)

// Runs only with a real database: TEST_DATABASE_URL=postgres://... go test ./routes/
func TestCupChatAndDMs(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	config.Load()
	ctx := context.Background()
	if err := db.Connect(ctx, url); err != nil {
		t.Fatal(err)
	}
	if err := db.RunMigrations(ctx); err != nil {
		t.Fatal(err)
	}
	hub := ws.NewHub()
	go hub.Run()
	services.Hub = hub
	p := fmt.Sprintf("so%d", os.Getpid())
	uid := func(u string) string { return "dev-" + p + u }
	app := fiber.New()
	api := app.Group("/api")
	SetupSocialRoutes(api)
	SetupMembershipRoutes(api)
	call := func(user, method, path string, body any) (int, map[string]any) {
		var r io.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			r = strings.NewReader(string(b))
		}
		req := httptest.NewRequest(method, path, r)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer dev:"+p+user)
		res, err := app.Test(req, -1)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]any{}
		json.NewDecoder(res.Body).Decode(&out)
		return res.StatusCode, out
	}
	for _, u := range []string{"a", "b", "stranger"} {
		call(u, "GET", "/api/membership", nil)
	}
	tid := p + "-cup"
	if _, err := db.Pool.Exec(ctx, `INSERT INTO tournaments (id, name, game, mode, format, currency, max_players, prizes, status) VALUES ($1,$1,'dls','knockout','knockout','NGN',8,'{"GHS":[5000],"NGN":[500000]}'::jsonb,'open')`, tid); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool.Exec(ctx, "INSERT INTO tournament_players (tournament_id, user_id) VALUES ($1,$2), ($1,$3)", tid, uid("a"), uid("b")); err != nil {
		t.Fatal(err)
	}

	// Cup chat: players only.
	if code, _ := call("stranger", "GET", "/api/tournaments/"+tid+"/chat", nil); code != 403 {
		t.Fatalf("stranger read cup chat: %d", code)
	}
	if code, out := call("a", "POST", "/api/tournaments/"+tid+"/chat", map[string]string{"text": "Good luck everyone"}); code != 200 {
		t.Fatalf("cup chat send: %d %v", code, out)
	}
	if code, _ := call("a", "POST", "/api/tournaments/"+tid+"/chat", map[string]string{"text": "join www.scam.example"}); code != 400 {
		t.Fatalf("link allowed: %d", code)
	}
	code, out := call("b", "GET", "/api/tournaments/"+tid+"/chat", nil)
	chat, _ := out["chat"].(map[string]any)
	if code != 200 || chat == nil || len(chat["messages"].([]any)) != 1 || len(chat["members"].([]any)) != 2 {
		t.Fatalf("cup chat read: %d %v", code, out)
	}

	// DMs: allowed between cup-mates, not to strangers (until they write first).
	if code, out := call("a", "POST", "/api/dm/"+uid("b"), map[string]string{"text": "Play at 8?"}); code != 200 {
		t.Fatalf("dm cup-mate: %d %v", code, out)
	}
	if code, _ := call("a", "POST", "/api/dm/"+uid("stranger"), map[string]string{"text": "hey"}); code != 403 {
		t.Fatalf("dm stranger allowed: %d", code)
	}
	_, out = call("b", "GET", "/api/dm", nil)
	if out["unread"].(float64) != 1 {
		t.Fatalf("unread: %v", out)
	}
	call("b", "GET", "/api/dm/"+uid("a"), nil) // reading marks it read
	_, out = call("b", "GET", "/api/dm", nil)
	if out["unread"].(float64) != 0 {
		t.Fatalf("still unread after reading: %v", out)
	}
	// The stranger writes first? Not allowed either (no shared cup) — but once
	// "a" is messaged by someone, "a" can reply. Simulate with b → a reply.
	if code, _ := call("b", "POST", "/api/dm/"+uid("a"), map[string]string{"text": "Yes 8 works"}); code != 200 {
		t.Fatalf("reply: %d", code)
	}
	// Block stops both directions.
	call("b", "POST", "/api/dm/"+uid("a")+"/block", map[string]bool{"block": true})
	if code, _ := call("a", "POST", "/api/dm/"+uid("b"), map[string]string{"text": "hello?"}); code != 403 {
		t.Fatalf("message after block: %d", code)
	}
	call("b", "POST", "/api/dm/"+uid("a")+"/block", map[string]bool{"block": false})
	if code, _ := call("a", "POST", "/api/dm/"+uid("b"), map[string]string{"text": "hello again"}); code != 200 {
		t.Fatalf("message after unblock: %d", code)
	}
	// Presence endpoint answers (nobody connected in tests).
	if code, out := call("a", "POST", "/api/presence", map[string]any{"ids": []string{uid("b")}}); code != 200 || out["online"] == nil {
		t.Fatalf("presence: %d %v", code, out)
	}
}
