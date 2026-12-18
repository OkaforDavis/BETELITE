package routes

import (
	"crypto/subtle"
	"encoding/json"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/livekit/protocol/auth"

	"betelite-go/config"
	"betelite-go/db"
	"betelite-go/middleware"
	"betelite-go/services"
	"betelite-go/utils"
	"betelite-go/ws"
)

// Stream is a live broadcast hosted by a player (LiveKit room).
type Stream struct {
	ID        string    `json:"id"`
	HostID    string    `json:"hostId"`
	HostName  string    `json:"hostName"`
	Title     string    `json:"title"`
	Game      string    `json:"game"`
	MatchID   string    `json:"matchId,omitempty"`
	StartedAt time.Time `json:"startedAt"`
	appKey    string    // lets the Android app end the stream it is sending (no sign-in there)
}

var (
	streamsMu sync.RWMutex
	streams   = map[string]*Stream{}
	sweepOnce sync.Once
)

func SetupStreamRoutes(api fiber.Router, hub *ws.Hub) {
	sweepOnce.Do(func() { sweepStreams(hub) })
	api.Get("/streams", func(c *fiber.Ctx) error {
		streamsMu.RLock()
		list := make([]*Stream, 0, len(streams))
		for _, s := range streams {
			list = append(list, s)
		}
		streamsMu.RUnlock()
		return utils.SendSuccess(c, fiber.Map{"streams": list})
	})

	// Tips: free thank-yous to a host or player, sent from a cup, match or stream.
	tips := api.Group("/tips", middleware.AuthRequired(), dbRequired)
	tips.Get("/options", func(c *fiber.Ctx) error {
		var currency string
		var balance int64
		db.Pool.QueryRow(c.Context(), "SELECT COALESCE(currency,'NGN'), balance FROM users WHERE id = $1", middleware.GetUID(c)).Scan(&currency, &balance)
		return utils.SendSuccess(c, fiber.Map{"currency": currency, "balance": balance, "min": services.MinTip[currency], "max": services.MaxTip[currency],
			"daily": services.MaxTipDaily[currency], "presets": services.TipPresets[currency]})
	})
	tips.Post("/", func(c *fiber.Ctx) error {
		var req services.TipRequest
		if err := c.BodyParser(&req); err != nil {
			return utils.SendError(c, 400, "Invalid request")
		}
		if req.Context == "stream" {
			streamsMu.RLock()
			s, ok := streams[req.RefID]
			streamsMu.RUnlock()
			if !ok || s.HostID != req.To {
				return utils.SendError(c, 400, "This stream has ended")
			}
		} else if err := services.TipAllowed(c.Context(), req); err != nil {
			return fail(c, err)
		}
		res, err := services.SendTip(c.Context(), middleware.GetUID(c), req)
		if err != nil {
			return fail(c, err)
		}
		return utils.SendSuccess(c, fiber.Map{"tip": res})
	})

	// The Android app ends its screen stream (Stop in the notification, or
	// Android stopped the capture). It has no sign-in, only the stream's key.
	api.Post("/streams/:id/end-app", func(c *fiber.Ctx) error {
		var req struct {
			Key string `json:"key"`
		}
		c.BodyParser(&req)
		streamsMu.RLock()
		s, ok := streams[c.Params("id")]
		ok = ok && s.appKey != "" && subtle.ConstantTimeCompare([]byte(s.appKey), []byte(req.Key)) == 1
		streamsMu.RUnlock()
		if ok {
			endStream(hub, s.ID)
		}
		return utils.SendSuccess(c, fiber.Map{"ended": ok})
	})

	// The Android app reports how its screen stream is doing every ~30
	// seconds (encoder, size, frame rate, upload speed, phone heat). Logged so
	// lag and heat problems can be traced to the phone or the network.
	api.Post("/streams/:id/health", func(c *fiber.Ctx) error {
		var req struct {
			Key     string          `json:"key"`
			Health  json.RawMessage `json:"health"`
			Model   string          `json:"model"`
			Android int             `json:"android"`
		}
		if err := c.BodyParser(&req); err != nil || len(req.Health) > 2000 || len(req.Model) > 80 {
			return utils.SendError(c, 400, "Invalid request")
		}
		streamsMu.RLock()
		s, ok := streams[c.Params("id")]
		ok = ok && s.appKey != "" && subtle.ConstantTimeCompare([]byte(s.appKey), []byte(req.Key)) == 1
		streamsMu.RUnlock()
		if !ok {
			return utils.SendError(c, 404, "Stream not found")
		}
		log.Printf("[STREAM HEALTH] %s %q android=%d %s", s.ID, req.Model, req.Android, req.Health)
		return utils.SendSuccess(c, fiber.Map{})
	})

	st := api.Group("/streams", middleware.AuthRequired())

	st.Post("/", func(c *fiber.Ctx) error {
		var req struct {
			Title   string `json:"title"`
			Game    string `json:"game"`
			MatchID string `json:"matchId"`
		}
		c.BodyParser(&req)
		uid := middleware.GetUID(c)
		// Going live is a membership perk.
		if !services.HasPaidPlan(c.Context(), uid) && !middleware.IsAdminCtx(c) {
			return utils.SendError(c, 403, "Going live is for members. Get a plan to stream your matches.")
		}
		title := strings.TrimSpace(req.Title)
		if title == "" || len(title) > 60 {
			title = "Live match"
		}
		s := &Stream{
			ID: "stream_" + utils.GenerateBaseID(), HostID: uid, HostName: services.Username(c.Context(), uid),
			Title: title, Game: req.Game, MatchID: req.MatchID, StartedAt: time.Now(),
		}
		var replaced []string
		streamsMu.Lock()
		for id, old := range streams { // one live stream per host
			if old.HostID == uid {
				replaced = append(replaced, id)
			}
		}
		streamsMu.Unlock()
		for _, id := range replaced { // the old one really stops (viewers and the phone app)
			endStream(hub, id)
		}
		streamsMu.Lock()
		streams[s.ID] = s
		streamsMu.Unlock()
		saveStream(s)
		ws.BroadcastEvent(hub, "stream_start", s)
		return utils.SendSuccess(c, fiber.Map{"stream": s})
	})

	st.Delete("/:id", func(c *fiber.Ctx) error {
		streamsMu.RLock()
		s, ok := streams[c.Params("id")]
		ok = ok && (s.HostID == middleware.GetUID(c) || middleware.IsAdminCtx(c))
		streamsMu.RUnlock()
		if !ok {
			return utils.SendError(c, 404, "Stream not found")
		}
		// Closes the room too, so the phone app stops recording the screen.
		endStream(hub, s.ID)
		return utils.SendSuccess(c, fiber.Map{})
	})

	// LiveKit token: only the host may publish video; viewers may chat.
	st.Post("/:id/token", func(c *fiber.Ctx) error {
		if config.Cfg.LiveKitAPIKey == "" || config.Cfg.LiveKitAPISecret == "" {
			return utils.SendError(c, 503, "Streaming is not available right now")
		}
		streamsMu.RLock()
		s, ok := streams[c.Params("id")]
		streamsMu.RUnlock()
		if !ok {
			return utils.SendError(c, 404, "This stream has ended")
		}
		var req struct {
			Device string `json:"device"`
		}
		c.BodyParser(&req)
		uid := middleware.GetUID(c)
		isHost := s.HostID == uid
		// The host's Android app streams the screen itself, as a second
		// participant next to the host's web page.
		identity, appKey := uid, ""
		if isHost && req.Device == "app" {
			identity = uid + "#app"
			streamsMu.Lock()
			fresh := s.appKey == ""
			if fresh {
				s.appKey = utils.GenerateBaseID() + utils.GenerateBaseID()
			}
			appKey = s.appKey
			streamsMu.Unlock()
			if fresh {
				saveStream(s)
			}
		}
		yes, no := true, false
		grant := &auth.VideoGrant{RoomJoin: true, Room: s.ID, CanPublishData: &yes, CanPublish: &no}
		if isHost {
			grant.CanPublish = &yes
		}
		token, err := auth.NewAccessToken(config.Cfg.LiveKitAPIKey, config.Cfg.LiveKitAPISecret).
			AddGrant(grant).SetIdentity(identity).SetName(services.Username(c.Context(), uid)).SetValidFor(4 * time.Hour).ToJWT()
		if err != nil {
			return fail(c, err)
		}
		out := fiber.Map{"token": token, "isHost": isHost, "url": config.Cfg.LiveKitURL}
		if appKey != "" {
			out["appKey"] = appKey
		}
		return utils.SendSuccess(c, out)
	})
}
