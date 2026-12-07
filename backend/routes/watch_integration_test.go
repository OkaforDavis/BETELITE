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
	"time"

	"github.com/gofiber/fiber/v2"

	"betelite-go/config"
	"betelite-go/db"
	"betelite-go/services"
	"betelite-go/ws"
)

// Runs only with a real database: TEST_DATABASE_URL=postgres://... go test ./routes/
func TestAdminWatchList(t *testing.T) {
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
	p := fmt.Sprintf("wa%d", os.Getpid())
	uid := func(u string) string { return "dev-" + p + u }
	config.Cfg.AdminEmail = uid("owner") + "@example.com"
	app := fiber.New()
	api := app.Group("/api")
	SetupAdminRoutes(api)
	SetupMembershipRoutes(api)
	SetupSocialRoutes(api)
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
	for _, u := range []string{"owner", "player", "nobody"} {
		call(u, "GET", "/api/membership", nil)
		db.Pool.Exec(ctx, "UPDATE users SET email = id || '@example.com' WHERE id = $1", uid(u))
	}

	if code, _ := call("nobody", "POST", "/api/admin/users/"+uid("player")+"/watch", map[string]bool{"on": true}); code != 403 {
		t.Fatalf("non-admin could watch: %d", code)
	}
	if code, out := call("owner", "POST", "/api/admin/users/"+uid("player")+"/watch", map[string]bool{"on": true}); code != 200 {
		t.Fatalf("watch: %d %v", code, out)
	}
	_, out := call("owner", "GET", "/api/admin/online", nil)
	if w, _ := out["watch"].([]any); len(w) != 1 {
		t.Fatalf("watch list: %v", out)
	}

	// The player opens the app → the owner gets a "watch_online" notification.
	services.OnUserOnline(uid("player"))
	services.OnUserOnline(uid("player")) // a reconnect right after: no second alert
	time.Sleep(200 * time.Millisecond)
	var n int
	db.Pool.QueryRow(ctx, "SELECT COUNT(*) FROM notifications WHERE user_id = $1 AND type = 'watch_online'", uid("owner")).Scan(&n)
	if n != 1 {
		t.Fatalf("watch alerts: %d", n)
	}

	call("owner", "POST", "/api/admin/users/"+uid("player")+"/watch", map[string]bool{"on": false})
	_, out = call("owner", "GET", "/api/admin/online", nil)
	if w, _ := out["watch"].([]any); len(w) != 0 {
		t.Fatalf("unwatch: %v", out)
	}
	if code, out := call("player", "GET", "/api/online-count", nil); code != 200 || out["count"] == nil {
		t.Fatalf("online count: %d %v", code, out)
	}

	// Test notification: says how many devices are signed up.
	if code, out := call("player", "POST", "/api/notifications/test", nil); code != 200 || out["devices"] != float64(0) {
		t.Fatalf("test push with no devices: %d %v", code, out)
	}
	db.Pool.Exec(ctx, "INSERT INTO push_subscriptions (user_id, endpoint, p256dh, auth) VALUES ($1, $2, 'k', 'a') ON CONFLICT DO NOTHING", uid("player"), "https://push.example.com/"+p)
	if code, out := call("player", "POST", "/api/notifications/test", nil); code != 200 || out["devices"] != float64(1) {
		t.Fatalf("test push with a device: %d %v", code, out)
	}
	if n := services.PushDevices(ctx, uid("player")); n != 1 {
		t.Fatalf("PushDevices = %d", n)
	}

	// Admin player search: by letters anywhere in the name, "starts with" first, paging and total.
	db.Pool.Exec(ctx, "UPDATE users SET username = 'Zplayer'||$2, balance = 900 WHERE id = $1", uid("player"), p)
	db.Pool.Exec(ctx, "UPDATE users SET username = 'Azplayer'||$2, balance = 100 WHERE id = $1", uid("nobody"), p)
	_, out = call("owner", "GET", "/api/admin/users?q=zplayer"+p, nil)
	list, _ := out["users"].([]any)
	if len(list) != 2 || out["total"] != float64(2) || list[0].(map[string]any)["id"] != uid("player") {
		t.Fatalf("search zplayer: %v", out)
	}
	_, out = call("owner", "GET", "/api/admin/users?q=zplayer"+p+"&sort=balance", nil)
	if l, _ := out["users"].([]any); len(l) != 2 || l[0].(map[string]any)["id"] != uid("player") {
		t.Fatalf("sort by balance: %v", out)
	}
	_, out = call("owner", "GET", "/api/admin/users?q=%25", nil) // a literal % matches nobody
	if out["total"] != float64(0) {
		t.Fatalf("%% search: %v", out["total"])
	}
	if _, out = call("owner", "GET", "/api/admin/users", nil); out["total"].(float64) < 3 {
		t.Fatalf("empty search should list everyone: %v", out["total"])
	}
}
