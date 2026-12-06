package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"betelite-go/config"
	"betelite-go/db"
	"betelite-go/utils"
	"betelite-go/ws"
)

// ── Restrictions: ban, suspend, mute ──────────────────────────────────
//
// A banned or suspended player can still sign in, browse, read notifications
// and contact support, but can't play, join, post, tip or withdraw. A muted
// player can't send chat messages.

type Restriction struct {
	Banned         bool       `json:"banned,omitempty"`
	SuspendedUntil *time.Time `json:"suspendedUntil,omitempty"`
	MutedUntil     *time.Time `json:"mutedUntil,omitempty"`
	Reason         string     `json:"reason,omitempty"`
	RevokedAt      *time.Time `json:"-"`
}

// Blocked: banned, or suspended right now.
func (r *Restriction) Blocked() bool {
	return r != nil && (r.Banned || (r.SuspendedUntil != nil && r.SuspendedUntil.After(time.Now())))
}
func (r *Restriction) Muted() bool {
	return r != nil && (r.Blocked() || (r.MutedUntil != nil && r.MutedUntil.After(time.Now())))
}

// Message is what the player is told.
func (r *Restriction) Message() string {
	why := ""
	if r.Reason != "" {
		why = " Reason: " + r.Reason + "."
	}
	if r.Banned {
		return "Your account is banned." + why + " Contact support if you think this is a mistake."
	}
	if r.SuspendedUntil != nil {
		return "Your account is suspended until " + r.SuspendedUntil.Format("2 Jan 2006, 15:04") + " (GMT)." + why + " You can still contact support."
	}
	return ""
}

var restrictCache sync.Map // uid → cachedRestriction

type cachedRestriction struct {
	r  *Restriction
	at time.Time
}

// GetRestriction returns a player's restrictions (cached for 20 seconds).
func GetRestriction(ctx context.Context, uid string) *Restriction {
	if db.Pool == nil || uid == "" {
		return nil
	}
	if c, ok := restrictCache.Load(uid); ok && time.Since(c.(cachedRestriction).at) < 20*time.Second {
		return c.(cachedRestriction).r
	}
	r := &Restriction{}
	if err := db.Pool.QueryRow(ctx, `SELECT banned, suspended_until, muted_until, COALESCE(restrict_reason,''), sessions_revoked_at FROM users WHERE id = $1`, uid).
		Scan(&r.Banned, &r.SuspendedUntil, &r.MutedUntil, &r.Reason, &r.RevokedAt); err != nil {
		r = nil
	}
	restrictCache.Store(uid, cachedRestriction{r, time.Now()})
	return r
}

func forgetRestriction(uid string) { restrictCache.Delete(uid) }

