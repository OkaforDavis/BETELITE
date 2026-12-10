package services

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"betelite-go/db"
	"betelite-go/utils"
)

// Teams: 2v2, 3v3, 4v4 and 5v5 matches.
//
//   - A saved team has a captain who invites players; they accept. Players can be
//     in one team per game.
//   - A quick team is just a line-up picked for one match (no saved team).
//
// In a team match the two captains stand in as home and away, so rooms,
// chat, results, disputes and cancelling all work as in a 1v1. Each side's
// players are stored in lineups (ref = the challenge id). Any player in a
// line-up can upload the scoreboard; prizes are split equally between the
// winning line-up.

const TeamMaxMembers = 8

type TeamMember struct {
	UserID   string `json:"userId"`
	Username string `json:"username"`
	Gamertag string `json:"gamertag"`
	Avatar   string `json:"avatarUrl"`
	Status   string `json:"status"` // active | invited
	Captain  bool   `json:"captain"`
}

type Team struct {
	ID        string       `json:"id"`
	Name      string       `json:"name"`
	Tag       string       `json:"tag"`
	Game      string       `json:"game"`
	GameName  string       `json:"gameName"`
	CaptainID string       `json:"captainId"`
	Members   []TeamMember `json:"members"`
	MyStatus  string       `json:"myStatus,omitempty"` // active | invited (for the viewer)
	CreatedAt time.Time    `json:"createdAt"`
}

// TeamSizesFor lists the team sizes a game supports (besides 1v1).
func TeamSizesFor(game string) []int {
	if g := GameByID(game); g != nil {
		return g.TeamSizes
	}
	return nil
}

func validTeamText(s string, min, max int) bool {
	n := utf8.RuneCountInString(s)
	if n < min || n > max {
		return false
	}
	for _, c := range s {
		ok := c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == ' ' || c == '-' || c == '_' || c == '.'
		if !ok {
			return false
		}
	}
	return true
}

// CreateTeam makes a saved team with the caller as captain.
func CreateTeam(ctx context.Context, uid, name, tag, game string) (*Team, error) {
	name, tag = strings.Join(strings.Fields(name), " "), strings.ToUpper(strings.TrimSpace(tag))
	if len(TeamSizesFor(game)) == 0 {
		return nil, userErr(400, "Teams aren't available for this game yet")
	}
	if !validTeamText(name, 3, 24) {
		return nil, userErr(400, "Team names are 3 to 24 letters, numbers or spaces")
	}
	if !validTeamText(tag, 2, 5) || strings.Contains(tag, " ") {
		return nil, userErr(400, "The team tag is 2 to 5 letters or numbers, e.g. WCX")
	}
	if err := RequireGameProfile(ctx, db.Pool, uid, game); err != nil {
		return nil, err
	}
	tx, err := db.Pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	if err := LockPlayers(ctx, tx, uid); err != nil {
		return nil, err
	}
	if t, _ := teamOfIn(ctx, tx, uid, game); t != "" {
		return nil, userErr(409, "You're already in a %s team. Leave it first to make a new one.", GameByID(game).Short)
	}
	var taken bool
	tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM teams WHERE game = $1 AND LOWER(name) = LOWER($2) AND deleted_at IS NULL)", game, name).Scan(&taken)
	if taken {
		return nil, userErr(409, "That team name is taken for this game")
	}
	id := "team_" + utils.GenerateBaseID()[:16]
	if _, err := tx.Exec(ctx, "INSERT INTO teams (id, name, tag, game, captain_id) VALUES ($1,$2,$3,$4,$5)", id, name, tag, game, uid); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, "INSERT INTO team_members (team_id, user_id, status, joined_at) VALUES ($1,$2,'active',NOW())", id, uid); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return GetTeam(ctx, id, uid)
}

// teamOfIn returns the team the player is an active member of for a game.
func teamOfIn(ctx context.Context, q querier, uid, game string) (string, error) {
	var id string
	err := q.QueryRow(ctx, `SELECT t.id FROM teams t JOIN team_members m ON m.team_id = t.id
		WHERE m.user_id = $1 AND m.status = 'active' AND t.game = $2 AND t.deleted_at IS NULL LIMIT 1`, uid, game).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return id, err
}

