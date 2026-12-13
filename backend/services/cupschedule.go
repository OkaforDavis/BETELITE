package services

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"betelite-go/db"
)

// Scheduled cups: a cup with a start time (bracket, points or league) waits
// for it instead of starting the moment it fills. Players get a countdown
// once a day, check in during the last 30 minutes (if the cup asks for it),
// and at start time no-shows are replaced from the waitlist and the cup
// starts by itself.

// CheckinWindow is how long before the start players can check in.
const CheckinWindow = 30 * time.Minute

// OnCupStarted lets the routes send the "your cup has started" alerts when
// the scheduler starts a cup (set in routes).
var OnCupStarted func(tid, name string)

// cupRow is what the schedule needs to know about a cup.
type cupRow struct {
	name, status, format, host string
	fee                        int64
	max                        int
	freeSeats                  *int
	startsAt                   *time.Time
	checkin                    bool
	teamSize                   int
}

func loadCup(ctx context.Context, q querier, tid string, lock bool) (*cupRow, error) {
	sql := `SELECT name, status, format, COALESCE(host_id,''), entry_fee, max_players, free_seats, starts_at, checkin, team_size FROM tournaments WHERE id = $1`
	if lock {
		sql += " FOR UPDATE"
	}
	var c cupRow
	err := q.QueryRow(ctx, sql, tid).Scan(&c.name, &c.status, &c.format, &c.host, &c.fee, &c.max, &c.freeSeats, &c.startsAt, &c.checkin, &c.teamSize)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, userErr(404, "Tournament not found")
	}
	return &c, err
}

// Scheduled reports whether the cup waits for its start time.
func (c *cupRow) scheduled() bool {
	return c.format != "ffa" && c.startsAt != nil && c.startsAt.After(time.Now())
}

// CupWaitsForStart is true when a full cup must not start yet (it has a start
// time in the future). Used by the join routes.
func CupWaitsForStart(ctx context.Context, q querier, tid string) bool {
	c, err := loadCup(ctx, q, tid, false)
	return err == nil && c.scheduled()
}

// ── Waitlist (1v1 cups without an entry fee) ────────────────────────

// WaitlistOK says whether a full cup takes a waitlist.
func WaitlistOK(ctx context.Context, q querier, tid string) bool {
	c, err := loadCup(ctx, q, tid, false)
	return err == nil && c.status == "open" && c.fee == 0 && c.teamSize <= 1 && c.format != "ffa"
}

// JoinWaitlist puts a player in line for a full cup (the join route has
// already run every eligibility check).
func JoinWaitlist(ctx context.Context, tx pgx.Tx, tid, uid string) error {
	tag, err := tx.Exec(ctx, "INSERT INTO tournament_waitlist (tournament_id, user_id) VALUES ($1,$2) ON CONFLICT DO NOTHING", tid, uid)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return userErr(409, "You're already on the waitlist")
	}
	return nil
}

// LeaveWaitlist takes a player out of the line.
func LeaveWaitlist(ctx context.Context, tid, uid string) error {
	tag, err := db.Pool.Exec(ctx, "DELETE FROM tournament_waitlist WHERE tournament_id = $1 AND user_id = $2", tid, uid)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return userErr(404, "You're not on the waitlist")
	}
	return nil
}

