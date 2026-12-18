package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/compress"
	"github.com/gofiber/fiber/v2/middleware/proxy"
	"github.com/gofiber/fiber/v2/middleware/recover"
	"github.com/gofiber/websocket/v2"

	"betelite-go/config"
	"betelite-go/db"
	"betelite-go/middleware"
	"betelite-go/routes"
	"betelite-go/services"
	"betelite-go/ws"
)

func main() {
	config.Load()
	ctx := context.Background()

	if err := db.Connect(ctx, config.Cfg.DatabaseURL); err != nil {
		log.Fatalf("Failed to connect to database: %v", err)
	}
	defer db.Close()
	if err := db.RunMigrations(ctx); err != nil {
		log.Fatalf("Migration failed: %v", err)
	}
	if err := middleware.InitFirebaseAuth(ctx); err != nil {
		log.Printf("[WARN] Failed to initialize Firebase Auth: %v", err)
	}

	app := fiber.New(fiber.Config{
		BodyLimit:               26 * 1024 * 1024,          // clips are up to 25 MB
		ProxyHeader:             fiber.HeaderXForwardedFor, // Render sits behind a proxy
		EnableIPValidation:      true,
		EnableTrustedProxyCheck: false,
		ReadTimeout:             90 * time.Second,
		WriteTimeout:            90 * time.Second,
	})
	app.Use(recover.New())
	app.Use(middleware.Cors())
	app.Use(securityHeaders)
	// gzip/brotli for pages, code, styles and API replies (about 70% smaller,
	// byte-for-byte the same once unpacked). Pictures and videos are already
	// compressed and are skipped. Not for the WebSocket or the Firebase proxy.
	app.Use(compress.New(compress.Config{
		Level: compress.LevelBestSpeed,
		Next: func(c *fiber.Ctx) bool {
			p := c.Path()
			return strings.HasPrefix(p, "/ws") || strings.HasPrefix(p, "/__/")
		},
	}))

	// WebSocket hub: live lobby, match updates, chat and in-app notifications.
	hub := ws.NewHub()
	go hub.Run()
	services.Hub = hub
	ws.VerifyToken = func(token string) (string, error) {
		id, err := middleware.VerifyToken(context.Background(), token)
		if err != nil {
			return "", err
		}
		return id.UID, nil
	}
	ws.DisplayName = func(uid string) string { return services.Username(context.Background(), uid) }
	ws.OnOnline = services.OnUserOnline
	go services.CheckServerIPOnStart() // which address this update sends from (Flutterwave whitelist)
	ws.CanChat = func(uid, room string) string {
		if strings.HasPrefix(room, "community_") {
			return "Use the community chat box." // saved and moderated through the API
		}
		ctx := context.Background()
		if r := services.GetRestriction(ctx, uid); r.Muted() {
			return "You can't chat right now: your account is muted, suspended or banned." // anywhere, not just the API chats
		}
		if !strings.HasPrefix(room, "stream:") {
			return "" // match rooms: opponents can always talk
		}
		if services.HasPaidPlan(ctx, uid) || services.IsAdmin(ctx, uid) {
			return ""
		}
		return "Chatting in live streams is for members. Get a plan to join the chat."
	}

	app.Use("/ws", func(c *fiber.Ctx) error {
		if websocket.IsWebSocketUpgrade(c) {
			return c.Next()
		}
		return fiber.ErrUpgradeRequired
	})
	// Backup notification connection for the Android app on phones without
	// Google services (registered via /api/notifications/device).
	app.Get("/ws/device", websocket.New(services.ServeDeviceSocket))
	app.Get("/ws", websocket.New(func(c *websocket.Conn) {
		client := &ws.Client{Hub: hub, Conn: c, Send: make(chan []byte, 256)}
		hub.Register <- client
		go client.WritePump()
		client.ReadPump()
	}))

	api := app.Group("/api", middleware.RateLimiter(), middleware.RateLimiterUser())
	api.Get("/health", func(c *fiber.Ctx) error {
		return c.JSON(fiber.Map{"status": "ok", "db": db.Pool != nil, "version": config.Cfg.AppVersion})
	})
	// The PWA polls this to show "New version available".
	api.Get("/version", func(c *fiber.Ctx) error {
		c.Set("Cache-Control", "no-store")
		return c.JSON(fiber.Map{"version": config.Cfg.AppVersion, "force": config.Cfg.ForceUpdate})
	})
	api.Get("/settings", func(c *fiber.Ctx) error {
		return c.JSON(fiber.Map{"success": true, "settings": fiber.Map{
			"paystackKey":     config.Cfg.PaystackPublicKey,
			"paystackKeyGH":   config.Cfg.PaystackPublicKeyGH,
			"vapidKey":        config.Cfg.VAPIDPublicKey,
			"termsVersion":    services.TermsVersion,
			"stakingEnabled":  config.Cfg.StakingEnabled,
			"hostCupsEnabled": services.FlagOn(c.Context(), "host_cups_enabled", config.Cfg.HostCupsEnabled),
			"bountyEnabled":   services.FlagOn(c.Context(), "bounty_enabled", config.Cfg.BountyEnabled),
			"teamsEnabled":    services.FlagOn(c.Context(), "teams_enabled", true),
			"holidaysEnabled": services.FlagOn(c.Context(), "holidays_enabled", true),
			"clipsEnabled":    services.FlagOn(c.Context(), "clips_enabled", true),
			"notice":          services.FlagText(c.Context(), "notice"),
			"hostFeePercent":  services.HostFeePercent,
		}})
	})

	routes.SetupMeRoutes(api)
	routes.SetupPaymentRoutes(api)
	routes.SetupMatchRoutes(api)
	routes.SetupLobbyRoutes(api, hub)
	routes.SetupTeamRoutes(api)
	routes.SetupClipRoutes(api)
	routes.SetupSocialRoutes(api)
	routes.SetupCommunityRoutes(api)
	routes.SetupSponsorRoutes(api)
	routes.SetupTournamentRoutes(api)
	routes.SetupMembershipRoutes(api)
	routes.SetupSupportRoutes(api)
	routes.SetupStreamRoutes(api, hub)
	routes.SetupNotificationRoutes(api)
	routes.SetupReferralRoutes(api)
	routes.SetupSettingsRoutes(api)
	routes.SetupFootballRoutes(api)
	routes.SetupAdminRoutes(api)

	setupStatic(app)

	services.StartAutomation(hub, services.DefaultAutomationConfig())

	go func() {
		log.Printf("Server %s listening on port %s", config.Cfg.AppVersion, config.Cfg.Port)
		if err := app.Listen(":" + config.Cfg.Port); err != nil {
			log.Fatalf("Error starting server: %v", err)
		}
	}()

	// Graceful shutdown so in-flight payouts finish on redeploy.
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	<-stop
	log.Println("Shutting down...")
	app.ShutdownWithTimeout(20 * time.Second)
	// Let payouts already being sent finish (Render allows ~30s after SIGTERM).
	services.WaitBackground(8 * time.Second)
}

