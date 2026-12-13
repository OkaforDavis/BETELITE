package routes

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/gofiber/fiber/v2"

	"betelite-go/config"
	"betelite-go/db"
	"betelite-go/services"
	"betelite-go/ws"
)

// Runs only with a real database: TEST_DATABASE_URL=postgres://... go test ./routes/
func TestCommunities(t *testing.T) {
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
	p := fmt.Sprintf("cm%d", os.Getpid())
	uid := func(u string) string { return "dev-" + p + u }
	app := fiber.New()
	api := app.Group("/api")
	SetupCommunityRoutes(api)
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
	for _, u := range []string{"a", "b", "c", "d", "e", "mod", "admin"} {
		call(u, "GET", "/api/membership", nil)
	}
	if _, err := db.Pool.Exec(ctx, "INSERT INTO admin_roles (user_id, perms, added_by) VALUES ($1, ARRAY['users'], 'test') ON CONFLICT (user_id) DO UPDATE SET perms = EXCLUDED.perms", uid("admin")); err != nil {
		t.Fatal(err)
	}
	const G = "free_fire"
	// Communities are shared per game: start this test database from empty ones.
	for _, q := range []string{"DELETE FROM community_messages", "DELETE FROM community_posts", "DELETE FROM community_members"} {
		if _, err := db.Pool.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	base := "/api/communities/" + G
	mustOK := func(what string, code int, out map[string]any) {
		t.Helper()
		if code != 200 {
			t.Fatalf("%s: %d %v", what, code, out)
		}
	}
	mustCode := func(what string, want, code int, out map[string]any) {
		t.Helper()
		if code != want {
			t.Fatalf("%s: want %d, got %d %v", what, want, code, out)
		}
	}

	// One community per game, readable by anyone signed in.
	code, out := call("a", "GET", "/api/communities", nil)
	mustOK("list", code, out)
	if n := len(out["communities"].([]any)); n != len(services.Games()) {
		t.Fatalf("want %d communities, got %d", len(services.Games()), n)
	}
	code, out = call("a", "GET", "/api/communities/not_a_game", nil)
	mustCode("unknown game", 404, code, out)
	code, out = call("a", "GET", base, nil)
	mustOK("read before joining", code, out)

	// Chat needs membership.
	code, out = call("a", "POST", base+"/messages", map[string]string{"text": "hi"})
	mustCode("chat before joining", 403, code, out)
	for _, u := range []string{"a", "b", "c", "d", "e"} {
		code, out = call(u, "POST", base+"/join", nil)
		mustOK("join "+u, code, out)
	}
	code, out = call("a", "POST", base+"/join", nil)
	mustOK("join twice", code, out)
	code, out = call("a", "POST", base+"/messages", map[string]string{"text": "Anyone for Clash Squad?"})
	mustOK("send", code, out)
	first := out["message"].(map[string]any)["id"].(string)
	code, out = call("a", "POST", base+"/messages", map[string]string{"text": "Anyone for Clash Squad?"})
	mustCode("duplicate message", 429, code, out)
	code, out = call("b", "POST", base+"/messages", map[string]string{"text": "join www.scam.example"})
	mustCode("link", 400, code, out)
	code, out = call("b", "POST", base+"/messages", map[string]string{"text": "Me! Heroic rank", "replyTo": first})
	mustOK("reply", code, out)
	if r, _ := out["message"].(map[string]any)["reply"].(map[string]any); r == nil || r["id"] != first {
		t.Fatalf("reply not linked: %v", out)
	}
	code, out = call("b", "POST", base+"/messages", map[string]string{"text": "x", "replyTo": "km_nope"})
	mustCode("reply to missing message", 404, code, out)
	// Replying to a message in another game's community isn't allowed.
	code, out = call("b", "POST", "/api/communities/codm/join", nil)
	mustOK("join codm", code, out)
	code, out = call("b", "POST", "/api/communities/codm/messages", map[string]string{"text": "x", "replyTo": first})
	mustCode("cross-community reply", 404, code, out)

	code, out = call("c", "GET", base, nil)
	mustOK("read", code, out)
	cv := out["community"].(map[string]any)
	if cv["joined"] != true || cv["members"].(float64) != 5 || len(cv["messages"].([]any)) != 2 || cv["canModerate"] != false {
		t.Fatalf("community view: %v", cv)
	}
	code, out = call("a", "GET", "/api/communities", nil)
	for _, x := range out["communities"].([]any) {
		c := x.(map[string]any)
		if c["game"] == G && (c["joined"] != true || c["members"].(float64) != 5 || c["last"] == nil) {
			t.Fatalf("summary: %v", c)
		}
	}

	// Community-mates can message each other directly.
	code, out = call("c", "POST", "/api/dm/"+uid("d"), map[string]string{"text": "Squad up?"})
	mustOK("dm community-mate", code, out)

	// Only the writer or a mod can delete; members can't mute or announce.
	code, out = call("c", "DELETE", base+"/messages/"+first, nil)
	mustCode("member deletes other's message", 403, code, out)
	code, out = call("c", "POST", base+"/mute", map[string]any{"userId": uid("a"), "hours": 2})
	mustCode("member mutes", 403, code, out)
	code, out = call("c", "POST", base+"/posts", map[string]any{"kind": "announce", "body": "Cup on Friday"})
	mustCode("member announces", 403, code, out)
	code, out = call("c", "POST", base+"/mods", map[string]any{"userId": uid("c"), "on": true})
	mustCode("member makes self mod", 403, code, out)

	// The admin picks a mod; the mod can moderate.
	code, out = call("admin", "POST", base+"/mods", map[string]any{"userId": uid("mod"), "on": true})
	mustOK("make mod", code, out)
	code, out = call("mod", "GET", base, nil)
	if out["community"].(map[string]any)["canModerate"] != true || out["community"].(map[string]any)["role"] != "mod" {
		t.Fatalf("mod view: %v", out)
	}
	code, out = call("mod", "POST", base+"/posts", map[string]any{"kind": "announce", "body": "Weekly cup on Friday, 8pm"})
	mustOK("mod announces", code, out)
	code, out = call("e", "GET", base, nil)
	if len(out["community"].(map[string]any)["pinned"].([]any)) != 1 {
		t.Fatalf("announcement not pinned: %v", out)
	}
	code, out = call("mod", "POST", base+"/mute", map[string]any{"userId": uid("e"), "hours": 2})
	mustOK("mod mutes", code, out)
	code, out = call("e", "POST", base+"/messages", map[string]string{"text": "let me talk"})
	mustCode("muted sends", 403, code, out)
	code, out = call("e", "POST", base+"/join", map[string]any{"join": false})
	mustCode("muted leaves (would clear mute)", 403, code, out)
	code, out = call("mod", "POST", base+"/mute", map[string]any{"userId": uid("e"), "hours": 0})
	mustOK("mod unmutes", code, out)
	code, out = call("e", "POST", base+"/messages", map[string]string{"text": "thanks"})
	mustOK("unmuted sends", code, out)
	code, out = call("admin", "POST", base+"/mods", map[string]any{"userId": uid("c"), "on": true})
	mustOK("make second mod", code, out)
	code, out = call("mod", "POST", base+"/mute", map[string]any{"userId": uid("c"), "hours": 2})
	mustCode("mod mutes mod", 403, code, out)
	code, out = call("admin", "POST", base+"/mods", map[string]any{"userId": uid("c"), "on": false})
	mustOK("remove mod", code, out)
	code, out = call("mod", "DELETE", base+"/messages/"+first, nil)
	mustOK("mod deletes", code, out)
	code, out = call("mod", "DELETE", base+"/messages/"+first, nil)
	mustCode("delete twice", 404, code, out)

	// Reports: three different players hide a message.
	code, out = call("a", "POST", base+"/messages", map[string]string{"text": "rude thing"})
	rude := out["message"].(map[string]any)["id"].(string)
	code, out = call("a", "POST", base+"/messages/"+rude+"/report", nil)
	mustCode("report own", 400, code, out)
	for _, u := range []string{"b", "b", "c", "d"} {
		code, out = call(u, "POST", base+"/messages/"+rude+"/report", map[string]string{"reason": "insult"})
		mustOK("report by "+u, code, out)
	}
	code, out = call("b", "GET", base, nil)
	for _, m := range out["community"].(map[string]any)["messages"].([]any) {
		if m.(map[string]any)["id"] == rude {
			t.Fatal("reported message still shown")
		}
	}

	// Squad posts: fill up and close; joining a full squad fails.
	code, out = call("a", "POST", base+"/posts", map[string]any{"kind": "squad", "body": "Need 2 for ranked BR", "mode": "Battle Royale", "rank": "Heroic", "slots": 2})
	mustOK("squad post", code, out)
	sp := out["post"].(map[string]any)["id"].(string)
	code, out = call("a", "POST", base+"/posts", map[string]any{"kind": "squad", "body": "x", "slots": 0})
	mustCode("0 slots", 400, code, out)
	code, out = call("a", "POST", base+"/posts", map[string]any{"kind": "squad", "body": "second", "slots": 1})
	mustOK("second post", code, out)
	code, out = call("a", "POST", base+"/posts", map[string]any{"kind": "squad", "body": "third", "slots": 1})
	mustCode("third open post", 429, code, out)
	code, out = call("a", "POST", base+"/posts/"+sp+"/join", nil)
	mustCode("join own squad", 400, code, out)
	code, out = call("admin", "POST", base+"/posts/"+sp+"/join", nil)
	mustCode("non-member joins squad", 403, code, out)
	// Two players race for the last spots plus one extra: exactly 2 get in.
	var wg sync.WaitGroup
	codes := make([]int, 3)
	for i, u := range []string{"b", "c", "d"} {
		wg.Add(1)
		go func(i int, u string) { defer wg.Done(); codes[i], _ = call(u, "POST", base+"/posts/"+sp+"/join", nil) }(i, u)
	}
	wg.Wait()
	ok, full := 0, 0
	for _, c := range codes {
		if c == 200 {
			ok++
		} else if c == 409 {
			full++
		}
	}
	if ok != 2 || full != 1 {
		t.Fatalf("squad race: %v", codes)
	}
	code, out = call("e", "GET", base+"/posts", nil)
	mustOK("posts", code, out)
	for _, x := range out["posts"].([]any) {
		po := x.(map[string]any)
		if po["id"] == sp && (po["closed"] != true || len(po["joined"].([]any)) != 2) {
			t.Fatalf("full squad: %v", po)
		}
	}
	// Someone leaves: the spot opens again.
	var leaver string
	for i, u := range []string{"b", "c", "d"} {
		if codes[i] == 200 {
			leaver = u
			break
		}
	}
	code, out = call(leaver, "POST", base+"/posts/"+sp+"/join", map[string]any{"in": false})
	mustOK("leave squad", code, out)
	code, out = call("e", "POST", base+"/posts/"+sp+"/join", nil)
	mustOK("join reopened squad", code, out)
	code, out = call("e", "DELETE", base+"/posts/"+sp, nil)
	mustCode("member removes other's post", 403, code, out)
	code, out = call("mod", "DELETE", base+"/posts/"+sp, nil)
	mustOK("mod removes post", code, out)

	// Online list answers (nobody has a socket open in tests).
	code, out = call("a", "GET", base+"/online", nil)
	mustOK("online", code, out)
	// Leaving works and stops chatting.
	code, out = call("d", "POST", base+"/join", map[string]any{"join": false})
	mustOK("leave", code, out)
	code, out = call("d", "POST", base+"/messages", map[string]string{"text": "still here?"})
	mustCode("chat after leaving", 403, code, out)
}
