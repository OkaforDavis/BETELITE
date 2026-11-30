package routes

import (
	"github.com/gofiber/fiber/v2"

	"betelite-go/middleware"
	"betelite-go/services"
	"betelite-go/utils"
)

// SetupTeamRoutes: saved teams for 2v2 to 5v5 matches.
func SetupTeamRoutes(api fiber.Router) {
	t := api.Group("/teams", middleware.AuthRequired(), dbRequired)

	// My teams and invites.
	t.Get("/mine", func(c *fiber.Ctx) error {
		list, err := services.MyTeams(c.Context(), middleware.GetUID(c))
		if err != nil {
			return fail(c, err)
		}
		return utils.SendSuccess(c, fiber.Map{"teams": list})
	})
	t.Post("/", func(c *fiber.Ctx) error {
		var in struct {
			Name string `json:"name"`
			Tag  string `json:"tag"`
			Game string `json:"game"`
		}
		if err := c.BodyParser(&in); err != nil {
			return utils.SendError(c, 400, "Invalid request")
		}
		team, err := services.CreateTeam(c.Context(), middleware.GetUID(c), in.Name, in.Tag, in.Game)
		if err != nil {
			return fail(c, err)
		}
		return utils.SendSuccess(c, fiber.Map{"team": team})
	})
	t.Get("/:id", func(c *fiber.Ctx) error {
		team, err := services.GetTeam(c.Context(), c.Params("id"), middleware.GetUID(c))
		if err != nil {
			return fail(c, err)
		}
		return utils.SendSuccess(c, fiber.Map{"team": team})
	})
	t.Post("/:id/invite", func(c *fiber.Ctx) error {
		var in struct {
			Who string `json:"who"`
		}
		c.BodyParser(&in)
		if err := services.InviteToTeam(c.Context(), c.Params("id"), middleware.GetUID(c), in.Who); err != nil {
			return fail(c, err)
		}
		return utils.SendSuccess(c, fiber.Map{})
	})
	t.Post("/:id/respond", func(c *fiber.Ctx) error {
		var in struct {
			Accept bool `json:"accept"`
		}
		c.BodyParser(&in)
		if err := services.RespondToInvite(c.Context(), c.Params("id"), middleware.GetUID(c), in.Accept); err != nil {
			return fail(c, err)
		}
		return utils.SendSuccess(c, fiber.Map{})
	})
	t.Post("/:id/leave", func(c *fiber.Ctx) error {
		if err := services.LeaveTeam(c.Context(), c.Params("id"), middleware.GetUID(c)); err != nil {
			return fail(c, err)
		}
		return utils.SendSuccess(c, fiber.Map{})
	})
	t.Delete("/:id/members/:uid", func(c *fiber.Ctx) error {
		if err := services.RemoveMember(c.Context(), c.Params("id"), middleware.GetUID(c), c.Params("uid")); err != nil {
			return fail(c, err)
		}
		return utils.SendSuccess(c, fiber.Map{})
	})
}