func securityHeaders(c *fiber.Ctx) error {
	c.Set("X-Content-Type-Options", "nosniff")
	c.Set("Referrer-Policy", "strict-origin-when-cross-origin")
	c.Set("X-Frame-Options", "SAMEORIGIN")
	c.Set("Permissions-Policy", "camera=(self), microphone=(self), geolocation=()")
	if config.Cfg.Env == "production" {
		c.Set("Strict-Transport-Security", "max-age=31536000")
	}
	return c.Next()
}

// assetHashes fingerprints the app's files (JSON: "/js/app.js" → hash) for the
// service worker, so after a deploy browsers download only the files that
// changed instead of the whole app again.
func assetHashes() string {
	out := map[string]string{}
	for _, dir := range []string{"js", "css", "icons", "legal"} {
		filepath.WalkDir(filepath.Join("static", dir), func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			if b, err := os.ReadFile(p); err == nil {
				sum := sha256.Sum256(b)
				out["/"+filepath.ToSlash(strings.TrimPrefix(p, "static"+string(filepath.Separator)))] = hex.EncodeToString(sum[:6])
			}
			return nil
		})
	}
	if b, err := os.ReadFile("static/manifest.json"); err == nil {
		sum := sha256.Sum256(b)
		out["/manifest.json"] = hex.EncodeToString(sum[:6])
	}
	j, _ := json.Marshal(out)
	return string(j)
}

