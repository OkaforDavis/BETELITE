package services

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"betelite-go/db"
	"betelite-go/utils"
	"betelite-go/ws"
)

// Cup chat rooms, direct messages and online status.
//
// A cup chat is open to the cup's players, its host and admins with the cups
// power. Direct messages are allowed between players who share a cup, a match
// or a team, or when the other person messaged first; anyone can be blocked.

const (
	socialMaxLen    = 400
	socialPerMinute = 12
)

type SocialMessage struct {
	ID        string    `json:"id"`
	UserID    string    `json:"userId"`
	Username  string    `json:"username"`
	Avatar    string    `json:"avatarUrl"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"createdAt"`
}

func cleanSocialText(uid, body string) (string, error) {
	body = strings.TrimSpace(body)
	if body == "" {
		return "", userErr(400, "Type a message first")
	}
	if utf8.RuneCountInString(body) > socialMaxLen {
		return "", userErr(400, "Messages can be up to %d characters", socialMaxLen)
	}
	if linkRe.MatchString(body) {
		return "", userErr(400, "Links can't be sent in chat")
	}
	if r := GetRestriction(context.Background(), uid); r.Muted() {
		return "", userErr(403, "You're muted and can't send messages right now")
	}
	return body, nil
}

// OnlineAmong returns which of the given players have the app open.
func OnlineAmong(ids []string) map[string]bool {
	if Hub == nil {
		return map[string]bool{}
	}
	if len(ids) > 300 {
		ids = ids[:300]
	}
	return Hub.OnlineAmong(ids)
}

// ── Cup chat ──────────────────────────────────────────────────────────

func cupMembers(ctx context.Context, tid string) (host string, players []string, name string, err error) {
	err = db.Pool.QueryRow(ctx, "SELECT COALESCE(host_id,''), name FROM tournaments WHERE id = $1", tid).Scan(&host, &name)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil, "", userErr(404, "Tournament not found")
	}
	if err != nil {
		return
	}
	players, err = cupPlayers(ctx, db.Pool, tid)
	return
}

func canCupChat(uid, host string, players []string, admin bool) bool {
	if admin || (host != "" && host == uid) {
		return true
	}
	for _, p := range players {
		if p == uid {
			return true
		}
	}
	return false
}

type CupChat struct {
	Messages []SocialMessage `json:"messages"`
	Members  []ChatMember    `json:"members"`
	CanSend  bool            `json:"canSend"`
}

type ChatMember struct {
	UserID   string `json:"userId"`
	Username string `json:"username"`
	Avatar   string `json:"avatarUrl"`
	Online   bool   `json:"online"`
	Host     bool   `json:"host,omitempty"`
	Mod      bool   `json:"mod,omitempty"` // community moderator
}

func GetCupChat(ctx context.Context, tid, uid string, admin bool) (*CupChat, error) {
	host, players, _, err := cupMembers(ctx, tid)
	if err != nil {
		return nil, err
	}
	if !canCupChat(uid, host, players, admin) {
		return nil, userErr(403, "Join the cup to see its chat")
	}
	rows, err := db.Pool.Query(ctx, `SELECT m.id, m.user_id, COALESCE(u.username,''), COALESCE(u.avatar_url,''), m.body, m.created_at FROM (
		SELECT * FROM cup_messages WHERE tournament_id = $1 ORDER BY created_at DESC LIMIT 150) m JOIN users u ON u.id = m.user_id ORDER BY m.created_at`, tid)
	if err != nil {
		return nil, err
	}
	out := &CupChat{Messages: []SocialMessage{}, Members: []ChatMember{}, CanSend: true}
	for rows.Next() {
		var m SocialMessage
		if rows.Scan(&m.ID, &m.UserID, &m.Username, &m.Avatar, &m.Body, &m.CreatedAt) == nil {
			out.Messages = append(out.Messages, m)
		}
	}
	rows.Close()
	ids := append([]string{}, players...)
	if host != "" {
		ids = append(ids, host)
	}
	online := OnlineAmong(ids)
	if mrows, err := db.Pool.Query(ctx, "SELECT id, COALESCE(username,''), COALESCE(avatar_url,'') FROM users WHERE id = ANY($1)", ids); err == nil {
		for mrows.Next() {
			var m ChatMember
			if mrows.Scan(&m.UserID, &m.Username, &m.Avatar) == nil {
				m.Online, m.Host = online[m.UserID], m.UserID == host
				out.Members = append(out.Members, m)
			}
		}
		mrows.Close()
	}
	return out, nil
}

