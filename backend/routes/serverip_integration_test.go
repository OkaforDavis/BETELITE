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
)

// Runs only with a real database: TEST_DATABASE_URL=postgres://... go test ./routes/
func TestServerIPsAdmin(t *testing.T) {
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
	p := fmt.Sprintf("si%d", os.Getpid())
	config.Cfg.AdminEmail = "dev-" + p + "owner@example.com"
	app := fiber.New()
	api := app.Group("/api")
	SetupAdminRoutes(api)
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
	for _, u := range []string{"owner", "player"} {
		call(u, "GET", "/api/membership", nil)
		db.Pool.Exec(ctx, "UPDATE users SET email = id || '@example.com' WHERE id = $1", "dev-"+p+u)
	}
	if code, _ := call("player", "POST", "/api/admin/server-ips/74.220.48.57/added", map[string]bool{"added": true}); code != 403 {
		t.Fatalf("non-admin could mark: %d", code)
	}
	if code, out := call("owner", "POST", "/api/admin/server-ips/74.220.48.57/added", map[string]bool{"added": true}); code != 200 {
		t.Fatalf("mark added: %d %v", code, out)
	}
	if code, _ := call("owner", "POST", "/api/admin/server-ips/not-an-ip/added", map[string]bool{"added": true}); code != 400 {
		t.Fatalf("bad ip accepted: %d", code)
	}
	var added bool
	db.Pool.QueryRow(ctx, "SELECT added FROM server_ips WHERE ip = '74.220.48.57'").Scan(&added)
	if !added {
		t.Fatal("address not saved as added")
	}
	code, out := call("owner", "GET", "/api/admin/server-ips", nil)
	if code != 200 || out["ips"] == nil {
		t.Fatalf("list: %d %v", code, out)
	}
}
