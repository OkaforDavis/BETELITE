package services

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"betelite-go/db"
	"betelite-go/utils"
)

// Team cups (2v2 ... 5v5).
//
//   - A saved team enters through its captain, who picks the players.
//   - Players without a team join solo; as soon as there are enough of them
//     they become a "Mix" team (the first to join is captain).
//   - Only captains are in tournament_players, so brackets, leagues, rooms,
//     results and disputes work exactly as in a 1v1 cup. Each cup match stores
//     both sides' players as line-ups, so every player sees the match, its room
//     and chat, and can upload the scoreboard.
//   - Prizes are per player. The admin then picks the MVP of the winning team,
//     who is topped up to the MVP prize.

type CupTeam struct {
	CaptainID string         `json:"captainId"`
	Name      string         `json:"name"`
	Mix       bool           `json:"mix,omitempty"` // made from solo players
	Players   []LineupPlayer `json:"players"`
}

type TeamCupState struct {
	TeamSize  int            `json:"teamSize"`
	Teams     []CupTeam      `json:"teams"`
	Solo      []LineupPlayer `json:"solo"`                // waiting for a mix team
	MyTeam    string         `json:"myTeam,omitempty"`    // my captain's id ("" = not in a team)
	MySolo    bool           `json:"mySolo,omitempty"`    // I'm waiting in the solo pool
	Captain   bool           `json:"captain,omitempty"`   // I captain a team in this cup
	MVP       *LineupPlayer  `json:"mvp,omitempty"`       // picked after the final
	MVPPrizes FixedPrizes    `json:"mvpPrizes,omitempty"` // per currency, one amount
}

// CupTeamSize is 1 for a normal cup.
func CupTeamSize(ctx context.Context, q querier, tid string) int {
	n := 1
	q.QueryRow(ctx, "SELECT team_size FROM tournaments WHERE id = $1", tid).Scan(&n)
	return max(n, 1)
}

// teamRoster lists a team's players, captain first.
func teamRoster(ctx context.Context, q interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}, tid, captain string) ([]string, error) {
	rows, err := q.Query(ctx, `SELECT user_id FROM tournament_team_players WHERE tournament_id = $1 AND captain_id = $2
		ORDER BY user_id = $2 DESC, joined_at`, tid, captain)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	return ids, rows.Err()
}

// createCupMatch makes a cup match; in a team cup it also saves both teams'
// players as the match's line-ups.
func createCupMatch(ctx context.Context, tx pgx.Tx, tid, game, home, away string, round, slot int, deadline time.Time) (string, error) {
	if away == "" || CupTeamSize(ctx, tx, tid) <= 1 {
		return CreateMatch(ctx, tx, "tournament", game, home, away, "", tid, round, slot, deadline)
	}
	ref := "ct_" + utils.GenerateBaseID()[:20]
	id, err := CreateMatch(ctx, tx, "tournament", game, home, away, ref, tid, round, slot, deadline)
	if err != nil {
		return "", err
	}
	for side, captain := range map[string]string{"home": home, "away": away} {
		ids, err := teamRoster(ctx, tx, tid, captain)
		if err != nil {
			return "", err
		}
		if err := SaveLineup(ctx, tx, ref, side, ids); err != nil {
			return "", err
		}
	}
	return id, nil
}

// checkCupPlayer: the checks every player in a team cup must pass.
func checkCupPlayer(ctx context.Context, tx pgx.Tx, tid, uid, game string, me bool) error {
	name := "You"
	if !me {
		name = Username(ctx, uid)
	}
	var in bool
	tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM tournament_team_players WHERE tournament_id = $1 AND user_id = $2)", tid, uid).Scan(&in)
	if in {
		if me {
			return userErr(409, "You're already registered")
		}
		return userErr(409, "%s is already registered in this cup", name)
	}
	if err := RequireGameProfile(ctx, tx, uid, game); err != nil {
		if me {
			return err
		}
		return userErr(400, "%s hasn't saved their %s name yet", name, GameByID(game).Short)
	}
	if err := RequireMoneyAccess(ctx, uid); err != nil {
		if me {
			return err
		}
		return userErr(403, "%s needs to accept the terms and confirm they're 18+ first", name)
	}
	if r := GetRestriction(ctx, uid); r.Blocked() {
		if me {
			return userErr(403, "%s", r.Message())
		}
		return userErr(403, "%s can't play right now", name)
	}
	usage, err := EntryUsage(ctx, tx, uid)
	if err != nil {
		return err
	}
	if usage.Left <= 0 {
		if me {
			return userErr(403, "You've used all %d tournament entries for this period. Upgrade your membership or wait until %s.", usage.Allowed, usage.ResetsAt.Format("2 Jan"))
		}
		return userErr(403, "%s has used all their tournament entries for this period", name)
	}
	return nil
}

