package services

import (
	"context"
	"fmt"
	"os"
	"testing"

	"betelite-go/config"
	"betelite-go/db"
)

// The R2 code paths can't reach Cloudflare in tests, so this checks the parts
// that can break locally: every query is valid SQL, files still save to and
// load from the database when R2 is off, and a row pointing at R2 is served
// by its key.
func TestMediaStorage(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	if err := db.Connect(ctx, url); err != nil {
		t.Fatal(err)
	}
	if err := db.RunMigrations(ctx); err != nil {
		t.Fatal(err)
	}
	if R2Enabled() {
		t.Fatal("R2 must be off in tests")
	}

	// Every clean-up and move query parses and runs.
	if _, err := db.Pool.Exec(ctx, "EXPLAIN "+unusedMediaSQL()); err != nil {
		t.Fatalf("clean-up query: %v", err)
	}
	for _, m := range mediaMovers {
		if _, err := db.Pool.Exec(ctx, "EXPLAIN "+m.pick); err != nil {
			t.Fatalf("%s pick: %v", m.folder, err)
		}
		if _, err := db.Pool.Exec(ctx, "EXPLAIN "+m.set, "x", "k", "s"); err != nil {
			t.Fatalf("%s set: %v", m.folder, err)
		}
	}

	uid := fmt.Sprintf("test-media-%d", os.Getpid())
	db.Pool.Exec(ctx, `INSERT INTO users (id, email, username) VALUES ($1, $1 || '@t.io', $1) ON CONFLICT DO NOTHING`, uid)

	// R2 off: the photo stays in the database.
	if _, err := SaveAvatar(ctx, uid, []byte("jpeg-bytes")); err != nil {
		t.Fatal(err)
	}
	img, _, _, key, err := LoadAvatar(ctx, uid)
	if err != nil || string(img) != "jpeg-bytes" || key != "" {
		t.Fatalf("database photo: %q key %q err %v", img, key, err)
	}

	// A photo already moved to R2 is served by its key.
	db.Pool.Exec(ctx, "UPDATE avatars SET image = NULL, r2_key = 'avatars/abc.jpg' WHERE user_id = $1", uid)
	img, _, _, key, err = LoadAvatar(ctx, uid)
	if err != nil || img != nil || key != "avatars/abc.jpg" {
		t.Fatalf("R2 photo: %q key %q err %v", img, key, err)
	}
	config.Cfg.R2PublicURL = "https://media.example.com"
	if u := MediaURL(key); u != "https://media.example.com/avatars/abc.jpg" {
		t.Fatalf("url %s", u)
	}
	config.Cfg.R2PublicURL = ""

	// A key still in use is never picked for deletion; one nothing uses is.
	db.Pool.Exec(ctx, "INSERT INTO r2_objects (key, created_at) VALUES ('avatars/abc.jpg', NOW() - INTERVAL '2 hours'), ($1, NOW() - INTERVAL '2 hours') ON CONFLICT DO NOTHING", "avatars/"+uid+"-old.jpg")
	unused := map[string]bool{}
	for _, k := range idsFrom(ctx, unusedMediaSQL()) {
		unused[k] = true
	}
	if unused["avatars/abc.jpg"] || !unused["avatars/"+uid+"-old.jpg"] {
		t.Fatalf("clean-up picked the wrong files: %v", unused)
	}
	db.Pool.Exec(ctx, "DELETE FROM r2_objects WHERE key IN ('avatars/abc.jpg', $1)", "avatars/"+uid+"-old.jpg")
	db.Pool.Exec(ctx, "DELETE FROM avatars WHERE user_id = $1", uid)
}
