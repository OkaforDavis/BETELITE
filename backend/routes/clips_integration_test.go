package routes

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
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
func TestClips(t *testing.T) {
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
	p := fmt.Sprintf("cl%d", os.Getpid())
	uid := func(u string) string { return "dev-" + p + u }
	config.Cfg.AdminEmail = uid("owner") + "@example.com"
	app := fiber.New(fiber.Config{BodyLimit: 26 << 20})
	api := app.Group("/api")
	SetupClipRoutes(api)
	SetupMembershipRoutes(api)

	do := func(user, method, path string, body io.Reader, ctype string) (int, map[string]any) {
		req := httptest.NewRequest(method, path, body)
		if ctype != "" {
			req.Header.Set("Content-Type", ctype)
		}
		req.Header.Set("Authorization", "Bearer dev:"+p+user)
		res, err := app.Test(req, -1)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]any{}
		json.NewDecoder(res.Body).Decode(&out)
		return res.StatusCode, out
	}
	post := func(user, path string, body any) (int, map[string]any) {
		b, _ := json.Marshal(body)
		return do(user, "POST", path, strings.NewReader(string(b)), "application/json")
	}
	for _, u := range []string{"owner", "maker", "fan"} {
		do(u, "GET", "/api/membership", nil, "")
		db.Pool.Exec(ctx, "UPDATE users SET email = id || '@example.com', currency = 'NGN' WHERE id = $1", uid(u))
	}
	fakeMP4 := append([]byte{0, 0, 0, 0x18, 'f', 't', 'y', 'p', 'i', 's', 'o', 'm'}, bytes.Repeat([]byte{1}, 2000)...)
	upload := func(user, title string, video []byte, secs int) (int, map[string]any) {
		var body bytes.Buffer
		w := multipart.NewWriter(&body)
		fw, _ := w.CreateFormFile("video", "clip.mp4")
		fw.Write(video)
		w.WriteField("game", "codm")
		w.WriteField("title", title)
		w.WriteField("seconds", fmt.Sprint(secs))
		w.Close()
		return do(user, "POST", "/api/clips", &body, w.FormDataContentType())
	}

	if code, _ := upload("maker", "Triple kill", []byte("not a video at all, just text"), 20); code != 400 {
		t.Fatalf("non-video accepted: %d", code)
	}
	if code, _ := upload("maker", "Too long", fakeMP4, 90); code != 400 {
		t.Fatalf("90 s clip accepted: %d", code)
	}
	code, out := upload("maker", "Triple kill on Nuketown", fakeMP4, 32)
	if code != 200 {
		t.Fatalf("upload: %d %v", code, out)
	}
	id := out["id"].(string)

	// Pending: not in the feed, only the owner/admin can play it.
	inFeed := func() bool {
		_, out := do("fan", "GET", "/api/clips", nil, "")
		for _, c := range out["clips"].([]any) {
			if c.(map[string]any)["id"] == id {
				return true
			}
		}
		return false
	}
	if inFeed() {
		t.Fatal("pending clip in the feed")
	}
	if code, _ := do("fan", "GET", "/api/clips/"+id+"/video", nil, ""); code != 404 {
		t.Fatalf("fan played a pending clip: %d", code)
	}
	if code, _ := do("maker", "GET", "/api/clips/"+id+"/video", nil, ""); code != 200 {
		t.Fatalf("owner can't play own clip: %d", code)
	}
	if code, _ := post("fan", "/api/admin/clips/"+id+"/review", map[string]string{"action": "approve"}); code != 403 {
		t.Fatalf("non-admin reviewed: %d", code)
	}
	if code, out := post("owner", "/api/admin/clips/"+id+"/review", map[string]string{"action": "approve"}); code != 200 {
		t.Fatalf("approve: %d %v", code, out)
	}

	// Feed, range request (phones), likes.
	if !inFeed() {
		t.Fatal("approved clip not in feed")
	}
	req := httptest.NewRequest("GET", "/api/clips/"+id+"/video", nil)
	req.Header.Set("Authorization", "Bearer dev:"+p+"fan")
	req.Header.Set("Range", "bytes=0-99")
	res, _ := app.Test(req, -1)
	if res.StatusCode != 206 {
		t.Fatalf("range request: %d", res.StatusCode)
	}
	if code, _ := post("maker", "/api/clips/"+id+"/like", nil); code != 400 {
		t.Fatalf("liked own clip: %d", code)
	}
	if code, out := post("fan", "/api/clips/"+id+"/like", nil); code != 200 || out["likes"].(float64) != 1 {
		t.Fatalf("like: %d %v", code, out)
	}

	// Reward once.
	var before int64
	db.Pool.QueryRow(ctx, "SELECT balance FROM users WHERE id = $1", uid("maker")).Scan(&before)
	if code, out := post("owner", "/api/admin/clips/"+id+"/reward", nil); code != 200 {
		t.Fatalf("reward: %d %v", code, out)
	}
	var after int64
	db.Pool.QueryRow(ctx, "SELECT balance FROM users WHERE id = $1", uid("maker")).Scan(&after)
	if after-before != services.ClipReward["NGN"] {
		t.Fatalf("reward paid %d", after-before)
	}
	if code, _ := post("owner", "/api/admin/clips/"+id+"/reward", nil); code != 409 {
		t.Fatalf("rewarded twice: %d", code)
	}

	// Pending limit.
	for i := 0; i < 3; i++ {
		upload("maker", fmt.Sprintf("More clips %d", i), fakeMP4, 10)
	}
	if code, _ := upload("maker", "One too many", fakeMP4, 10); code != 429 {
		t.Fatalf("pending limit not enforced: %d", code)
	}
}