// JoinTeamCup registers a saved team (teamID set, players = who plays) or a
// solo player. Runs inside the join transaction, with the cup row locked.
// It returns true when the last team slot was filled (the cup has started).
func JoinTeamCup(ctx context.Context, tx pgx.Tx, tid, uid, game, teamID string, players []string, maxTeams, size int) (bool, error) {
	var teams int
	tx.QueryRow(ctx, "SELECT COUNT(*) FROM tournament_players WHERE tournament_id = $1", tid).Scan(&teams)
	if teams >= maxTeams {
		return false, userErr(409, "This tournament is full")
	}
	if teamID == "" {
		if err := checkCupPlayer(ctx, tx, tid, uid, game, true); err != nil {
			return false, err
		}
		if _, err := tx.Exec(ctx, "INSERT INTO tournament_team_players (tournament_id, user_id) VALUES ($1,$2)", tid, uid); err != nil {
			return false, err
		}
		return formMixTeams(ctx, tx, tid, maxTeams, size)
	}
	ids, teamName, err := ResolveLineup(ctx, tx, uid, game, teamID, size, players)
	if err != nil {
		return false, err
	}
	for _, id := range ids {
		if err := checkCupPlayer(ctx, tx, tid, id, game, id == uid); err != nil {
			return false, err
		}
	}
	var taken bool
	tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM tournament_team_players WHERE tournament_id = $1 AND team_id = $2)", tid, teamID).Scan(&taken)
	if taken {
		return false, userErr(409, "%s is already in this cup", teamName)
	}
	for _, id := range ids {
		if _, err := tx.Exec(ctx, "INSERT INTO tournament_team_players (tournament_id, user_id, captain_id, team_name, team_id) VALUES ($1,$2,$3,$4,$5)",
			tid, id, uid, teamName, teamID); err != nil {
			return false, err
		}
	}
	if _, err := tx.Exec(ctx, "INSERT INTO tournament_players (tournament_id, user_id) VALUES ($1,$2)", tid, uid); err != nil {
		return false, err
	}
	var name string
	tx.QueryRow(ctx, "SELECT name FROM tournaments WHERE id = $1", tid).Scan(&name)
	for _, id := range ids[1:] {
		Notify(id, "tournament", "Your team entered a cup", teamName+" is registered for "+name+". You'll get a notification when your match is ready.", "/tournaments/"+tid, map[string]any{"tournamentId": tid})
	}
	return teams+1 >= maxTeams, nil
}

// formMixTeams turns waiting solo players into teams of `size`, oldest first.
func formMixTeams(ctx context.Context, tx pgx.Tx, tid string, maxTeams, size int) (bool, error) {
	for {
		var teams int
		tx.QueryRow(ctx, "SELECT COUNT(*) FROM tournament_players WHERE tournament_id = $1", tid).Scan(&teams)
		if teams >= maxTeams {
			return true, nil
		}
		rows, err := tx.Query(ctx, "SELECT user_id FROM tournament_team_players WHERE tournament_id = $1 AND captain_id IS NULL ORDER BY joined_at LIMIT $2", tid, size)
		if err != nil {
			return false, err
		}
		var ids []string
		for rows.Next() {
			var id string
			if rows.Scan(&id) == nil {
				ids = append(ids, id)
			}
		}
		rows.Close()
		if len(ids) < size {
			return false, nil
		}
		var mixes int
		tx.QueryRow(ctx, "SELECT COUNT(DISTINCT captain_id) FROM tournament_team_players WHERE tournament_id = $1 AND team_id IS NULL AND captain_id IS NOT NULL", tid).Scan(&mixes)
		name := fmt.Sprintf("Mix %d", mixes+1)
		if _, err := tx.Exec(ctx, "UPDATE tournament_team_players SET captain_id = $3, team_name = $4 WHERE tournament_id = $1 AND user_id = ANY($2)", tid, ids, ids[0], name); err != nil {
			return false, err
		}
		if _, err := tx.Exec(ctx, "INSERT INTO tournament_players (tournament_id, user_id) VALUES ($1,$2)", tid, ids[0]); err != nil {
			return false, err
		}
		var cup string
		tx.QueryRow(ctx, "SELECT name FROM tournaments WHERE id = $1", tid).Scan(&cup)
		for i, id := range ids {
			msg := "You're in team " + name + " for " + cup + ". Say hi to your teammates in the cup chat."
			if i == 0 {
				msg = "You're the captain of " + name + " for " + cup + ": you post the game room and upload the result. Say hi to your team in the cup chat."
			}
			Notify(id, "tournament", "Your team is ready", msg, "/tournaments/"+tid, map[string]any{"tournamentId": tid})
		}
	}
}

