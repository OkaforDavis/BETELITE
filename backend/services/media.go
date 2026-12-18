package services

// Big public files (clips, clip thumbnails, sponsor pictures and videos, cup
// covers, profile photos) live in Cloudflare R2 instead of the database, and
// phones download them straight from media.crestarena.com. That keeps the
// database small and takes them off Render's bandwidth.
//
// Safety rules:
//   - If R2 isn't set up or an upload fails, the file is kept in the database
//     as before, so an upload never fails because of R2.
//   - Every key is random and unguessable; the server still checks who may see
//     a file before sending them to its address.
//   - Files nothing points to any more (replaced photos, deleted clips, ended
//     sponsors) are deleted from R2 an hour later by cleanUpMedia.
//   - Files saved in the database before R2 are copied across slowly by
//     moveMediaToR2.

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"

	"betelite-go/config"
	"betelite-go/db"
)

var (
	r2Once   sync.Once
	r2Client *minio.Client
)

// R2Enabled reports whether Cloudflare R2 is set up (all five settings).
func R2Enabled() bool {
	c := config.Cfg
	return c.R2AccountID != "" && c.R2AccessKeyID != "" && c.R2SecretAccessKey != "" && c.R2Bucket != "" && c.R2PublicURL != ""
}

func r2() *minio.Client {
	r2Once.Do(func() {
		if !R2Enabled() {
			return
		}
		c := config.Cfg
		cl, err := minio.New(c.R2AccountID+".r2.cloudflarestorage.com", &minio.Options{
			Creds:        credentials.NewStaticV4(c.R2AccessKeyID, c.R2SecretAccessKey, ""),
			Secure:       true,
			Region:       "auto",
			BucketLookup: minio.BucketLookupPath,
		})
		if err != nil {
			log.Printf("[MEDIA] R2 setup failed: %v", err)
			return
		}
		r2Client = cl
	})
	return r2Client
}

// MediaURL is the public address of a file in R2.
func MediaURL(key string) string { return config.Cfg.R2PublicURL + "/" + key }

var mediaExt = map[string]string{"image/jpeg": ".jpg", "image/png": ".png", "image/webp": ".webp", "video/mp4": ".mp4", "video/quicktime": ".mov", "video/webm": ".webm"}

// putMedia uploads a file to R2 under folder/<random> and returns its key.
func putMedia(ctx context.Context, folder string, data []byte, ctype string) (string, error) {
	cl := r2()
	if cl == nil {
		return "", fmt.Errorf("r2 not configured")
	}
	b := make([]byte, 16)
	rand.Read(b)
	key := folder + "/" + hex.EncodeToString(b) + mediaExt[ctype]
	// Remember the key first, so the clean-up can always find it.
	if _, err := db.Pool.Exec(ctx, "INSERT INTO r2_objects (key) VALUES ($1)", key); err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	_, err := cl.PutObject(ctx, config.Cfg.R2Bucket, key, bytes.NewReader(data), int64(len(data)), minio.PutObjectOptions{
		ContentType:  ctype,
		CacheControl: "public, max-age=31536000, immutable", // a key never changes content
	})
	if err != nil {
		return "", err
	}
	return key, nil
}

var mediaAlertMu sync.Mutex
var mediaAlerted time.Time

// storeMedia sends a file to R2. It returns (nil, key) when it's in R2, or
// (data, nil) to keep it in the database when R2 is off or the upload failed.
func storeMedia(ctx context.Context, folder string, data []byte, ctype string) ([]byte, *string) {
	if len(data) == 0 || !R2Enabled() || db.Pool == nil {
		return data, nil
	}
	key, err := putMedia(ctx, folder, data, ctype)
	if err != nil {
		log.Printf("[MEDIA] R2 upload failed, keeping %s in the database: %v", folder, err)
		mediaAlertMu.Lock()
		alert := time.Since(mediaAlerted) > 6*time.Hour
		if alert {
			mediaAlerted = time.Now()
		}
		mediaAlertMu.Unlock()
		if alert {
			NotifyAdminsAt(context.Background(), PermMoney, "Cloudflare R2 upload failed",
				"Files are being kept in the database for now. Check the R2_* settings on Render. Error: "+trimErr(err), AdminLink("overview", "", ""))
		}
		return data, nil
	}
	return nil, &key
}

func trimErr(err error) string {
	s := err.Error()
	if len(s) > 160 {
		s = s[:160]
	}
	return s
}

// mediaRefs lists every column that points at an R2 file.
var mediaRefs = []string{
	"SELECT 1 FROM avatars WHERE r2_key = o.key",
	"SELECT 1 FROM tournament_covers WHERE r2_key = o.key",
	"SELECT 1 FROM cup_sponsor_media WHERE r2_key = o.key",
	"SELECT 1 FROM clip_media WHERE r2_key = o.key",
	"SELECT 1 FROM clips WHERE poster_key = o.key",
}

