package services

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"betelite-go/db"
	"betelite-go/utils"
)

// Clips: players upload short gameplay or replay recordings (up to 60 s and
// 25 MB). An admin approves them into the Clips feed and can reward the best
// with a small prize. Every week the most-liked clip wins a bigger prize.
// Videos are deleted 60 days after upload unless featured.

const (
	ClipMaxBytes      = 25 << 20
	ClipMaxSeconds    = 60
	clipPendingMax    = 3
	clipPerDay        = 5
	clipRewardsWeek   = 3  // per player
	clipRewardsDay    = 30 // overall
	ClipKeepDays      = 60
	clipWeeklyMinLike = 3
)

var (
	ClipReward       = map[string]int64{"NGN": 500_00, "GHS": 5_00}
	ClipWeeklyReward = map[string]int64{"NGN": 3_000_00, "GHS": 30_00}
)

type Clip struct {
	ID        string     `json:"id"`
	UserID    string     `json:"userId"`
	Username  string     `json:"username"`
	Avatar    string     `json:"avatarUrl"`
	Game      string     `json:"game"`
	Title     string     `json:"title"`
	Status    string     `json:"status"` // pending approved rejected
	Reason    string     `json:"reason,omitempty"`
	Featured  bool       `json:"featured,omitempty"`
	Seconds   int        `json:"seconds"`
	Likes     int        `json:"likes"`
	Liked     bool       `json:"liked"`
	Rewarded  int64      `json:"rewarded,omitempty"` // total paid, minor units
	Currency  string     `json:"currency,omitempty"`
	HasPoster bool       `json:"hasPoster"`
	CreatedAt time.Time  `json:"createdAt"`
	WeekWin   *time.Time `json:"weekWin,omitempty"`
}

const clipSelect = `SELECT c.id, c.user_id, COALESCE(u.username,''), COALESCE(u.avatar_url,''), c.game, c.title, c.status, COALESCE(c.reason,''), c.featured, c.seconds,
	(SELECT COUNT(*) FROM clip_likes l WHERE l.clip_id = c.id), EXISTS(SELECT 1 FROM clip_likes l WHERE l.clip_id = c.id AND l.user_id = $1),
	c.rewarded, COALESCE(u.currency,'NGN'), (c.poster IS NOT NULL OR c.poster_key IS NOT NULL), c.created_at, c.week_win
	FROM clips c JOIN users u ON u.id = c.user_id`