// SetRestriction applies an admin action: "ban", "unban", "suspend" (days),
// "unsuspend", "mute" (hours), "unmute".
func SetRestriction(ctx context.Context, adminID, uid, action string, amount int, reason string) error {
	reason = strings.TrimSpace(reason)
	if len([]rune(reason)) > 200 {
		reason = string([]rune(reason)[:200])
	}
	var q string
	var args []any
	switch action {
	case "ban":
		q, args = "UPDATE users SET banned = TRUE, restrict_reason = $2 WHERE id = $1", []any{uid, reason}
	case "unban":
		q, args = "UPDATE users SET banned = FALSE WHERE id = $1", []any{uid}
	case "suspend":
		if amount < 1 || amount > 365 {
			return userErr(400, "Suspend for 1 to 365 days")
		}
		q, args = "UPDATE users SET suspended_until = NOW() + make_interval(days => $2), restrict_reason = $3 WHERE id = $1", []any{uid, amount, reason}
	case "unsuspend":
		q, args = "UPDATE users SET suspended_until = NULL WHERE id = $1", []any{uid}
	case "mute":
		if amount < 1 || amount > 24*90 {
			return userErr(400, "Mute for 1 hour to 90 days")
		}
		q, args = "UPDATE users SET muted_until = NOW() + make_interval(hours => $2), restrict_reason = COALESCE(NULLIF($3,''), restrict_reason) WHERE id = $1", []any{uid, amount, reason}
	case "unmute":
		q, args = "UPDATE users SET muted_until = NULL WHERE id = $1", []any{uid}
	default:
		return userErr(400, "Unknown action")
	}
	if (action == "ban" || action == "suspend") && reason == "" {
		return userErr(400, "Give a reason (the player sees it)")
	}
	var email string
	db.Pool.QueryRow(ctx, "SELECT COALESCE(email,'') FROM users WHERE id = $1", uid).Scan(&email)
	if config.Cfg.AdminEmail != "" && strings.EqualFold(email, config.Cfg.AdminEmail) {
		return userErr(400, "The owner's account can't be restricted")
	}
	if IsAdmin(ctx, uid) && (action == "ban" || action == "suspend" || action == "mute") {
		return userErr(400, "Remove their admin powers first")
	}
	tag, err := db.Pool.Exec(ctx, q, args...)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return userErr(404, "Player not found")
	}
	forgetRestriction(uid)
	AdminLog(ctx, adminID, "player_"+action, uid, strings.TrimSpace(fmt.Sprintf("%s %s", amountText(action, amount), reason)))
	switch action {
	case "ban":
		Notify(uid, "account_restricted", "Account banned", "Your account has been banned. Reason: "+reason+". Contact support if you think this is a mistake.", "/support", nil)
	case "suspend":
		Notify(uid, "account_restricted", "Account suspended", fmt.Sprintf("Your account is suspended for %d day(s). Reason: %s. You can still contact support.", amount, reason), "/support", nil)
	case "mute":
		Notify(uid, "account_restricted", "Chat muted", fmt.Sprintf("You can't send chat messages for %s.%s", amountText(action, amount), map[bool]string{true: " Reason: " + reason + ".", false: ""}[reason != ""]), "/support", nil)
	case "unban", "unsuspend":
		Notify(uid, "account_restored", "Account restored", "Your account is active again. Welcome back.", "/", nil)
	}
	return nil
}

func amountText(action string, n int) string {
	switch action {
	case "suspend":
		return fmt.Sprintf("%d day(s)", n)
	case "mute":
		if n%24 == 0 {
			return fmt.Sprintf("%d day(s)", n/24)
		}
		return fmt.Sprintf("%d hour(s)", n)
	}
	return ""
}

// RevokeSessions marks the player's sessions as ended (tokens issued before now stop working).
func RevokeSessions(ctx context.Context, adminID, uid string) error {
	if _, err := db.Pool.Exec(ctx, "UPDATE users SET sessions_revoked_at = NOW() WHERE id = $1", uid); err != nil {
		return err
	}
	forgetRestriction(uid)
	AdminLog(ctx, adminID, "player_signed_out", uid, "")
	if Hub != nil {
		ws.SendEvent(Hub, uid, "force_logout", map[string]string{})
	}
	return nil
}

// ── Last seen ──────────────────────────────────────────────────────────

var lastSeen sync.Map

// TouchLastSeen records activity at most every 5 minutes per player.
func TouchLastSeen(uid string) {
	if db.Pool == nil || uid == "" {
		return
	}
	if t, ok := lastSeen.Load(uid); ok && time.Since(t.(time.Time)) < 5*time.Minute {
		return
	}
	lastSeen.Store(uid, time.Now())
	go db.Pool.Exec(context.Background(), "UPDATE users SET last_seen_at = NOW() WHERE id = $1", uid)
}

// ── App switches (owner) ─────────────────────────────────────────────

var flagCache struct {
	sync.Mutex
	at   time.Time
	vals map[string]string
}

func flags(ctx context.Context) map[string]string {
	flagCache.Lock()
	defer flagCache.Unlock()
	if flagCache.vals != nil && time.Since(flagCache.at) < 30*time.Second {
		return flagCache.vals
	}
	vals := map[string]string{}
	if db.Pool != nil {
		if rows, err := db.Pool.Query(ctx, "SELECT key, value FROM app_settings"); err == nil {
			for rows.Next() {
				var k, v string
				if rows.Scan(&k, &v) == nil {
					vals[k] = v
				}
			}
			rows.Close()
		}
	}
	flagCache.vals, flagCache.at = vals, time.Now()
	return vals
}