// promoteWaitlist fills free seats from the waitlist, first come first
// served. checkedInOnly (at start time): only players who checked in. A
// player who can't take the seat now (no entries left, free seats taken)
// is skipped and stays in line. Returns who got in, to notify after commit.
func promoteWaitlist(ctx context.Context, tx pgx.Tx, tid string, checkedInOnly bool) ([]string, error) {
	c, err := loadCup(ctx, tx, tid, false)
	if err != nil || c.status != "open" || c.fee > 0 || c.teamSize > 1 {
		return nil, err
	}
	var count, freeTaken int
	tx.QueryRow(ctx, "SELECT COUNT(*), COUNT(*) FILTER (WHERE free_entry) FROM tournament_players WHERE tournament_id = $1", tid).Scan(&count, &freeTaken)
	if count >= c.max {
		return nil, nil
	}
	rows, err := tx.Query(ctx, `SELECT user_id, checked_in_at FROM tournament_waitlist WHERE tournament_id = $1
		AND ($2 = false OR checked_in_at IS NOT NULL) ORDER BY joined_at`, tid, checkedInOnly)
	if err != nil {
		return nil, err
	}
	type w struct {
		uid string
		in  *time.Time
	}
	var line []w
	for rows.Next() {
		var x w
		if rows.Scan(&x.uid, &x.in) == nil {
			line = append(line, x)
		}
	}
	rows.Close()
	var in []string
	for _, x := range line {
		if count >= c.max {
			break
		}
		free := false
		if c.host == "" {
			usage, err := EntryUsage(ctx, tx, x.uid)
			if err != nil {
				return nil, err
			}
			if usage.Left <= 0 {
				continue
			}
			free = usage.Tier == FreeTier
			if free && c.freeSeats != nil && freeTaken >= *c.freeSeats {
				continue
			}
		}
		if _, err := tx.Exec(ctx, "INSERT INTO tournament_players (tournament_id, user_id, free_entry, checked_in_at) VALUES ($1,$2,$3,$4) ON CONFLICT DO NOTHING", tid, x.uid, free, x.in); err != nil {
			return nil, err
		}
		if _, err := tx.Exec(ctx, "DELETE FROM tournament_waitlist WHERE tournament_id = $1 AND user_id = $2", tid, x.uid); err != nil {
			return nil, err
		}
		count++
		if free {
			freeTaken++
		}
		in = append(in, x.uid)
	}
	return in, nil
}

func notifyPromoted(tid, name string, ids []string) {
	for _, id := range ids {
		Notify(id, "tournament_joined", "You're in "+name+"!", "A spot opened up and you were next on the waitlist.", "/tournaments/"+tid, map[string]any{"tournamentId": tid})
	}
}

// PromoteWaitlist fills a seat that just opened (a player left or was removed).
func PromoteWaitlist(ctx context.Context, tid string) {
	tx, err := db.Pool.Begin(ctx)
	if err != nil {
		return
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, "SELECT 1 FROM tournaments WHERE id = $1 FOR UPDATE", tid); err != nil {
		return
	}
	in, err := promoteWaitlist(ctx, tx, tid, false)
	if err != nil || len(in) == 0 || tx.Commit(ctx) != nil {
		return
	}
	var name string
	db.Pool.QueryRow(ctx, "SELECT name FROM tournaments WHERE id = $1", tid).Scan(&name)
	notifyPromoted(tid, name, in)
}

// ── Check-in ─────────────────────────────────────────────────────────

// CheckIn: "I'm here". Open in the 30 minutes before the start. In team cups
// the captain checks in for the team.
func CheckIn(ctx context.Context, tid, uid string) error {
	c, err := loadCup(ctx, db.Pool, tid, false)
	if err != nil {
		return err
	}
	if !c.checkin || c.startsAt == nil || c.status != "open" {
		return userErr(409, "This cup doesn't need a check-in")
	}
	if until := time.Until(*c.startsAt); until > CheckinWindow {
		return userErr(409, "Check-in opens 30 minutes before the start")
	} else if until < 0 {
		return userErr(409, "Check-in has closed")
	}
	tag, err := db.Pool.Exec(ctx, "UPDATE tournament_players SET checked_in_at = COALESCE(checked_in_at, NOW()) WHERE tournament_id = $1 AND user_id = $2", tid, uid)
	if err != nil {
		return err
	}
	if tag.RowsAffected() > 0 {
		return nil
	}
	tag, err = db.Pool.Exec(ctx, "UPDATE tournament_waitlist SET checked_in_at = COALESCE(checked_in_at, NOW()) WHERE tournament_id = $1 AND user_id = $2", tid, uid)
	if err != nil {
		return err
	}
	if tag.RowsAffected() > 0 {
		return nil
	}
	var captain string
	db.Pool.QueryRow(ctx, "SELECT COALESCE(captain_id,'') FROM tournament_team_players WHERE tournament_id = $1 AND user_id = $2", tid, uid).Scan(&captain)
	if captain != "" {
		return userErr(409, "Your captain checks in for the team")
	}
	return userErr(404, "You're not in this cup")
}

