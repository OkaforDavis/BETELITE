package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"betelite-go/db"
)

// Free-for-All cups ("ffa"): every player is in ONE game room (CODM private
// room, up to 8). There are no 1v1 matches.
//
// Who runs the room: the cup's host (the player who hosts the cup), or, for
// CrestArena's own cups, one of the players. From 30 minutes before the start
// any player can volunteer ("I'll host the room"); at start time, if nobody
// has, the most recently active player is picked. A room host who doesn't post
// the Room ID within 10 minutes is replaced by the next player. Admins can
// always step in, but don't need to be in the game.
//
// Posting the room starts the cup and alerts every player. After the game each
// player can report the result (scoreboard screenshot + scores). Two matching
// reports pay the winner; a single report is final after 30 minutes if nobody
// reports something different; reports that disagree go to an admin. The cup's
// host and admins can still enter the final result directly.

const FFAMaxPlayers = 8

// CupRoom is the game room of an FFA cup, shown to its players and host only.
type CupRoom struct {
	Code     string     `json:"code"`
	Password string     `json:"password,omitempty"`
	Note     string     `json:"note,omitempty"`
	PostedAt *time.Time `json:"postedAt,omitempty"`
}

type ffaCup struct {
	name, game, format, status, host, createdBy string
	settings                                    *MatchSettings
	roomHost, roomCode                          string
	roomHostSince, startsAt                     *time.Time
	skipped                                     []string
	disputed                                    bool
}

// Room-host timing.
const (
	volunteerWindow = 30 * time.Minute // players can volunteer this long before the start
	roomHostGrace   = 10 * time.Minute // time to post the Room ID before the next player is asked
	loneReportWait  = 30 * time.Minute // a single, unchallenged report becomes final after this
)

func loadFFACup(ctx context.Context, tx pgx.Tx, tid string) (*ffaCup, error) {
	var c ffaCup
	var settings []byte
	err := tx.QueryRow(ctx, `SELECT name, game, format, status, COALESCE(host_id,''), COALESCE(created_by,''), settings,
		COALESCE(room_host_id,''), COALESCE(room_code,''), room_host_since, starts_at, room_host_skipped, ffa_disputed_at IS NOT NULL
		FROM tournaments WHERE id = $1 FOR UPDATE`, tid).Scan(&c.name, &c.game, &c.format, &c.status, &c.host, &c.createdBy, &settings,
		&c.roomHost, &c.roomCode, &c.roomHostSince, &c.startsAt, &c.skipped, &c.disputed)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, userErr(404, "Tournament not found")
	}
	if err != nil {
		return nil, err
	}
	if c.format != "ffa" {
		return nil, userErr(400, "This isn't a Free-for-All cup")
	}
	c.settings = ParseSettings(settings)
	return &c, nil
}

// CanManageCup: the hosting player of a host cup, or an admin for CrestArena's own cups
// (admins can step in on any cup).
func CanManageCup(hostID, uid string, admin bool) bool {
	return admin || (hostID != "" && hostID == uid)
}

