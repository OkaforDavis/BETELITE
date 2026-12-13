package services

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"betelite-go/db"
	"betelite-go/utils"
	"betelite-go/ws"
)

// Game communities: one per supported game. Anyone signed in can read a
// community; members can chat, post "looking for squad" requests and see who
// is online. Moderators (picked per community by admins with the users power)
// and those admins can delete messages, mute members in the community and post
// announcements. Three reports from different players hide a message.

const (
	communityPerMinute  = 12
	communityReportHide = 3
	squadPostTTL        = 6 * time.Hour
	squadOpenPerPlayer  = 2
	communityMaxMute    = 24 * 30 // hours
)

// CommunityRoom is the socket room that live community events go to.
func CommunityRoom(game string) string { return "community_" + game }

func communityGame(game string) (*Game, error) {
	g := GameByID(game)
	if g == nil {
		return nil, userErr(404, "Community not found")
	}
	return g, nil
}

func communityEvent(game, event string, data map[string]any) {
	if Hub == nil {
		return
	}
	data["game"] = game
	ws.RoomEvent(Hub, CommunityRoom(game), event, data)
}

// onlineIDs lists every signed-in player with the app open.
func onlineIDs() []string {
	if Hub == nil {
		return nil
	}
	list := Hub.Online()
	out := make([]string, 0, len(list))
	for _, e := range list {
		out = append(out, e.UID)
	}
	return out
}

type CommunitySummary struct {
	Game    string            `json:"game"`
	Name    string            `json:"name"`
	Short   string            `json:"short"`
	Members int               `json:"members"`
	Online  int               `json:"online"`
	Joined  bool              `json:"joined"`
	Last    *CommunityMessage `json:"last,omitempty"`
}

// Communities lists every game's community with its member and online counts.
func Communities(ctx context.Context, uid string) ([]CommunitySummary, error) {
	byGame := map[string]*CommunitySummary{}
	out := []CommunitySummary{}
	for _, g := range Games() {
		out = append(out, CommunitySummary{Game: g.ID, Name: g.Name, Short: g.Short})
	}
	for i := range out {
		byGame[out[i].Game] = &out[i]
	}
	rows, err := db.Pool.Query(ctx, `SELECT game, COUNT(*), COUNT(*) FILTER (WHERE user_id = ANY($1)), BOOL_OR(user_id = $2)
		FROM community_members GROUP BY game`, onlineIDs(), uid)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var game string
		var members, online int
		var joined bool
		if rows.Scan(&game, &members, &online, &joined) == nil && byGame[game] != nil {
			byGame[game].Members, byGame[game].Online, byGame[game].Joined = members, online, joined
		}
	}
	rows.Close()
	rows, err = db.Pool.Query(ctx, `SELECT DISTINCT ON (m.game) m.game, m.id, m.user_id, COALESCE(u.username,''), COALESCE(u.avatar_url,''), m.body, m.created_at
		FROM community_messages m JOIN users u ON u.id = m.user_id WHERE m.deleted_by IS NULL ORDER BY m.game, m.created_at DESC`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var game string
		m := &CommunityMessage{}
		if rows.Scan(&game, &m.ID, &m.UserID, &m.Username, &m.Avatar, &m.Body, &m.CreatedAt) == nil && byGame[game] != nil {
			byGame[game].Last = m
		}
	}
	rows.Close()
	return out, nil
}

type CommunityMessage struct {
	ID        string        `json:"id"`
	UserID    string        `json:"userId"`
	Username  string        `json:"username"`
	Avatar    string        `json:"avatarUrl"`
	Mod       bool          `json:"mod,omitempty"`
	Body      string        `json:"body"`
	Reply     *CommunityRef `json:"reply,omitempty"`
	CreatedAt time.Time     `json:"createdAt"`
}

// CommunityRef is the quoted message a reply points to.
type CommunityRef struct {
	ID       string `json:"id"`
	Username string `json:"username"`
	Body     string `json:"body"`
}