// ── The scheduler (runs every minute) ───────────────────────────────

// gmtWhen formats a start time for messages: "Fri 18 Dec, 8:00 PM GMT (9:00 PM in Nigeria)".
func gmtWhen(t time.Time) string {
	g := t.UTC()
	return fmt.Sprintf("%s GMT (%s in Nigeria)", g.Format("Mon 2 Jan, 3:04 PM"), g.Add(time.Hour).Format("3:04 PM"))
}

// waitlistIDs lists who is waiting for a cup.
func waitlistIDs(ctx context.Context, tid string) []string {
	return idsFrom(ctx, "SELECT user_id FROM tournament_waitlist WHERE tournament_id = $1 ORDER BY joined_at", tid)
}

func runCupSchedule(ctx context.Context) {
	dailyCupCountdown(ctx)
	openCheckins(ctx)
	startScheduledCups(ctx)
}

// dailyCupCountdown: once a day from 9:00 GMT, "3 days to go", "tomorrow",
// "today at 8:00 PM", to everyone in a cup with a start time.
func dailyCupCountdown(ctx context.Context) {
	if time.Now().UTC().Hour() < 9 {
		return
	}
	for _, tid := range idsFrom(ctx, `UPDATE tournaments SET daily_reminded_on = (NOW() AT TIME ZONE 'UTC')::date
		WHERE status = 'open' AND starts_at IS NOT NULL AND starts_at > NOW() + INTERVAL '1 hour' AND starts_at < NOW() + INTERVAL '31 days'
		  AND (daily_reminded_on IS NULL OR daily_reminded_on < (NOW() AT TIME ZONE 'UTC')::date) RETURNING id`) {
		c, err := loadCup(ctx, db.Pool, tid, false)
		if err != nil || c.startsAt == nil {
			continue
		}
		today := time.Now().UTC().Truncate(24 * time.Hour)
		days := int(c.startsAt.UTC().Truncate(24*time.Hour).Sub(today).Hours() / 24)
		title := fmt.Sprintf("%s: %d days to go", c.name, days)
		switch days {
		case 0:
			title = c.name + " is today"
		case 1:
			title = c.name + " is tomorrow"
		}
		body := "Starts " + gmtWhen(*c.startsAt) + "."
		if c.checkin {
			body += " Check in during the 30 minutes before the start to keep your spot."
		}
		players, _ := cupPlayers(ctx, db.Pool, tid)
		for _, p := range players {
			Notify(p, "tournament_start", title, body, "/tournaments/"+tid, map[string]any{"tournamentId": tid})
		}
		for _, p := range waitlistIDs(ctx, tid) {
			Notify(p, "tournament_start", title+" (you're on the waitlist)", body+" If someone doesn't show, you could take their spot.", "/tournaments/"+tid, map[string]any{"tournamentId": tid})
		}
	}
}

// openCheckins tells players (captains in team cups) that check-in is open.
func openCheckins(ctx context.Context) {
	for _, tid := range idsFrom(ctx, `UPDATE tournaments SET checkin_alerted_at = NOW()
		WHERE status = 'open' AND checkin AND checkin_alerted_at IS NULL AND starts_at IS NOT NULL
		  AND starts_at BETWEEN NOW() AND NOW() + INTERVAL '30 minutes' RETURNING id`) {
		c, err := loadCup(ctx, db.Pool, tid, false)
		if err != nil {
			continue
		}
		who := "you"
		if c.teamSize > 1 {
			who = "your team"
		}
		for _, p := range idsFrom(ctx, "SELECT user_id FROM tournament_players WHERE tournament_id = $1 AND checked_in_at IS NULL", tid) {
			Notify(p, "tournament_start", "Check in now: "+c.name, "Tap \"I'm here\" on the cup page before the start, or "+who+" will lose the spot.", "/tournaments/"+tid, map[string]any{"tournamentId": tid})
		}
		for _, p := range waitlistIDs(ctx, tid) {
			Notify(p, "tournament_start", "Check in now: "+c.name, "You're on the waitlist. Check in and you'll get the spot of anyone who doesn't show.", "/tournaments/"+tid, map[string]any{"tournamentId": tid})
		}
	}
}

