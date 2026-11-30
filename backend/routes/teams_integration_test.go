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
func TestTeams(t *testing.T) {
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
	middleware.MatchCreationPerMinute = 100
	defer func() { middleware.MatchCreationPerMinute = 3 }()
	app := fiber.New()
	api := app.Group("/api")
	SetupTeamRoutes(api)
	SetupLobbyRoutes(api, hub)
	SetupMatchRoutes(api)
	SetupMembershipRoutes(api)

	p := fmt.Sprintf("tm%d", os.Getpid())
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
	uid := func(u string) string { return "dev-" + p + u }
	for _, u := range []string{"a1", "a2", "b1", "b2", "x"} {
		call(u, "GET", "/api/membership", nil)
		if _, err := db.Pool.Exec(ctx, `UPDATE users SET username = $2, currency = 'NGN', terms_version = $3, birth_date = '1995-01-01' WHERE id = $1`, uid(u), p+u, services.TermsVersion); err != nil {
			t.Fatal(err)
		}
		if u != "x" {
			if _, err := db.Pool.Exec(ctx, `INSERT INTO game_profiles (user_id, game, gamertag) VALUES ($1,'codm',$2) ON CONFLICT DO NOTHING`, uid(u), "Tag"+p+u); err != nil {
				t.Fatal(err)
			}
		}
	}
	db.Pool.Exec(ctx, "UPDATE users SET balance = 1000000 WHERE id = $1", uid("a1"))

	// Saved team: create, invite, accept.
	code, out := call("a1", "POST", "/api/teams", map[string]string{"name": "Alpha " + p, "tag": "ALP", "game": "codm"})
	if code != 200 {
		t.Fatalf("create team: %d %v", code, out)
	}
	teamID := out["team"].(map[string]any)["id"].(string)
	if code, _ := call("b1", "POST", "/api/teams", map[string]string{"name": "alpha " + p, "tag": "ALQ", "game": "codm"}); code != 409 {
		t.Fatalf("duplicate team name: %d", code)
	}
	if code, _ := call("a1", "POST", "/api/teams", map[string]string{"name": "Second " + p, "tag": "SEC", "game": "codm"}); code != 409 {
		t.Fatalf("second team for same game: %d", code)
	}
	if code, _ := call("a2", "POST", "/api/teams/"+teamID+"/invite", map[string]string{"who": p + "b1"}); code != 403 {
		t.Fatalf("non-captain invited: %d", code)
	}
	if code, out := call("a1", "POST", "/api/teams/"+teamID+"/invite", map[string]string{"who": p + "a2"}); code != 200 {
		t.Fatalf("invite: %d %v", code, out)
	}
	if code, _ := call("a2", "POST", "/api/teams/"+teamID+"/respond", map[string]bool{"accept": true}); code != 200 {
		t.Fatalf("accept invite: %d", code)
	}
	_, out = call("a2", "GET", "/api/teams/mine", nil)
	if teams := out["teams"].([]any); len(teams) != 1 || len(teams[0].(map[string]any)["members"].([]any)) != 2 {
		t.Fatalf("my teams: %v", out)
	}

	// Line-up checks.
	if code, _ := call("a1", "POST", "/api/lobby/create", map[string]any{"game": "codm", "teamSize": 2, "teamId": teamID}); code != 400 {
		t.Fatalf("2v2 with one player: %d", code)
	}
	if code, _ := call("a1", "POST", "/api/lobby/create", map[string]any{"game": "codm", "teamSize": 4, "lineup": []string{p + "a2", p + "b1", p + "b2"}}); code != 400 {
		t.Fatalf("4v4 in CODM accepted: %d", code)
	}
	if code, _ := call("a1", "POST", "/api/lobby/create", map[string]any{"game": "codm", "teamSize": 2, "teamId": teamID, "lineup": []string{p + "b1"}}); code != 400 {
		t.Fatalf("non-member in saved team line-up: %d", code)
	}
	if code, _ := call("a1", "POST", "/api/lobby/create", map[string]any{"game": "codm", "teamSize": 2, "lineup": []string{p + "x"}}); code != 400 {
		t.Fatalf("player without a game name: %d", code)
	}

	// 2v2 friendly: saved team vs a quick team.
	code, out = call("a1", "POST", "/api/lobby/create", map[string]any{"game": "codm", "teamSize": 2, "teamId": teamID, "lineup": []string{uid("a2")},
		"settings": map[string]any{"mode": "gunfight"}})
	if code != 200 {
		t.Fatalf("post 2v2: %d %v", code, out)
	}
	chal := out["challengeId"].(string)
	_, out = call("b1", "GET", "/api/lobby", nil)
	found := false
	for _, c := range out["challenges"].([]any) {
		ch := c.(map[string]any)
		if ch["id"] == chal {
			found = ch["teamSize"].(float64) == 2 && strings.HasPrefix(ch["teamName"].(string), "Alpha") && len(ch["lineup"].([]any)) == 2
		}
	}
	if !found {
		t.Fatalf("2v2 not listed properly: %v", out)
	}
	if code, _ := call("b1", "POST", "/api/lobby/accept", map[string]any{"challengeId": chal, "lineup": []string{p + "a2"}}); code != 400 {
		t.Fatalf("overlapping line-ups accepted: %d", code)
	}
	code, out = call("b1", "POST", "/api/lobby/accept", map[string]any{"challengeId": chal, "lineup": []string{p + "b2"}})
	if code != 200 {
		t.Fatalf("accept 2v2: %d %v", code, out)
	}
	matchID := out["matchId"].(string)
	_, out = call("b2", "GET", "/api/matches/"+matchID, nil)
	m := out["match"].(map[string]any)
	if m["teamSize"].(float64) != 2 || len(m["homeLineup"].([]any)) != 2 || len(m["awayLineup"].([]any)) != 2 || m["awayTeam"] != "Team "+p+"b1" {
		t.Fatalf("match view: %v", m)
	}
	_, out = call("b2", "GET", "/api/matches/mine", nil)
	if len(out["matches"].([]any)) == 0 {
		t.Fatal("teammate doesn't see the match in My matches")
	}
	// Teammates are busy too: one match at a time.
	if code, _ := call("a2", "POST", "/api/lobby/create", map[string]any{"game": "codm"}); code != 409 {
		t.Fatalf("busy teammate posted a challenge: %d", code)
	}
	if err := services.VoidMatch(ctx, matchID, "test", "test"); err != nil {
		t.Fatal(err)
	}

	// 2v2 bounty: the winning team splits the bounty.
	code, out = call("a1", "POST", "/api/lobby/create", map[string]any{"game": "codm", "teamSize": 2, "teamId": teamID, "lineup": []string{uid("a2")}, "kind": "bounty", "amount": 200000})
	if code != 200 {
		t.Fatalf("post 2v2 bounty: %d %v", code, out)
	}
	chal = out["challengeId"].(string)
	code, out = call("b1", "POST", "/api/lobby/accept", map[string]any{"challengeId": chal, "lineup": []string{p + "b2"}})
	if code != 200 {
		t.Fatalf("accept bounty: %d %v", code, out)
	}
	matchID = out["matchId"].(string)
	bal := func(u string) int64 {
		var b int64
		db.Pool.QueryRow(ctx, "SELECT balance FROM users WHERE id = $1", uid(u)).Scan(&b)
		return b
	}
	b1, b2 := bal("b1"), bal("b2")
	db.Pool.Exec(ctx, "UPDATE matches SET status = 'submitted', score_home = 3, score_away = 6, winner_id = $2 WHERE id = $1", matchID, uid("b1"))
	if err := services.SettleMatch(ctx, matchID, "test"); err != nil {
		t.Fatal(err)
	}
	if bal("b1")-b1 != 100000 || bal("b2")-b2 != 100000 {
		t.Fatalf("bounty split: b1 +%d, b2 +%d (want 100000 each)", bal("b1")-b1, bal("b2")-b2)
	}

	// Leaving: the captain hands over to the other member.
	if code, _ := call("a1", "POST", "/api/teams/"+teamID+"/leave", nil); code != 200 {
		t.Fatalf("captain leave: %d", code)
	}
	_, out = call("a2", "GET", "/api/teams/"+teamID, nil)
	if out["team"].(map[string]any)["captainId"] != uid("a2") {
		t.Fatalf("captain not handed over: %v", out)
	}
}

func TestMatchTeams(t *testing.T) {
	res := &services.OCRResult{Players: []services.OCRPlayer{{Name: "Kojo_GH, Ama99, Tobi", Score: 4}, {Name: "Femi, Chidi, Zainab", Score: 2}}}
	home := []services.ExpectedPlayer{{Gamertag: "Femi"}, {Gamertag: "Chidi"}, {Gamertag: "Zainab"}}
	away := []services.ExpectedPlayer{{Gamertag: "Kojo_GH"}, {Gamertag: "Ama99"}, {Gamertag: "Tobi"}}
	if h, a, err := services.MatchTeams(res, home, away); err != nil || h != 1 || a != 0 {
		t.Fatalf("swapped sides: %d %d %v", h, a, err)
	}
	stranger := []services.ExpectedPlayer{{Gamertag: "Nobody1"}, {Gamertag: "Nobody2"}, {Gamertag: "Zainab"}}
	if _, _, err := services.MatchTeams(res, stranger, away); err == nil {
		t.Fatal("team with 1 of 3 names matched")
	}
}