type CommunityPost struct {
	ID        string       `json:"id"`
	Kind      string       `json:"kind"` // squad | announce
	UserID    string       `json:"userId"`
	Username  string       `json:"username"`
	Avatar    string       `json:"avatarUrl"`
	Body      string       `json:"body"`
	Mode      string       `json:"mode,omitempty"`
	Rank      string       `json:"rank,omitempty"`
	Slots     int          `json:"slots,omitempty"`
	Joined    []ChatMember `json:"joined"`
	Closed    bool         `json:"closed,omitempty"`
	ExpiresAt *time.Time   `json:"expiresAt,omitempty"`
	CreatedAt time.Time    `json:"createdAt"`
}

type CommunityView struct {
	CommunitySummary
	Role        string             `json:"role,omitempty"` // member | mod ("" = not joined)
	CanModerate bool               `json:"canModerate"`
	CanAssign   bool               `json:"canAssign"` // admins: make and remove mods
	MutedUntil  *time.Time         `json:"mutedUntil,omitempty"`
	Messages    []CommunityMessage `json:"messages"`
	Pinned      []CommunityPost    `json:"pinned"`
}

// communityRole returns the player's role ("" when not a member) and mute.
func communityRole(ctx context.Context, game, uid string) (role string, muted *time.Time) {
	db.Pool.QueryRow(ctx, "SELECT role, muted_until FROM community_members WHERE game = $1 AND user_id = $2", game, uid).Scan(&role, &muted)
	if muted != nil && !muted.After(time.Now()) {
		muted = nil
	}
	return
}

func canModerateCommunity(ctx context.Context, game, uid string, admin bool) bool {
	if admin {
		return true
	}
	role, _ := communityRole(ctx, game, uid)
	return role == "mod"
}

// GetCommunity is one community: the last 120 messages and its announcements.
func GetCommunity(ctx context.Context, game, uid string, admin bool) (*CommunityView, error) {
	g, err := communityGame(game)
	if err != nil {
		return nil, err
	}
	v := &CommunityView{CommunitySummary: CommunitySummary{Game: g.ID, Name: g.Name, Short: g.Short}, Messages: []CommunityMessage{}, Pinned: []CommunityPost{}}
	db.Pool.QueryRow(ctx, "SELECT COUNT(*), COUNT(*) FILTER (WHERE user_id = ANY($2)) FROM community_members WHERE game = $1", game, onlineIDs()).Scan(&v.Members, &v.Online)
	v.Role, v.MutedUntil = communityRole(ctx, game, uid)
	v.Joined = v.Role != ""
	v.CanModerate = admin || v.Role == "mod"
	v.CanAssign = admin
	rows, err := db.Pool.Query(ctx, `SELECT m.id, m.user_id, COALESCE(u.username,''), COALESCE(u.avatar_url,''), COALESCE(cm.role,'') = 'mod', m.body, m.created_at,
			r.id, COALESCE(ru.username,''), r.body, r.deleted_by IS NOT NULL
		FROM (SELECT * FROM community_messages WHERE game = $1 AND deleted_by IS NULL ORDER BY created_at DESC LIMIT 120) m
		JOIN users u ON u.id = m.user_id
		LEFT JOIN community_members cm ON cm.game = m.game AND cm.user_id = m.user_id
		LEFT JOIN community_messages r ON r.id = m.reply_to
		LEFT JOIN users ru ON ru.id = r.user_id
		ORDER BY m.created_at`, game)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var m CommunityMessage
		var rid, rbody *string
		var rname string
		var rgone *bool
		if rows.Scan(&m.ID, &m.UserID, &m.Username, &m.Avatar, &m.Mod, &m.Body, &m.CreatedAt, &rid, &rname, &rbody, &rgone) != nil {
			continue
		}
		if rid != nil {
			m.Reply = &CommunityRef{ID: *rid, Username: rname, Body: *rbody}
			if rgone != nil && *rgone {
				m.Reply.Body = "Message removed"
			}
		}
		v.Messages = append(v.Messages, m)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	v.Pinned, err = communityPosts(ctx, game, "announce", 5)
	return v, err
}