func GetTeam(ctx context.Context, id, viewer string) (*Team, error) {
	var t Team
	err := db.Pool.QueryRow(ctx, "SELECT id, name, tag, game, captain_id, created_at FROM teams WHERE id = $1 AND deleted_at IS NULL", id).
		Scan(&t.ID, &t.Name, &t.Tag, &t.Game, &t.CaptainID, &t.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, userErr(404, "Team not found")
	}
	if err != nil {
		return nil, err
	}
	if g := GameByID(t.Game); g != nil {
		t.GameName = g.Short
	}
	rows, err := db.Pool.Query(ctx, `SELECT m.user_id, COALESCE(u.username,''), COALESCE(gp.gamertag,''), COALESCE(u.avatar_url,''), m.status
		FROM team_members m JOIN users u ON u.id = m.user_id
		LEFT JOIN game_profiles gp ON gp.user_id = m.user_id AND gp.game = $2
		WHERE m.team_id = $1 ORDER BY m.status, m.joined_at NULLS LAST, m.created_at`, id, t.Game)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	t.Members = []TeamMember{}
	for rows.Next() {
		var m TeamMember
		if err := rows.Scan(&m.UserID, &m.Username, &m.Gamertag, &m.Avatar, &m.Status); err != nil {
			return nil, err
		}
		m.Captain = m.UserID == t.CaptainID
		if m.UserID == viewer {
			t.MyStatus = m.Status
		}
		t.Members = append(t.Members, m)
	}
	return &t, rows.Err()
}

// MyTeams lists the viewer's teams and pending invites.
func MyTeams(ctx context.Context, uid string) ([]*Team, error) {
	rows, err := db.Pool.Query(ctx, `SELECT t.id FROM teams t JOIN team_members m ON m.team_id = t.id
		WHERE m.user_id = $1 AND t.deleted_at IS NULL ORDER BY m.status, t.created_at`, uid)
	if err != nil {
		return nil, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	rows.Close()
	list := []*Team{}
	for _, id := range ids {
		if t, err := GetTeam(ctx, id, uid); err == nil {
			list = append(list, t)
		}
	}
	return list, nil
}

func loadCaptainTeam(ctx context.Context, q querier, id, uid string) (name, game string, err error) {
	var captain string
	err = q.QueryRow(ctx, "SELECT name, game, captain_id FROM teams WHERE id = $1 AND deleted_at IS NULL", id).Scan(&name, &game, &captain)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", userErr(404, "Team not found")
	}
	if err == nil && captain != uid {
		err = userErr(403, "Only the captain can do this")
	}
	return
}

// InviteToTeam: the captain invites a player by username (or email).
func InviteToTeam(ctx context.Context, teamID, uid, who string) error {
	name, game, err := loadCaptainTeam(ctx, db.Pool, teamID, uid)
	if err != nil {
		return err
	}
	var target string
	err = db.Pool.QueryRow(ctx, `SELECT id FROM users WHERE deleted_at IS NULL AND (LOWER(username) = LOWER($1) OR LOWER(email) = LOWER($1)) LIMIT 1`,
		strings.TrimSpace(who)).Scan(&target)
	if errors.Is(err, pgx.ErrNoRows) {
		return userErr(404, "No player called %q", strings.TrimSpace(who))
	}
	if err != nil {
		return err
	}
	var count int
	db.Pool.QueryRow(ctx, "SELECT COUNT(*) FROM team_members WHERE team_id = $1", teamID).Scan(&count)
	if count >= TeamMaxMembers {
		return userErr(409, "A team can have up to %d players (including invites)", TeamMaxMembers)
	}
	tag, err := db.Pool.Exec(ctx, "INSERT INTO team_members (team_id, user_id, status, invited_by) VALUES ($1,$2,'invited',$3) ON CONFLICT DO NOTHING", teamID, target, uid)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return userErr(409, "They're already in the team or invited")
	}
	Notify(target, "team_invite", "Team invite: "+name, Username(ctx, uid)+" invited you to their "+GameByID(game).Short+" team. Open Teams to accept.", "/teams?team="+teamID, map[string]any{"teamId": teamID})
	return nil
}

// RespondToInvite accepts or declines a team invite.
func RespondToInvite(ctx context.Context, teamID, uid string, accept bool) error {
	tx, err := db.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var name, game, captain, status string
	err = tx.QueryRow(ctx, `SELECT t.name, t.game, t.captain_id, m.status FROM teams t JOIN team_members m ON m.team_id = t.id
		WHERE t.id = $1 AND m.user_id = $2 AND t.deleted_at IS NULL FOR UPDATE OF m`, teamID, uid).Scan(&name, &game, &captain, &status)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && status != "invited") {
		return userErr(404, "No invite from this team")
	}
	if err != nil {
		return err
	}
	if !accept {
		if _, err := tx.Exec(ctx, "DELETE FROM team_members WHERE team_id = $1 AND user_id = $2", teamID, uid); err != nil {
			return err
		}
		return tx.Commit(ctx)
	}
	if err := RequireGameProfile(ctx, tx, uid, game); err != nil {
		return err
	}
	if other, _ := teamOfIn(ctx, tx, uid, game); other != "" {
		return userErr(409, "You're already in a %s team. Leave it first.", GameByID(game).Short)
	}
	if _, err := tx.Exec(ctx, "UPDATE team_members SET status = 'active', joined_at = NOW() WHERE team_id = $1 AND user_id = $2", teamID, uid); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	Notify(captain, "team_joined", Username(ctx, uid)+" joined "+name, "Your team has a new player.", "/teams?team="+teamID, map[string]any{"teamId": teamID})
	return nil
}

