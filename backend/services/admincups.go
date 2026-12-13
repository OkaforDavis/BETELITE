package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"betelite-go/db"
)

// Admin cup controls: start a cup now with the players who joined, remove or
// disqualify a player, and change the prizes of CrestArena's own cups.

// ForceStartCup starts an open cup with everyone who has joined (the cup size
// shrinks to that number). Returns the cup name for the start notification.
func ForceStartCup(ctx context.Context, adminID, tid string) (string, error) {
	tx, err := db.Pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)
	var name, format, status string
	if err := tx.QueryRow(ctx, "SELECT name, format, status FROM tournaments WHERE id = $1 FOR UPDATE", tid).Scan(&name, &format, &status); err != nil {
		return "", userErr(404, "Tournament not found")
	}
	if status != "open" {
		return "", userErr(409, "Only cups that are still registering can be started")
	}
	if format == "ffa" {
		return "", userErr(400, "Free-for-All cups start when the host posts the room")
	}
	var n int
	tx.QueryRow(ctx, "SELECT COUNT(*) FROM tournament_players WHERE tournament_id = $1", tid).Scan(&n)
	if n < 2 {
		return "", userErr(409, "At least 2 players must have joined")
	}
	if format == "swiss" && n%2 == 1 {
		return "", userErr(409, "Points cups need an even number of players (%d joined)", n)
	}
	if _, err := tx.Exec(ctx, "UPDATE tournaments SET max_players = $2 WHERE id = $1", tid, n); err != nil {
		return "", err
	}
	if err := StartTournament(ctx, tx, tid); err != nil {
		return "", err
	}
	if err := tx.Commit(ctx); err != nil {
		return "", err
	}
	AdminLog(ctx, adminID, "cup_force_started", tid, fmt.Sprintf("%s with %d players", name, n))
	return name, nil
}

// RemoveCupPlayer takes a player out of a cup. Before it starts they are
// removed (any entry fee refunded). Once it has started they are disqualified:
// their unfinished matches are given to their opponents.
func RemoveCupPlayer(ctx context.Context, adminID, tid, uid, reason string) error {
	var name, status, format string
	var fee int64
	if err := db.Pool.QueryRow(ctx, "SELECT name, status, format, entry_fee FROM tournaments WHERE id = $1", tid).Scan(&name, &status, &format, &fee); err != nil {
		return userErr(404, "Tournament not found")
	}
	if reason == "" {
		return userErr(400, "Give a reason (the player sees it)")
	}
	switch {
	case status == "open" || (status == "active" && format == "ffa"):
		tx, err := db.Pool.Begin(ctx)
		if err != nil {
			return err
		}
		defer tx.Rollback(ctx)
		tag, err := tx.Exec(ctx, "DELETE FROM tournament_players WHERE tournament_id = $1 AND user_id = $2", tid, uid)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return userErr(404, "That player isn't in this cup")
		}
		if fee > 0 {
			if err := AdjustBalance(ctx, tx, uid, fee, "tournament_refund", tid); err != nil {
				return err
			}
		}
		if err := tx.Commit(ctx); err != nil {
			return err
		}
		if status == "open" {
			defer PromoteWaitlist(context.Background(), tid) // next in line takes the spot
		}
	case status == "active":
		rows, err := db.Pool.Query(ctx, `SELECT id, home_id, COALESCE(away_id,'') FROM matches WHERE tournament_id = $1
			AND status IN ('ready','submitted','disputed','review') AND (home_id = $2 OR away_id = $2)`, tid, uid)
		if err != nil {
			return err
		}
		type m struct{ id, home, away string }
		var ms []m
		for rows.Next() {
			var x m
			if rows.Scan(&x.id, &x.home, &x.away) == nil {
				ms = append(ms, x)
			}
		}
		rows.Close()
		if len(ms) == 0 {
			return userErr(409, "They have no match left to forfeit in this cup")
		}
		for _, x := range ms {
			if x.away == "" {
				continue
			}
			h, a := 0, 3
			if x.away == uid {
				h, a = 3, 0
			}
			if err := AdminResolve(ctx, x.id, adminID, h, a, nil, nil); err != nil {
				return err
			}
		}
	default:
		return userErr(409, "This cup has finished")
	}
	AdminLog(ctx, adminID, "cup_player_removed", tid, Username(ctx, uid)+": "+reason)
	Notify(uid, "cup_removed", "Removed from "+name, "An admin removed you from this cup. Reason: "+reason+".", "/tournaments/"+tid, map[string]any{"tournamentId": tid})
	return nil
}

// EditCupPrizes changes the fixed prizes of a CrestArena cup (not a
// player-hosted cup, whose pool is the host's money).
func EditCupPrizes(ctx context.Context, adminID, tid string, prizes FixedPrizes) error {
	var host, status, format string
	var maxPlayers int
	var old []byte
	err := db.Pool.QueryRow(ctx, "SELECT COALESCE(host_id,''), status, format, max_players, prizes FROM tournaments WHERE id = $1", tid).Scan(&host, &status, &format, &maxPlayers, &old)
	if errors.Is(err, pgx.ErrNoRows) {
		return userErr(404, "Tournament not found")
	}
	if err != nil {
		return err
	}
	if host != "" {
		return userErr(400, "This is a player-hosted cup: its prizes are the host's pool")
	}
	if status != "open" && status != "active" {
		return userErr(409, "This cup has finished")
	}
	places := prizes.Places()
	if places == 0 || len(prizes["GHS"]) != places || len(prizes["NGN"]) != places {
		return userErr(400, "Set the prizes in both cedis and naira, one amount per paid place")
	}
	for _, list := range prizes {
		for _, p := range list {
			if p <= 0 {
				return userErr(400, "Every paid place needs a prize above zero")
			}
		}
	}
	if places > maxPlayers {
		return userErr(400, "More paid places than players")
	}
	if format == "knockout" && places > 3 {
		return userErr(400, "Knockouts can pay up to 3 places")
	}
	b, _ := json.Marshal(map[string][]int64{"GHS": prizes["GHS"], "NGN": prizes["NGN"]})
	if _, err := db.Pool.Exec(ctx, "UPDATE tournaments SET prizes = $2::jsonb WHERE id = $1", tid, string(b)); err != nil {
		return err
	}
	AdminLog(ctx, adminID, "cup_prizes_changed", tid, string(old)+" → "+string(b))
	return nil
}