// startScheduledCups starts bracket, points and league cups at their start
// time. With check-in on, players who didn't check in lose their spot and
// checked-in waitlist players take it. If fewer than 2 are left, whoever
// made the cup is told (once) and it stays open for a new date.
func startScheduledCups(ctx context.Context) {
	for _, tid := range idsFrom(ctx, `SELECT id FROM tournaments WHERE format <> 'ffa' AND status = 'open' AND host_alerted_at IS NULL
		AND starts_at IS NOT NULL AND starts_at <= NOW() AND starts_at > NOW() - INTERVAL '6 hours'`) {
		if err := startScheduledCup(ctx, tid); err != nil {
			log.Printf("[CUPS] scheduled start %s: %v", tid, err)
		}
	}
}

func startScheduledCup(ctx context.Context, tid string) error {
	tx, err := db.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	c, err := loadCup(ctx, tx, tid, true)
	if err != nil || c.status != "open" {
		return err
	}
	var dropped []string
	if c.checkin {
		dropped = idsFromTx(ctx, tx, "DELETE FROM tournament_players WHERE tournament_id = $1 AND checked_in_at IS NULL RETURNING user_id", tid)
		for _, uid := range dropped {
			if c.teamSize > 1 {
				if _, err := tx.Exec(ctx, "DELETE FROM tournament_team_players WHERE tournament_id = $1 AND (captain_id = $2 OR user_id = $2)", tid, uid); err != nil {
					return err
				}
			}
			if c.fee > 0 {
				if err := AdjustBalance(ctx, tx, uid, c.fee, "tournament_refund", tid); err != nil {
					return err
				}
			}
		}
	}
	promoted, err := promoteWaitlist(ctx, tx, tid, c.checkin)
	if err != nil {
		return err
	}
	var n int
	tx.QueryRow(ctx, "SELECT COUNT(*) FROM tournament_players WHERE tournament_id = $1", tid).Scan(&n)
	started := n >= 2 && !(c.format == "swiss" && n%2 == 1)
	if started {
		if _, err := tx.Exec(ctx, "UPDATE tournaments SET max_players = $2 WHERE id = $1", tid, n); err != nil {
			return err
		}
		if err := StartTournament(ctx, tx, tid); err != nil {
			return err
		}
	} else if _, err := tx.Exec(ctx, "UPDATE tournaments SET host_alerted_at = NOW() WHERE id = $1", tid); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	unit := "players"
	if c.teamSize > 1 {
		unit = "teams"
	}
	for _, uid := range dropped {
		Notify(uid, "cup_removed", "You missed the check-in for "+c.name, "You didn't check in before the start, so your spot went to someone else.", "/tournaments/"+tid, map[string]any{"tournamentId": tid})
	}
	notifyPromoted(tid, c.name, promoted)
	var maker string
	db.Pool.QueryRow(ctx, "SELECT COALESCE(host_id, created_by, '') FROM tournaments WHERE id = $1", tid).Scan(&maker)
	if started {
		if OnCupStarted != nil {
			OnCupStarted(tid, c.name)
		}
		if maker != "" && len(dropped) > 0 {
			Notify(maker, "match_ping", c.name+" has started", fmt.Sprintf("It started with %d %s. %d didn't check in and lost their spot.", n, unit, len(dropped)), "/tournaments/"+tid, map[string]any{"tournamentId": tid})
		}
		return nil
	}
	if maker != "" {
		msg := fmt.Sprintf("Only %d %s", n, unit)
		if c.checkin {
			msg += " checked in"
		}
		msg += ", so it didn't start. Open the cup to set a new date, or start it from Manage cup."
		if c.format == "swiss" && n%2 == 1 && n >= 2 {
			msg = fmt.Sprintf("%d %s are in, but points cups need an even number. Remove or add one, then start it from Manage cup.", n, unit)
		}
		Notify(maker, "match_ping", c.name+" didn't start", msg, "/tournaments/"+tid, map[string]any{"tournamentId": tid})
	}
	return nil
}