// LeaveTeamCup: a solo player leaves the pool; a captain withdraws their saved
// team; when anyone leaves a mix team, the rest of it goes back to the solo
// pool and new teams are formed. Players in a saved team ask their captain.
func LeaveTeamCup(ctx context.Context, tx pgx.Tx, tid, uid string, maxTeams, size int) error {
	var captain, teamID *string
	err := tx.QueryRow(ctx, "SELECT captain_id, team_id FROM tournament_team_players WHERE tournament_id = $1 AND user_id = $2", tid, uid).Scan(&captain, &teamID)
	if errors.Is(err, pgx.ErrNoRows) {
		return userErr(404, "You're not registered")
	}
	if err != nil {
		return err
	}
	switch {
	case captain == nil: // waiting solo
		_, err = tx.Exec(ctx, "DELETE FROM tournament_team_players WHERE tournament_id = $1 AND user_id = $2", tid, uid)
		return err
	case teamID != nil && *captain != uid:
		return userErr(403, "Ask your captain to withdraw the team")
	case teamID != nil: // captain withdraws a saved team
		ids, _ := teamRoster(ctx, tx, tid, uid)
		if _, err := tx.Exec(ctx, "DELETE FROM tournament_team_players WHERE tournament_id = $1 AND captain_id = $2", tid, uid); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "DELETE FROM tournament_players WHERE tournament_id = $1 AND user_id = $2", tid, uid); err != nil {
			return err
		}
		for _, id := range ids {
			if id != uid {
				Notify(id, "tournament", "Your team left a cup", "Your captain withdrew the team from the cup.", "/tournaments/"+tid, map[string]any{"tournamentId": tid})
			}
		}
		return nil
	}
	// A mix team breaks up: the others go back to the solo pool.
	if _, err := tx.Exec(ctx, "DELETE FROM tournament_players WHERE tournament_id = $1 AND user_id = $2", tid, *captain); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, "DELETE FROM tournament_team_players WHERE tournament_id = $1 AND user_id = $2", tid, uid); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, "UPDATE tournament_team_players SET captain_id = NULL, team_name = '' WHERE tournament_id = $1 AND captain_id = $2", tid, *captain); err != nil {
		return err
	}
	_, err = formMixTeams(ctx, tx, tid, maxTeams, size)
	return err
}

// dropUnplacedSolos removes solo players still waiting when a team cup starts.
func dropUnplacedSolos(ctx context.Context, tx pgx.Tx, tid, name string) error {
	rows, err := tx.Query(ctx, "DELETE FROM tournament_team_players WHERE tournament_id = $1 AND captain_id IS NULL RETURNING user_id", tid)
	if err != nil {
		return err
	}
	var ids []string
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	rows.Close()
	for _, id := range ids {
		Notify(id, "tournament", "Not enough players for a team", name+" started before a full team could be made with you. It didn't use one of your entries. Look out for the next one!", "/tournaments", nil)
	}
	return rows.Err()
}