// FlagOn reads an on/off switch, falling back to def (the Render setting).
func FlagOn(ctx context.Context, key string, def bool) bool {
	if v, ok := flags(ctx)[key]; ok {
		b, err := strconv.ParseBool(v)
		if err == nil {
			return b
		}
	}
	return def
}

// FlagText reads a text setting (e.g. the notice banner).
func FlagText(ctx context.Context, key string) string { return flags(ctx)[key] }

// AppSwitchKeys are the switches the owner can change in the dashboard.
var AppSwitchKeys = []string{"bounty_enabled", "host_cups_enabled", "teams_enabled", "holidays_enabled", "clips_enabled", "notice"}

// SetAppSetting saves a switch.
func SetAppSetting(ctx context.Context, adminID, key, value string) error {
	ok := false
	for _, k := range AppSwitchKeys {
		ok = ok || k == key
	}
	if !ok {
		return userErr(400, "Unknown setting")
	}
	value = strings.TrimSpace(value)
	if key == "notice" && len([]rune(value)) > 160 {
		return userErr(400, "Keep the notice under 160 characters")
	}
	if key != "notice" {
		if _, err := strconv.ParseBool(value); err != nil {
			return userErr(400, "Use true or false")
		}
	}
	if _, err := db.Pool.Exec(ctx, `INSERT INTO app_settings (key, value, updated_by) VALUES ($1,$2,$3)
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_by = EXCLUDED.updated_by, updated_at = NOW()`, key, value, adminID); err != nil {
		return err
	}
	flagCache.Lock()
	flagCache.vals = nil
	flagCache.Unlock()
	AdminLog(ctx, adminID, "setting_changed", key, value)
	return nil
}

// ── Admin notes ──────────────────────────────────────────────────────

type AdminNote struct {
	ID        int64     `json:"id"`
	Author    string    `json:"author"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"createdAt"`
}

func AddAdminNote(ctx context.Context, adminID, uid, body string) error {
	body = strings.TrimSpace(body)
	if body == "" || len([]rune(body)) > 1000 {
		return userErr(400, "Write a note (up to 1000 characters)")
	}
	_, err := db.Pool.Exec(ctx, "INSERT INTO admin_notes (user_id, author_id, body) VALUES ($1,$2,$3)", uid, adminID, body)
	return err
}

// ── Edit a player ─────────────────────────────────────────────────────

type PlayerEdit struct {
	Username *string `json:"username"`
	Games    []struct {
		Game     string `json:"game"`
		Gamertag string `json:"gamertag"`
		InGameID string `json:"ingameId"`
		Unlock   bool   `json:"unlock"`
		Remove   bool   `json:"remove"`
	} `json:"games"`
}