// LeaveTeam removes the caller (a captain leaving hands over to the longest
// member, or deletes the team if nobody is left).
func LeaveTeam(ctx context.Context, teamID, uid string) error {
	tx, err := db.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var captain string
	if err := tx.QueryRow(ctx, "SELECT captain_id FROM teams WHERE id = $1 AND deleted_at IS NULL FOR UPDATE", teamID).Scan(&captain); err != nil {
		return userErr(404, "Team not found")
	}
	tag, err := tx.Exec(ctx, "DELETE FROM team_members WHERE team_id = $1 AND user_id = $2", teamID, uid)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return userErr(404, "You're not in this team")
	}
	if captain == uid {
		var next string
		err := tx.QueryRow(ctx, "SELECT user_id FROM team_members WHERE team_id = $1 AND status = 'active' ORDER BY joined_at LIMIT 1", teamID).Scan(&next)
		if errors.Is(err, pgx.ErrNoRows) {
			if _, err := tx.Exec(ctx, "UPDATE teams SET deleted_at = NOW() WHERE id = $1", teamID); err != nil {
				return err
			}
			tx.Exec(ctx, "DELETE FROM team_members WHERE team_id = $1", teamID)
		} else if err != nil {
			return err
		} else {
			if _, err := tx.Exec(ctx, "UPDATE teams SET captain_id = $2 WHERE id = $1", teamID, next); err != nil {
				return err
			}
			defer Notify(next, "team_captain", "You're the new captain", Username(ctx, uid)+" left the team and made you captain.", "/teams?team="+teamID, map[string]any{"teamId": teamID})
		}
	}
	return tx.Commit(ctx)
}

// RemoveMember: the captain removes a player or cancels an invite.
func RemoveMember(ctx context.Context, teamID, uid, member string) error {
	if _, _, err := loadCaptainTeam(ctx, db.Pool, teamID, uid); err != nil {
		return err
	}
	if member == uid {
		return userErr(400, "Use Leave team instead")
	}
	tag, err := db.Pool.Exec(ctx, "DELETE FROM team_members WHERE team_id = $1 AND user_id = $2", teamID, member)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return userErr(404, "Not in this team")
	}
	return nil
}

// ── Line-ups for team matches ─────────────────────────────────────────

// ResolveLineup turns the poster's/acceptor's choice into user ids and checks
// it: the right size, includes the caller, everyone has a game name, and (for a
// saved team) everyone is an active member. who = user ids or usernames.
func ResolveLineup(ctx context.Context, q querier, uid, game, teamID string, size int, who []string) ([]string, string, error) {
	if !slices.Contains(TeamSizesFor(game), size) {
		return nil, "", userErr(400, "%dv%d isn't available for this game", size, size)
	}
	ids := []string{uid}
	for _, w := range who {
		w = strings.TrimSpace(w)
		if w == "" {
			continue
		}
		var id string
		err := q.QueryRow(ctx, `SELECT id FROM users WHERE deleted_at IS NULL AND (id = $1 OR LOWER(username) = LOWER($1)) LIMIT 1`, w).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, "", userErr(404, "No player called %q", w)
		}
		if err != nil {
			return nil, "", err
		}
		if slices.Contains(ids, id) {
			continue
		}
		ids = append(ids, id)
	}
	if len(ids) != size {
		return nil, "", userErr(400, "Pick exactly %d players including you (you picked %d)", size, len(ids))
	}
	teamName := ""
	if teamID != "" {
		var captain string
		if err := q.QueryRow(ctx, "SELECT name, captain_id FROM teams WHERE id = $1 AND game = $2 AND deleted_at IS NULL", teamID, game).Scan(&teamName, &captain); err != nil {
			return nil, "", userErr(404, "Team not found for this game")
		}
		if captain != uid {
			return nil, "", userErr(403, "Only the team captain can enter the team")
		}
		for _, id := range ids {
			var active bool
			q.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM team_members WHERE team_id = $1 AND user_id = $2 AND status = 'active')", teamID, id).Scan(&active)
			if !active {
				return nil, "", userErr(400, "%s isn't an active member of %s", Username(ctx, id), teamName)
			}
		}
	}
	for _, id := range ids {
		if err := RequireGameProfile(ctx, q, id, game); err != nil {
			if id == uid {
				return nil, "", err
			}
			return nil, "", userErr(400, "%s hasn't saved their %s name yet", Username(ctx, id), GameByID(game).Short)
		}
	}
	return ids, teamName, nil
}

