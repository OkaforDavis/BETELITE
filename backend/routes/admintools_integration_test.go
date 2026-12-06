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
	"betelite-go/middleware"
	"betelite-go/services"
	"betelite-go/ws"
)

// Runs only with a real database: TEST_DATABASE_URL=postgres://... go test ./routes/
func TestAdminTools(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	config.Load()
	config.Cfg.BountyEnabled = true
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
	p := fmt.Sprintf("at%d", os.Getpid())
	uid := func(u string) string { return "dev-" + p + u }
	config.Cfg.AdminEmail = uid("owner") + "@example.com"
	middleware.MatchCreationPerMinute = 100
	defer func() { middleware.MatchCreationPerMinute = 3 }()

	app := fiber.New()
	api := app.Group("/api")
	SetupAdminRoutes(api)
	SetupMembershipRoutes(api)
	SetupMeRoutes(api)
	SetupLobbyRoutes(api, hub)
	SetupMatchRoutes(api)
	SetupSupportRoutes(api)
	SetupTournamentRoutes(api)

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
	for _, u := range []string{"owner", "bad", "other"} {
		call(u, "GET", "/api/membership", nil)
		db.Pool.Exec(ctx, `UPDATE users SET currency = 'NGN', terms_version = $2, birth_date = '1995-01-01', email = id || '@example.com' WHERE id = $1`, uid(u), services.TermsVersion)
		db.Pool.Exec(ctx, `INSERT INTO game_profiles (user_id, game, gamertag) VALUES ($1,'dls',$2) ON CONFLICT DO NOTHING`, uid(u), "G"+p+u)
	}

	// Player page.
	code, out := call("owner", "GET", "/api/admin/users/"+uid("bad"), nil)
	if code != 200 || out["player"].(map[string]any)["id"] != uid("bad") {
		t.Fatalf("player page: %d %v", code, out)
	}
	if code, _ := call("bad", "GET", "/api/admin/online", nil); code != 403 {
		t.Fatalf("non-admin saw online list: %d", code)
	}
	if code, _ := call("owner", "GET", "/api/admin/online", nil); code != 200 {
		t.Fatalf("online list: %d", code)
	}

	// Suspend: can browse and contact support, can't act.
	if code, _ := call("owner", "POST", "/api/admin/users/"+uid("bad")+"/restrict", map[string]any{"action": "suspend", "amount": 3}); code != 400 {
		t.Fatalf("suspend without reason: %d", code)
	}
	if code, out := call("owner", "POST", "/api/admin/users/"+uid("bad")+"/restrict", map[string]any{"action": "suspend", "amount": 3, "reason": "Fake screenshots"}); code != 200 {
		t.Fatalf("suspend: %d %v", code, out)
	}
	if code, out := call("bad", "POST", "/api/lobby/create", map[string]any{"game": "dls"}); code != 403 || out["restricted"] != true {
		t.Fatalf("suspended player posted: %d %v", code, out)
	}
	if code, _ := call("bad", "GET", "/api/me", nil); code != 200 {
		t.Fatalf("suspended player can't load profile: %d", code)
	}
	_, out = call("bad", "GET", "/api/me", nil)
	if out["profile"].(map[string]any)["restriction"] == nil {
		t.Fatal("profile doesn't show the suspension")
	}
	if code, out := call("bad", "POST", "/api/support", map[string]any{"category": "account", "subject": "Appeal", "message": "Please review my suspension"}); code != 200 {
		t.Fatalf("suspended player can't contact support: %d %v", code, out)
	}
	call("owner", "POST", "/api/admin/users/"+uid("bad")+"/restrict", map[string]any{"action": "unsuspend"})
	if code, out := call("bad", "POST", "/api/lobby/create", map[string]any{"game": "dls"}); code != 200 {
		t.Fatalf("unsuspended player blocked: %d %v", code, out)
	}

	// Mute: no chat.
	code, out = call("other", "POST", "/api/lobby/accept", map[string]any{"challengeId": firstChallenge(t, ctx, uid("bad"))})
	if code != 200 {
		t.Fatalf("accept: %d %v", code, out)
	}
	matchID := out["matchId"].(string)
	call("owner", "POST", "/api/admin/users/"+uid("bad")+"/restrict", map[string]any{"action": "mute", "amount": 24, "reason": "Abuse in chat"})
	if code, _ := call("bad", "POST", "/api/matches/"+matchID+"/chat", map[string]string{"text": "hi"}); code != 403 {
		t.Fatalf("muted player chatted: %d", code)
	}
	if code, _ := call("other", "POST", "/api/matches/"+matchID+"/chat", map[string]string{"text": "hi"}); code != 200 {
		t.Fatalf("other player can't chat: %d", code)
	}
	// Admins can't restrict other admins.
	if code, _ := call("owner", "POST", "/api/admin/users/"+uid("owner")+"/restrict", map[string]any{"action": "ban", "reason": "x"}); code != 400 {
		t.Fatalf("banned an admin: %d", code)
	}

	// Edit, membership gift, note.
	if code, out := call("owner", "POST", "/api/admin/users/"+uid("bad")+"/edit", map[string]any{"username": "Renamed " + p, "games": []map[string]any{{"game": "dls", "gamertag": "NewTag" + p, "unlock": true}}}); code != 200 {
		t.Fatalf("edit: %d %v", code, out)
	}
	var name, tag string
	db.Pool.QueryRow(ctx, "SELECT u.username, g.gamertag FROM users u JOIN game_profiles g ON g.user_id = u.id AND g.game = 'dls' WHERE u.id = $1", uid("bad")).Scan(&name, &tag)
	if name != "Renamed "+p || tag != "NewTag"+p {
		t.Fatalf("edit not saved: %q %q", name, tag)
	}
	if code, out := call("owner", "POST", "/api/admin/users/"+uid("other")+"/membership", map[string]any{"tier": "elite", "days": 30}); code != 200 {
		t.Fatalf("grant: %d %v", code, out)
	}
	if m, _ := services.ActiveMembership(ctx, db.Pool, uid("other")); m == nil || m.Tier != "elite" {
		t.Fatalf("membership not granted: %+v", m)
	}
	if code, _ := call("owner", "POST", "/api/admin/users/"+uid("bad")+"/notes", map[string]string{"body": "Warned on 6 Dec"}); code != 200 {
		t.Fatal("note")
	}
	_, out = call("owner", "GET", "/api/admin/users/"+uid("bad"), nil)
	if len(out["player"].(map[string]any)["notes"].([]any)) != 1 {
		t.Fatal("note not on the player page")
	}

	// Switches: bounties off from the dashboard.
	if code, _ := call("owner", "POST", "/api/admin/settings", map[string]any{"bounty_enabled": false, "notice": "Maintenance at 10pm"}); code != 200 {
		t.Fatal("settings")
	}
	db.Pool.Exec(ctx, "UPDATE users SET balance = 1000000 WHERE id = $1", uid("other"))
	call("other", "GET", "/api/matches/"+matchID, nil)
	services.VoidMatch(ctx, matchID, "test", "test")
	if code, out := call("other", "POST", "/api/lobby/create", map[string]any{"game": "dls", "kind": "bounty", "amount": 200000}); code != 409 {
		t.Fatalf("bounty posted while switched off: %d %v", code, out)
	}
	call("owner", "POST", "/api/admin/settings", map[string]any{"bounty_enabled": true, "notice": ""})

	// Cup controls: force start, prizes.
	tid := p + "-cup"
	db.Pool.Exec(ctx, `INSERT INTO tournaments (id, name, game, mode, format, currency, max_players, prizes, status) VALUES ($1,$1,'dls','knockout','knockout','NGN',8,'{"GHS":[5000],"NGN":[500000]}'::jsonb,'open')`, tid)
	for _, u := range []string{"bad", "other"} {
		db.Pool.Exec(ctx, "INSERT INTO tournament_players (tournament_id, user_id) VALUES ($1,$2)", tid, uid(u))
	}
	if code, out := call("owner", "POST", "/api/admin/tournaments/"+tid+"/prizes", map[string]any{"GHS": []int64{6000}, "NGN": []int64{600000}}); code != 200 {
		t.Fatalf("prizes: %d %v", code, out)
	}
	if code, out := call("owner", "POST", "/api/admin/tournaments/"+tid+"/start", nil); code != 200 {
		t.Fatalf("force start: %d %v", code, out)
	}
	var status string
	var maxP int
	db.Pool.QueryRow(ctx, "SELECT status, max_players FROM tournaments WHERE id = $1", tid).Scan(&status, &maxP)
	if status != "active" || maxP != 2 {
		t.Fatalf("after force start: %s %d", status, maxP)
	}
	// Disqualify: their match goes to the opponent.
	if code, out := call("owner", "POST", "/api/admin/tournaments/"+tid+"/remove", map[string]any{"userId": uid("bad"), "reason": "No-show"}); code != 200 {
		t.Fatalf("disqualify: %d %v", code, out)
	}
	var winner string
	db.Pool.QueryRow(ctx, "SELECT COALESCE(winner_id,'') FROM matches WHERE tournament_id = $1", tid).Scan(&winner)
	if winner != uid("other") {
		t.Fatalf("disqualified player's match not given to opponent: %q", winner)
	}
}

func firstChallenge(t *testing.T, ctx context.Context, creator string) string {
	var id string
	if err := db.Pool.QueryRow(ctx, "SELECT challenge_id FROM escrow WHERE creator_id = $1 AND status = 'waiting' ORDER BY created_at DESC LIMIT 1", creator).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}
