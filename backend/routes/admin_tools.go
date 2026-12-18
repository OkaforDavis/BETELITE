package routes

import (
	"sort"
	"strconv"

	"github.com/gofiber/fiber/v2"

	"betelite-go/config"
	"betelite-go/middleware"
	"betelite-go/services"
	"betelite-go/utils"
)

// setupAdminTools: who's online, player pages, restrictions, edits,
// messages, cup controls and the owner's on/off switches.
func setupAdminTools(admin fiber.Router) {
	users := middleware.RequirePerm(services.PermUsers)
	cups := middleware.RequirePerm(services.PermCups)
	owner := middleware.RequirePerm(services.PermAdmins)
	money := middleware.RequirePerm(services.PermMoney)

	// Everyone with the app open right now.
	admin.Get("/online", users, func(c *fiber.Ctx) error {
		list := []services.OnlineEntryView{}
		if services.Hub != nil {
			entries := services.Hub.Online()
			ids := make([]string, 0, len(entries))
			for _, e := range entries {
				ids = append(ids, e.UID)
			}
			names := services.PlayerNames(c.Context(), ids)
			for _, e := range entries {
				n := names[e.UID]
				list = append(list, services.OnlineEntryView{OnlineEntry: e, Username: n[0], Country: n[1]})
			}
		}
		sort.Slice(list, func(i, j int) bool { return list[i].Since.Before(list[j].Since) })
		watch, _ := services.WatchList(c.Context(), middleware.GetUID(c))
		return utils.SendSuccess(c, fiber.Map{"online": list, "count": len(list), "watch": watch})
	})

	// Watch list: alert me when this player comes online.
	admin.Post("/users/:id/watch", users, func(c *fiber.Ctx) error {
		var in struct {
			On bool `json:"on"`
		}
		c.BodyParser(&in)
		if err := services.SetWatch(c.Context(), middleware.GetUID(c), c.Params("id"), in.On); err != nil {
			return fail(c, err)
		}
		return utils.SendSuccess(c, fiber.Map{"watching": in.On})
	})

	// One player's full page.
	admin.Get("/users/:id", users, func(c *fiber.Ctx) error {
		uid := c.Params("id")
		online := services.Hub != nil && services.Hub.IsOnline(uid)
		p, err := services.LoadPlayerPage(c.Context(), uid, middleware.HasPerm(c, services.PermMoney), middleware.HasPerm(c, services.PermWithdrawals), online)
		if err != nil {
			return fail(c, err)
		}
		return utils.SendSuccess(c, fiber.Map{"player": p, "watching": services.IsWatching(c.Context(), middleware.GetUID(c), uid)})
	})

	admin.Post("/users/:id/restrict", users, func(c *fiber.Ctx) error {
		var in struct {
			Action string `json:"action"` // ban unban suspend unsuspend mute unmute
			Amount int    `json:"amount"` // days (suspend) or hours (mute)
			Reason string `json:"reason"`
		}
		if err := c.BodyParser(&in); err != nil {
			return utils.SendError(c, 400, "Invalid request")
		}
		if err := services.SetRestriction(c.Context(), middleware.GetUID(c), c.Params("id"), in.Action, in.Amount, in.Reason); err != nil {
			return fail(c, err)
		}
		return utils.SendSuccess(c, fiber.Map{})
	})
	admin.Post("/users/:id/signout", users, func(c *fiber.Ctx) error {
		if err := services.RevokeSessions(c.Context(), middleware.GetUID(c), c.Params("id")); err != nil {
			return fail(c, err)
		}
		return utils.SendSuccess(c, fiber.Map{})
	})
	admin.Post("/users/:id/edit", users, func(c *fiber.Ctx) error {
		var in services.PlayerEdit
		if err := c.BodyParser(&in); err != nil {
			return utils.SendError(c, 400, "Invalid request")
		}
		if err := services.EditPlayer(c.Context(), middleware.GetUID(c), c.Params("id"), in); err != nil {
			return fail(c, err)
		}
		return utils.SendSuccess(c, fiber.Map{})
	})
	// Email verification is automatic (the player taps the link); this is only for when it fails.
	admin.Post("/users/:id/verify-email", users, func(c *fiber.Ctx) error {
		if err := middleware.SetEmailVerified(c.Context(), c.Params("id")); err != nil {
			return utils.SendError(c, 400, "Couldn't verify: "+err.Error())
		}
		services.AdminLog(c.Context(), middleware.GetUID(c), "email_verified", c.Params("id"), "")
		return utils.SendSuccess(c, fiber.Map{})
	})
	admin.Post("/users/:id/membership", money, func(c *fiber.Ctx) error {
		var in struct {
			Tier string `json:"tier"`
			Days int    `json:"days"`
		}
		c.BodyParser(&in)
		if err := services.GrantMembership(c.Context(), middleware.GetUID(c), c.Params("id"), in.Tier, in.Days); err != nil {
			return fail(c, err)
		}
		return utils.SendSuccess(c, fiber.Map{})
	})
	admin.Post("/users/:id/message", middleware.RequirePerm(services.PermSupport), func(c *fiber.Ctx) error {
		var in struct {
			Title string `json:"title"`
			Body  string `json:"body"`
		}
		c.BodyParser(&in)
		if err := services.MessagePlayer(c.Context(), middleware.GetUID(c), c.Params("id"), in.Title, in.Body); err != nil {
			return fail(c, err)
		}
		return utils.SendSuccess(c, fiber.Map{})
	})
	admin.Post("/users/:id/notes", users, func(c *fiber.Ctx) error {
		var in struct {
			Body string `json:"body"`
		}
		c.BodyParser(&in)
		if err := services.AddAdminNote(c.Context(), middleware.GetUID(c), c.Params("id"), in.Body); err != nil {
			return fail(c, err)
		}
		return utils.SendSuccess(c, fiber.Map{})
	})

	// Message everyone, or one country (owner only).
	admin.Post("/broadcast", owner, func(c *fiber.Ctx) error {
		var in struct {
			Country string `json:"country"` // "", NG, GH
			Title   string `json:"title"`
			Body    string `json:"body"`
			URL     string `json:"url"`
		}
		c.BodyParser(&in)
		n, err := services.Broadcast(c.Context(), middleware.GetUID(c), in.Country, in.Title, in.Body, in.URL)
		if err != nil {
			return fail(c, err)
		}
		return utils.SendSuccess(c, fiber.Map{"sent": n})
	})

	// Cup controls.
	admin.Post("/tournaments/:id/start", cups, func(c *fiber.Ctx) error {
		name, err := services.ForceStartCup(c.Context(), middleware.GetUID(c), c.Params("id"))
		if err != nil {
			return fail(c, err)
		}
		go notifyTournamentStart(c.Params("id"), name)
		return utils.SendSuccess(c, fiber.Map{})
	})
	admin.Post("/tournaments/:id/remove", cups, func(c *fiber.Ctx) error {
		var in struct {
			UserID string `json:"userId"`
			Reason string `json:"reason"`
		}
		c.BodyParser(&in)
		if err := services.RemoveCupPlayer(c.Context(), middleware.GetUID(c), c.Params("id"), in.UserID, in.Reason); err != nil {
			return fail(c, err)
		}
		return utils.SendSuccess(c, fiber.Map{})
	})
	admin.Post("/tournaments/:id/replace", cups, func(c *fiber.Ctx) error {
		var in struct {
			UserID string `json:"userId"`
			With   string `json:"with"` // username or user ID of the new player
			Reason string `json:"reason"`
		}
		c.BodyParser(&in)
		name, err := services.ReplaceCupPlayer(c.Context(), middleware.GetUID(c), c.Params("id"), in.UserID, in.With, in.Reason)
		if err != nil {
			return fail(c, err)
		}
		return utils.SendSuccess(c, fiber.Map{"username": name})
	})
	// Team cups: swap a player inside a team, or make another player captain.
	admin.Post("/tournaments/:id/team/swap", cups, func(c *fiber.Ctx) error {
		var in struct {
			UserID string `json:"userId"`
			With   string `json:"with"`
			Reason string `json:"reason"`
		}
		c.BodyParser(&in)
		name, err := services.SwapTeamPlayer(c.Context(), middleware.GetUID(c), true, c.Params("id"), in.UserID, in.With, in.Reason)
		if err != nil {
			return fail(c, err)
		}
		return utils.SendSuccess(c, fiber.Map{"username": name})
	})
	admin.Post("/tournaments/:id/team/captain", cups, func(c *fiber.Ctx) error {
		var in struct {
			UserID string `json:"userId"`
			Reason string `json:"reason"`
		}
		c.BodyParser(&in)
		name, err := services.ChangeTeamCaptain(c.Context(), middleware.GetUID(c), c.Params("id"), in.UserID, in.Reason)
		if err != nil {
			return fail(c, err)
		}
		return utils.SendSuccess(c, fiber.Map{"username": name})
	})
	admin.Post("/tournaments/:id/prizes", cups, func(c *fiber.Ctx) error {
		var in services.FixedPrizes
		if err := c.BodyParser(&in); err != nil {
			return utils.SendError(c, 400, "Invalid request")
		}
		if err := services.EditCupPrizes(c.Context(), middleware.GetUID(c), c.Params("id"), in); err != nil {
			return fail(c, err)
		}
		return utils.SendSuccess(c, fiber.Map{})
	})

	// The owner's on/off switches.
	admin.Get("/settings", owner, func(c *fiber.Ctx) error {
		out := fiber.Map{}
		for _, k := range services.AppSwitchKeys {
			if k == "notice" {
				out[k] = services.FlagText(c.Context(), k)
				continue
			}
			def := true
			switch k {
			case "bounty_enabled":
				def = config.Cfg.BountyEnabled
			case "host_cups_enabled":
				def = config.Cfg.HostCupsEnabled
			}
			out[k] = services.FlagOn(c.Context(), k, def)
		}
		return utils.SendSuccess(c, fiber.Map{"settings": out})
	})
	admin.Post("/settings", owner, func(c *fiber.Ctx) error {
		var in map[string]any
		if err := c.BodyParser(&in); err != nil {
			return utils.SendError(c, 400, "Invalid request")
		}
		for k, v := range in {
			val := ""
			switch t := v.(type) {
			case bool:
				val = strconv.FormatBool(t)
			case string:
				val = t
			default:
				return utils.SendError(c, 400, "Invalid value for "+k)
			}
			if err := services.SetAppSetting(c.Context(), middleware.GetUID(c), k, val); err != nil {
				return fail(c, err)
			}
		}
		return utils.SendSuccess(c, fiber.Map{})
	})
}