// LineupBusy returns the first player in the list who is already in an
// unfinished 1v1 or team match.
func LineupBusy(ctx context.Context, q querier, ids []string) (string, error) {
	for _, id := range ids {
		busy, err := ActiveP2PMatch(ctx, q, id)
		if err != nil {
			return "", err
		}
		if busy != "" {
			return id, nil
		}
	}
	return "", nil
}

func SaveLineup(ctx context.Context, tx pgx.Tx, ref, side string, ids []string) error {
	for _, id := range ids {
		if _, err := tx.Exec(ctx, "INSERT INTO lineups (ref, side, user_id) VALUES ($1,$2,$3) ON CONFLICT DO NOTHING", ref, side, id); err != nil {
			return err
		}
	}
	return nil
}

type LineupPlayer struct {
	UserID   string `json:"userId"`
	Username string `json:"username"`
	Gamertag string `json:"gamertag"`
	Avatar   string `json:"avatarUrl"`
}

// Lineup returns one side's players for a challenge/match ref.
func Lineup(ctx context.Context, q interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}, ref, side, game string) ([]LineupPlayer, error) {
	rows, err := q.Query(ctx, `SELECT l.user_id, COALESCE(u.username,''), COALESCE(gp.gamertag,''), COALESCE(u.avatar_url,'')
		FROM lineups l JOIN users u ON u.id = l.user_id LEFT JOIN game_profiles gp ON gp.user_id = l.user_id AND gp.game = $3
		WHERE l.ref = $1 AND l.side = $2 ORDER BY l.created_at`, ref, side, game)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []LineupPlayer{}
	for rows.Next() {
		var p LineupPlayer
		if err := rows.Scan(&p.UserID, &p.Username, &p.Gamertag, &p.Avatar); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func lineupIDs(ctx context.Context, q interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}, ref, side string) []string {
	rows, err := q.Query(ctx, "SELECT user_id FROM lineups WHERE ref = $1 AND side = $2 ORDER BY created_at", ref, side)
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

// InLineup reports whether the user plays on a side of the match's challenge.
func InLineup(ctx context.Context, challengeID, uid string) string {
	if challengeID == "" {
		return ""
	}
	var side string
	db.Pool.QueryRow(ctx, "SELECT side FROM lineups WHERE ref = $1 AND user_id = $2", challengeID, uid).Scan(&side)
	return side
}

// allLineupIDs lists both sides' players of a team match ref.
func allLineupIDs(ctx context.Context, ref string) []string {
	if ref == "" {
		return nil
	}
	return append(lineupIDs(ctx, db.Pool, ref, "home"), lineupIDs(ctx, db.Pool, ref, "away")...)
}

// splitPrize pays an amount equally to a line-up (the captain gets any odd
// minor units). Each player is paid in their own currency at the market rate.
func splitPrize(ctx context.Context, tx pgx.Tx, ids []string, amount int64, currency, txType, ref, meta string) error {
	if len(ids) == 0 || amount <= 0 {
		return nil
	}
	share := amount / int64(len(ids))
	for i, id := range ids {
		a := share
		if i == 0 {
			a += amount - share*int64(len(ids))
		}
		var cur string
		tx.QueryRow(ctx, "SELECT COALESCE(currency,'NGN') FROM users WHERE id = $1", id).Scan(&cur)
		paid, err := ConvertPrize(ctx, a, currency, cur)
		if err != nil {
			return fmt.Errorf("convert team prize: %w", err)
		}
		if err := AdjustBalance(ctx, tx, id, paid, txType, ref, meta); err != nil {
			return err
		}
	}
	return nil
}

// notifyLineup tells the non-captain players of a side about their match.
func notifyLineup(ctx context.Context, ref, side, captain, title, message, matchID string) {
	for _, id := range lineupIDs(ctx, db.Pool, ref, side) {
		if id != captain {
			Notify(id, "team_match", title, message, "/match/"+matchID, map[string]any{"matchId": matchID})
		}
	}
}