func unusedMediaSQL() string {
	q := "SELECT key FROM r2_objects o WHERE created_at < NOW() - INTERVAL '1 hour'"
	for _, r := range mediaRefs {
		q += " AND NOT EXISTS (" + r + ")"
	}
	return q + " LIMIT 200"
}

// cleanUpMedia deletes R2 files nothing points to any more (an hour after
// upload at the earliest, so a file being saved right now is never touched).
func cleanUpMedia(ctx context.Context) {
	cl := r2()
	if cl == nil {
		return
	}
	for _, key := range idsFrom(ctx, unusedMediaSQL()) {
		err := cl.RemoveObject(ctx, config.Cfg.R2Bucket, key, minio.RemoveObjectOptions{})
		if err != nil && !strings.Contains(err.Error(), "does not exist") {
			log.Printf("[MEDIA] delete %s: %v", key, err)
			continue
		}
		db.Pool.Exec(ctx, "DELETE FROM r2_objects WHERE key = $1", key)
	}
}

type mediaMover struct {
	folder, pick, set string
}

// mediaMovers: how to find files still in the database, and how to point a
// row at its new R2 copy ($1 id, $2 key, $3 "unchanged since" stamp).
var mediaMovers = []mediaMover{
	{"avatars", `SELECT user_id, content_type, image, updated_at::text FROM avatars WHERE image IS NOT NULL AND r2_key IS NULL LIMIT 20`,
		`UPDATE avatars SET r2_key = $2, image = NULL WHERE user_id = $1 AND r2_key IS NULL AND updated_at::text = $3`},
	{"covers", `SELECT tournament_id, 'image/jpeg', image, updated_at::text FROM tournament_covers WHERE image IS NOT NULL AND r2_key IS NULL LIMIT 20`,
		`UPDATE tournament_covers SET r2_key = $2, image = NULL WHERE tournament_id = $1 AND r2_key IS NULL AND updated_at::text = $3`},
	{"sponsors", `SELECT id::text, content_type, data, '' FROM cup_sponsor_media WHERE data IS NOT NULL AND r2_key IS NULL LIMIT 5`,
		`UPDATE cup_sponsor_media SET r2_key = $2, data = NULL WHERE id::text = $1 AND r2_key IS NULL AND $3::text IS NOT NULL`},
	{"posters", `SELECT id, 'image/jpeg', poster, '' FROM clips WHERE poster IS NOT NULL AND poster_key IS NULL LIMIT 20`,
		`UPDATE clips SET poster_key = $2, poster = NULL WHERE id = $1 AND poster_key IS NULL AND $3::text IS NOT NULL`},
	{"clips", `SELECT m.clip_id, c.content_type, m.data, '' FROM clip_media m JOIN clips c ON c.id = m.clip_id WHERE m.data IS NOT NULL AND m.r2_key IS NULL LIMIT 3`,
		`UPDATE clip_media SET r2_key = $2, data = NULL WHERE clip_id = $1 AND r2_key IS NULL AND $3::text IS NOT NULL`},
}

// moveMediaToR2 copies files saved in the database before R2 was set up, a
// few at a time, then frees the space in the database.
func moveMediaToR2(ctx context.Context) {
	if r2() == nil {
		return
	}
	for _, m := range mediaMovers {
		type row struct {
			id, ctype, stamp string
			data             []byte
		}
		var list []row
		rows, err := db.Pool.Query(ctx, m.pick)
		if err != nil {
			log.Printf("[MEDIA] move %s: %v", m.folder, err)
			continue
		}
		for rows.Next() {
			var r row
			if rows.Scan(&r.id, &r.ctype, &r.data, &r.stamp) == nil {
				list = append(list, r)
			}
		}
		rows.Close()
		for _, r := range list {
			if ctx.Err() != nil {
				return
			}
			key, err := putMedia(ctx, m.folder, r.data, r.ctype)
			if err != nil {
				log.Printf("[MEDIA] move %s %s: %v (will retry)", m.folder, r.id, err)
				return // R2 trouble: try again next round
			}
			// If the row changed meanwhile, nothing is updated and the unused
			// copy is cleaned up later.
			db.Pool.Exec(ctx, m.set, r.id, key, r.stamp)
		}
	}
}

// runMediaJobs: one round of clean-up and moving, at most ~50 seconds.
func runMediaJobs() {
	if !R2Enabled() || db.Pool == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Second)
	defer cancel()
	job("move media to R2", func() { moveMediaToR2(ctx) })
	job("clean up R2", func() { cleanUpMedia(ctx) })
}