func scanClips(rows pgx.Rows) ([]Clip, error) {
	defer rows.Close()
	out := []Clip{}
	for rows.Next() {
		var c Clip
		if err := rows.Scan(&c.ID, &c.UserID, &c.Username, &c.Avatar, &c.Game, &c.Title, &c.Status, &c.Reason, &c.Featured, &c.Seconds,
			&c.Likes, &c.Liked, &c.Rewarded, &c.Currency, &c.HasPoster, &c.CreatedAt, &c.WeekWin); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// ClipInput is an upload.
type ClipInput struct {
	Game    string
	Title   string
	Seconds int
	Video   []byte
	Poster  []byte // a JPEG frame the app grabs from the video (optional)
}

func UploadClip(ctx context.Context, uid string, in ClipInput) (string, error) {
	if !FlagOn(ctx, "clips_enabled", true) {
		return "", userErr(409, "Clips are paused right now")
	}
	if GameByID(in.Game) == nil {
		return "", userErr(400, "Pick the game")
	}
	in.Title = strings.Join(strings.Fields(in.Title), " ")
	if n := utf8.RuneCountInString(in.Title); n < 3 || n > 80 {
		return "", userErr(400, "Give your clip a title (3 to 80 characters)")
	}
	if len(in.Video) == 0 || len(in.Video) > ClipMaxBytes {
		return "", userErr(400, "Clips can be up to 25 MB")
	}
	ctype := videoType(in.Video)
	if ctype == "" {
		return "", userErr(400, "Upload an MP4, MOV or WebM video")
	}
	if in.Seconds <= 0 || in.Seconds > ClipMaxSeconds+1 {
		return "", userErr(400, "Clips can be up to %d seconds", ClipMaxSeconds)
	}
	var poster []byte
	if len(in.Poster) > 0 && len(in.Poster) < 600<<10 {
		if p, err := evidenceJPEG(in.Poster); err == nil {
			poster = p
		}
	}
	var pending, today int
	db.Pool.QueryRow(ctx, `SELECT COUNT(*) FILTER (WHERE status = 'pending'), COUNT(*) FILTER (WHERE created_at > NOW() - INTERVAL '1 day') FROM clips WHERE user_id = $1`, uid).Scan(&pending, &today)
	if pending >= clipPendingMax {
		return "", userErr(429, "You have %d clips waiting for review. Wait for those first.", pending)
	}
	if today >= clipPerDay {
		return "", userErr(429, "You can upload %d clips a day", clipPerDay)
	}
	id := "clip_" + utils.GenerateBaseID()[:16]
	// Upload before the database transaction (a 25 MB upload can take a while).
	poster, posterKey := storeMedia(ctx, "posters", poster, "image/jpeg")
	video, videoKey := storeMedia(ctx, "clips", in.Video, ctype)
	tx, err := db.Pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `INSERT INTO clips (id, user_id, game, title, seconds, content_type, size_bytes, poster, poster_key) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`,
		id, uid, in.Game, in.Title, in.Seconds, ctype, len(in.Video), poster, posterKey); err != nil {
		return "", err
	}
	if _, err := tx.Exec(ctx, "INSERT INTO clip_media (clip_id, data, r2_key) VALUES ($1,$2,$3)", id, video, videoKey); err != nil {
		return "", err
	}
	if err := tx.Commit(ctx); err != nil {
		return "", err
	}
	NotifyAdminsAt(ctx, PermClips, "New clip to review", Username(ctx, uid)+" uploaded \""+in.Title+"\". Check it in Admin → Clips.", AdminLink("clips", id, "pending"))
	return id, nil
}

// Feed: approved clips. sort = "top" (most liked this week) or "new".
func ClipFeed(ctx context.Context, viewer, sort, game string, limit int) ([]Clip, error) {
	where := "WHERE c.status = 'approved' AND c.media_deleted = FALSE"
	args := []any{viewer}
	if game != "" {
		args = append(args, game)
		where += fmt.Sprintf(" AND c.game = $%d", len(args))
	}
	order := "c.featured DESC, c.created_at DESC"
	if sort == "top" {
		where += " AND c.created_at > NOW() - INTERVAL '7 days'"
		order = "(SELECT COUNT(*) FROM clip_likes l WHERE l.clip_id = c.id) DESC, c.created_at DESC"
	}
	args = append(args, limit)
	rows, err := db.Pool.Query(ctx, clipSelect+" "+where+" ORDER BY "+order+fmt.Sprintf(" LIMIT $%d", len(args)), args...)
	if err != nil {
		return nil, err
	}
	return scanClips(rows)
}

func MyClips(ctx context.Context, uid string) ([]Clip, error) {
	rows, err := db.Pool.Query(ctx, clipSelect+" WHERE c.user_id = $1 ORDER BY c.created_at DESC LIMIT 30", uid)
	if err != nil {
		return nil, err
	}
	return scanClips(rows)
}

func AdminClips(ctx context.Context, status string) ([]Clip, error) {
	if status == "" {
		status = "pending"
	}
	rows, err := db.Pool.Query(ctx, clipSelect+" WHERE c.status = $2 AND c.media_deleted = FALSE ORDER BY c.created_at LIMIT 60", "", status)
	if err != nil {
		return nil, err
	}
	return scanClips(rows)
}

// ClipVideo returns the video (approved clips for everyone; any for its owner or an admin).
// The file comes back as bytes, or as its R2 key.
func ClipVideo(ctx context.Context, id, viewer string, admin bool, poster bool) ([]byte, string, string, error) {
	var owner, status, ctype, key string
	var data []byte
	q := "SELECT c.user_id, c.status, c.content_type, m.data, COALESCE(m.r2_key,'') FROM clips c JOIN clip_media m ON m.clip_id = c.id WHERE c.id = $1 AND NOT c.media_deleted"
	if poster {
		q = "SELECT user_id, status, 'image/jpeg', poster, COALESCE(poster_key,'') FROM clips WHERE id = $1 AND (poster IS NOT NULL OR poster_key IS NOT NULL)"
	}
	err := db.Pool.QueryRow(ctx, q, id).Scan(&owner, &status, &ctype, &data, &key)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, "", "", userErr(404, "Clip not found")
	}
	if err != nil {
		return nil, "", "", err
	}
	if status != "approved" && owner != viewer && !admin {
		return nil, "", "", userErr(404, "Clip not found")
	}
	return data, ctype, key, nil
}

