package routes

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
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
	"betelite-go/ws"
)

// Runs only with a real database: TEST_DATABASE_URL=postgres://... go test ./routes/
func TestFreeForAllCup(t *testing.T) {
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
	SetupTournamentRoutes(api)
	SetupMembershipRoutes(api)

	p := fmt.Sprintf("f%d", os.Getpid())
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
	uid := func(u string) string { return "dev-" + p + u }
	for _, u := range []string{"host", "a", "b", "c", "x"} {
		do(u, "GET", "/api/membership", nil, "")
		db.Pool.Exec(ctx, "UPDATE users SET currency = 'GHS' WHERE id = $1", uid(u))
	}

	tid := p + "-cup"
	if _, err := db.Pool.Exec(ctx, `INSERT INTO tournaments (id, name, game, mode, format, currency, max_players, prizes, status, host_id, created_by, settings)
		VALUES ($1,'Black Friday FFA','codm','ffa','ffa','GHS',8,'{"GHS":[15000],"NGN":[1600000]}'::jsonb,'open',$2,$2,
		'{"mode":"ffa","scoreLimit":50,"timeLimit":10,"map":"Host picks","rules":["no_scorestreaks","no_operator"]}'::jsonb)`, tid, uid("host")); err != nil {
		t.Fatal(err)
	}
	path := "/api/tournaments/" + tid

	// One player can't start a room game.
	db.Pool.Exec(ctx, "INSERT INTO tournament_players (tournament_id, user_id) VALUES ($1,$2)", tid, uid("a"))
	if code, _ := post("host", path+"/room", map[string]string{"code": "24827", "password": "1234"}); code != 409 {
		t.Fatalf("room with 1 player: %d", code)
	}
	for _, u := range []string{"b", "c"} {
		db.Pool.Exec(ctx, "INSERT INTO tournament_players (tournament_id, user_id) VALUES ($1,$2)", tid, uid(u))
	}
	if code, _ := post("a", path+"/room", map[string]string{"code": "24827"}); code != 403 {
		t.Fatalf("player posted the room: %d", code)
	}
	if code, _ := post("host", path+"/room", map[string]string{"code": "24<827>"}); code != 400 {
		t.Fatalf("bad room id accepted: %d", code)
	}
	if code, out := post("host", path+"/room", map[string]string{"code": "24827", "password": "1234", "note": "Map: Crash"}); code != 200 {
		t.Fatalf("post room: %d %v", code, out)
	}
	var alerts int
	db.Pool.QueryRow(ctx, "SELECT COUNT(*) FROM notifications WHERE type = 'match_ping' AND metadata->>'tournamentId' = $1", tid).Scan(&alerts)
	if alerts != 3 {
		t.Fatalf("%d room alerts, want 3", alerts)
	}

	// Players see the room and settings; outsiders don't see the room.
	_, out := do("a", "GET", path, nil, "")
	tv := out["tournament"].(map[string]any)
	room, _ := tv["room"].(map[string]any)
	if tv["status"] != "active" || room == nil || room["code"] != "24827" || room["password"] != "1234" {
		t.Fatalf("player view: %v", tv)
	}
	if tv["settingsSummary"] != "Free for All · First to 50 kills · 10 min" {
		t.Fatalf("summary: %v", tv["settingsSummary"])
	}
	_, out = do("x", "GET", path, nil, "")
	if out["tournament"].(map[string]any)["room"] != nil {
		t.Fatal("outsider saw the room")
	}

	// Result: screenshot + scores; the winner must have the top score.
	var pngBuf bytes.Buffer
	png.Encode(&pngBuf, image.NewRGBA(image.Rect(0, 0, 40, 20)))
	result := func(user string, res services.CupResult) int {
		var body bytes.Buffer
		w := multipart.NewWriter(&body)
		fw, _ := w.CreateFormFile("image", "board.png")
		fw.Write(pngBuf.Bytes())
		b, _ := json.Marshal(res)
		w.WriteField("result", string(b))
		w.Close()
		code, _ := do(user, "POST", path+"/result", &body, w.FormDataContentType())
		return code
	}
	scores := map[string]int{uid("a"): 50, uid("b"): 31, uid("c"): 12}
	if code := result("x", services.CupResult{Scores: scores, Winner: uid("a")}); code != 403 {
		t.Fatalf("outsider reported a result: %d", code)
	}
	// A player's submission is a report: saved, not paid yet.
	if code := result("a", services.CupResult{Scores: scores, Winner: uid("a")}); code != 200 {
		t.Fatalf("player report: %d", code)
	}
	var st0 string
	db.Pool.QueryRow(ctx, "SELECT status FROM tournaments WHERE id = $1", tid).Scan(&st0)
	if st0 != "active" {
		t.Fatalf("one report finished the cup: %s", st0)
	}
	if code := result("host", services.CupResult{Scores: scores, Winner: uid("b")}); code != 400 {
		t.Fatalf("winner without top score accepted: %d", code)
	}
	if code := result("host", services.CupResult{Scores: map[string]int{uid("a"): 51}, Winner: uid("a")}); code != 400 {
		t.Fatalf("score above limit accepted: %d", code)
	}
	if code := result("host", services.CupResult{Scores: map[string]int{uid("x"): 5}, Winner: uid("a")}); code != 400 {
		t.Fatalf("outsider score accepted: %d", code)
	}
	var before int64
	db.Pool.QueryRow(ctx, "SELECT balance FROM users WHERE id = $1", uid("a")).Scan(&before)
	if code := result("host", services.CupResult{Scores: scores, Winner: uid("a")}); code != 200 {
		t.Fatalf("result: %d", code)
	}
	var after int64
	var status, winner string
	db.Pool.QueryRow(ctx, "SELECT balance FROM users WHERE id = $1", uid("a")).Scan(&after)
	db.Pool.QueryRow(ctx, "SELECT status, COALESCE(winner_id,'') FROM tournaments WHERE id = $1", tid).Scan(&status, &winner)
	if after-before != 15000 || status != "finished" || winner != uid("a") {
		t.Fatalf("payout %d, status %s, winner %s", after-before, status, winner)
	}
	var pos, score int
	db.Pool.QueryRow(ctx, "SELECT final_position, score FROM tournament_players WHERE tournament_id = $1 AND user_id = $2", tid, uid("b")).Scan(&pos, &score)
	if pos != 2 || score != 31 {
		t.Fatalf("b: position %d score %d", pos, score)
	}
	if code, _ := do("c", "GET", path+"/result-image", nil, ""); code != 200 {
		t.Fatalf("player can't see scoreboard: %d", code)
	}
	if code, _ := do("x", "GET", path+"/result-image", nil, ""); code != 403 {
		t.Fatalf("outsider saw scoreboard: %d", code)
	}
	if code := result("host", services.CupResult{Scores: scores, Winner: uid("a")}); code != 409 {
		t.Fatalf("second result accepted: %d", code)
	}

	ffaPlayerHosted(t, ctx, p, do, post, result, uid, &pngBuf)
}