// JoinCommunity adds (or, with join=false, removes) the player.
func JoinCommunity(ctx context.Context, game, uid string, join bool) error {
	if _, err := communityGame(game); err != nil {
		return err
	}
	if !join {
		// Leaving would clear a mute, so it waits until the mute ends.
		if _, muted := communityRole(ctx, game, uid); muted != nil {
			return userErr(403, "You can't leave while you're muted here")
		}
		_, err := db.Pool.Exec(ctx, "DELETE FROM community_members WHERE game = $1 AND user_id = $2", game, uid)
		return err
	}
	if r := GetRestriction(ctx, uid); r.Blocked() {
		return userErr(403, "%s", r.Message())
	}
	_, err := db.Pool.Exec(ctx, "INSERT INTO community_members (game, user_id) VALUES ($1,$2) ON CONFLICT DO NOTHING", game, uid)
	return err
}

// SendCommunityMessage posts to the community chat. replyTo may be "".
func SendCommunityMessage(ctx context.Context, game, uid, body, replyTo string) (*CommunityMessage, error) {
	if _, err := communityGame(game); err != nil {
		return nil, err
	}
	body, err := cleanSocialText(uid, body)
	if err != nil {
		return nil, err
	}
	role, muted := communityRole(ctx, game, uid)
	if role == "" {
		return nil, userErr(403, "Join the community to chat")
	}
	if muted != nil {
		return nil, userErr(403, "A moderator muted you here until %s (GMT)", muted.UTC().Format("2 Jan, 15:04"))
	}
	var recent, same int
	db.Pool.QueryRow(ctx, `SELECT COUNT(*), COUNT(*) FILTER (WHERE body = $3 AND created_at > NOW() - INTERVAL '30 seconds')
		FROM community_messages WHERE game = $1 AND user_id = $2 AND created_at > NOW() - INTERVAL '1 minute'`, game, uid, body).Scan(&recent, &same)
	if recent >= communityPerMinute {
		return nil, userErr(429, "You're sending messages too fast")
	}
	if same > 0 {
		return nil, userErr(429, "You just sent that")
	}
	m := &CommunityMessage{ID: "km_" + utils.GenerateBaseID()[:16], UserID: uid, Body: body, Mod: role == "mod"}
	var replyAuthor string
	if replyTo != "" {
		ref := &CommunityRef{ID: replyTo}
		err := db.Pool.QueryRow(ctx, `SELECT m.user_id, COALESCE(u.username,''), m.body FROM community_messages m JOIN users u ON u.id = m.user_id
			WHERE m.id = $1 AND m.game = $2 AND m.deleted_by IS NULL`, replyTo, game).Scan(&replyAuthor, &ref.Username, &ref.Body)
		if err != nil {
			return nil, userErr(404, "That message was removed")
		}
		m.Reply = ref
	}
	var reply any
	if m.Reply != nil {
		reply = replyTo
	}
	if err := db.Pool.QueryRow(ctx, "INSERT INTO community_messages (id, game, user_id, body, reply_to) VALUES ($1,$2,$3,$4,$5) RETURNING created_at",
		m.ID, game, uid, body, reply).Scan(&m.CreatedAt); err != nil {
		return nil, err
	}
	db.Pool.QueryRow(ctx, "SELECT COALESCE(username,''), COALESCE(avatar_url,'') FROM users WHERE id = $1", uid).Scan(&m.Username, &m.Avatar)
	communityEvent(game, "community_msg", map[string]any{"message": m})
	// Only a reply buzzes a phone: the whole room would be far too noisy.
	if replyAuthor != "" && replyAuthor != uid && !blockedEither(ctx, uid, replyAuthor) {
		g := GameByID(game)
		ChatPush([]string{replyAuthor}, m.Username, g.Short+" community · replied to you", body, "/communities/"+game, "community_"+game)
	}
	return m, nil
}

func blockedEither(ctx context.Context, a, b string) bool {
	var blocked bool
	db.Pool.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM dm_blocks WHERE (blocker = $1 AND blocked = $2) OR (blocker = $2 AND blocked = $1))", a, b).Scan(&blocked)
	return blocked
}