func ToggleClipLike(ctx context.Context, id, uid string) (bool, int, error) {
	var owner, status string
	if err := db.Pool.QueryRow(ctx, "SELECT user_id, status FROM clips WHERE id = $1", id).Scan(&owner, &status); err != nil {
		return false, 0, userErr(404, "Clip not found")
	}
	if status != "approved" {
		return false, 0, userErr(409, "This clip isn't in the feed")
	}
	if owner == uid {
		return false, 0, userErr(400, "You can't like your own clip")
	}
	tag, err := db.Pool.Exec(ctx, "DELETE FROM clip_likes WHERE clip_id = $1 AND user_id = $2", id, uid)
	if err != nil {
		return false, 0, err
	}
	liked := false
	if tag.RowsAffected() == 0 {
		if _, err := db.Pool.Exec(ctx, "INSERT INTO clip_likes (clip_id, user_id) VALUES ($1,$2) ON CONFLICT DO NOTHING", id, uid); err != nil {
			return false, 0, err
		}
		liked = true
	}
	var n int
	db.Pool.QueryRow(ctx, "SELECT COUNT(*) FROM clip_likes WHERE clip_id = $1", id).Scan(&n)
	return liked, n, nil
}

func DeleteClip(ctx context.Context, id, uid string, admin bool) error {
	q, args := "DELETE FROM clips WHERE id = $1 AND user_id = $2", []any{id, uid}
	if admin {
		q, args = "DELETE FROM clips WHERE id = $1", []any{id}
	}
	tag, err := db.Pool.Exec(ctx, q, args...)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return userErr(404, "Clip not found")
	}
	return nil
}

// ReviewClip approves or rejects a pending clip (and can feature an approved one).
func ReviewClip(ctx context.Context, adminID, id, action, reason string) error {
	var owner, title, status string
	if err := db.Pool.QueryRow(ctx, "SELECT user_id, title, status FROM clips WHERE id = $1", id).Scan(&owner, &title, &status); err != nil {
		return userErr(404, "Clip not found")
	}
	switch action {
	case "approve":
		if _, err := db.Pool.Exec(ctx, "UPDATE clips SET status = 'approved', reason = NULL, reviewed_by = $2, reviewed_at = NOW() WHERE id = $1", id, adminID); err != nil {
			return err
		}
		Notify(owner, "clip_approved", "Your clip is live 🎬", "\""+title+"\" is now in the Clips feed. Share it to get likes: the most-liked clip each week wins a prize.", "/clips", nil)
	case "reject":
		if strings.TrimSpace(reason) == "" {
			return userErr(400, "Say why (the player sees it)")
		}
		if _, err := db.Pool.Exec(ctx, "UPDATE clips SET status = 'rejected', reason = $3, reviewed_by = $2, reviewed_at = NOW() WHERE id = $1", id, adminID, reason); err != nil {
			return err
		}
		Notify(owner, "clip_rejected", "Clip not approved", "\""+title+"\" wasn't approved. Reason: "+reason, "/clips?mine=1", nil)
	case "feature", "unfeature":
		if status != "approved" {
			return userErr(409, "Approve the clip first")
		}
		if _, err := db.Pool.Exec(ctx, "UPDATE clips SET featured = $2 WHERE id = $1", id, action == "feature"); err != nil {
			return err
		}
	default:
		return userErr(400, "Unknown action")
	}
	AdminLog(ctx, adminID, "clip_"+action, id, title)
	return nil
}

