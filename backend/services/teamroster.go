package services

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"betelite-go/db"
)

// Team cup roster changes.
//
//   - SwapTeamPlayer: a captain swaps a teammate for another active member of
//     their saved team before the cup starts; an admin can swap any player
//     (not the captain) for anyone, before or during the cup.
//   - ChangeTeamCaptain: an admin hands a team to another of its players,
//     before or during the cup (for a captain who has gone missing). The team
//     keeps its place, its results and its bracket spot.
//
// Played results stay as they are. A match whose result is waiting
// (submitted, disputed or under review) must be settled first.

// teamOf returns the captain and saved team (nil for a Mix team) of a player
// in a team cup.
func teamOf(ctx context.Context, q querier, tid, uid string) (captain string, teamID *string, err error) {
	var cap *string
	err = q.QueryRow(ctx, "SELECT captain_id, team_id FROM tournament_team_players WHERE tournament_id = $1 AND user_id = $2", tid, uid).Scan(&cap, &teamID)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && cap == nil) {
		return "", nil, userErr(404, "That player isn't in a team in this cup")
	}
	if err != nil {
		return "", nil, err
	}
	return *cap, teamID, nil
}

// teamBusy refuses while the team has a result waiting.
func teamBusy(ctx context.Context, tx pgx.Tx, tid, captain string) error {
	var busy int
	tx.QueryRow(ctx, `SELECT COUNT(*) FROM matches WHERE tournament_id = $1 AND (home_id = $2 OR away_id = $2)
		AND status IN ('submitted','disputed','review')`, tid, captain).Scan(&busy)
	if busy > 0 {
		return userErr(409, "This team's match has a result waiting. Settle it first, then change the team")
	}
	return nil
}

