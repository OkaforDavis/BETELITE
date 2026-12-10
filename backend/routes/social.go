package routes

import (
	"github.com/gofiber/fiber/v2"

	"betelite-go/middleware"
	"betelite-go/services"
	"betelite-go/utils"
)

// SetupSocialRoutes: cup chat rooms, direct messages, blocks and online status.
func SetupSocialRoutes(api fiber.Router) {
	auth := []fiber.Handler{middleware.AuthRequired(), dbRequired}

	// Which of these players have the app open (green dots).
	api.Post("/presence", append(auth, func(c *fiber.Ctx) error {
		var in struct {
			IDs []string `json:"ids"`
		}
		c.BodyParser(&in)
		return utils.SendSuccess(c, fiber.Map{"online": services.OnlineAmong(in.IDs)})
	})...)

	// A player's public profile (tap any name or photo).
	api.Get("/players/:id", append(auth, func(c *fiber.Ctx) error {
		id := c.Params("id")
		p, err := services.LoadPublicPlayer(c.Context(), id, services.Hub != nil && services.Hub.IsOnline(id))
		if err != nil {
			return fail(c, err)
		}
		return utils.SendSuccess(c, fiber.Map{"player": p, "me": id == middleware.GetUID(c)})
	})...)

	// "X players online now" (Home).
	api.Get("/online-count", append(auth, func(c *fiber.Ctx) error {
		return utils.SendSuccess(c, fiber.Map{"count": services.OnlinePlayers()})
	})...)

	// A test notification to my own phone (Profile → notification setup).
	// Android app installs register here (FCM token, or a backup-connection key).
	api.Post("/notifications/device", append(auth, func(c *fiber.Ctx) error {
		var req struct {
			Kind  string `json:"kind"`
			Token string `json:"token"`
		}
		if err := c.BodyParser(&req); err != nil {
			return utils.SendError(c, 400, "Invalid request")
		}
		key, err := services.RegisterDevice(c.Context(), middleware.GetUID(c), req.Kind, req.Token)
		if err != nil {
			return fail(c, err)
		}
		return utils.SendSuccess(c, fiber.Map{"key": key})
	})...)
	// Buttons on Android app notifications (reply, "I'm ready"). Signed by the
	// install's private key, so they work with the website closed.
	api.Post("/device/act", func(c *fiber.Ctx) error {
		var req struct {
			Key    string `json:"key"`
			Action string `json:"action"`
			URL    string `json:"url"`
			Text   string `json:"text"`
		}
		if err := c.BodyParser(&req); err != nil {
			return utils.SendError(c, 400, "Invalid request")
		}
		if err := services.DeviceAct(c.Context(), req.Key, req.Action, req.URL, req.Text); err != nil {
			return fail(c, err)
		}
		return utils.SendSuccess(c, fiber.Map{})
	})
	api.Post("/notifications/device/remove", append(auth, func(c *fiber.Ctx) error {
		var req struct {
			Token string `json:"token"`
		}
		c.BodyParser(&req)
		services.RemoveDevice(c.Context(), middleware.GetUID(c), req.Token)
		return utils.SendSuccess(c, fiber.Map{})
	})...)

	api.Post("/notifications/test", append(auth, func(c *fiber.Ctx) error {
		uid := middleware.GetUID(c)
		devices := services.PushDevices(c.Context(), uid)
		if devices > 0 {
			go services.SendTestPush(uid, middleware.HasPerm(c, services.PermUsers) || middleware.IsOwner(c))
		}
		return utils.SendSuccess(c, fiber.Map{"devices": devices})
	})...)

	api.Get("/tournaments/:id/chat", append(auth, func(c *fiber.Ctx) error {
		chat, err := services.GetCupChat(c.Context(), c.Params("id"), middleware.GetUID(c), middleware.HasPerm(c, services.PermCups))
		if err != nil {
			return fail(c, err)
		}
		return utils.SendSuccess(c, fiber.Map{"chat": chat})
	})...)
	api.Post("/tournaments/:id/chat", append(auth, func(c *fiber.Ctx) error {
		var in struct {
			Text string `json:"text"`
		}
		c.BodyParser(&in)
		m, err := services.SendCupChat(c.Context(), c.Params("id"), middleware.GetUID(c), middleware.HasPerm(c, services.PermCups), in.Text)
		if err != nil {
			return fail(c, err)
		}
		return utils.SendSuccess(c, fiber.Map{"message": m})
	})...)

	dm := api.Group("/dm", auth...)
	dm.Get("/", func(c *fiber.Ctx) error {
		list, unread, err := services.Conversations(c.Context(), middleware.GetUID(c))
		if err != nil {
			return fail(c, err)
		}
		return utils.SendSuccess(c, fiber.Map{"conversations": list, "unread": unread})
	})
	dm.Get("/:uid", func(c *fiber.Ctx) error {
		t, err := services.GetThread(c.Context(), middleware.GetUID(c), c.Params("uid"))
		if err != nil {
			return fail(c, err)
		}
		return utils.SendSuccess(c, fiber.Map{"thread": t})
	})
	dm.Post("/:uid", func(c *fiber.Ctx) error {
		var in struct {
			Text string `json:"text"`
		}
		c.BodyParser(&in)
		m, err := services.SendDM(c.Context(), middleware.GetUID(c), c.Params("uid"), in.Text)
		if err != nil {
			return fail(c, err)
		}
		return utils.SendSuccess(c, fiber.Map{"message": m})
	})
	dm.Post("/:uid/block", func(c *fiber.Ctx) error {
		var in struct {
			Block bool `json:"block"`
		}
		c.BodyParser(&in)
		if err := services.SetBlock(c.Context(), middleware.GetUID(c), c.Params("uid"), in.Block); err != nil {
			return fail(c, err)
		}
		return utils.SendSuccess(c, fiber.Map{})
	})
}
