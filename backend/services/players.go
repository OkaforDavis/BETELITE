package services

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"betelite-go/db"
)

// Public player profiles: what any signed-in player sees when they tap
// someone's name or photo. No email, wallet, in-game IDs or admin details.

type PublicPlayer struct {
	ID         string         `json:"id"`
	Username   string         `json:"username"`
	AvatarURL  string         `json:"avatarUrl"`
	Country    string         `json:"country"`
	JoinedAt   time.Time      `json:"joinedAt"`
	LastSeenAt *time.Time     `json:"lastSeenAt,omitempty"`
	Online     bool           `json:"online"`
	Tier       string         `json:"tier,omitempty"`
	Games      []PublicGame   `json:"games"`
	Stats      PublicStats    `json:"stats"`
	Matches    []PublicMatch  `json:"matches"`
	Cups       []PublicCupRow `json:"cups"`
}

type PublicGame struct {
	Game     string `json:"game"`
	Gamertag string `json:"gamertag"`
}

type PublicStats struct {
	Played  int `json:"played"`
	Won     int `json:"won"`
	CupsWon int `json:"cupsWon"`
	Podiums int `json:"podiums"` // top 3 in a cup
}

// PublicMatch is one finished match, seen from this player's side.
type PublicMatch struct {
	ID             string    `json:"id"`
	Game           string    `json:"game"`
	OpponentID     string    `json:"opponentId"`
	OpponentName   string    `json:"opponentName"`
	OpponentAvatar string    `json:"opponentAvatar"`
	Mine           *int      `json:"mine"`
	Theirs         *int      `json:"theirs"`
	Result         string    `json:"result"` // won, lost, draw
	TournamentID   string    `json:"tournamentId,omitempty"`
	TournamentName string    `json:"tournamentName,omitempty"`
	At             time.Time `json:"at"`
}

type PublicCupRow struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Game     string `json:"game"`
	Status   string `json:"status"`
	Position *int   `json:"position,omitempty"`
}

// LoadPublicPlayer builds a player's public profile. Banned players aren't shown.
func LoadPublicPlayer(ctx context.Context, uid string, online bool) (*PublicPlayer, error) {
	p := &PublicPlayer{ID: uid, Online: online, Games: []PublicGame{}, Matches: []PublicMatch{}, Cups: []PublicCupRow{}}
	var banned bool
	err := db.Pool.QueryRow(ctx, `SELECT COALESCE(username,''), COALESCE(avatar_url,''), COALESCE(country,''), created_at, last_seen_at, COALESCE(banned, false)
		FROM users WHERE id = $1`, uid).Scan(&p.Username, &p.AvatarURL, &p.Country, &p.JoinedAt, &p.LastSeenAt, &banned)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && (p.Username == "" || banned)) {
		return nil, userErr(404, "Player not found")
	}
	if err != nil {
		return nil, err
	}
	if m, _ := ActiveMembership(ctx, db.Pool, uid); m != nil {
		p.Tier = m.Tier
	}
	if rows, err := db.Pool.Query(ctx, "SELECT game, gamertag FROM game_profiles WHERE user_id = $1 AND gamertag <> '' ORDER BY game", uid); err == nil {
		for rows.Next() {
			var g PublicGame
			if rows.Scan(&g.Game, &g.Gamertag) == nil {
				p.Games = append(p.Games, g)
			}
		}
		rows.Close()
	}
	db.Pool.QueryRow(ctx, `SELECT COUNT(*) FILTER (WHERE status = 'confirmed'), COUNT(*) FILTER (WHERE status = 'confirmed' AND winner_id = $1)
		FROM matches WHERE home_id = $1 OR away_id = $1`, uid).Scan(&p.Stats.Played, &p.Stats.Won)
	db.Pool.QueryRow(ctx, `SELECT COUNT(*) FILTER (WHERE final_position = 1), COUNT(*) FILTER (WHERE final_position BETWEEN 1 AND 3)
		FROM tournament_players WHERE user_id = $1`, uid).Scan(&p.Stats.CupsWon, &p.Stats.Podiums)

	if ms, err := queryMatches(ctx, `WHERE (m.home_id = $1 OR m.away_id = $1) AND m.status = 'confirmed' AND m.away_id IS NOT NULL
		ORDER BY COALESCE(m.settled_at, m.created_at) DESC LIMIT 10`, uid); err == nil {
		for _, m := range ms {
			pm := PublicMatch{ID: m.ID, Game: m.Game, TournamentID: m.TournamentID, TournamentName: m.TournamentName, At: m.CreatedAt}
			if m.SettledAt != nil {
				pm.At = *m.SettledAt
			}
			if m.HomeID == uid {
				pm.OpponentID, pm.OpponentName, pm.OpponentAvatar, pm.Mine, pm.Theirs = m.AwayID, m.AwayName, m.AwayAvatar, m.ScoreHome, m.ScoreAway
			} else {
				pm.OpponentID, pm.OpponentName, pm.OpponentAvatar, pm.Mine, pm.Theirs = m.HomeID, m.HomeName, m.HomeAvatar, m.ScoreAway, m.ScoreHome
			}
			switch m.WinnerID {
			case uid:
				pm.Result = "won"
			case "":
				pm.Result = "draw"
			default:
				pm.Result = "lost"
			}
			p.Matches = append(p.Matches, pm)
		}
	}
	if rows, err := db.Pool.Query(ctx, `SELECT t.id, t.name, t.game, t.status, tp.final_position FROM tournament_players tp JOIN tournaments t ON t.id = tp.tournament_id
		WHERE tp.user_id = $1 ORDER BY t.created_at DESC LIMIT 10`, uid); err == nil {
		for rows.Next() {
			var c PublicCupRow
			if rows.Scan(&c.ID, &c.Name, &c.Game, &c.Status, &c.Position) == nil {
				p.Cups = append(p.Cups, c)
			}
		}
		rows.Close()
	}
	return p, nil
}