func SendCupChat(ctx context.Context, tid, uid string, admin bool, body string) (*SocialMessage, error) {
	body, err := cleanSocialText(uid, body)
	if err != nil {
		return nil, err
	}
	host, players, _, err := cupMembers(ctx, tid)
	if err != nil {
		return nil, err
	}
	if !canCupChat(uid, host, players, admin) {
		return nil, userErr(403, "Join the cup to chat")
	}
	var recent int
	db.Pool.QueryRow(ctx, "SELECT COUNT(*) FROM cup_messages WHERE tournament_id = $1 AND user_id = $2 AND created_at > NOW() - INTERVAL '1 minute'", tid, uid).Scan(&recent)
	if recent >= socialPerMinute {
		return nil, userErr(429, "You're sending messages too fast")
	}
	m := &SocialMessage{ID: "cm_" + utils.GenerateBaseID()[:16], UserID: uid, Body: body}
	if err := db.Pool.QueryRow(ctx, "INSERT INTO cup_messages (id, tournament_id, user_id, body) VALUES ($1,$2,$3,$4) RETURNING created_at", m.ID, tid, uid, body).Scan(&m.CreatedAt); err != nil {
		return nil, err
	}
	db.Pool.QueryRow(ctx, "SELECT COALESCE(username,''), COALESCE(avatar_url,'') FROM users WHERE id = $1", uid).Scan(&m.Username, &m.Avatar)
	if Hub != nil {
		ids := append([]string{}, players...)
		if host != "" {
			ids = append(ids, host)
		}
		for _, p := range ids {
			ws.SendEvent(Hub, p, "cup_chat", map[string]any{"tournamentId": tid, "message": m})
		}
	}
	others := []string{}
	for _, p := range append(append([]string{}, players...), host) {
		if p != "" && p != uid {
			others = append(others, p)
		}
	}
	var cupName string
	db.Pool.QueryRow(ctx, "SELECT name FROM tournaments WHERE id = $1", tid).Scan(&cupName)
	ChatPush(others, m.Username, cupName+" · cup chat", body, "/tournaments/"+tid+"?tab=chat", "chat_cup_"+tid)
	return m, nil
}

// ── Direct messages ──────────────────────────────────────────────────

// canDM: they share a cup, a match, a team or a game community, or the other
// one wrote first.
func canDM(ctx context.Context, from, to string) error {
	if from == to {
		return userErr(400, "That's you")
	}
	var blocked bool
	db.Pool.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM dm_blocks WHERE (blocker = $1 AND blocked = $2) OR (blocker = $2 AND blocked = $1))", from, to).Scan(&blocked)
	if blocked {
		return userErr(403, "You can't message this player")
	}
	var ok bool
	db.Pool.QueryRow(ctx, `SELECT
		EXISTS(SELECT 1 FROM dm_messages WHERE from_id = $2 AND to_id = $1)
		OR EXISTS(SELECT 1 FROM tournament_players a JOIN tournament_players b ON a.tournament_id = b.tournament_id WHERE a.user_id = $1 AND b.user_id = $2)
		OR EXISTS(SELECT 1 FROM matches WHERE (home_id = $1 AND away_id = $2) OR (home_id = $2 AND away_id = $1))
		OR EXISTS(SELECT 1 FROM lineups a JOIN lineups b ON a.ref = b.ref WHERE a.user_id = $1 AND b.user_id = $2)
		OR EXISTS(SELECT 1 FROM team_members a JOIN team_members b ON a.team_id = b.team_id WHERE a.user_id = $1 AND b.user_id = $2 AND a.status = 'active' AND b.status = 'active')
		OR EXISTS(SELECT 1 FROM tournament_team_players a JOIN tournament_team_players b ON a.tournament_id = b.tournament_id WHERE a.user_id = $1 AND b.user_id = $2)
		OR EXISTS(SELECT 1 FROM community_members a JOIN community_members b ON a.game = b.game WHERE a.user_id = $1 AND b.user_id = $2)`,
		from, to).Scan(&ok)
	if !ok {
		return userErr(403, "You can message players you've played, share a cup, team or game community with, or who messaged you first")
	}
	return nil
}

type Conversation struct {
	UserID   string    `json:"userId"`
	Username string    `json:"username"`
	Avatar   string    `json:"avatarUrl"`
	Last     string    `json:"last"`
	LastMine bool      `json:"lastMine"`
	At       time.Time `json:"at"`
	Unread   int       `json:"unread"`
	Online   bool      `json:"online"`
}

func Conversations(ctx context.Context, uid string) ([]Conversation, int, error) {
	rows, err := db.Pool.Query(ctx, `SELECT t.other, COALESCE(u.username,''), COALESCE(u.avatar_url,''), t.body, t.from_id = $1, t.created_at,
		(SELECT COUNT(*) FROM dm_messages x WHERE x.from_id = t.other AND x.to_id = $1 AND x.read_at IS NULL)
		FROM (SELECT DISTINCT ON (other) CASE WHEN from_id = $1 THEN to_id ELSE from_id END AS other, body, from_id, created_at
			FROM dm_messages WHERE from_id = $1 OR to_id = $1 ORDER BY other, created_at DESC) t
		JOIN users u ON u.id = t.other ORDER BY t.created_at DESC LIMIT 60`, uid)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	list := []Conversation{}
	ids := []string{}
	total := 0
	for rows.Next() {
		var c Conversation
		if err := rows.Scan(&c.UserID, &c.Username, &c.Avatar, &c.Last, &c.LastMine, &c.At, &c.Unread); err != nil {
			return nil, 0, err
		}
		total += c.Unread
		ids = append(ids, c.UserID)
		list = append(list, c)
	}
	online := OnlineAmong(ids)
	for i := range list {
		list[i].Online = online[list[i].UserID]
	}
	return list, total, rows.Err()
}

