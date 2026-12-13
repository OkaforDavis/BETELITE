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

// A scheduled 1v1 cup: it waits for its start time when full, keeps a
// waitlist, lets an admin replace a player, and at start time drops players
// who didn't check in and moves checked-in waitlist players up.
func TestCupSchedule(t *testing.T) {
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
	SetupMembershipRoutes(api)
	p := fmt.Sprintf("cs%d", os.Getpid())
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
	users := []string{"admin", "p1", "p2", "p3", "p4", "p5", "p6", "p7"}
	for _, u := range users {
		call(u, "GET", "/api/membership", nil)
		if _, err := db.Pool.Exec(ctx, `UPDATE users SET username = $2, currency = 'GHS', balance = 0, terms_version = $3, birth_date = '1995-01-01' WHERE id = $1`, uid(u), p+u, services.TermsVersion); err != nil {
			t.Fatal(err)
		}
		db.Pool.Exec(ctx, `INSERT INTO game_profiles (user_id, game, gamertag) VALUES ($1,'fc_mobile',$2) ON CONFLICT DO NOTHING`, uid(u), "Tag"+p+u)
	}
	db.Pool.Exec(ctx, "INSERT INTO admin_roles (user_id, perms, added_by) VALUES ($1, ARRAY['cups'], 'test') ON CONFLICT (user_id) DO UPDATE SET perms = EXCLUDED.perms", uid("admin"))

	code, out := call("admin", "POST", "/api/admin/tournaments", map[string]any{"name": "Golden Boot " + p, "game": "fc_mobile", "format": "knockout",
		"maxPlayers": 4, "freeSeats": 4, "roundHours": 24, "prizes": map[string][]int64{"GHS": {15000}, "NGN": {1500000}},
		"startsAt": time.Now().Add(2 * time.Hour).UTC().Format(time.RFC3339), "checkin": true})
	ok("create", code, out)
	tid := out["tournamentId"].(string)
	base := "/api/tournaments/" + tid
	status := func() (s string) {
		db.Pool.QueryRow(ctx, "SELECT status FROM tournaments WHERE id = $1", tid).Scan(&s)
		return
	}

	// Full, but it has a start time: it waits. The next player joins the waitlist.
	for _, u := range []string{"p1", "p2", "p3", "p4"} {
		code, out = call(u, "POST", base+"/join", map[string]any{})
		ok("join "+u, code, out)
	}
	if s := status(); s != "open" {
		t.Fatalf("a full scheduled cup started early: %s", s)
	}
	code, out = call("p5", "POST", base+"/join", map[string]any{})
	ok("waitlist p5", code, out)
	if out["waitlisted"] != true {
		t.Fatalf("p5 not waitlisted: %v", out)
	}
	code, out = call("p5", "GET", base, nil)
	if tv := out["tournament"].(map[string]any); tv["waitlistPos"] != float64(1) || tv["checkin"] != true {
		t.Fatalf("p5 view: %v", tv)
	}

	// A player leaves: the waitlist moves up.
	code, out = call("p1", "POST", base+"/leave", nil)
	ok("p1 leaves", code, out)
	var in bool
	db.Pool.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM tournament_players WHERE tournament_id = $1 AND user_id = $2)", tid, uid("p5")).Scan(&in)
	if !in {
		t.Fatal("p5 wasn't moved up from the waitlist")
	}

	// Admin replaces p2 with p6; the roster shows last-online for managers only.
	code, out = call("admin", "POST", "/api/admin/tournaments/"+tid+"/replace", map[string]any{"userId": uid("p2"), "with": p + "p6", "reason": "No reply"})
	ok("replace", code, out)
	code, out = call("p3", "GET", base+"/roster", nil)
	if code != 403 {
		t.Fatalf("roster for a player: %d", code)
	}
	code, out = call("admin", "GET", base+"/roster", nil)
	ok("roster", code, out)
	if n := len(out["players"].([]any)); n != 4 {
		t.Fatalf("roster players: %d %v", n, out)
	}

	// p7 waits; check-in opens 30 minutes before.
	code, out = call("p7", "POST", base+"/join", map[string]any{})
	ok("waitlist p7", code, out)
	code, out = call("p3", "POST", base+"/checkin", nil)
	if code != 409 {
		t.Fatalf("check-in 2h early: %d %v", code, out)
	}
	db.Pool.Exec(ctx, "UPDATE tournaments SET starts_at = NOW() + INTERVAL '20 minutes' WHERE id = $1", tid)
	for _, u := range []string{"p3", "p4", "p5", "p7"} { // p6 never checks in
		code, out = call(u, "POST", base+"/checkin", nil)
		ok("check in "+u, code, out)
	}

	// Start time: p6 loses the spot to p7, and the cup starts with 4.
	db.Pool.Exec(ctx, "UPDATE tournaments SET starts_at = NOW() - INTERVAL '1 minute' WHERE id = $1", tid)
	services.RunCupSchedule(ctx)
	if s := status(); s != "active" {
		t.Fatalf("cup didn't start at its time: %s", s)
	}
	var p6, p7 bool
	db.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM tournament_players WHERE tournament_id = $1 AND user_id = $2),
		EXISTS(SELECT 1 FROM tournament_players WHERE tournament_id = $1 AND user_id = $3)`, tid, uid("p6"), uid("p7")).Scan(&p6, &p7)
	if p6 || !p7 {
		t.Fatalf("no-show p6 still in %v, waitlisted p7 in %v", p6, p7)
	}
	var matches int
	db.Pool.QueryRow(ctx, "SELECT COUNT(*) FROM matches WHERE tournament_id = $1", tid).Scan(&matches)
	if matches != 2 {
		t.Fatalf("first round matches: %d", matches)
	}
	var missed int
	db.Pool.QueryRow(ctx, "SELECT COUNT(*) FROM notifications WHERE user_id = $1 AND title LIKE 'You missed the check-in%'", uid("p6")).Scan(&missed)
	if missed != 1 {
		t.Fatalf("p6 not told about the missed check-in: %d", missed)
	}

	// During the cup: replace p3 with p1; p1 takes over p3's match.
	code, out = call("admin", "POST", "/api/admin/tournaments/"+tid+"/replace", map[string]any{"userId": uid("p3"), "with": p + "p1", "reason": "Phone broke"})
	ok("replace during the cup", code, out)
	var p1Match int
	db.Pool.QueryRow(ctx, "SELECT COUNT(*) FROM matches WHERE tournament_id = $1 AND status = 'ready' AND (home_id = $2 OR away_id = $2)", tid, uid("p1")).Scan(&p1Match)
	if p1Match != 1 {
		t.Fatalf("p1 didn't take over the match: %d", p1Match)
	}
}