func cupPlayers(ctx context.Context, q interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}, tid string) ([]string, error) {
	// Team cups: every player of every team (and solo players still waiting).
	rows, err := q.Query(ctx, "SELECT user_id FROM tournament_players WHERE tournament_id = $1 UNION SELECT user_id FROM tournament_team_players WHERE tournament_id = $1", tid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// PostCupRoom saves the room and, the first time, starts the cup (sign-up
// closes) and alerts every player with the loud match alert.
func PostCupRoom(ctx context.Context, tid, uid string, admin bool, code, pass, note string) (*CupRoom, error) {
	code = strings.TrimSpace(code)
	pass = strings.TrimSpace(pass)
	note = cleanReason(note)
	if !validRoomText(code, 3, 24) {
		return nil, userErr(400, "Type the Room ID exactly as the game shows it (letters and numbers)")
	}
	if pass != "" && !validRoomText(pass, 1, 24) {
		return nil, userErr(400, "Passwords can use letters and numbers only")
	}
	tx, err := db.Pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	c, err := loadFFACup(ctx, tx, tid)
	if err != nil {
		return nil, err
	}
	if !CanManageCup(c.host, uid, admin) && (c.roomHost == "" || c.roomHost != uid) {
		return nil, userErr(403, "Only the room host can post the room")
	}
	if c.status != "open" && c.status != "active" {
		return nil, userErr(409, "This cup has finished")
	}
	players, err := cupPlayers(ctx, tx, tid)
	if err != nil {
		return nil, err
	}
	var oldCode string
	tx.QueryRow(ctx, "SELECT COALESCE(room_code,'') FROM tournaments WHERE id = $1", tid).Scan(&oldCode)
	starting := oldCode == "" // first post: the game is about to start
	if c.status == "open" && len(players) < 2 {
		return nil, userErr(409, "At least 2 players must join before you post the room")
	}
	if _, err := tx.Exec(ctx, `UPDATE tournaments SET room_code = $2, room_pass = NULLIF($3,''), room_note = NULLIF($4,''), room_at = NOW(),
		status = 'active', current_round = 1, started_at = COALESCE(started_at, NOW()) WHERE id = $1`, tid, code, pass, note); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	title, msg := c.name+": the room is open!", "Open the cup, copy the Room ID and password, and join in the game now."
	if !starting {
		title, msg = c.name+": room changed", "The host posted a new Room ID. Open the cup to see it."
	}
	for _, p := range players {
		// "match_ping" plays the loud match sound and stays on screen.
		Notify(p, "match_ping", title, msg, "/tournaments/"+tid, map[string]any{"tournamentId": tid})
	}
	now := time.Now()
	return &CupRoom{Code: code, Password: pass, Note: note, PostedAt: &now}, nil
}

// GetCupRoom returns the room to the cup's players and its host (nil if not posted).
func GetCupRoom(ctx context.Context, tid, uid string, admin bool) (*CupRoom, error) {
	var host, code, pass, note string
	var at *time.Time
	var joined bool
	err := db.Pool.QueryRow(ctx, `SELECT COALESCE(host_id,''), COALESCE(room_code,''), COALESCE(room_pass,''), COALESCE(room_note,''), room_at,
		EXISTS(SELECT 1 FROM tournament_players p WHERE p.tournament_id = t.id AND p.user_id = $2)
		FROM tournaments t WHERE id = $1`, tid, uid).Scan(&host, &code, &pass, &note, &at, &joined)
	if err != nil || code == "" {
		return nil, err
	}
	if !joined && !CanManageCup(host, uid, admin) {
		return nil, nil
	}
	return &CupRoom{Code: code, Password: pass, Note: note, PostedAt: at}, nil
}

// volunteerBlock says why uid can't volunteer to run the room ("" = they can).
func volunteerBlock(c *ffaCup, isPlayer bool, players int, uid string) string {
	switch {
	case c.status != "open" && c.status != "active":
		return "This cup has finished"
	case c.roomCode != "":
		return "The room is already posted"
	case !isPlayer:
		return "Only the cup's players can host the room"
	case c.roomHost != "" && c.roomHost != uid:
		return "Another player is already hosting the room"
	case players < 2:
		return "At least 2 players must join first"
	case c.startsAt != nil && time.Until(*c.startsAt) > volunteerWindow:
		return "You can volunteer from 30 minutes before the start"
	case c.host != "" && (c.startsAt == nil || time.Since(*c.startsAt) < roomHostGrace):
		return "The cup's host runs the room. If it isn't posted 10 minutes after the start, any player can take over."
	}
	return ""
}

// roomHostDeadline: when the room host must have posted the room (10 minutes
// after they took it on, or after the start if they volunteered early).
func roomHostDeadline(c *ffaCup) time.Time {
	from := time.Now()
	if c.roomHostSince != nil {
		from = *c.roomHostSince
	}
	if c.startsAt != nil && c.startsAt.After(from) {
		from = *c.startsAt
	}
	return from.Add(roomHostGrace)
}

// FFAState is what a viewer of a Free-for-All cup may do about the room and the result.
type FFAState struct {
	RoomHostID       string     `json:"roomHostId,omitempty"`
	RoomHostName     string     `json:"roomHostName,omitempty"`
	RoomHostDeadline *time.Time `json:"roomHostDeadline,omitempty"`
	CanPostRoom      bool       `json:"canPostRoom"`
	CanVolunteer     bool       `json:"canVolunteer"`
	VolunteerNote    string     `json:"volunteerNote,omitempty"` // why not (yet)
	CanReport        bool       `json:"canReport"`
	Reports          int        `json:"reports"`
	MyReport         bool       `json:"myReport"`
	Disputed         bool       `json:"disputed"`
}

func GetFFAState(ctx context.Context, tid, uid string, admin bool) (*FFAState, error) {
	tx, err := db.Pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	c, err := loadFFACup(ctx, tx, tid)
	if err != nil {
		return nil, err
	}
	players, err := cupPlayers(ctx, tx, tid)
	if err != nil {
		return nil, err
	}
	joined := slices.Contains(players, uid)
	st := &FFAState{RoomHostID: c.roomHost, Disputed: c.disputed}
	if c.roomHost != "" {
		st.RoomHostName = Username(ctx, c.roomHost)
		if c.roomCode == "" {
			d := roomHostDeadline(c)
			st.RoomHostDeadline = &d
		}
	}
	live := c.status == "open" || c.status == "active"
	st.CanPostRoom = live && (CanManageCup(c.host, uid, admin) || (c.roomHost != "" && c.roomHost == uid))
	if joined && live && c.roomCode == "" && c.roomHost == "" {
		st.VolunteerNote = volunteerBlock(c, joined, len(players), uid)
		st.CanVolunteer = st.VolunteerNote == ""
	}
	tx.QueryRow(ctx, "SELECT COUNT(*), COALESCE(BOOL_OR(user_id = $2), false) FROM ffa_reports WHERE tournament_id = $1", tid, uid).Scan(&st.Reports, &st.MyReport)
	st.CanReport = joined && c.status == "active" && c.roomCode != "" && !CanManageCup(c.host, uid, admin)
	return st, nil
}

// FFAReport is one player's result report (shown to the cup's host and admins).
type FFAReport struct {
	UserID     string         `json:"userId"`
	Username   string         `json:"username"`
	Winner     string         `json:"winner"`
	WinnerName string         `json:"winnerName"`
	Scores     map[string]int `json:"scores"`
	CreatedAt  time.Time      `json:"createdAt"`
}

func FFAReports(ctx context.Context, tid, uid string, admin bool) ([]FFAReport, error) {
	var host string
	db.Pool.QueryRow(ctx, "SELECT COALESCE(host_id,'') FROM tournaments WHERE id = $1", tid).Scan(&host)
	if !CanManageCup(host, uid, admin) {
		return nil, userErr(403, "Only the cup's host and admins can see the reports")
	}
	rows, err := db.Pool.Query(ctx, "SELECT user_id, winner, scores, created_at FROM ffa_reports WHERE tournament_id = $1 ORDER BY created_at", tid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []FFAReport{}
	for rows.Next() {
		var r FFAReport
		var scores []byte
		if rows.Scan(&r.UserID, &r.Winner, &scores, &r.CreatedAt) == nil {
			json.Unmarshal(scores, &r.Scores)
			list = append(list, r)
		}
	}
	rows.Close()
	for i := range list {
		list[i].Username, list[i].WinnerName = Username(ctx, list[i].UserID), Username(ctx, list[i].Winner)
	}
	return list, nil
}

func FFAReportImage(ctx context.Context, tid, reporter, uid string, admin bool) ([]byte, error) {
	var host string
	db.Pool.QueryRow(ctx, "SELECT COALESCE(host_id,'') FROM tournaments WHERE id = $1", tid).Scan(&host)
	if !CanManageCup(host, uid, admin) {
		return nil, userErr(403, "Only the cup's host and admins can see the reports")
	}
	var img []byte
	err := db.Pool.QueryRow(ctx, "SELECT image FROM ffa_reports WHERE tournament_id = $1 AND user_id = $2", tid, reporter).Scan(&img)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, userErr(404, "No report from this player")
	}
	return img, err
}

// VolunteerRoomHost: a player offers to create the game room and post its ID.
func VolunteerRoomHost(ctx context.Context, tid, uid string) error {
	tx, err := db.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	c, err := loadFFACup(ctx, tx, tid)
	if err != nil {
		return err
	}
	if c.roomHost == uid {
		return nil
	}
	players, err := cupPlayers(ctx, tx, tid)
	if err != nil {
		return err
	}
	if why := volunteerBlock(c, slices.Contains(players, uid), len(players), uid); why != "" {
		return userErr(409, "%s", why)
	}
	if _, err := tx.Exec(ctx, "UPDATE tournaments SET room_host_id = $2, room_host_since = NOW() WHERE id = $1", tid, uid); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	name := Username(ctx, uid)
	for _, p := range players {
		if p != uid {
			Notify(p, "tournament_start", c.name+": "+name+" is hosting the room", "Get the game open. You'll get a loud alert with the Room ID.", "/tournaments/"+tid, map[string]any{"tournamentId": tid})
		}
	}
	return nil
}

// StepDownRoomHost: the room host can't do it after all (before posting the room).
func StepDownRoomHost(ctx context.Context, tid, uid string) error {
	tx, err := db.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	c, err := loadFFACup(ctx, tx, tid)
	if err != nil {
		return err
	}
	if c.roomHost != uid {
		return userErr(409, "You aren't hosting this room")
	}
	if c.roomCode != "" {
		return userErr(409, "You already posted the room. Stay in it so players can join.")
	}
	if _, err := tx.Exec(ctx, `UPDATE tournaments SET room_host_id = NULL, room_host_since = NULL,
		room_host_skipped = array_append(room_host_skipped, $2) WHERE id = $1`, tid, uid); err != nil {
		return err
	}
	players, _ := cupPlayers(ctx, tx, tid)
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	name := Username(ctx, uid)
	for _, p := range players {
		if p != uid {
			Notify(p, "tournament_start", c.name+": the room needs a host", name+" can't host. Open the cup and tap \"I'll host the room\" if you can.", "/tournaments/"+tid, map[string]any{"tournamentId": tid})
		}
	}
	return nil
}

// pickRoomHost asks the next player to run the room: at start time when
// nobody volunteered, or when the room host didn't post it in time.
func pickRoomHost(ctx context.Context, tid string) {
	tx, err := db.Pool.Begin(ctx)
	if err != nil {
		return
	}
	defer tx.Rollback(ctx)
	c, err := loadFFACup(ctx, tx, tid)
	if err != nil || c.roomCode != "" || (c.status != "open" && c.status != "active") {
		return
	}
	missed := c.roomHost
	if missed != "" && c.roomHostSince != nil && time.Now().Before(roomHostDeadline(c)) {
		return // still has time
	}
	skipped := append([]string{}, c.skipped...)
	if missed != "" {
		skipped = append(skipped, missed)
	}
	players, err := cupPlayers(ctx, tx, tid)
	if err != nil || len(players) < 2 {
		return
	}
	var next string
	tx.QueryRow(ctx, `SELECT p.user_id FROM tournament_players p JOIN users u ON u.id = p.user_id
		WHERE p.tournament_id = $1 AND NOT (p.user_id = ANY($2)) ORDER BY u.last_seen_at DESC NULLS LAST, random() LIMIT 1`, tid, skipped).Scan(&next)
	if next == "" {
		// Everyone has had a turn: start over with whoever is around, and tell the admins.
		skipped = nil
		tx.QueryRow(ctx, `SELECT p.user_id FROM tournament_players p JOIN users u ON u.id = p.user_id
			WHERE p.tournament_id = $1 AND p.user_id <> $2 ORDER BY u.last_seen_at DESC NULLS LAST, random() LIMIT 1`, tid, missed).Scan(&next)
		NotifyAdminsAt(ctx, PermCups, c.name+": nobody has posted the room", "Every player has been asked to host and the room still isn't posted. You can post it yourself in Admin, or message the players.", "/tournaments/"+tid)
	}
	if next == "" {
		return
	}
	if _, err := tx.Exec(ctx, "UPDATE tournaments SET room_host_id = $2, room_host_since = NOW(), room_host_skipped = $3 WHERE id = $1",
		tid, next, append([]string{}, skipped...)); err != nil {
		return
	}
	if tx.Commit(ctx) != nil {
		return
	}
	nextName := Username(ctx, next)
	url, meta := "/tournaments/"+tid, map[string]any{"tournamentId": tid}
	Notify(next, "match_ping", c.name+": you're the room host", "Create the private room in the game and post the Room ID in the next 10 minutes. You play in it too. Can't do it? Tap \"I can't host\".", url, meta)
	for _, p := range players {
		switch p {
		case next:
		case missed:
			Notify(p, "tournament_start", c.name+": hosting passed to "+nextName, "The room wasn't posted in 10 minutes, so "+nextName+" hosts now.", url, meta)
		default:
			Notify(p, "tournament_start", c.name+": "+nextName+" is hosting the room", "You'll get a loud alert with the Room ID.", url, meta)
		}
	}
}

// CupResult is what the host submits after the game: each player's score
// (kills) and the winner.
type CupResult struct {
	Scores map[string]int `json:"scores"`
	Winner string         `json:"winner"`
}

// Result outcomes returned to the reporter.
const (
	ResultPaid     = "paid"     // final: the winner was paid
	ResultWaiting  = "waiting"  // saved; waiting for another player's report (or 30 minutes)
	ResultDisputed = "disputed" // reports disagree: an admin checks the screenshots
)

// SubmitCupResult: the cup's host or an admin enters the final result (paid
// straight away); a player's submission is their report (see ffaConsensus).
func SubmitCupResult(ctx context.Context, tid, uid string, admin bool, res CupResult, image []byte) (string, error) {
	if len(image) == 0 {
		return "", userErr(400, "Upload the final scoreboard screenshot")
	}
	img, err := evidenceJPEG(image)
	if err != nil {
		return "", err
	}
	tx, err := db.Pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)
	c, err := loadFFACup(ctx, tx, tid)
	if err != nil {
		return "", err
	}
	manager := CanManageCup(c.host, uid, admin)
	if c.status != "active" {
		return "", userErr(409, "Post the room and play the game first")
	}
	players, err := cupPlayers(ctx, tx, tid)
	if err != nil {
		return "", err
	}
	if err := validateCupResult(c, players, res); err != nil {
		return "", err
	}
	if !manager {
		if !slices.Contains(players, uid) {
			return "", userErr(403, "Only the cup's players and host can report the result")
		}
		if c.roomCode == "" {
			return "", userErr(409, "The room hasn't been posted yet")
		}
		scores, _ := json.Marshal(res.Scores)
		if _, err := tx.Exec(ctx, `INSERT INTO ffa_reports (tournament_id, user_id, scores, winner, image) VALUES ($1,$2,$3,$4,$5)
			ON CONFLICT (tournament_id, user_id) DO UPDATE SET scores = EXCLUDED.scores, winner = EXCLUDED.winner, image = EXCLUDED.image, created_at = NOW()`,
			tid, uid, scores, res.Winner, img); err != nil {
			return "", err
		}
		return ffaConsensus(ctx, tx, tid, c, players, false, uid)
	}
	if err := finalizeCupResult(ctx, tx, tid, players, res, img, uid); err != nil {
		return "", err
	}
	return ResultPaid, tx.Commit(ctx)
}

// ffaConsensus decides from the players' reports (and commits tx): two or
// more matching reports pay the winner; reports that disagree go to an admin;
// otherwise wait. allowSingle (after 30 minutes) accepts one unchallenged report.
func ffaConsensus(ctx context.Context, tx pgx.Tx, tid string, c *ffaCup, players []string, allowSingle bool, reporter string) (string, error) {
	rows, err := tx.Query(ctx, "SELECT user_id, scores, winner, image FROM ffa_reports WHERE tournament_id = $1 ORDER BY created_at", tid)
	if err != nil {
		return "", err
	}
	type report struct {
		user string
		res  CupResult
		img  []byte
	}
	var reports []report
	for rows.Next() {
		var r report
		var scores []byte
		if rows.Scan(&r.user, &scores, &r.res.Winner, &r.img) == nil {
			json.Unmarshal(scores, &r.res.Scores)
			reports = append(reports, r)
		}
	}
	rows.Close()
	if len(reports) == 0 {
		return ResultWaiting, tx.Commit(ctx)
	}
	key := func(r CupResult) string {
		parts := make([]string, 0, len(players))
		for _, p := range players {
			parts = append(parts, fmt.Sprintf("%s=%d", p, r.Scores[p]))
		}
		sort.Strings(parts)
		return r.Winner + "|" + strings.Join(parts, ",")
	}
	first := key(reports[0].res)
	agree := true
	for _, r := range reports[1:] {
		if key(r.res) != first {
			agree = false
		}
	}
	switch {
	case !agree:
		newDispute := !c.disputed
		if newDispute {
			if _, err := tx.Exec(ctx, "UPDATE tournaments SET ffa_disputed_at = NOW() WHERE id = $1", tid); err != nil {
				return "", err
			}
		}
		if err := tx.Commit(ctx); err != nil {
			return "", err
		}
		if newDispute {
			url, meta := "/tournaments/"+tid, map[string]any{"tournamentId": tid}
			NotifyAdminsAt(ctx, PermCups, c.name+": results don't match", "Players reported different results. Open the cup, compare their scoreboards and enter the final result.", url)
			if c.host != "" {
				Notify(c.host, "admin_review", c.name+": results don't match", "Players reported different results. Compare their scoreboards and enter the final result.", url, meta)
			}
			for _, p := range players {
				Notify(p, "tournament_start", c.name+": results don't match", "Players reported different results. An admin is checking the scoreboards; the prize is paid once it's settled.", url, meta)
			}
		}
		return ResultDisputed, nil
	case len(reports) >= 2 || allowSingle:
		if err := finalizeCupResult(ctx, tx, tid, players, reports[0].res, reports[0].img, reports[0].user); err != nil {
			return "", err
		}
		return ResultPaid, tx.Commit(ctx)
	}
	if err := tx.Commit(ctx); err != nil {
		return "", err
	}
	// The first report: everyone else can check it.
	if reporter != "" {
		r := reports[0].res
		name, winner := Username(ctx, reporter), Username(ctx, r.Winner)
		for _, p := range players {
			if p != reporter {
				Notify(p, "tournament_start", c.name+": result reported", fmt.Sprintf("%s says %s won with %d. Wrong? Open the cup and report yours within 30 minutes.", name, winner, r.Scores[r.Winner]),
					"/tournaments/"+tid, map[string]any{"tournamentId": tid})
			}
		}
	}
	return ResultWaiting, nil
}

// finalizeLoneReports makes a single unchallenged report final after 30 minutes.
func finalizeLoneReports(ctx context.Context) {
	for _, tid := range idsFrom(ctx, `SELECT r.tournament_id FROM ffa_reports r JOIN tournaments t ON t.id = r.tournament_id
		WHERE t.status = 'active' AND t.format = 'ffa' AND t.ffa_disputed_at IS NULL
		GROUP BY r.tournament_id HAVING MIN(r.created_at) < NOW() - make_interval(secs => $1)`, loneReportWait.Seconds()) {
		tx, err := db.Pool.Begin(ctx)
		if err != nil {
			continue
		}
		c, err := loadFFACup(ctx, tx, tid)
		if err == nil && c.status == "active" && !c.disputed {
			if players, err := cupPlayers(ctx, tx, tid); err == nil {
				if _, err := ffaConsensus(ctx, tx, tid, c, players, true, ""); err != nil {
					log.Printf("[FFA] finalize %s: %v", tid, err)
				}
			}
		}
		tx.Rollback(ctx)
	}
}

// validateCupResult checks a result against the cup's players and score limit.
func validateCupResult(c *ffaCup, players []string, res CupResult) error {
	isPlayer := map[string]bool{}
	for _, p := range players {
		isPlayer[p] = true
	}
	if !isPlayer[res.Winner] {
		return userErr(400, "Pick the winner from the cup's players")
	}
	limit := 0
	if c.settings != nil {
		limit = c.settings.ScoreLimit
	}
	for p, s := range res.Scores {
		if !isPlayer[p] {
			return userErr(400, "A score was sent for someone who isn't in this cup")
		}
		maxScore := 999
		if limit > 0 {
			maxScore = limit
		}
		if s < 0 || s > maxScore {
			return userErr(400, "Scores must be between 0 and %d", maxScore)
		}
	}
	top := 0
	for _, s := range res.Scores {
		top = max(top, s)
	}
	if res.Scores[res.Winner] < top {
		return userErr(400, "The winner must have the highest score. For a tie, play a tiebreak and pick its winner.")
	}
	return nil
}

// finalizeCupResult saves scores and the scoreboard, ranks the players (winner
// first, then by score) and pays the prizes. The caller commits tx.
func finalizeCupResult(ctx context.Context, tx pgx.Tx, tid string, players []string, res CupResult, img []byte, submittedBy string) error {
	order := append([]string(nil), players...)
	sort.SliceStable(order, func(i, j int) bool {
		a, b := order[i], order[j]
		if (a == res.Winner) != (b == res.Winner) {
			return a == res.Winner
		}
		return res.Scores[a] > res.Scores[b]
	})
	for _, p := range players {
		if _, err := tx.Exec(ctx, "UPDATE tournament_players SET score = $3 WHERE tournament_id = $1 AND user_id = $2", tid, p, res.Scores[p]); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `INSERT INTO tournament_results (tournament_id, image, submitted_by) VALUES ($1,$2,$3)
		ON CONFLICT (tournament_id) DO UPDATE SET image = EXCLUDED.image, submitted_by = EXCLUDED.submitted_by, created_at = NOW()`, tid, img, submittedBy); err != nil {
		return err
	}
	return finishTournament(ctx, tx, tid, order)
}

// CupResultImage returns the final scoreboard to the cup's players, host and admins.
func CupResultImage(ctx context.Context, tid, uid string, admin bool) ([]byte, error) {
	var host string
	var joined bool
	var img []byte
	err := db.Pool.QueryRow(ctx, `SELECT COALESCE(t.host_id,''), EXISTS(SELECT 1 FROM tournament_players p WHERE p.tournament_id = t.id AND p.user_id = $2), r.image
		FROM tournaments t JOIN tournament_results r ON r.tournament_id = t.id WHERE t.id = $1`, tid, uid).Scan(&host, &joined, &img)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, userErr(404, "No result yet")
	}
	if err != nil {
		return nil, err
	}
	if !joined && !CanManageCup(host, uid, admin) {
		return nil, userErr(403, "Only the cup's players can see the scoreboard")
	}
	return img, nil
}