// setupStatic serves the PWA. index.html and sw.js get the build version
// stamped in (so each deploy installs a fresh service worker) and are never
// cached; code and styles are revalidated on every load.
func setupStatic(app *fiber.App) {
	versioned := map[string]string{}
	for _, f := range []string{"index.html", "sw.js"} {
		b, err := os.ReadFile("./static/" + f)
		if err != nil {
			log.Printf("[WARN] static/%s missing: %v", f, err)
			continue
		}
		versioned[f] = strings.NewReplacer("__APP_VERSION__", config.Cfg.AppVersion, "__AUTH_DOMAIN__", config.Cfg.FirebaseAuthDomain,
			"/*__ASSET_HASHES__*/ {}", assetHashes()).Replace(string(b))
	}
	serve := func(name, ctype string) fiber.Handler {
		return func(c *fiber.Ctx) error {
			c.Set("Cache-Control", "no-cache")
			c.Type(ctype)
			return c.SendString(versioned[name])
		}
	}
	app.Get("/sw.js", func(c *fiber.Ctx) error {
		c.Set("Service-Worker-Allowed", "/")
		return serve("sw.js", "js")(c)
	})
	// Firebase sign-in helper pages served from our own domain, so Google
	// sign-in keeps working in browsers that block third-party storage
	// (set FIREBASE_AUTH_DOMAIN to this host once Google Cloud allows it).
	authHost := "https://" + firebaseProject() + ".firebaseapp.com"
	app.All("/__/auth/*", func(c *fiber.Ctx) error { return proxy.Do(c, authHost+c.OriginalURL()) })
	app.All("/__/firebase/*", func(c *fiber.Ctx) error { return proxy.Do(c, authHost+c.OriginalURL()) })

	app.Get("/", serve("index.html", "html"))
	app.Get("/index.html", serve("index.html", "html"))

	// JS/CSS module URLs don't change between deploys, so browsers must
	// revalidate them (cheap 304s); the service worker provides the offline cache.
	app.Use(func(c *fiber.Ctx) error {
		if p := c.Path(); strings.HasPrefix(p, "/js/") || strings.HasPrefix(p, "/css/") || strings.HasPrefix(p, "/legal/") || p == "/manifest.json" {
			c.Set("Cache-Control", "no-cache")
		} else if strings.HasPrefix(p, "/vendor/") { // versioned file names: keep for a year
			c.Set("Cache-Control", "public, max-age=31536000, immutable")
		}
		return c.Next()
	})
	// The Android app, downloaded straight from crestarena.com (no Play Store).
	// Android App Links: lets crestarena.com links open straight in the app.
	// The fingerprint is the public certificate of the release signing key.
	app.Get("/.well-known/assetlinks.json", func(c *fiber.Ctx) error {
		c.Set("Cache-Control", "public, max-age=3600")
		return c.JSON([]fiber.Map{{
			"relation": []string{"delegate_permission/common.handle_all_urls"},
			"target": fiber.Map{
				"namespace":                "android_app",
				"package_name":             "com.crestarena.app",
				"sha256_cert_fingerprints": []string{"16:13:68:D9:0F:3F:AB:B3:AE:06:50:94:53:61:AB:AA:C8:0A:D2:74:46:3D:8C:FA:24:5A:97:9E:AB:F9:AD:C9"},
			},
		}})
	})
	// The app itself is hosted on GitHub Releases (free, no bandwidth limit);
	// android.json names it. Old links and the app's update button land here.
	apkURL := func() string {
		var info struct {
			URL string `json:"url"`
		}
		if b, err := os.ReadFile("./static/download/android.json"); err == nil {
			json.Unmarshal(b, &info)
		}
		return info.URL
	}
	app.Get("/download/crestarena.apk", func(c *fiber.Ctx) error { return c.Redirect("/download/android", fiber.StatusFound) })
	app.Get("/download/android", func(c *fiber.Ctx) error {
		if u := apkURL(); strings.HasPrefix(u, "https://") {
			c.Set("Cache-Control", "no-cache")
			return c.Redirect(u, fiber.StatusFound)
		}
		c.Set("Content-Type", "application/vnd.android.package-archive")
		c.Set("Content-Disposition", `attachment; filename="CrestArena.apk"`)
		c.Set("Cache-Control", "no-cache")
		return c.SendFile("./static/download/crestarena.apk")
	})
	// Game art, icons and holiday pictures rarely change: let browsers keep
	// them for a week instead of downloading them on every visit.
	for _, dir := range []string{"/games", "/icons", "/holiday"} {
		app.Static(dir, "./static"+dir, fiber.Static{MaxAge: 7 * 24 * 3600})
	}
	app.Static("/", "./static")

	// SPA fallback: any other non-API path renders the app (deep links like /match/123).
	app.Use(func(c *fiber.Ctx) error {
		p := c.Path()
		if strings.HasPrefix(p, "/api") || strings.HasPrefix(p, "/ws") || strings.Contains(p[strings.LastIndex(p, "/")+1:], ".") {
			return fiber.ErrNotFound
		}
		return serve("index.html", "html")(c)
	})
}

// firebaseProject is the Firebase project behind sign-in.
func firebaseProject() string {
	if p := config.Cfg.FirebaseProjectID; p != "" {
		return p
	}
	return "betelite-crest"
}