// DeleteCommunityMessage: the writer, a community mod or an admin.
func DeleteCommunityMessage(ctx context.Context, game, id, uid string, admin bool) error {
	var author string
	err := db.Pool.QueryRow(ctx, "SELECT user_id FROM community_messages WHERE id = $1 AND game = $2 AND deleted_by IS NULL", id, game).Scan(&author)
	if errors.Is(err, pgx.ErrNoRows) {
		return userErr(404, "That message was already removed")
	}
	if err != nil {
		return err
	}
	if author != uid && !canModerateCommunity(ctx, game, uid, admin) {
		return userErr(403, "Only moderators can remove other players' messages")
	}
	if _, err := db.Pool.Exec(ctx, "UPDATE community_messages SET deleted_by = $2 WHERE id = $1", id, uid); err != nil {
		return err
	}
	if author != uid {
		AdminLog(ctx, uid, "community_delete", author, game+": removed a chat message")
	}
	communityEvent(game, "community_del", map[string]any{"id": id})
	return nil
}

// ReportCommunityMessage tells admins; enough reports hide the message.
func ReportCommunityMessage(ctx context.Context, game, id, uid, reason string) error {
	reason = strings.TrimSpace(reason)
	if utf8.RuneCountInString(reason) > 200 {
		reason = string([]rune(reason)[:200])
	}
	var author, body string
	err := db.Pool.QueryRow(ctx, "SELECT user_id, body FROM community_messages WHERE id = $1 AND game = $2 AND deleted_by IS NULL", id, game).Scan(&author, &body)
	if errors.Is(err, pgx.ErrNoRows) {
		return userErr(404, "That message was already removed")
	}
	if err != nil {
		return err
	}
	if author == uid {
		return userErr(400, "That's your own message")
	}
	tag, err := db.Pool.Exec(ctx, "INSERT INTO community_reports (message_id, reporter, reason) VALUES ($1,$2,$3) ON CONFLICT DO NOTHING", id, uid, reason)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return nil // already reported by this player
	}
	var n int
	db.Pool.QueryRow(ctx, "SELECT COUNT(*) FROM community_reports WHERE message_id = $1", id).Scan(&n)
	g := GameByID(game)
	var name string
	db.Pool.QueryRow(ctx, "SELECT COALESCE(username,'') FROM users WHERE id = $1", author).Scan(&name)
	if n >= communityReportHide {
		db.Pool.Exec(ctx, "UPDATE community_messages SET deleted_by = 'reports' WHERE id = $1 AND deleted_by IS NULL", id)
		communityEvent(game, "community_del", map[string]any{"id": id})
	}
	if n == 1 || n == communityReportHide {
		preview := body
		if utf8.RuneCountInString(preview) > 80 {
			preview = string([]rune(preview)[:80]) + "…"
		}
		msg := name + ": “" + preview + "”"
		if reason != "" {
			msg += " Reason: " + reason
		}
		if n >= communityReportHide {
			msg += " (hidden after " + strconv.Itoa(n) + " reports)"
		}
		notifyAdminsAt(ctx, PermUsers, "Reported message · "+g.Short+" community", msg, "/admin/users/"+author, nil)
	}
	return nil
}

// MuteInCommunity stops a member chatting here for some hours (0 = unmute).
// Mods can't mute other mods; only admins can.
func MuteInCommunity(ctx context.Context, game, uid, target string, hours int, admin bool) error {
	if !canModerateCommunity(ctx, game, uid, admin) {
		return userErr(403, "Only moderators can mute players")
	}
	if target == uid {
		return userErr(400, "That's you")
	}
	if hours < 0 || hours > communityMaxMute {
		return userErr(400, "Mute for up to 30 days")
	}
	role, _ := communityRole(ctx, game, target)
	if role == "" {
		return userErr(404, "That player isn't in this community")
	}
	if role == "mod" && !admin {
		return userErr(403, "Only admins can mute a moderator")
	}
	var until any
	if hours > 0 {
		until = time.Now().Add(time.Duration(hours) * time.Hour)
	}
	if _, err := db.Pool.Exec(ctx, "UPDATE community_members SET muted_until = $3 WHERE game = $1 AND user_id = $2", game, target, until); err != nil {
		return err
	}
	g := GameByID(game)
	if hours > 0 {
		AdminLog(ctx, uid, "community_mute", target, g.Short+" community, "+strconv.Itoa(hours)+" hours")
		Notify(target, "system", "Muted in the "+g.Short+" community", "A moderator muted you there for "+strconv.Itoa(hours)+" hours. You can still read the chat.", "/communities/"+game, nil)
	} else {
		AdminLog(ctx, uid, "community_unmute", target, g.Short+" community")
	}
	return nil
}