// GetTeamCup describes the teams and the solo pool.
func GetTeamCup(ctx context.Context, tid, viewer string) (*TeamCupState, error) {
	var size int
	var mvpRaw []byte
	var mvpID, game string
	if err := db.Pool.QueryRow(ctx, "SELECT team_size, mvp_prizes, COALESCE(mvp_id,''), game FROM tournaments WHERE id = $1", tid).Scan(&size, &mvpRaw, &mvpID, &game); err != nil {
		return nil, err
	}
	st := &TeamCupState{TeamSize: size, Teams: []CupTeam{}, Solo: []LineupPlayer{}, MVPPrizes: ParseFixedPrizes(mvpRaw)}
	rows, err := db.Pool.Query(ctx, `SELECT tp.user_id, COALESCE(tp.captain_id,''), tp.team_name, tp.team_id IS NULL, COALESCE(u.username,''), COALESCE(gp.gamertag,''), COALESCE(u.avatar_url,'')
		FROM tournament_team_players tp JOIN users u ON u.id = tp.user_id LEFT JOIN game_profiles gp ON gp.user_id = tp.user_id AND gp.game = $2
		WHERE tp.tournament_id = $1 ORDER BY tp.joined_at`, tid, game)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	idx := map[string]int{}
	for rows.Next() {
		var p LineupPlayer
		var captain, name string
		var mix bool
		if err := rows.Scan(&p.UserID, &captain, &name, &mix, &p.Username, &p.Gamertag, &p.Avatar); err != nil {
			return nil, err
		}
		if p.UserID == mvpID {
			mp := p
			st.MVP = &mp
		}
		if captain == "" {
			st.Solo = append(st.Solo, p)
			if p.UserID == viewer {
				st.MySolo = true
			}
			continue
		}
		if p.UserID == viewer {
			st.MyTeam, st.Captain = captain, captain == viewer
		}
		i, ok := idx[captain]
		if !ok {
			i = len(st.Teams)
			idx[captain] = i
			st.Teams = append(st.Teams, CupTeam{CaptainID: captain, Name: name, Mix: mix, Players: []LineupPlayer{}})
		}
		if p.UserID == captain {
			st.Teams[i].Players = append([]LineupPlayer{p}, st.Teams[i].Players...)
		} else {
			st.Teams[i].Players = append(st.Teams[i].Players, p)
		}
	}
	return st, rows.Err()
}

// payTeamPlace pays every player of a team their per-player prize for a place.
func payTeamPlace(ctx context.Context, tx pgx.Tx, tid, captain string, place int, prizes FixedPrizes) (map[string]award, error) {
	ids, err := teamRoster(ctx, tx, tid, captain)
	if err != nil {
		return nil, err
	}
	out := map[string]award{}
	for _, id := range ids {
		amount, cur, err := prizeFor(ctx, tx, id, place, prizes)
		if err != nil {
			return nil, err
		}
		if amount <= 0 {
			continue
		}
		meta := fmt.Sprintf(`{"position": %d, "team": true}`, place+1)
		if err := AdjustBalance(ctx, tx, id, amount, "tournament_prize", tid, meta); err != nil {
			return nil, err
		}
		out[id] = award{amount, cur}
	}
	return out, nil
}

type award struct {
	amount   int64
	currency string
}

// prizeFor is a player's prize for a place (0-based) in their own currency:
// the amount set for that currency, or another currency's amount converted.
func prizeFor(ctx context.Context, q querier, uid string, place int, prizes FixedPrizes) (int64, string, error) {
	var cur string
	q.QueryRow(ctx, "SELECT COALESCE(currency,'NGN') FROM users WHERE id = $1", uid).Scan(&cur)
	if list := prizes[cur]; place < len(list) {
		return list[place], cur, nil
	}
	for _, from := range []string{"GHS", "NGN"} {
		if list := prizes[from]; place < len(list) && list[place] > 0 {
			a, err := ConvertPrize(ctx, list[place], from, cur)
			return a, cur, err
		}
	}
	return 0, cur, nil
}