func idsFromTx(ctx context.Context, tx pgx.Tx, sql string, args ...any) []string {
	rows, err := tx.Query(ctx, sql, args...)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	return ids
}

// ── Admin: replace a player, and the roster with last-online ─────────

// findUser looks a player up by user ID or username.
func findUser(ctx context.Context, ref string) (string, string, error) {
	ref = strings.TrimSpace(strings.TrimPrefix(ref, "@"))
	var id, name string
	err := db.Pool.QueryRow(ctx, "SELECT id, COALESCE(username,'') FROM users WHERE id = $1 OR LOWER(username) = LOWER($1) LIMIT 1", ref).Scan(&id, &name)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", userErr(404, "No player called %q", ref)
	}
	return id, name, err
}

// ReplaceCupPlayer swaps a player for another. Before the start the new
// player simply takes the spot. During a bracket, points or league cup they
// take over the old player's unplayed matches (results already played stay).
func ReplaceCupPlayer(ctx context.Context, adminID, tid, oldID, newRef, reason string) (string, error) {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return "", userErr(400, "Give a reason (both players see it)")
	}
	newID, newName, err := findUser(ctx, newRef)
	if err != nil {
		return "", err
	}
	if newID == oldID {
		return "", userErr(400, "Pick a different player")
	}
	tx, err := db.Pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)
	c, err := loadCup(ctx, tx, tid, true)
	if err != nil {
		return "", err
	}
	var game string
	var round int
	tx.QueryRow(ctx, "SELECT game, current_round FROM tournaments WHERE id = $1", tid).Scan(&game, &round)
	switch {
	case c.teamSize > 1:
		return "", userErr(400, "In team cups, change the player inside the team")
	case c.fee > 0:
		return "", userErr(400, "Paid-entry cups: remove the player instead (they get their fee back)")
	case c.status == "finished" || c.status == "cancelled":
		return "", userErr(409, "This cup is over")
	case c.status == "active" && c.format == "ffa":
		return "", userErr(409, "Free-for-All cups can't swap players once the room is open")
	}
	var in bool
	tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM tournament_players WHERE tournament_id = $1 AND user_id = $2)", tid, newID).Scan(&in)
	if in {
		return "", userErr(409, "%s is already in this cup", newName)
	}
	if err := RequireGameProfile(ctx, tx, newID, game); err != nil {
		return "", userErr(400, "%s hasn't added their %s player ID yet", newName, GameByID(game).Short)
	}
	tag, err := tx.Exec(ctx, "UPDATE tournament_players SET user_id = $3, checked_in_at = NULL WHERE tournament_id = $1 AND user_id = $2", tid, oldID, newID)
	if err != nil {
		return "", err
	}
	if tag.RowsAffected() == 0 {
		return "", userErr(404, "That player isn't in this cup")
	}
	tx.Exec(ctx, "DELETE FROM tournament_waitlist WHERE tournament_id = $1 AND user_id = $2", tid, newID)
	if c.status == "active" {
		var busy int
		tx.QueryRow(ctx, `SELECT COUNT(*) FROM matches WHERE tournament_id = $1 AND (home_id = $2 OR away_id = $2)
			AND status IN ('submitted','disputed','review')`, tid, oldID).Scan(&busy)
		if busy > 0 {
			return "", userErr(409, "Their current match has a result waiting. Settle it first, then replace them")
		}
		if _, err := tx.Exec(ctx, `UPDATE matches SET home_id = CASE WHEN home_id = $2 THEN $3 ELSE home_id END,
			away_id = CASE WHEN away_id = $2 THEN $3 ELSE away_id END
			WHERE tournament_id = $1 AND status = 'ready' AND (home_id = $2 OR away_id = $2)`, tid, oldID, newID); err != nil {
			return "", err
		}
		// A bye in the current round: the new player goes through instead.
		if _, err := tx.Exec(ctx, `UPDATE matches SET home_id = $3, winner_id = $3 WHERE tournament_id = $1 AND round = $4
			AND away_id IS NULL AND home_id = $2`, tid, oldID, newID, round); err != nil {
			return "", err
		}
		if _, err := tx.Exec(ctx, "UPDATE game_profiles SET locked = TRUE WHERE game = $1 AND user_id = $2", game, newID); err != nil {
			return "", err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return "", err
	}
	oldName := Username(ctx, oldID)
	AdminLog(ctx, adminID, "cup_player_replaced", tid, fmt.Sprintf("%s → %s: %s", oldName, newName, reason))
	Notify(oldID, "cup_removed", "Replaced in "+c.name, "An admin gave your spot to another player. Reason: "+reason+".", "/tournaments/"+tid, map[string]any{"tournamentId": tid})
	Notify(newID, "tournament_joined", "You're in "+c.name+"!", "An admin added you in place of "+oldName+". Open the cup to see your match.", "/tournaments/"+tid, map[string]any{"tournamentId": tid})
	return newName, nil
}