// SetCommunityMod makes a member a moderator (on) or a plain member again.
// Admins with the users power only (checked by the caller).
func SetCommunityMod(ctx context.Context, game, admin, target string, on bool) error {
	g, err := communityGame(game)
	if err != nil {
		return err
	}
	role := "member"
	if on {
		role = "mod"
		// Making someone a mod also makes them a member.
		db.Pool.Exec(ctx, "INSERT INTO community_members (game, user_id) VALUES ($1,$2) ON CONFLICT DO NOTHING", game, target)
	}
	tag, err := db.Pool.Exec(ctx, "UPDATE community_members SET role = $3 WHERE game = $1 AND user_id = $2", game, target, role)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return userErr(404, "That player isn't in this community")
	}
	if on {
		AdminLog(ctx, admin, "community_mod", target, g.Short+" community")
		Notify(target, "system", "You're a moderator now", "You can now remove messages, mute players and post announcements in the "+g.Short+" community.", "/communities/"+game, nil)
	} else {
		AdminLog(ctx, admin, "community_unmod", target, g.Short+" community")
	}
	return nil
}

// CommunityOnline lists members who have the app open (mods first).
func CommunityOnline(ctx context.Context, game string) ([]ChatMember, error) {
	if _, err := communityGame(game); err != nil {
		return nil, err
	}
	rows, err := db.Pool.Query(ctx, `SELECT u.id, COALESCE(u.username,''), COALESCE(u.avatar_url,''), m.role = 'mod'
		FROM community_members m JOIN users u ON u.id = m.user_id
		WHERE m.game = $1 AND m.user_id = ANY($2) ORDER BY m.role = 'mod' DESC, u.username LIMIT 150`, game, onlineIDs())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ChatMember{}
	for rows.Next() {
		var m ChatMember
		if rows.Scan(&m.UserID, &m.Username, &m.Avatar, &m.Mod) == nil {
			m.Online = true
			out = append(out, m)
		}
	}
	return out, rows.Err()
}

// ── Squad posts and announcements ─────────────────────────────────────