type Thread struct {
	With     ChatMember      `json:"with"`
	Messages []SocialMessage `json:"messages"`
	CanSend  bool            `json:"canSend"`
	Blocked  bool            `json:"blocked"` // I blocked them
	Reason   string          `json:"reason,omitempty"`
}

func GetThread(ctx context.Context, uid, other string) (*Thread, error) {
	t := &Thread{Messages: []SocialMessage{}}
	if err := db.Pool.QueryRow(ctx, "SELECT id, COALESCE(username,''), COALESCE(avatar_url,'') FROM users WHERE id = $1 AND deleted_at IS NULL", other).
		Scan(&t.With.UserID, &t.With.Username, &t.With.Avatar); err != nil {
		return nil, userErr(404, "Player not found")
	}
	t.With.Online = OnlineAmong([]string{other})[other]
	rows, err := db.Pool.Query(ctx, `SELECT m.id, m.from_id, COALESCE(u.username,''), COALESCE(u.avatar_url,''), m.body, m.created_at FROM (
		SELECT * FROM dm_messages WHERE (from_id = $1 AND to_id = $2) OR (from_id = $2 AND to_id = $1) ORDER BY created_at DESC LIMIT 150) m
		JOIN users u ON u.id = m.from_id ORDER BY m.created_at`, uid, other)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var m SocialMessage
		if rows.Scan(&m.ID, &m.UserID, &m.Username, &m.Avatar, &m.Body, &m.CreatedAt) == nil {
			t.Messages = append(t.Messages, m)
		}
	}
	rows.Close()
	db.Pool.Exec(ctx, "UPDATE dm_messages SET read_at = NOW() WHERE from_id = $2 AND to_id = $1 AND read_at IS NULL", uid, other)
	db.Pool.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM dm_blocks WHERE blocker = $1 AND blocked = $2)", uid, other).Scan(&t.Blocked)
	if err := canDM(ctx, uid, other); err != nil {
		var ue *UserError
		if errors.As(err, &ue) {
			t.Reason = ue.Msg
		}
	} else {
		t.CanSend = true
	}
	return t, nil
}

func SendDM(ctx context.Context, uid, to, body string) (*SocialMessage, error) {
	body, err := cleanSocialText(uid, body)
	if err != nil {
		return nil, err
	}
	if err := canDM(ctx, uid, to); err != nil {
		return nil, err
	}
	var recent int
	db.Pool.QueryRow(ctx, "SELECT COUNT(*) FROM dm_messages WHERE from_id = $1 AND created_at > NOW() - INTERVAL '1 minute'", uid).Scan(&recent)
	if recent >= socialPerMinute {
		return nil, userErr(429, "You're sending messages too fast")
	}
	m := &SocialMessage{ID: "dm_" + utils.GenerateBaseID()[:16], UserID: uid, Body: body}
	if err := db.Pool.QueryRow(ctx, "INSERT INTO dm_messages (id, from_id, to_id, body) VALUES ($1,$2,$3,$4) RETURNING created_at", m.ID, uid, to, body).Scan(&m.CreatedAt); err != nil {
		return nil, err
	}
	db.Pool.QueryRow(ctx, "SELECT COALESCE(username,''), COALESCE(avatar_url,'') FROM users WHERE id = $1", uid).Scan(&m.Username, &m.Avatar)
	if Hub != nil {
		ws.SendEvent(Hub, to, "dm", map[string]any{"from": uid, "message": m})
		ws.SendEvent(Hub, uid, "dm", map[string]any{"to": to, "message": m})
	}
	ChatPush([]string{to}, m.Username, m.Username, body, "/messages/"+uid, "chat_dm_"+uid)
	return m, nil
}

func SetBlock(ctx context.Context, uid, other string, block bool) error {
	if uid == other {
		return userErr(400, "That's you")
	}
	if block {
		_, err := db.Pool.Exec(ctx, "INSERT INTO dm_blocks (blocker, blocked) VALUES ($1,$2) ON CONFLICT DO NOTHING", uid, other)
		return err
	}
	_, err := db.Pool.Exec(ctx, "DELETE FROM dm_blocks WHERE blocker = $1 AND blocked = $2", uid, other)
	return err
}

// purgeOldSocial: cup chats 30 days after the cup ends, direct messages after 180 days.
func purgeOldSocial(ctx context.Context) {
	db.Pool.Exec(ctx, `DELETE FROM cup_messages c USING tournaments t WHERE c.tournament_id = t.id AND t.status IN ('finished','cancelled')
		AND COALESCE(t.finished_at, c.created_at) < NOW() - INTERVAL '30 days'`)
	db.Pool.Exec(ctx, "DELETE FROM dm_messages WHERE created_at < NOW() - INTERVAL '180 days'")
}
