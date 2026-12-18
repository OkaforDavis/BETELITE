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

// Team cup roster changes: the captain swaps a teammate before the start; an
// admin swaps players and changes the captain before and during the cup.
// Runs only with a real database: TEST_DATABASE_URL=postgres://... go test ./routes/
func TestTeamRoster(t *testing.T) {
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
	p := fmt.Sprintf("tr%d", os.Getpid())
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
	want := func(what string, w, code int, out map[string]any) {
		t.Helper()
		if code != w {
			t.Fatalf("%s: want %d got %d %v", what, w, code, out)
		}
	}
	team := []string{"a1", "a2", "a3", "a4", "a5", "a6"} // a6 is on the bench
	var solos []string
	for i := 1; i <= 15; i++ {
		solos = append(solos, fmt.Sprintf("s%d", i))
	}
	for _, u := range append(append([]string{"admin", "x1"}, team...), solos...) {
		call(u, "GET", "/api/membership", nil)
		if _, err := db.Pool.Exec(ctx, `UPDATE users SET username = $2, currency = 'GHS', balance = 0, terms_version = $3, birth_date = '1995-01-01' WHERE id = $1`, uid(u), p+u, services.TermsVersion); err != nil {
			t.Fatal(err)
		}
		db.Pool.Exec(ctx, `INSERT INTO game_profiles (user_id, game, gamertag) VALUES ($1,'codm',$2) ON CONFLICT DO NOTHING`, uid(u), "Tag"+p+u)
	}
	db.Pool.Exec(ctx, "INSERT INTO admin_roles (user_id, perms, added_by) VALUES ($1, ARRAY['cups'], 'test') ON CONFLICT (user_id) DO UPDATE SET perms = EXCLUDED.perms", uid("admin"))
	teamID := "team_" + p
	db.Pool.Exec(ctx, "INSERT INTO teams (id, name, tag, game, captain_id) VALUES ($1,$2,'ALP','codm',$3)", teamID, "Alpha "+p, uid("a1"))
	for _, u := range team {
		db.Pool.Exec(ctx, "INSERT INTO team_members (team_id, user_id, status, joined_at) VALUES ($1,$2,'active',NOW())", teamID, uid(u))
	}
	code, out := call("admin", "POST", "/api/admin/tournaments", map[string]any{"name": "Roster Cup " + p, "game": "codm", "format": "knockout", "maxPlayers": 4, "teamSize": 5,
		"prizes": map[string][]int64{"GHS": {9000}, "NGN": {900000}}})
	want("create", 200, code, out)
	tid := out["tournamentId"].(string)
	base := "/api/tournaments/" + tid
	adm := "/api/admin/tournaments/" + tid
	inTeam := func(u, captain string) bool {
		var n int
		db.Pool.QueryRow(ctx, "SELECT COUNT(*) FROM tournament_team_players WHERE tournament_id = $1 AND user_id = $2 AND captain_id = $3", tid, uid(u), uid(captain)).Scan(&n)
		return n == 1
	}

	// Before the start: a Mix team and Alpha.
	for _, u := range solos[:5] {
		code, out = call(u, "POST", base+"/join", map[string]any{})
		want("solo join "+u, 200, code, out)
	}
	code, out = call("a1", "POST", base+"/join", map[string]any{"teamId": teamID, "players": []string{p + "a2", p + "a3", p + "a4", p + "a5"}})
	want("team join", 200, code, out)

	// The captain swaps a5 for a6 (bench). Others can't; outsiders can't come in.
	code, out = call("a2", "POST", base+"/team/swap", map[string]any{"userId": uid("a5"), "with": p + "a6"})
	want("non-captain swaps", 403, code, out)
	code, out = call("a1", "POST", base+"/team/swap", map[string]any{"userId": uid("a5"), "with": p + "x1"})
	want("swap in a non-member", 400, code, out)
	code, out = call("a1", "POST", base+"/team/swap", map[string]any{"userId": uid("a5"), "with": p + "s2"})
	want("swap in someone already in the cup", 400, code, out)
	code, out = call("a1", "POST", base+"/team/swap", map[string]any{"userId": uid("a1"), "with": p + "a6"})
	want("swap the captain", 400, code, out)
	code, out = call("s1", "POST", base+"/team/swap", map[string]any{"userId": uid("s2"), "with": p + "x1"})
	want("mix captain swaps", 400, code, out)
	code, out = call("a1", "POST", base+"/team/swap", map[string]any{"userId": uid("a5"), "with": p + "a6"})
	want("captain swap", 200, code, out)
	if !inTeam("a6", "a1") || inTeam("a5", "a1") {
		t.Fatal("a6 should have replaced a5")
	}

	// Admin: reason needed; makes a2 captain while the cup is open.
	code, out = call("a1", "POST", adm+"/team/captain", map[string]any{"userId": uid("a2"), "reason": "x"})
	want("player uses admin route", 403, code, out)
	code, out = call("admin", "POST", adm+"/team/captain", map[string]any{"userId": uid("a2")})
	want("no reason", 400, code, out)
	code, out = call("admin", "POST", adm+"/team/captain", map[string]any{"userId": uid("a2"), "reason": "Captain offline"})
	want("change captain", 200, code, out)
	var inBracket int
	db.Pool.QueryRow(ctx, "SELECT COUNT(*) FROM tournament_players WHERE tournament_id = $1 AND user_id IN ($2, $3)", tid, uid("a2"), uid("a1")).Scan(&inBracket)
	if inBracket != 1 || !inTeam("a1", "a2") || !inTeam("a6", "a2") {
		t.Fatal("a2 should captain all of Alpha, and be its only bracket entry")
	}
	code, out = call("a2", "GET", base, nil)
	tv := out["tournament"].(map[string]any)["teams"].(map[string]any)
	for _, x := range tv["teams"].([]any) {
		tm := x.(map[string]any)
		if tm["captainId"] == uid("a2") && tm["players"].([]any)[0].(map[string]any)["userId"] != uid("a2") {
			t.Fatalf("new captain should be listed first: %v", tm["players"])
		}
	}

	// Two more Mix teams fill the cup and it starts.
	for _, u := range solos[5:] {
		code, out = call(u, "POST", base+"/join", map[string]any{})
		want("solo join "+u, 200, code, out)
	}
	var status string
	db.Pool.QueryRow(ctx, "SELECT status FROM tournaments WHERE id = $1", tid).Scan(&status)
	if status != "active" {
		t.Fatalf("cup should have started, is %s", status)
	}
	var mid, ref string
	if err := db.Pool.QueryRow(ctx, "SELECT id, challenge_id FROM matches WHERE tournament_id = $1 AND (home_id = $2 OR away_id = $2)", tid, uid("a2")).Scan(&mid, &ref); err != nil {
		t.Fatal(err)
	}
	inLineup := func(u string) bool {
		var n int
		db.Pool.QueryRow(ctx, "SELECT COUNT(*) FROM lineups WHERE ref = $1 AND user_id = $2", ref, uid(u)).Scan(&n)
		return n == 1
	}

	// During the cup only an admin can change the team.
	code, out = call("a2", "POST", base+"/team/swap", map[string]any{"userId": uid("a3"), "with": p + "a5"})
	want("captain swaps after the start", 409, code, out)
	code, out = call("admin", "POST", adm+"/team/swap", map[string]any{"userId": uid("a3"), "with": p + "a5", "reason": "No-show"})
	want("admin swap during cup", 200, code, out)
	if !inLineup("a5") || inLineup("a3") {
		t.Fatal("the match line-up should have a5 instead of a3")
	}
	code, out = call("admin", "POST", adm+"/team/swap", map[string]any{"userId": uid("a2"), "with": p + "a3", "reason": "x"})
	want("admin swaps the captain", 400, code, out)
	code, out = call("admin", "POST", adm+"/team/captain", map[string]any{"userId": uid("a4"), "reason": "Captain offline"})
	want("change captain during cup", 200, code, out)
	var home, away string
	db.Pool.QueryRow(ctx, "SELECT home_id, COALESCE(away_id,'') FROM matches WHERE id = $1", mid).Scan(&home, &away)
	if home != uid("a4") && away != uid("a4") {
		t.Fatal("the match should now be under the new captain")
	}
	code, out = call("a4", "GET", "/api/matches/"+mid, nil)
	want("new captain opens the match", 200, code, out)

	// A result waiting: settle it first.
	db.Pool.Exec(ctx, "UPDATE matches SET status = 'submitted' WHERE id = $1", mid)
	code, out = call("admin", "POST", adm+"/team/swap", map[string]any{"userId": uid("a6"), "with": p + "a3", "reason": "x"})
	want("swap with a result waiting", 409, code, out)
	code, out = call("admin", "POST", adm+"/team/captain", map[string]any{"userId": uid("a6"), "reason": "x"})
	want("captain change with a result waiting", 409, code, out)
}