// SwapTeamPlayer puts newRef (username or ID) in oldID's place in their team.
func SwapTeamPlayer(ctx context.Context, actorID string, admin bool, tid, oldID, newRef, reason string) (string, error) {
	reason = strings.TrimSpace(reason)
	if admin && reason == "" {
		return "", userErr(400, "Give a reason (the players see it)")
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
	if c.teamSize <= 1 {
		return "", userErr(400, "This isn't a team cup")
	}
	if c.status != "open" && c.status != "active" {
		return "", userErr(409, "This cup is over")
	}
	captain, teamID, err := teamOf(ctx, tx, tid, oldID)
	if err != nil {
		return "", err
	}
	if oldID == captain {
		return "", userErr(400, "That's the captain. Make someone else captain first")
	}
	var game, teamName string
	tx.QueryRow(ctx, "SELECT game FROM tournaments WHERE id = $1", tid).Scan(&game)
	tx.QueryRow(ctx, "SELECT team_name FROM tournament_team_players WHERE tournament_id = $1 AND user_id = $2", tid, oldID).Scan(&teamName)
	if !admin {
		switch {
		case actorID != captain:
			return "", userErr(403, "Only the team captain can swap players")
		case c.status != "open":
			return "", userErr(409, "The cup has started. Ask an admin to swap a player")
		case teamID == nil:
			return "", userErr(400, "Mix teams can't swap players. The player can leave and the next solo player fills in")
		}
		var active bool
		tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM team_members WHERE team_id = $1 AND user_id = $2 AND status = 'active')", *teamID, newID).Scan(&active)
		if !active {
			return "", userErr(400, "%s isn't an active member of %s. Invite them to the team first", newName, teamName)
		}
	}
	if err := checkCupPlayer(ctx, tx, tid, newID, game, false); err != nil {
		return "", err
	}
	if c.status == "active" {
		if err := teamBusy(ctx, tx, tid, captain); err != nil {
			return "", err
		}
	}
	if _, err := tx.Exec(ctx, "UPDATE tournament_team_players SET user_id = $3 WHERE tournament_id = $1 AND user_id = $2", tid, oldID, newID); err != nil {
		return "", err
	}
	if c.status == "active" {
		// Unplayed matches: the new player takes the old one's line-up place.
		if _, err := tx.Exec(ctx, `UPDATE lineups SET user_id = $3 WHERE user_id = $2 AND ref IN
			(SELECT challenge_id FROM matches WHERE tournament_id = $1 AND status = 'ready' AND challenge_id IS NOT NULL)`, tid, oldID, newID); err != nil {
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
	why := ""
	if reason != "" {
		why = " Reason: " + reason + "."
	}
	by := "Your captain"
	if admin {
		by = "An admin"
		AdminLog(ctx, actorID, "cup_team_swap", tid, fmt.Sprintf("%s: %s → %s: %s", teamName, oldName, newName, reason))
	}
	link, data := "/tournaments/"+tid, map[string]any{"tournamentId": tid}
	Notify(oldID, "cup_removed", "Swapped out of "+teamName, by+" gave your place in "+teamName+" ("+c.name+") to "+newName+"."+why, link, data)
	Notify(newID, "tournament_joined", "You're in "+teamName+"!", by+" added you to "+teamName+" for "+c.name+" in place of "+oldName+".", link, data)
	if admin {
		Notify(captain, "tournament", "Your team changed", "An admin swapped "+oldName+" for "+newName+" in "+teamName+"."+why, link, data)
	}
	return newName, nil
}

// ChangeTeamCaptain makes newID (already in the team) its captain. Admins only.
func ChangeTeamCaptain(ctx context.Context, adminID, tid, newID, reason string) (string, error) {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return "", userErr(400, "Give a reason (the team sees it)")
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
	if c.teamSize <= 1 {
		return "", userErr(400, "This isn't a team cup")
	}
	if c.status != "open" && c.status != "active" {
		return "", userErr(409, "This cup is over")
	}
	old, _, err := teamOf(ctx, tx, tid, newID)
	if err != nil {
		return "", err
	}
	if old == newID {
		return "", userErr(400, "They're already the captain")
	}
	if c.status == "active" {
		if err := teamBusy(ctx, tx, tid, old); err != nil {
			return "", err
		}
	}
	// The team plays under its captain's ID everywhere: the bracket, every
	// match of the cup (so standings and results stay the team's), check-in.
	if _, err := tx.Exec(ctx, "UPDATE tournament_team_players SET captain_id = $3 WHERE tournament_id = $1 AND captain_id = $2", tid, old, newID); err != nil {
		return "", err
	}
	if _, err := tx.Exec(ctx, "UPDATE tournament_players SET user_id = $3 WHERE tournament_id = $1 AND user_id = $2", tid, old, newID); err != nil {
		return "", err
	}
	if _, err := tx.Exec(ctx, `UPDATE matches SET home_id = CASE WHEN home_id = $2 THEN $3 ELSE home_id END,
		away_id = CASE WHEN away_id = $2 THEN $3 ELSE away_id END,
		winner_id = CASE WHEN winner_id = $2 THEN $3 ELSE winner_id END
		WHERE tournament_id = $1 AND (home_id = $2 OR away_id = $2)`, tid, old, newID); err != nil {
		return "", err
	}
	// Line-ups list the captain first: move the new captain to the front.
	if _, err := tx.Exec(ctx, `UPDATE lineups l SET created_at = x.first - INTERVAL '1 second'
		FROM (SELECT ref, MIN(created_at) AS first FROM lineups WHERE ref IN
			(SELECT challenge_id FROM matches WHERE tournament_id = $1 AND challenge_id IS NOT NULL) GROUP BY ref) x
		WHERE l.ref = x.ref AND l.user_id = $2`, tid, newID); err != nil {
		return "", err
	}
	if _, err := tx.Exec(ctx, `UPDATE tournament_team_players SET joined_at = (SELECT MIN(joined_at) - INTERVAL '1 second'
		FROM tournament_team_players WHERE tournament_id = $1 AND captain_id = $2) WHERE tournament_id = $1 AND user_id = $2`, tid, newID); err != nil {
		return "", err
	}
	var teamName string
	tx.QueryRow(ctx, "SELECT team_name FROM tournament_team_players WHERE tournament_id = $1 AND user_id = $2", tid, newID).Scan(&teamName)
	ids, err := teamRoster(ctx, tx, tid, newID)
	if err != nil {
		return "", err
	}
	if err := tx.Commit(ctx); err != nil {
		return "", err
	}
	oldName, newName := Username(ctx, old), Username(ctx, newID)
	AdminLog(ctx, adminID, "cup_team_captain", tid, fmt.Sprintf("%s: %s → %s: %s", teamName, oldName, newName, reason))
	link, data := "/tournaments/"+tid, map[string]any{"tournamentId": tid}
	for _, id := range ids {
		if id == newID {
			Notify(id, "tournament", "You're the captain of "+teamName, "An admin made you captain for "+c.name+": you post the game room and upload results. Reason: "+reason+".", link, data)
		} else {
			Notify(id, "tournament", teamName+" has a new captain", "An admin made "+newName+" captain for "+c.name+". Reason: "+reason+".", link, data)
		}
	}
	return newName, nil
}
