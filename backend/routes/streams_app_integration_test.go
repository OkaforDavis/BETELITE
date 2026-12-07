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

// The Android app streams the host's screen with its own token and ends the
// stream with a key (it has no sign-in). Runs only with TEST_DATABASE_URL.
func TestAppScreenStream(t *testing.T) {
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
	p := fmt.Sprintf("ls%d", os.Getpid())
	uid := func(u string) string { return "dev-" + p + u }
	config.Cfg.AdminEmail = uid("host") + "@example.com" // the owner may go live without a plan
	config.Cfg.LiveKitAPIKey, config.Cfg.LiveKitAPISecret = "key", "secret-secret-secret-secret-secret"
	app := fiber.New()
	api := app.Group("/api")
	SetupMembershipRoutes(api)
	SetupStreamRoutes(api, hub)
	call := func(user, method, path string, body any) (int, map[string]any) {
		var r io.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			r = strings.NewReader(string(b))
		}
		req := httptest.NewRequest(method, path, r)
		req.Header.Set("Content-Type", "application/json")
		if user != "" {
			req.Header.Set("Authorization", "Bearer dev:"+p+user)
		}
		res, err := app.Test(req, -1)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]any{}
		json.NewDecoder(res.Body).Decode(&out)
		return res.StatusCode, out
	}
	for _, u := range []string{"host", "viewer"} {
		call(u, "GET", "/api/membership", nil)
	}

	code, out := call("host", "POST", "/api/streams", map[string]string{"title": "Screen test"})
	if code != 200 {
		t.Fatalf("go live: %d %v", code, out)
	}
	data, _ := out["data"].(map[string]any)
	if data == nil {
		data = out
	}
	id, _ := data["stream"].(map[string]any)["id"].(string)
	field := func(m map[string]any, k string) any {
		if d, ok := m["data"].(map[string]any); ok {
			return d[k]
		}
		return m[k]
	}

	// Only the host's app gets a key; viewers asking for "app" get a normal token.
	if _, out := call("viewer", "POST", "/api/streams/"+id+"/token", map[string]string{"device": "app"}); field(out, "appKey") != nil || field(out, "token") == nil {
		t.Fatalf("viewer app token: %v", out)
	}
	_, out = call("host", "POST", "/api/streams/"+id+"/token", map[string]string{"device": "app"})
	key, _ := field(out, "appKey").(string)
	if key == "" || field(out, "token") == nil {
		t.Fatalf("host app token: %v", out)
	}
	if _, again := call("host", "POST", "/api/streams/"+id+"/token", map[string]string{"device": "app"}); field(again, "appKey") != key {
		t.Fatalf("app key changed: %v", again)
	}

	// Wrong key: the stream stays. Right key (no sign-in): it ends.
	if _, out := call("", "POST", "/api/streams/"+id+"/end-app", map[string]string{"key": "nope"}); field(out, "ended") != false {
		t.Fatalf("wrong key ended it: %v", out)
	}
	if _, out := call("", "POST", "/api/streams/"+id+"/end-app", map[string]string{"key": key}); field(out, "ended") != true {
		t.Fatalf("end-app: %v", out)
	}
	_, out = call("", "GET", "/api/streams", nil)
	if l, _ := field(out, "streams").([]any); len(l) != 0 {
		for _, x := range l {
			if x.(map[string]any)["id"] == id {
				t.Fatalf("stream still listed: %v", out)
			}
		}
	}
}