// CrestArena's own Free-for-All cup with no admin in the game: a player
// volunteers, a late host is replaced, and matching reports pay the winner.
func ffaPlayerHosted(t *testing.T, ctx context.Context, p string,
	do func(string, string, string, io.Reader, string) (int, map[string]any),
	post func(string, string, any) (int, map[string]any),
	_ func(string, services.CupResult) int, uid func(string) string, pngBuf *bytes.Buffer) {
	tid := p + "-own"
	if _, err := db.Pool.Exec(ctx, `INSERT INTO tournaments (id, name, game, mode, format, currency, max_players, prizes, status, created_by, starts_at, settings)
		VALUES ($1,'Frontline Showdown','codm','ffa','ffa','GHS',8,'{"GHS":[10000],"NGN":[1000000]}'::jsonb,'open',$2, NOW() + INTERVAL '2 hours',
		'{"mode":"ffa","scoreLimit":50,"timeLimit":10,"map":"Host picks"}'::jsonb)`, tid, uid("host")); err != nil {
		t.Fatal(err)
	}
	for _, u := range []string{"a", "b", "c"} {
		db.Pool.Exec(ctx, "INSERT INTO tournament_players (tournament_id, user_id) VALUES ($1,$2)", tid, uid(u))
	}
	path := "/api/tournaments/" + tid
	result := func(user string, res services.CupResult) (int, string) {
		var body bytes.Buffer
		w := multipart.NewWriter(&body)
		fw, _ := w.CreateFormFile("image", "board.png")
		fw.Write(pngBuf.Bytes())
		b, _ := json.Marshal(res)
		w.WriteField("result", string(b))
		w.Close()
		code, out := do(user, "POST", path+"/result", &body, w.FormDataContentType())
		o, _ := out["outcome"].(string)
		return code, o
	}

	// Too early to volunteer (2 hours before), and outsiders never can.
	if code, _ := post("a", path+"/room-host", nil); code != 409 {
		t.Fatalf("volunteered 2h early: %d", code)
	}
	db.Pool.Exec(ctx, "UPDATE tournaments SET starts_at = NOW() + INTERVAL '20 minutes' WHERE id = $1", tid)
	if code, _ := post("x", path+"/room-host", nil); code != 409 {
		t.Fatalf("outsider volunteered: %d", code)
	}
	if code, out := post("a", path+"/room-host", nil); code != 200 {
		t.Fatalf("volunteer: %d %v", code, out)
	}
	if code, _ := post("b", path+"/room-host", nil); code != 409 {
		t.Fatalf("second volunteer: %d", code)
	}
	_, out := do("b", "GET", path, nil, "")
	ffa := out["tournament"].(map[string]any)["ffa"].(map[string]any)
	if ffa["roomHostId"] != uid("a") || ffa["canPostRoom"] != false {
		t.Fatalf("b's view: %v", ffa)
	}
	// b can't post; a doesn't post in time: after start + 10 min the next player is asked.
	if code, _ := post("b", path+"/room", map[string]string{"code": "55501"}); code != 403 {
		t.Fatalf("non-host posted the room: %d", code)
	}
	db.Pool.Exec(ctx, "UPDATE tournaments SET starts_at = NOW() - INTERVAL '11 minutes', room_host_since = NOW() - INTERVAL '40 minutes' WHERE id = $1", tid)
	services.RunFFAAutomation(ctx)
	var host string
	var skipped []string
	db.Pool.QueryRow(ctx, "SELECT COALESCE(room_host_id,''), room_host_skipped FROM tournaments WHERE id = $1", tid).Scan(&host, &skipped)
	if host == "" || host == uid("a") || len(skipped) != 1 {
		t.Fatalf("hosting not passed on: host %s skipped %v", host, skipped)
	}
	hostUser := strings.TrimPrefix(host, "dev-"+p)
	if code, out := post(hostUser, path+"/room", map[string]string{"code": "55501", "password": "9"}); code != 200 {
		t.Fatalf("new host posts room: %d %v", code, out)
	}

	// Results: two matching reports pay the winner without anyone else.
	scores := map[string]int{uid("a"): 20, uid("b"): 50, uid("c"): 33}
	if code, o := result("a", services.CupResult{Scores: scores, Winner: uid("b")}); code != 200 || o != "waiting" {
		t.Fatalf("first report: %d %s", code, o)
	}
	var before int64
	db.Pool.QueryRow(ctx, "SELECT balance FROM users WHERE id = $1", uid("b")).Scan(&before)
	if code, o := result("c", services.CupResult{Scores: scores, Winner: uid("b")}); code != 200 || o != "paid" {
		t.Fatalf("matching report: %d %s", code, o)
	}
	var after int64
	var status string
	db.Pool.QueryRow(ctx, "SELECT balance FROM users WHERE id = $1", uid("b")).Scan(&after)
	db.Pool.QueryRow(ctx, "SELECT status FROM tournaments WHERE id = $1", tid).Scan(&status)
	if after-before != 10000 || status != "finished" {
		t.Fatalf("paid %d, status %s", after-before, status)
	}

	// Another cup: reports that disagree go to an admin; a single report is final after 30 min.
	tid2 := p + "-own2"
	db.Pool.Exec(ctx, `INSERT INTO tournaments (id, name, game, mode, format, currency, max_players, prizes, status, created_by, starts_at, room_code, settings)
		VALUES ($1,'Frontline Showdown 2','codm','ffa','ffa','GHS',8,'{"GHS":[10000],"NGN":[1000000]}'::jsonb,'active',$2, NOW(), '777',
		'{"mode":"ffa","scoreLimit":50,"timeLimit":10,"map":"Host picks"}'::jsonb)`, tid2, uid("host"))
	for _, u := range []string{"a", "b", "c"} {
		db.Pool.Exec(ctx, "INSERT INTO tournament_players (tournament_id, user_id) VALUES ($1,$2)", tid2, uid(u))
	}
	path = "/api/tournaments/" + tid2
	if _, o := result("a", services.CupResult{Scores: map[string]int{uid("a"): 50}, Winner: uid("a")}); o != "waiting" {
		t.Fatalf("report: %s", o)
	}
	if _, o := result("b", services.CupResult{Scores: map[string]int{uid("b"): 50}, Winner: uid("b")}); o != "disputed" {
		t.Fatalf("conflicting report: %s", o)
	}
	if code, out := do("host", "GET", path+"/reports", nil, ""); code != 403 {
		t.Fatalf("creator without admin power saw reports: %d %v", code, out)
	}
	// Single report path.
	tid3 := p + "-own3"
	db.Pool.Exec(ctx, `INSERT INTO tournaments (id, name, game, mode, format, currency, max_players, prizes, status, created_by, starts_at, room_code, settings)
		VALUES ($1,'Frontline Showdown 3','codm','ffa','ffa','GHS',8,'{"GHS":[10000],"NGN":[1000000]}'::jsonb,'active',$2, NOW(), '778',
		'{"mode":"ffa","scoreLimit":50,"timeLimit":10,"map":"Host picks"}'::jsonb)`, tid3, uid("host"))
	for _, u := range []string{"a", "b"} {
		db.Pool.Exec(ctx, "INSERT INTO tournament_players (tournament_id, user_id) VALUES ($1,$2)", tid3, uid(u))
	}
	path = "/api/tournaments/" + tid3
	if _, o := result("a", services.CupResult{Scores: map[string]int{uid("a"): 40, uid("b"): 12}, Winner: uid("a")}); o != "waiting" {
		t.Fatalf("lone report: %s", o)
	}
	db.Pool.Exec(ctx, "UPDATE ffa_reports SET created_at = NOW() - INTERVAL '31 minutes' WHERE tournament_id = $1", tid3)
	services.RunFFAAutomation(ctx)
	db.Pool.QueryRow(ctx, "SELECT status FROM tournaments WHERE id = $1", tid3).Scan(&status)
	if status != "finished" {
		t.Fatalf("lone report not final after 30 min: %s", status)
	}
}