func EditPlayer(ctx context.Context, adminID, uid string, in PlayerEdit) error {
	tx, err := db.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var changes []string
	if in.Username != nil {
		name := strings.Join(strings.Fields(*in.Username), " ")
		if n := len([]rune(name)); n < 3 || n > 24 {
			return userErr(400, "Names are 3 to 24 characters")
		}
		if _, err := tx.Exec(ctx, "UPDATE users SET username = $2 WHERE id = $1", uid, name); err != nil {
			return err
		}
		changes = append(changes, "name → "+name)
	}
	for _, g := range in.Games {
		if GameByID(g.Game) == nil {
			return userErr(400, "Unknown game %q", g.Game)
		}
		switch {
		case g.Remove:
			if _, err := tx.Exec(ctx, "DELETE FROM game_profiles WHERE user_id = $1 AND game = $2", uid, g.Game); err != nil {
				return err
			}
			changes = append(changes, g.Game+" ID removed")
		case strings.TrimSpace(g.Gamertag) != "":
			tag := strings.TrimSpace(g.Gamertag)
			_, err := tx.Exec(ctx, `INSERT INTO game_profiles (user_id, game, gamertag, ingame_id, locked) VALUES ($1,$2,$3,NULLIF($4,''),NOT $5)
				ON CONFLICT (user_id, game) DO UPDATE SET gamertag = EXCLUDED.gamertag, ingame_id = EXCLUDED.ingame_id, locked = EXCLUDED.locked`,
				uid, g.Game, tag, strings.TrimSpace(g.InGameID), g.Unlock)
			if err != nil {
				return userErr(409, "Couldn't save %s: that name may already be used by another player", g.Game)
			}
			changes = append(changes, g.Game+" → "+tag)
		case g.Unlock:
			if _, err := tx.Exec(ctx, "UPDATE game_profiles SET locked = FALSE WHERE user_id = $1 AND game = $2", uid, g.Game); err != nil {
				return err
			}
			changes = append(changes, g.Game+" unlocked")
		}
	}
	if len(changes) == 0 {
		return userErr(400, "Nothing to change")
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	AdminLog(ctx, adminID, "player_edited", uid, strings.Join(changes, "; "))
	return nil
}

// GrantMembership gives a free plan (stacked after any current one).
func GrantMembership(ctx context.Context, adminID, uid, tier string, days int) error {
	if TierRank(tier) <= 0 {
		return userErr(400, "Pick a paid plan")
	}
	if days < 1 || days > 365 {
		return userErr(400, "1 to 365 days")
	}
	tx, err := db.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var cur string
	start := time.Now()
	if err := tx.QueryRow(ctx, "SELECT COALESCE(currency,'NGN') FROM users WHERE id = $1 FOR UPDATE", uid).Scan(&cur); err != nil {
		return userErr(404, "Player not found")
	}
	var latest *time.Time
	tx.QueryRow(ctx, "SELECT MAX(ends_at) FROM memberships WHERE user_id = $1", uid).Scan(&latest)
	if latest != nil && latest.After(start) {
		start = *latest
	}
	end := start.Add(time.Duration(days) * 24 * time.Hour)
	if _, err := tx.Exec(ctx, `INSERT INTO memberships (id, user_id, tier, price, currency, starts_at, ends_at) VALUES ($1,$2,$3,0,$4,$5,$6)`,
		"mem_"+utils.GenerateBaseID()[:16], uid, tier, cur, start, end); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	AdminLog(ctx, adminID, "membership_granted", uid, fmt.Sprintf("%s for %d days", tier, days))
	Notify(uid, "membership_gift", "You've been given a membership 🎁", fmt.Sprintf("CrestArena gave you %d days of %s. Enjoy!", days, strings.ToUpper(tier[:1])+tier[1:]), "/membership", nil)
	return nil
}

// ── Messages ──────────────────────────────────────────────────────────

func MessagePlayer(ctx context.Context, adminID, uid, title, body string) error {
	title, body = strings.TrimSpace(title), strings.TrimSpace(body)
	if title == "" || body == "" || len([]rune(body)) > 600 {
		return userErr(400, "Add a title and a message (up to 600 characters)")
	}
	var exists bool
	db.Pool.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM users WHERE id = $1)", uid).Scan(&exists)
	if !exists {
		return userErr(404, "Player not found")
	}
	Notify(uid, "admin_message", title, body, "/notifications", nil)
	AdminLog(ctx, adminID, "message_sent", uid, title)
	return nil
}