// RewardClip pays the small clip prize (capped per player and per day).
func RewardClip(ctx context.Context, adminID, id string) error {
	tx, err := db.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var owner, title, status, cur string
	var rewarded int64
	if err := tx.QueryRow(ctx, `SELECT c.user_id, c.title, c.status, c.rewarded, COALESCE(u.currency,'NGN') FROM clips c JOIN users u ON u.id = c.user_id WHERE c.id = $1 FOR UPDATE OF c`, id).
		Scan(&owner, &title, &status, &rewarded, &cur); err != nil {
		return userErr(404, "Clip not found")
	}
	if status != "approved" {
		return userErr(409, "Approve the clip first")
	}
	if rewarded > 0 {
		return userErr(409, "This clip was already rewarded")
	}
	var week, day int
	tx.QueryRow(ctx, "SELECT COUNT(*) FROM clips WHERE user_id = $1 AND rewarded_at > NOW() - INTERVAL '7 days'", owner).Scan(&week)
	tx.QueryRow(ctx, "SELECT COUNT(*) FROM clips WHERE rewarded_at > NOW() - INTERVAL '1 day'").Scan(&day)
	if week >= clipRewardsWeek {
		return userErr(429, "This player already got %d clip rewards this week", clipRewardsWeek)
	}
	if day >= clipRewardsDay {
		return userErr(429, "Daily limit of %d clip rewards reached", clipRewardsDay)
	}
	amount := ClipReward[cur]
	if amount == 0 {
		amount, cur = ClipReward["NGN"], "NGN"
	}
	if err := AdjustBalance(ctx, tx, owner, amount, "clip_reward", id); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, "UPDATE clips SET rewarded = $2, rewarded_at = NOW() WHERE id = $1", id, amount); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	AdminLog(ctx, adminID, "clip_rewarded", id, FormatMoney(amount, cur)+" · "+title)
	Notify(owner, "clip_reward", "Your clip won a prize! 🏆", FormatMoney(amount, cur)+" for \""+title+"\" has been added to your wallet.", "/wallet", nil)
	return nil
}

// weeklyClipWinner pays the most-liked clip of the last 7 days, once a week (Mondays).
func weeklyClipWinner(ctx context.Context) {
	now := time.Now().UTC()
	if now.Weekday() != time.Monday {
		return
	}
	weekKey := now.Format("2006-01-02")
	if FlagText(ctx, "clip_weekly_last") == weekKey || !FlagOn(ctx, "clips_enabled", true) {
		return
	}
	tx, err := db.Pool.Begin(ctx)
	if err != nil {
		return
	}
	defer tx.Rollback(ctx)
	// Claim the week first, so two servers can't both pay.
	tag, err := tx.Exec(ctx, `INSERT INTO app_settings (key, value, updated_by) VALUES ('clip_weekly_last', $1, 'auto')
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = NOW() WHERE app_settings.value <> EXCLUDED.value`, weekKey)
	if err != nil || tag.RowsAffected() == 0 {
		return
	}
	var id, owner, title, cur string
	var likes int
	err = tx.QueryRow(ctx, `SELECT c.id, c.user_id, c.title, COALESCE(u.currency,'NGN'), COUNT(l.user_id) AS n FROM clips c
		JOIN users u ON u.id = c.user_id JOIN clip_likes l ON l.clip_id = c.id
		WHERE c.status = 'approved' AND c.created_at > NOW() - INTERVAL '7 days' AND c.week_win IS NULL
		GROUP BY c.id, u.currency ORDER BY n DESC, c.created_at LIMIT 1`).Scan(&id, &owner, &title, &cur, &likes)
	if err != nil || likes < clipWeeklyMinLike {
		tx.Commit(ctx) // still mark the week as done
		return
	}
	amount := ClipWeeklyReward[cur]
	if amount == 0 {
		amount, cur = ClipWeeklyReward["NGN"], "NGN"
	}
	if err := AdjustBalance(ctx, tx, owner, amount, "clip_weekly_prize", id); err != nil {
		log.Printf("[CLIPS] weekly prize: %v", err)
		return
	}
	tx.Exec(ctx, "UPDATE clips SET week_win = NOW(), featured = TRUE WHERE id = $1", id)
	if tx.Commit(ctx) != nil {
		return
	}
	flagCache.Lock()
	flagCache.vals = nil
	flagCache.Unlock()
	Notify(owner, "clip_reward", "Clip of the week! 🏆", fmt.Sprintf("\"%s\" got the most likes (%d) this week. %s has been added to your wallet.", title, likes, FormatMoney(amount, cur)), "/clips", nil)
}

// purgeOldClips frees storage: rejected clips after 7 days, others after 60 (featured kept).
func purgeOldClips(ctx context.Context) {
	db.Pool.Exec(ctx, "DELETE FROM clips WHERE status = 'rejected' AND created_at < NOW() - INTERVAL '7 days'")
	db.Pool.Exec(ctx, `UPDATE clips SET media_deleted = TRUE WHERE NOT featured AND NOT media_deleted AND created_at < NOW() - make_interval(days => $1)`, ClipKeepDays)
	db.Pool.Exec(ctx, "DELETE FROM clip_media m USING clips c WHERE m.clip_id = c.id AND c.media_deleted")
}