// RosterPlayer is one row of the admin's cup roster.
type RosterPlayer struct {
	UserID    string     `json:"userId"`
	Username  string     `json:"username"`
	Gamertag  string     `json:"gamertag"`
	TeamName  string     `json:"teamName,omitempty"`
	Online    bool       `json:"online"`
	LastSeen  *time.Time `json:"lastSeen"`
	CheckedIn bool       `json:"checkedIn"`
}

// CupRoster: the players (captains in team cups) and the waitlist, with when
// each was last online and whether they've checked in. For admins and hosts.
func CupRoster(ctx context.Context, tid string) (players, waitlist []RosterPlayer, err error) {
	var game string
	if err := db.Pool.QueryRow(ctx, "SELECT game FROM tournaments WHERE id = $1", tid).Scan(&game); err != nil {
		return nil, nil, userErr(404, "Tournament not found")
	}
	read := func(sql string) ([]RosterPlayer, error) {
		rows, err := db.Pool.Query(ctx, sql, tid, game)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		out := []RosterPlayer{}
		for rows.Next() {
			var p RosterPlayer
			if err := rows.Scan(&p.UserID, &p.Username, &p.Gamertag, &p.TeamName, &p.LastSeen, &p.CheckedIn); err != nil {
				return nil, err
			}
			out = append(out, p)
		}
		return out, rows.Err()
	}
	if players, err = read(`SELECT p.user_id, COALESCE(u.username,''), COALESCE(g.gamertag,''),
		COALESCE((SELECT team_name FROM tournament_team_players x WHERE x.tournament_id = p.tournament_id AND x.user_id = p.user_id),''),
		u.last_seen_at, p.checked_in_at IS NOT NULL
		FROM tournament_players p JOIN users u ON u.id = p.user_id LEFT JOIN game_profiles g ON g.user_id = p.user_id AND g.game = $2
		WHERE p.tournament_id = $1 ORDER BY p.joined_at`); err != nil {
		return nil, nil, err
	}
	if waitlist, err = read(`SELECT w.user_id, COALESCE(u.username,''), COALESCE(g.gamertag,''), '', u.last_seen_at, w.checked_in_at IS NOT NULL
		FROM tournament_waitlist w JOIN users u ON u.id = w.user_id LEFT JOIN game_profiles g ON g.user_id = w.user_id AND g.game = $2
		WHERE w.tournament_id = $1 ORDER BY w.joined_at`); err != nil {
		return nil, nil, err
	}
	ids := make([]string, 0, len(players)+len(waitlist))
	for _, p := range append(append([]RosterPlayer{}, players...), waitlist...) {
		ids = append(ids, p.UserID)
	}
	on := OnlineAmong(ids)
	for i := range players {
		players[i].Online = on[players[i].UserID]
	}
	for i := range waitlist {
		waitlist[i].Online = on[waitlist[i].UserID]
	}
	return players, waitlist, nil
}

// RunCupSchedule runs the scheduled-cup jobs once (tests).
func RunCupSchedule(ctx context.Context) { runCupSchedule(ctx) }