// Broadcast sends a notification to every player (or one country) in the background.
func Broadcast(ctx context.Context, adminID, country, title, body, url string) (int, error) {
	title, body = strings.TrimSpace(title), strings.TrimSpace(body)
	if title == "" || body == "" || len([]rune(body)) > 400 {
		return 0, userErr(400, "Add a title and a message (up to 400 characters)")
	}
	if url == "" || !strings.HasPrefix(url, "/") {
		url = "/"
	}
	q, args := "SELECT id FROM users WHERE deleted_at IS NULL AND NOT banned", []any{}
	if country == "NG" || country == "GH" {
		q, args = q+" AND country = $1", []any{country}
	}
	rows, err := db.Pool.Query(ctx, q, args...)
	if err != nil {
		return 0, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	rows.Close()
	Background(func() {
		for _, id := range ids {
			Notify(id, "announcement", title, body, url, nil)
		}
	})
	AdminLog(ctx, adminID, "broadcast", country, fmt.Sprintf("%s (%d players)", title, len(ids)))
	return len(ids), nil
}

// ── Player page ───────────────────────────────────────────────────────

type PlayerPage struct {
	ID            string          `json:"id"`
	Username      string          `json:"username"`
	Email         string          `json:"email"`
	AvatarURL     string          `json:"avatarUrl"`
	Country       string          `json:"country"`
	Currency      string          `json:"currency"`
	Balance       *int64          `json:"balance,omitempty"`
	CreatedAt     time.Time       `json:"createdAt"`
	LastSeenAt    *time.Time      `json:"lastSeenAt,omitempty"`
	Online        bool            `json:"online"`
	Membership    *Membership     `json:"membership,omitempty"`
	Restriction   *Restriction    `json:"restriction,omitempty"`
	AdminPerms    []string        `json:"adminPerms,omitempty"`
	Games         []GameRow       `json:"games"`
	Matches       []*MatchView    `json:"matches"`
	Cups          []CupRow        `json:"cups"`
	Transactions  []TxRow         `json:"transactions,omitempty"`
	Withdrawals   []WithdrawalRow `json:"withdrawals,omitempty"`
	Notes         []AdminNote     `json:"notes"`
	Tickets       int             `json:"tickets"`
	Stats         map[string]int  `json:"stats"`
	ReferralCount int             `json:"referralCount"`
}
type GameRow struct {
	Game     string `json:"game"`
	Gamertag string `json:"gamertag"`
	InGameID string `json:"ingameId"`
	Locked   bool   `json:"locked"`
}
type CupRow struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Status   string `json:"status"`
	Position *int   `json:"position,omitempty"`
}
type TxRow struct {
	Type      string    `json:"type"`
	Amount    int64     `json:"amount"`
	Ref       string    `json:"ref"`
	CreatedAt time.Time `json:"createdAt"`
}
type WithdrawalRow struct {
	ID        string    `json:"id"`
	Amount    int64     `json:"amount"`
	Currency  string    `json:"currency"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"createdAt"`
}

