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

// A 5v5 CODM Hardpoint team cup: a saved team and a "Mix" team made of solo
// players, line-ups on the match, per-player prizes and the MVP bonus.
// Runs only with a real database: TEST_DATABASE_URL=postgres://... go test ./routes/
func TestTeamCup(t *testing.T) {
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
	app := fiber.New()
	api := app.Group("/api")
	SetupAdminRoutes(api)
	SetupTournamentRoutes(api)
	SetupMatchRoutes(api)
	SetupMembershipRoutes(api)
	SetupSocialRoutes(api)
	p := fmt.Sprintf("tc%d", os.Getpid())
	uid := func(u string) string { return "dev-" + p + u }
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
	ok := func(what string, code int, out map[string]any) {
		t.Helper()
		if code != 200 {
			t.Fatalf("%s: %d %v", what, code, out)
		}
	}
	want := func(what string, w, code int, out map[string]any) {
		t.Helper()
		if code != w {
			t.Fatalf("%s: want %d got %d %v", what, w, code, out)
		}
	}
	team := []string{"a1", "a2", "a3", "a4", "a5"}
	solos := []string{"s1", "s2", "s3", "s4", "s5", "s6", "s7"}
	for _, u := range append(append([]string{"admin", "noname"}, team...), solos...) {
		call(u, "GET", "/api/membership", nil)
		if _, err := db.Pool.Exec(ctx, `UPDATE users SET username = $2, currency = 'GHS', balance = 0, terms_version = $3, birth_date = '1995-01-01' WHERE id = $1`, uid(u), p+u, services.TermsVersion); err != nil {
			t.Fatal(err)
		}
		if u != "noname" {
			db.Pool.Exec(ctx, `INSERT INTO game_profiles (user_id, game, gamertag) VALUES ($1,'codm',$2) ON CONFLICT DO NOTHING`, uid(u), "Tag"+p+u)
		}
	}
	db.Pool.Exec(ctx, "INSERT INTO admin_roles (user_id, perms, added_by) VALUES ($1, ARRAY['cups'], 'test') ON CONFLICT (user_id) DO UPDATE SET perms = EXCLUDED.perms", uid("admin"))
	teamID := "team_" + p
	db.Pool.Exec(ctx, "INSERT INTO teams (id, name, tag, game, captain_id) VALUES ($1,$2,'ALP','codm',$3)", teamID, "Alpha "+p, uid("a1"))
	for _, u := range team {
		db.Pool.Exec(ctx, "INSERT INTO team_members (team_id, user_id, status, joined_at) VALUES ($1,$2,'active',NOW())", teamID, uid(u))
	}

	// Create: 2 teams of 5, Hardcore Hardpoint to 300, GHS 90 each, MVP GHS 120.
	cup := map[string]any{"name": "Hardpoint Heroes " + p, "game": "codm", "format": "knockout", "maxPlayers": 2, "teamSize": 5,
		"settings": map[string]any{"mode": "hardpoint", "scoreLimit": 300, "timeLimit": 10, "map": "Nuketown", "rules": []string{"hardcore"}},
		"prizes":   map[string][]int64{"GHS": {9000}, "NGN": {900000}}, "mvpPrizes": map[string][]int64{"GHS": {12000}, "NGN": {1200000}},
		"startsAt": time.Now().Add(10 * time.Minute).UTC().Format(time.RFC3339)}
	bad := map[string]any{}
	for k, v := range cup {
		bad[k] = v
	}
	bad["teamSize"] = 4
	code, out := call("admin", "POST", "/api/admin/tournaments", bad)
	want("4v4 in CODM", 400, code, out)
	bad["teamSize"], bad["mvpPrizes"] = 5, map[string][]int64{"GHS": {5000}, "NGN": {500000}}
	code, out = call("admin", "POST", "/api/admin/tournaments", bad)
	want("MVP below the share", 400, code, out)
	code, out = call("admin", "POST", "/api/admin/tournaments", cup)
	ok("create", code, out)
	tid := out["tournamentId"].(string)
	base := "/api/tournaments/" + tid

	// Solo players: five make "Mix 1"; one leaving breaks it up and it re-forms.
	for _, u := range []string{"s1", "s2", "s3", "s4", "s5", "s6", "s7"} {
		code, out = call(u, "POST", base+"/join", map[string]any{})
		ok("solo join "+u, code, out)
	}
	code, out = call("s1", "POST", base+"/join", map[string]any{})
	want("join twice", 409, code, out)

	// Start time: players get the 15-minute reminder once; the admin can clear it.
	services.RunFFAAutomation(ctx)
	services.RunFFAAutomation(ctx)
	var reminders int
	db.Pool.QueryRow(ctx, "SELECT COUNT(*) FROM notifications WHERE user_id = $1 AND type = 'tournament_start' AND title LIKE '%starts in 15 minutes'", uid("s1")).Scan(&reminders)
	if reminders != 1 {
		t.Fatalf("15-minute reminders for s1: %d", reminders)
	}
	code, out = call("admin", "POST", base+"/edit", map[string]any{"name": cup["name"], "roundHours": 24, "maxPlayers": 2, "startsAt": "2001-01-01T00:00:00Z"})
	want("start time in the past", 400, code, out)
	code, out = call("admin", "POST", base+"/edit", map[string]any{"name": cup["name"], "roundHours": 24, "maxPlayers": 2, "startsAt": ""})
	ok("clear start time", code, out)
	var cleared bool
	db.Pool.QueryRow(ctx, "SELECT starts_at IS NULL AND reminded_at IS NULL FROM tournaments WHERE id = $1", tid).Scan(&cleared)
	if !cleared {
		t.Fatal("start time not cleared")
	}
	code, out = call("noname", "POST", base+"/join", map[string]any{})
	want("no game name", 400, code, out)
	code, out = call("a1", "GET", base, nil)
	tv := out["tournament"].(map[string]any)
	teams := tv["teams"].(map[string]any)
	if tv["playerCount"].(float64) != 1 || len(teams["teams"].([]any)) != 1 || len(teams["solo"].([]any)) != 2 {
		t.Fatalf("after 7 solos: %v", teams)
	}
	code, out = call("s3", "POST", base+"/leave", nil)
	ok("mix player leaves", code, out)
	code, out = call("a1", "GET", base, nil)
	teams = out["tournament"].(map[string]any)["teams"].(map[string]any)
	if len(teams["teams"].([]any)) != 1 || len(teams["solo"].([]any)) != 1 {
		t.Fatalf("mix should re-form with 5 of the 6 left: %v", teams)
	}

	// The saved team: wrong size, a non-member, then the real line-up.
	code, out = call("a1", "POST", base+"/join", map[string]any{"teamId": teamID, "players": []string{p + "a2", p + "a3"}})
	want("too few players", 400, code, out)
	code, out = call("a1", "POST", base+"/join", map[string]any{"teamId": teamID, "players": []string{p + "a2", p + "a3", p + "a4", p + "s1"}})
	want("non-member", 400, code, out)
	code, out = call("a2", "POST", base+"/join", map[string]any{"teamId": teamID, "players": []string{p + "a1", p + "a3", p + "a4", p + "a5"}})
	want("non-captain enters team", 403, code, out)
	code, out = call("a1", "POST", base+"/join", map[string]any{"teamId": teamID, "players": []string{p + "a2", p + "a3", p + "a4", p + "a5"}})
	ok("team join", code, out)
	if out["started"] != true {
		t.Fatalf("2 teams should start the cup: %v", out)
	}
	// The solo player left over was dropped.
	var left int
	db.Pool.QueryRow(ctx, "SELECT COUNT(*) FROM tournament_team_players WHERE tournament_id = $1 AND captain_id IS NULL", tid).Scan(&left)
	if left != 0 {
		t.Fatalf("%d solo players still waiting after the start", left)
	}

	// One match; any player of either team sees it with both line-ups.
	var mid, home string
	if err := db.Pool.QueryRow(ctx, "SELECT id, home_id FROM matches WHERE tournament_id = $1", tid).Scan(&mid, &home); err != nil {
		t.Fatal(err)
	}
	code, out = call("a4", "GET", "/api/matches/"+mid, nil)
	ok("teammate opens match", code, out)
	mv := out["match"].(map[string]any)
	if mv["teamSize"].(float64) != 5 || len(mv["homeLineup"].([]any)) != 5 || len(mv["awayLineup"].([]any)) != 5 {
		t.Fatalf("match line-ups: %v", mv)
	}
	if mv["homeTeam"] == "" || mv["awayTeam"] == "" {
		t.Fatalf("team names missing: %v", mv)
	}
	code, out = call("a5", "GET", "/api/matches/current", nil)
	if code == 200 {
		if m, _ := out["match"].(map[string]any); m == nil || m["id"] != mid {
			t.Fatalf("teammate's current match: %v", out)
		}
	}

	// Alpha wins: every Alpha player gets GHS 90, Mix gets nothing.
	if _, err := db.Pool.Exec(ctx, "UPDATE matches SET status = 'submitted', winner_id = $2, score_home = 300, score_away = 210 WHERE id = $1", mid, uid("a1")); err != nil {
		t.Fatal(err)
	}
	if home != uid("a1") {
		db.Pool.Exec(ctx, "UPDATE matches SET score_home = 210, score_away = 300 WHERE id = $1", mid)
	}
	if err := services.SettleMatch(ctx, mid, "test"); err != nil {
		t.Fatal(err)
	}
	services.AdvanceTournament(ctx, tid)
	bal := func(u string) int64 {
		var b int64
		db.Pool.QueryRow(ctx, "SELECT balance FROM users WHERE id = $1", uid(u)).Scan(&b)
		return b
	}
	for _, u := range team {
		if b := bal(u); b != 9000 {
			t.Fatalf("%s got %d, want 9000", u, b)
		}
	}
	for _, u := range []string{"s1", "s2", "s4", "s5", "s6", "s7"} {
		if b := bal(u); b != 0 {
			t.Fatalf("losing/dropped player %s got %d", u, b)
		}
	}

	// MVP: must be on the winning team; paid once, topped up to GHS 120.
	code, out = call("a3", "POST", "/api/admin/tournaments/"+tid+"/mvp", map[string]string{"userId": uid("a3")})
	want("player picks MVP", 403, code, out)
	code, out = call("admin", "POST", "/api/admin/tournaments/"+tid+"/mvp", map[string]string{"userId": uid("s1")})
	want("MVP from losing team", 400, code, out)
	code, out = call("admin", "POST", "/api/admin/tournaments/"+tid+"/mvp", map[string]string{"userId": uid("a3")})
	ok("pick MVP", code, out)
	code, out = call("admin", "POST", "/api/admin/tournaments/"+tid+"/mvp", map[string]string{"userId": uid("a2")})
	want("second MVP", 409, code, out)
	if b := bal("a3"); b != 12000 {
		t.Fatalf("MVP balance %d, want 12000", b)
	}
	code, out = call("s2", "GET", base, nil)
	if mvp := out["tournament"].(map[string]any)["teams"].(map[string]any)["mvp"]; mvp == nil || mvp.(map[string]any)["userId"] != uid("a3") {
		t.Fatalf("MVP not shown: %v", out["tournament"].(map[string]any)["teams"])
	}

	// Every player of a team cup used an entry.
	u, err := services.EntryUsage(ctx, db.Pool, uid("a4"))
	if err != nil || u.Used < 1 {
		t.Fatalf("team member entry not counted: %+v %v", u, err)
	}
}