// SetCupMVP: an admin picks the MVP of the winning team after the final. The
// MVP was already paid the team share; this pays the difference.
func SetCupMVP(ctx context.Context, adminID, tid, uid string) error {
	tx, err := db.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var status, winner, mvp, name string
	var size int
	var prizesRaw, mvpRaw []byte
	err = tx.QueryRow(ctx, "SELECT status, COALESCE(winner_id,''), COALESCE(mvp_id,''), team_size, prizes, mvp_prizes, name FROM tournaments WHERE id = $1 FOR UPDATE", tid).
		Scan(&status, &winner, &mvp, &size, &prizesRaw, &mvpRaw, &name)
	if errors.Is(err, pgx.ErrNoRows) {
		return userErr(404, "Tournament not found")
	}
	if err != nil {
		return err
	}
	if size <= 1 {
		return userErr(400, "MVPs are for team cups")
	}
	if status != "finished" || winner == "" {
		return userErr(409, "Pick the MVP after the final")
	}
	if mvp != "" {
		return userErr(409, "The MVP was already picked")
	}
	roster, err := teamRoster(ctx, tx, tid, winner)
	if err != nil {
		return err
	}
	if !slices.Contains(roster, uid) {
		return userErr(400, "The MVP must be on the winning team")
	}
	mvpPrizes := ParseFixedPrizes(mvpRaw)
	top, cur, err := prizeFor(ctx, tx, uid, 0, mvpPrizes)
	if err != nil {
		return err
	}
	share, _, err := prizeFor(ctx, tx, uid, 0, ParseFixedPrizes(prizesRaw))
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, "UPDATE tournaments SET mvp_id = $2 WHERE id = $1", tid, uid); err != nil {
		return err
	}
	bonus := top - share
	if bonus > 0 {
		if err := AdjustBalance(ctx, tx, uid, bonus, "tournament_prize", tid, `{"mvp": true}`); err != nil {
			return err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	AdminLog(ctx, adminID, "cup_mvp", uid, tid)
	msg := "You were the best player of " + name + "."
	if bonus > 0 {
		msg += " Your MVP bonus of " + FormatMoney(bonus, cur) + " has been added to your wallet."
	}
	Notify(uid, "tournament_finished", "You're the MVP! ⭐", msg, "/tournaments/"+tid, map[string]any{"tournamentId": tid})
	return nil
}

// finishTeamCup pays each team's players for their place (order = captains,
// 1st first) and asks admins to pick the MVP.
func finishTeamCup(ctx context.Context, tx pgx.Tx, tid, name string, order []string, prizes FixedPrizes) error {
	paid := map[string]map[string]award{}
	for i, captain := range order {
		if _, err := tx.Exec(ctx, "UPDATE tournament_players SET final_position = $3 WHERE tournament_id = $1 AND user_id = $2", tid, captain, i+1); err != nil {
			return err
		}
		got, err := payTeamPlace(ctx, tx, tid, captain, i, prizes)
		if err != nil {
			return err
		}
		paid[captain] = got
	}
	winner := ""
	if len(order) > 0 {
		winner = order[0]
	}
	if _, err := tx.Exec(ctx, "UPDATE tournaments SET status = 'finished', winner_id = NULLIF($2,''), finished_at = NOW() WHERE id = $1", tid, winner); err != nil {
		return err
	}
	var mvpRaw []byte
	tx.QueryRow(ctx, "SELECT mvp_prizes FROM tournaments WHERE id = $1", tid).Scan(&mvpRaw)
	askMVP := len(ParseFixedPrizes(mvpRaw)) > 0
	rosters := map[string][]string{}
	for _, c := range order {
		rosters[c], _ = teamRoster(ctx, tx, tid, c)
	}
	go func() {
		for i, captain := range order {
			for _, uid := range rosters[captain] {
				title, msg := "Tournament finished", fmt.Sprintf("%s has finished. Your team placed #%d.", name, i+1)
				if a := paid[captain][uid]; a.amount > 0 {
					title = fmt.Sprintf("Your team placed #%d! 🏆", i+1)
					msg = fmt.Sprintf("Your %s share from %s has been added to your wallet.", FormatMoney(a.amount, a.currency), name)
					if i == 0 && askMVP {
						msg += " The MVP gets a bonus: watch for the announcement."
					}
				}
				Notify(uid, "tournament_finished", title, msg, "/tournaments/"+tid, map[string]any{"tournamentId": tid})
			}
		}
		if askMVP {
			NotifyAdminsAt(context.Background(), PermCups, "Pick the MVP", name+" has finished. Check the final scoreboard and pick the winning team's MVP.", "/tournaments/"+tid)
		}
	}()
	return nil
}