// LoadPlayerPage gathers everything about a player. Money parts only when
// money is true; withdrawals when withdrawals is true.
func LoadPlayerPage(ctx context.Context, uid string, money, withdrawals bool, online bool) (*PlayerPage, error) {
	p := &PlayerPage{ID: uid, Online: online, Stats: map[string]int{}}
	var bal int64
	err := db.Pool.QueryRow(ctx, `SELECT COALESCE(username,''), COALESCE(email,''), COALESCE(avatar_url,''), COALESCE(country,''), COALESCE(currency,'NGN'), balance, created_at, last_seen_at
		FROM users WHERE id = $1`, uid).Scan(&p.Username, &p.Email, &p.AvatarURL, &p.Country, &p.Currency, &bal, &p.CreatedAt, &p.LastSeenAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, userErr(404, "Player not found")
	}
	if err != nil {
		return nil, err
	}
	if money {
		p.Balance = &bal
	}
	p.Membership, _ = ActiveMembership(ctx, db.Pool, uid)
	if r := GetRestriction(ctx, uid); r != nil && (r.Blocked() || r.Muted()) {
		p.Restriction = r
	}
	p.AdminPerms = AdminPerms(ctx, uid)
	if rows, err := db.Pool.Query(ctx, "SELECT game, gamertag, COALESCE(ingame_id,''), locked FROM game_profiles WHERE user_id = $1 ORDER BY game", uid); err == nil {
		for rows.Next() {
			var g GameRow
			if rows.Scan(&g.Game, &g.Gamertag, &g.InGameID, &g.Locked) == nil {
				p.Games = append(p.Games, g)
			}
		}
		rows.Close()
	}
	p.Matches, _ = UserMatches(ctx, uid, 15)
	if rows, err := db.Pool.Query(ctx, `SELECT t.id, t.name, t.status, tp.final_position FROM tournament_players tp JOIN tournaments t ON t.id = tp.tournament_id
		WHERE tp.user_id = $1 ORDER BY t.created_at DESC LIMIT 15`, uid); err == nil {
		for rows.Next() {
			var c CupRow
			if rows.Scan(&c.ID, &c.Name, &c.Status, &c.Position) == nil {
				p.Cups = append(p.Cups, c)
			}
		}
		rows.Close()
	}
	if money {
		if rows, err := db.Pool.Query(ctx, "SELECT type, amount, COALESCE(ref_id,''), created_at FROM transactions WHERE user_id = $1 ORDER BY created_at DESC LIMIT 25", uid); err == nil {
			for rows.Next() {
				var t TxRow
				if rows.Scan(&t.Type, &t.Amount, &t.Ref, &t.CreatedAt) == nil {
					p.Transactions = append(p.Transactions, t)
				}
			}
			rows.Close()
		}
	}
	if withdrawals {
		if rows, err := db.Pool.Query(ctx, "SELECT id, amount, currency, status, created_at FROM withdrawals WHERE user_id = $1 ORDER BY created_at DESC LIMIT 10", uid); err == nil {
			for rows.Next() {
				var w WithdrawalRow
				if rows.Scan(&w.ID, &w.Amount, &w.Currency, &w.Status, &w.CreatedAt) == nil {
					p.Withdrawals = append(p.Withdrawals, w)
				}
			}
			rows.Close()
		}
	}
	if rows, err := db.Pool.Query(ctx, `SELECT n.id, COALESCE(u.username, n.author_id, ''), n.body, n.created_at FROM admin_notes n LEFT JOIN users u ON u.id = n.author_id
		WHERE n.user_id = $1 ORDER BY n.created_at DESC LIMIT 30`, uid); err == nil {
		for rows.Next() {
			var n AdminNote
			if rows.Scan(&n.ID, &n.Author, &n.Body, &n.CreatedAt) == nil {
				p.Notes = append(p.Notes, n)
			}
		}
		rows.Close()
	}
	if p.Notes == nil {
		p.Notes = []AdminNote{}
	}
	var played, won, disputes int
	db.Pool.QueryRow(ctx, `SELECT COUNT(*) FILTER (WHERE status = 'confirmed'), COUNT(*) FILTER (WHERE status = 'confirmed' AND winner_id = $1),
		COUNT(*) FILTER (WHERE disputed_by = $1) FROM matches WHERE home_id = $1 OR away_id = $1`, uid).Scan(&played, &won, &disputes)
	p.Stats["played"], p.Stats["won"], p.Stats["disputes"] = played, won, disputes
	db.Pool.QueryRow(ctx, "SELECT COUNT(*) FROM support_tickets WHERE user_id = $1", uid).Scan(&p.Tickets)
	db.Pool.QueryRow(ctx, "SELECT COUNT(*) FROM users WHERE referred_by = $1", uid).Scan(&p.ReferralCount)
	return p, nil
}

// PlayerNames maps user ids to display names (for the online list).
func PlayerNames(ctx context.Context, ids []string) map[string][2]string {
	out := map[string][2]string{}
	if len(ids) == 0 {
		return out
	}
	rows, err := db.Pool.Query(ctx, "SELECT id, COALESCE(username,''), COALESCE(country,'') FROM users WHERE id = ANY($1)", ids)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id, name, c string
		if rows.Scan(&id, &name, &c) == nil {
			out[id] = [2]string{name, c}
		}
	}
	return out
}

// jsonString is a tiny helper for logs.
func jsonString(v any) string { b, _ := json.Marshal(v); return string(b) }

// OnlineEntryView is an online player with their name, for admins.
type OnlineEntryView struct {
	ws.OnlineEntry
	Username string `json:"username"`
	Country  string `json:"country"`
}