// RunFFAAutomation runs the Free-for-All background jobs once (tests).
func RunFFAAutomation(ctx context.Context) { remindFFACups(ctx) }

// remindFFACups alerts players 15 minutes before a Free-for-All cup starts,
// and the host when the start time comes and no room is posted yet. Each
// alert is sent once (the UPDATE claims it).
func remindFFACups(ctx context.Context) {
	for _, tid := range idsFrom(ctx, `UPDATE tournaments SET reminded_at = NOW()
		WHERE format = 'ffa' AND status = 'open' AND reminded_at IS NULL AND starts_at IS NOT NULL
		  AND starts_at BETWEEN NOW() AND NOW() + INTERVAL '15 minutes' RETURNING id`) {
		var name string
		db.Pool.QueryRow(ctx, "SELECT name FROM tournaments WHERE id = $1", tid).Scan(&name)
		players, _ := cupPlayers(ctx, db.Pool, tid)
		for _, p := range players {
			Notify(p, "tournament_start", name+" starts in 15 minutes", "Open the game and be ready. The host will post the Room ID here.", "/tournaments/"+tid, map[string]any{"tournamentId": tid})
		}
	}
	// Bracket and league cups with a start time: same 15-minute reminder, then
	// a nudge to whoever made the cup to start it (it never starts by itself).
	for _, tid := range idsFrom(ctx, `UPDATE tournaments SET reminded_at = NOW()
		WHERE format <> 'ffa' AND status = 'open' AND reminded_at IS NULL AND starts_at IS NOT NULL
		  AND starts_at BETWEEN NOW() AND NOW() + INTERVAL '15 minutes' RETURNING id`) {
		var name string
		db.Pool.QueryRow(ctx, "SELECT name FROM tournaments WHERE id = $1", tid).Scan(&name)
		players, _ := cupPlayers(ctx, db.Pool, tid)
		for _, p := range players {
			Notify(p, "tournament_start", name+" starts in 15 minutes", "Open the game and get ready. Your first match shows up here when the cup starts.", "/tournaments/"+tid, map[string]any{"tournamentId": tid})
		}
	}
	for _, tid := range idsFrom(ctx, `UPDATE tournaments SET host_alerted_at = NOW()
		WHERE format <> 'ffa' AND status = 'open' AND host_alerted_at IS NULL AND starts_at IS NOT NULL
		  AND starts_at BETWEEN NOW() - INTERVAL '1 hour' AND NOW() RETURNING id`) {
		var name, who string
		db.Pool.QueryRow(ctx, "SELECT name, COALESCE(host_id, created_by, '') FROM tournaments WHERE id = $1", tid).Scan(&name, &who)
		if who != "" {
			Notify(who, "match_ping", name+": time to start", "It's start time. Open the cup and press Start.", "/tournaments/"+tid, map[string]any{"tournamentId": tid})
		}
	}
	// CrestArena's own cups: a player runs the room (picked at start time if
	// nobody volunteered). Player-hosted cups: the next player takes over when
	// the host hasn't posted the room 10 minutes after the start.
	for _, tid := range idsFrom(ctx, `SELECT id FROM tournaments WHERE format = 'ffa' AND status = 'open' AND room_code IS NULL AND starts_at IS NOT NULL
		AND starts_at > NOW() - INTERVAL '6 hours'
		AND ((room_host_id IS NULL AND starts_at <= NOW() - CASE WHEN host_id IS NULL THEN INTERVAL '0 minutes' ELSE INTERVAL '10 minutes' END)
		  OR (room_host_id IS NOT NULL AND GREATEST(room_host_since, starts_at) < NOW() - INTERVAL '10 minutes'))`) {
		pickRoomHost(ctx, tid)
	}
	finalizeLoneReports(ctx)
	for _, tid := range idsFrom(ctx, `UPDATE tournaments SET host_alerted_at = NOW()
		WHERE format = 'ffa' AND status = 'open' AND host_alerted_at IS NULL AND room_code IS NULL AND host_id IS NOT NULL AND room_host_id IS NULL
		  AND starts_at BETWEEN NOW() - INTERVAL '1 hour' AND NOW() RETURNING id`) {
		var name, who string
		db.Pool.QueryRow(ctx, "SELECT name, COALESCE(host_id, created_by, '') FROM tournaments WHERE id = $1", tid).Scan(&name, &who)
		players, _ := cupPlayers(ctx, db.Pool, tid)
		Notify(who, "match_ping", name+": post the room now",
			fmt.Sprintf("It's start time and %d players are waiting. Create the room in the game and post the Room ID.", len(players)),
			"/tournaments/"+tid, map[string]any{"tournamentId": tid})
	}
}
