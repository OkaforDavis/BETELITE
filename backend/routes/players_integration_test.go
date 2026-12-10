package routes

import (
	"context"
	"encoding/json"
	"fmt"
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

// Tapping a player opens their public profile: no email, wallet or in-game ID,
// and banned players aren't shown. Runs only with TEST_DATABASE_URL.
func TestPublicPlayerProfile(t *testing.T) {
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
	p := fmt.Sprintf("pp%d", os.Getpid())
	uid := func(u string) string { return "dev-" + p + u }
	app := fiber.New()
	api := app.Group("/api")
	SetupMembershipRoutes(api)
	SetupSocialRoutes(api)
	call := func(user, path string) (int, string, map[string]any) {
		req := httptest.NewRequest("GET", path, nil)
		req.Header.Set("Authorization", "Bearer dev:"+p+user)
		res, err := app.Test(req, -1)
		if err != nil {
			t.Fatal(err)
		}
		var raw strings.Builder
		b := make([]byte, 4096)
		for {
			n, err := res.Body.Read(b)
			raw.Write(b[:n])
			if err != nil {
				break
			}
		}
		out := map[string]any{}
		json.Unmarshal([]byte(raw.String()), &out)
		if d, ok := out["data"].(map[string]any); ok {
			out = d
		}
		return res.StatusCode, raw.String(), out
	}
	for _, u := range []string{"ann", "ben"} {
		call(u, "/api/membership")
	}
	db.Pool.Exec(ctx, "UPDATE users SET username = $2, balance = 777700 WHERE id = $1", uid("ann"), "Ann"+p)
	db.Pool.Exec(ctx, "UPDATE users SET username = $2 WHERE id = $1", uid("ben"), "Ben"+p)
	db.Pool.Exec(ctx, `INSERT INTO game_profiles (user_id, game, gamertag, ingame_id) VALUES ($1, 'codm', $2, '987654321') ON CONFLICT DO NOTHING`, uid("ann"), "AnnTag"+p)

	code, raw, out := call("ben", "/api/players/"+uid("ann"))
	if code != 200 {
		t.Fatalf("profile: %d %s", code, raw)
	}
	pl, _ := out["player"].(map[string]any)
	if pl["username"] != "Ann"+p || out["me"] != false {
		t.Fatalf("profile: %s", raw)
	}
	for _, secret := range []string{"@example", "777700", "7777", "987654321", "email", "balance"} {
		if strings.Contains(raw, secret) {
			t.Fatalf("profile leaks %q: %s", secret, raw)
		}
	}
	if !strings.Contains(raw, "AnnTag"+p) {
		t.Fatalf("gamertag missing: %s", raw)
	}
	if _, _, out := call("ann", "/api/players/"+uid("ann")); out["me"] != true {
		t.Fatalf("own profile: %v", out)
	}
	db.Pool.Exec(ctx, "UPDATE users SET banned = true WHERE id = $1", uid("ann"))
	if code, raw, _ := call("ben", "/api/players/"+uid("ann")); code != 404 {
		t.Fatalf("banned player shown: %d %s", code, raw)
	}
	if code, _, _ := call("ben", "/api/players/nobody-"+p); code != 404 {
		t.Fatalf("missing player: %d", code)
	}
}