func communityPosts(ctx context.Context, game, kind string, limit int) ([]CommunityPost, error) {
	rows, err := db.Pool.Query(ctx, `SELECT p.id, p.kind, p.user_id, COALESCE(u.username,''), COALESCE(u.avatar_url,''), p.body, p.mode, p.game_rank, p.slots, p.closed, p.expires_at, p.created_at
		FROM community_posts p JOIN users u ON u.id = p.user_id
		WHERE p.game = $1 AND p.kind = $2 AND (p.expires_at IS NULL OR p.expires_at > NOW())
		ORDER BY p.closed, p.created_at DESC LIMIT $3`, game, kind, limit)
	if err != nil {
		return nil, err
	}
	out := []CommunityPost{}
	idx := map[string]int{}
	ids := []string{}
	for rows.Next() {
		var p CommunityPost
		if rows.Scan(&p.ID, &p.Kind, &p.UserID, &p.Username, &p.Avatar, &p.Body, &p.Mode, &p.Rank, &p.Slots, &p.Closed, &p.ExpiresAt, &p.CreatedAt) == nil {
			p.Joined = []ChatMember{}
			idx[p.ID] = len(out)
			ids = append(ids, p.ID)
			out = append(out, p)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil || len(ids) == 0 {
		return out, err
	}
	online := map[string]bool{}
	for _, id := range onlineIDs() {
		online[id] = true
	}
	jrows, err := db.Pool.Query(ctx, `SELECT j.post_id, u.id, COALESCE(u.username,''), COALESCE(u.avatar_url,'')
		FROM community_post_joins j JOIN users u ON u.id = j.user_id WHERE j.post_id = ANY($1) ORDER BY j.created_at`, ids)
	if err != nil {
		return nil, err
	}
	defer jrows.Close()
	for jrows.Next() {
		var pid string
		var m ChatMember
		if jrows.Scan(&pid, &m.UserID, &m.Username, &m.Avatar) == nil {
			m.Online = online[m.UserID]
			out[idx[pid]].Joined = append(out[idx[pid]].Joined, m)
		}
	}
	return out, jrows.Err()
}

// SquadPosts lists open and recently filled "looking for squad" posts.
func SquadPosts(ctx context.Context, game string) ([]CommunityPost, error) {
	if _, err := communityGame(game); err != nil {
		return nil, err
	}
	return communityPosts(ctx, game, "squad", 40)
}

type NewCommunityPost struct {
	Kind  string `json:"kind"`
	Body  string `json:"body"`
	Mode  string `json:"mode"`
	Rank  string `json:"rank"`
	Slots int    `json:"slots"`
}

func shortField(s string, max int, what string) (string, error) {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) > max {
		return "", userErr(400, "%s can be up to %d characters", what, max)
	}
	if linkRe.MatchString(s) {
		return "", userErr(400, "Links can't be posted")
	}
	return s, nil
}

// CreateCommunityPost: a squad request (any member) or an announcement (mods).
func CreateCommunityPost(ctx context.Context, game, uid string, admin bool, in NewCommunityPost) (*CommunityPost, error) {
	g, err := communityGame(game)
	if err != nil {
		return nil, err
	}
	role, muted := communityRole(ctx, game, uid)
	if role == "" && !admin {
		return nil, userErr(403, "Join the community first")
	}
	if muted != nil {
		return nil, userErr(403, "You're muted in this community")
	}
	body, err := cleanSocialText(uid, in.Body)
	if err != nil {
		return nil, err
	}
	p := &CommunityPost{ID: "kp_" + utils.GenerateBaseID()[:16], Kind: in.Kind, UserID: uid, Body: body, Joined: []ChatMember{}}
	var expires any
	switch in.Kind {
	case "announce":
		if !canModerateCommunity(ctx, game, uid, admin) {
			return nil, userErr(403, "Only moderators can post announcements")
		}
	case "squad":
		if p.Mode, err = shortField(in.Mode, 40, "Game mode"); err != nil {
			return nil, err
		}
		if p.Rank, err = shortField(in.Rank, 30, "Rank"); err != nil {
			return nil, err
		}
		if in.Slots < 1 || in.Slots > 9 {
			return nil, userErr(400, "Ask for 1 to 9 players")
		}
		p.Slots = in.Slots
		var open int
		db.Pool.QueryRow(ctx, "SELECT COUNT(*) FROM community_posts WHERE game = $1 AND user_id = $2 AND kind = 'squad' AND NOT closed AND expires_at > NOW()", game, uid).Scan(&open)
		if open >= squadOpenPerPlayer {
			return nil, userErr(429, "You already have %d open squad posts here. Close one first.", squadOpenPerPlayer)
		}
		t := time.Now().Add(squadPostTTL)
		p.ExpiresAt, expires = &t, t
	default:
		return nil, userErr(400, "Unknown post type")
	}
	if err := db.Pool.QueryRow(ctx, `INSERT INTO community_posts (id, game, user_id, kind, body, mode, game_rank, slots, expires_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING created_at`, p.ID, game, uid, p.Kind, p.Body, p.Mode, p.Rank, p.Slots, expires).Scan(&p.CreatedAt); err != nil {
		return nil, err
	}
	db.Pool.QueryRow(ctx, "SELECT COALESCE(username,''), COALESCE(avatar_url,'') FROM users WHERE id = $1", uid).Scan(&p.Username, &p.Avatar)
	if p.Kind == "announce" {
		AdminLog(ctx, uid, "community_announce", "", g.Short+" community")
	}
	communityEvent(game, "community_post", map[string]any{"kind": p.Kind})
	return p, nil
}

func loadPost(ctx context.Context, game, id string) (owner, kind string, slots int, closed bool, err error) {
	err = db.Pool.QueryRow(ctx, "SELECT user_id, kind, slots, closed FROM community_posts WHERE id = $1 AND game = $2 AND (expires_at IS NULL OR expires_at > NOW())", id, game).
		Scan(&owner, &kind, &slots, &closed)
	if errors.Is(err, pgx.ErrNoRows) {
		err = userErr(404, "That post has ended")
	}
	return
}

// JoinSquad says "I'm in" (or takes it back). Full posts close by themselves.
func JoinSquad(ctx context.Context, game, id, uid string, in bool) (full bool, err error) {
	owner, kind, slots, closed, err := loadPost(ctx, game, id)
	if err != nil {
		return false, err
	}
	if kind != "squad" {
		return false, userErr(400, "That isn't a squad post")
	}
	if owner == uid {
		return false, userErr(400, "That's your own post")
	}
	if !in {
		tag, err := db.Pool.Exec(ctx, "DELETE FROM community_post_joins WHERE post_id = $1 AND user_id = $2", id, uid)
		if err == nil && tag.RowsAffected() > 0 {
			db.Pool.Exec(ctx, "UPDATE community_posts SET closed = FALSE WHERE id = $1 AND closed", id)
			communityEvent(game, "community_post", map[string]any{"kind": "squad"})
		}
		return false, err
	}
	if closed {
		return false, userErr(409, "This squad is full")
	}
	if role, _ := communityRole(ctx, game, uid); role == "" {
		return false, userErr(403, "Join the community first")
	}
	if blockedEither(ctx, uid, owner) {
		return false, userErr(403, "You can't join this player's squad")
	}
	tx, err := db.Pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)
	// Lock the post so two last-spot joins can't both get in.
	if err := tx.QueryRow(ctx, "SELECT closed FROM community_posts WHERE id = $1 FOR UPDATE", id).Scan(&closed); err != nil {
		return false, err
	}
	if closed {
		return false, userErr(409, "This squad is full")
	}
	tag, err := tx.Exec(ctx, "INSERT INTO community_post_joins (post_id, user_id) VALUES ($1,$2) ON CONFLICT DO NOTHING", id, uid)
	if err != nil {
		return false, err
	}
	var n int
	tx.QueryRow(ctx, "SELECT COUNT(*) FROM community_post_joins WHERE post_id = $1", id).Scan(&n)
	full = n >= slots
	if full {
		tx.Exec(ctx, "UPDATE community_posts SET closed = TRUE WHERE id = $1", id)
	}
	if err := tx.Commit(ctx); err != nil {
		return false, err
	}
	if tag.RowsAffected() > 0 {
		var name string
		db.Pool.QueryRow(ctx, "SELECT COALESCE(username,'') FROM users WHERE id = $1", uid).Scan(&name)
		g := GameByID(game)
		text := name + " joined your squad (" + strconv.Itoa(n) + "/" + strconv.Itoa(slots) + "). Message them to team up."
		if full {
			text = name + " joined. Your squad is full! Message your players to team up."
		}
		Notify(owner, "system", g.Short+" squad", text, "/communities/"+game+"?tab=squads", nil)
		communityEvent(game, "community_post", map[string]any{"kind": "squad"})
	}
	return full, nil
}

// CloseCommunityPost removes a post (its writer, a mod or an admin).
func CloseCommunityPost(ctx context.Context, game, id, uid string, admin bool) error {
	owner, kind, _, _, err := loadPost(ctx, game, id)
	if err != nil {
		return err
	}
	if owner != uid && !canModerateCommunity(ctx, game, uid, admin) {
		return userErr(403, "Only the person who posted it or a moderator can remove it")
	}
	if _, err := db.Pool.Exec(ctx, "DELETE FROM community_posts WHERE id = $1", id); err != nil {
		return err
	}
	if owner != uid {
		AdminLog(ctx, uid, "community_post_remove", owner, game)
	}
	communityEvent(game, "community_post", map[string]any{"kind": kind})
	return nil
}
