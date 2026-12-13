package routes

import (
	"github.com/gofiber/fiber/v2"

	"betelite-go/middleware"
	"betelite-go/services"
	"betelite-go/utils"
)

// SetupCommunityRoutes: game communities (chat, who's online, squad posts,
// announcements) and their moderation.
func SetupCommunityRoutes(api fiber.Router) {
	g := api.Group("/communities", middleware.AuthRequired(), dbRequired)
	uid := middleware.GetUID
	// Admins with the users power moderate every community and pick mods.
	admin := func(c *fiber.Ctx) bool { return middleware.IsOwner(c) || middleware.HasPerm(c, services.PermUsers) }

	g.Get("/", func(c *fiber.Ctx) error {
		list, err := services.Communities(c.Context(), uid(c))
		if err != nil {
			return fail(c, err)
		}
		return utils.SendSuccess(c, fiber.Map{"communities": list})
	})
	g.Get("/:game", func(c *fiber.Ctx) error {
		v, err := services.GetCommunity(c.Context(), c.Params("game"), uid(c), admin(c))
		if err != nil {
			return fail(c, err)
		}
		return utils.SendSuccess(c, fiber.Map{"community": v})
	})
	g.Post("/:game/join", func(c *fiber.Ctx) error {
		var in struct {
			Join *bool `json:"join"`
		}
		c.BodyParser(&in)
		if err := services.JoinCommunity(c.Context(), c.Params("game"), uid(c), in.Join == nil || *in.Join); err != nil {
			return fail(c, err)
		}
		return utils.SendSuccess(c, fiber.Map{})
	})
	g.Get("/:game/online", func(c *fiber.Ctx) error {
		list, err := services.CommunityOnline(c.Context(), c.Params("game"))
		if err != nil {
			return fail(c, err)
		}
		return utils.SendSuccess(c, fiber.Map{"online": list})
	})

	g.Post("/:game/messages", func(c *fiber.Ctx) error {
		var in struct {
			Text    string `json:"text"`
			ReplyTo string `json:"replyTo"`
		}
		c.BodyParser(&in)
		m, err := services.SendCommunityMessage(c.Context(), c.Params("game"), uid(c), in.Text, in.ReplyTo)
		if err != nil {
			return fail(c, err)
		}
		return utils.SendSuccess(c, fiber.Map{"message": m})
	})
	g.Delete("/:game/messages/:id", func(c *fiber.Ctx) error {
		if err := services.DeleteCommunityMessage(c.Context(), c.Params("game"), c.Params("id"), uid(c), admin(c)); err != nil {
			return fail(c, err)
		}
		return utils.SendSuccess(c, fiber.Map{})
	})
	g.Post("/:game/messages/:id/report", func(c *fiber.Ctx) error {
		var in struct {
			Reason string `json:"reason"`
		}
		c.BodyParser(&in)
		if err := services.ReportCommunityMessage(c.Context(), c.Params("game"), c.Params("id"), uid(c), in.Reason); err != nil {
			return fail(c, err)
		}
		return utils.SendSuccess(c, fiber.Map{})
	})
	g.Post("/:game/mute", func(c *fiber.Ctx) error {
		var in struct {
			UserID string `json:"userId"`
			Hours  int    `json:"hours"`
		}
		c.BodyParser(&in)
		if err := services.MuteInCommunity(c.Context(), c.Params("game"), uid(c), in.UserID, in.Hours, admin(c)); err != nil {
			return fail(c, err)
		}
		return utils.SendSuccess(c, fiber.Map{})
	})
	g.Post("/:game/mods", func(c *fiber.Ctx) error {
		if !admin(c) {
			return utils.SendError(c, 403, "Only admins can choose moderators")
		}
		var in struct {
			UserID string `json:"userId"`
			On     bool   `json:"on"`
		}
		c.BodyParser(&in)
		if err := services.SetCommunityMod(c.Context(), c.Params("game"), uid(c), in.UserID, in.On); err != nil {
			return fail(c, err)
		}
		return utils.SendSuccess(c, fiber.Map{})
	})

	g.Get("/:game/posts", func(c *fiber.Ctx) error {
		list, err := services.SquadPosts(c.Context(), c.Params("game"))
		if err != nil {
			return fail(c, err)
		}
		return utils.SendSuccess(c, fiber.Map{"posts": list})
	})
	g.Post("/:game/posts", func(c *fiber.Ctx) error {
		var in services.NewCommunityPost
		if err := c.BodyParser(&in); err != nil {
			return utils.SendError(c, 400, "Invalid request")
		}
		p, err := services.CreateCommunityPost(c.Context(), c.Params("game"), uid(c), admin(c), in)
		if err != nil {
			return fail(c, err)
		}
		return utils.SendSuccess(c, fiber.Map{"post": p})
	})
	g.Post("/:game/posts/:id/join", func(c *fiber.Ctx) error {
		var in struct {
			In *bool `json:"in"`
		}
		c.BodyParser(&in)
		full, err := services.JoinSquad(c.Context(), c.Params("game"), c.Params("id"), uid(c), in.In == nil || *in.In)
		if err != nil {
			return fail(c, err)
		}
		return utils.SendSuccess(c, fiber.Map{"full": full})
	})
	g.Delete("/:game/posts/:id", func(c *fiber.Ctx) error {
		if err := services.CloseCommunityPost(c.Context(), c.Params("game"), c.Params("id"), uid(c), admin(c)); err != nil {
			return fail(c, err)
		}
		return utils.SendSuccess(c, fiber.Map{})
	})
}
