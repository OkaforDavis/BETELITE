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
)

// Runs only with a real database: TEST_DATABASE_URL=postgres://... go test ./routes/
func TestAppDevices(t *testing.T) {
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
	p := fmt.Sprintf("dv%d", os.Getpid())
	uid := "dev-" + p + "a"
	app := fiber.New()
	api := app.Group("/api")
	SetupMembershipRoutes(api)
	SetupSocialRoutes(api)
	call := func(method, path string, body any) (int, map[string]any) {
		var r io.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			r = strings.NewReader(string(b))
		}
		req := httptest.NewRequest(method, path, r)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer dev:"+p+"a")
		res, err := app.Test(req, -1)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]any{}
		json.NewDecoder(res.Body).Decode(&out)
		return res.StatusCode, out
	}
	call("GET", "/api/membership", nil) // creates the user

	if code, _ := call("POST", "/api/notifications/device", map[string]string{"kind": "fcm", "token": "short"}); code != 400 {
		t.Fatalf("short token accepted: %d", code)
	}
	tok := "fcm-" + p + strings.Repeat("x", 40)
	code0, out0 := call("POST", "/api/notifications/device", map[string]string{"kind": "fcm", "token": tok})
	actKey, _ := out0["key"].(string)
	if code0 != 200 || !strings.HasPrefix(actKey, "dk_") {
		t.Fatalf("fcm register should return an action key: %d %v", code0, out0)
	}
	if services.DeviceUser(ctx, actKey) != uid {
		t.Fatal("action key not linked to the player")
	}
	// Notification buttons: bad key, unknown link, real link to a missing match.
	if code, _ := call("POST", "/api/device/act", map[string]string{"key": "dk_nope", "action": "reply", "url": "/messages/x", "text": "hi"}); code != 401 {
		t.Fatalf("bad key: %d", code)
	}
	if code, _ := call("POST", "/api/device/act", map[string]string{"key": actKey, "action": "reply", "url": "/wallet", "text": "hi"}); code != 400 {
		t.Fatalf("unknown link: %d", code)
	}
	if code, _ := call("POST", "/api/device/act", map[string]string{"key": actKey, "action": "ready", "url": "/match/nope", "text": ""}); code < 400 {
		t.Fatalf("missing match accepted: %d", code)
	}
	code, out := call("POST", "/api/notifications/device", map[string]string{"kind": "socket"})
	key, _ := out["key"].(string)
	if code != 200 || !strings.HasPrefix(key, "dk_") {
		t.Fatalf("socket register: %d %v", code, out)
	}
	if got := services.DeviceUser(ctx, key); got != uid {
		t.Fatalf("DeviceUser = %q, want %q", got, uid)
	}
	if n := services.PushDevices(ctx, uid); n != 2 {
		t.Fatalf("PushDevices = %d, want 2", n)
	}
	if code, out := call("POST", "/api/notifications/test", nil); code != 200 || out["devices"] != float64(2) {
		t.Fatalf("test push: %d %v", code, out)
	}
	call("POST", "/api/notifications/device/remove", map[string]string{"token": tok})
	call("POST", "/api/notifications/device/remove", map[string]string{"token": key})
	call("POST", "/api/notifications/device/remove", map[string]string{"token": actKey})
	if n := services.PushDevices(ctx, uid); n != 0 {
		t.Fatalf("after remove PushDevices = %d", n)
	}
	if services.DeviceUser(ctx, key) != "" {
		t.Fatal("removed key still works")
	}
}
