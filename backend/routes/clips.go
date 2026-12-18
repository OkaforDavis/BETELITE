package routes

import (
	"io"
	"strconv"

	"github.com/gofiber/fiber/v2"

	"betelite-go/middleware"
	"betelite-go/services"
	"betelite-go/utils"
)

// SetupClipRoutes: gameplay clips (upload, feed, likes) and their admin review.
func SetupClipRoutes(api fiber.Router) {
	// Public: approved clips' video and thumbnail (a <video> tag can't send a
	// sign-in token). Pending clips are only served through the signed-in route.
	public := func(poster bool) fiber.Handler {
		return func(c *fiber.Ctx) error {
			data, ctype, key, err := services.ClipVideo(c.Context(), c.Params("id"), "", false, poster)
			if err != nil {
				return fail(c, err)
			}
			if key != "" { // in Cloudflare R2: videos stream from there (it handles byte ranges)
				c.Set("Cache-Control", "public, max-age=86400")
				return c.Redirect(services.MediaURL(key), fiber.StatusFound)
			}
			c.Set("Content-Type", ctype)
			c.Set("X-Content-Type-Options", "nosniff")
			c.Set("Cache-Control", "public, max-age=86400")
			c.Set("Accept-Ranges", "bytes")
			if start, end, ok := byteRange(c.Get("Range"), len(data)); ok {
				c.Set("Content-Range", "bytes "+strconv.Itoa(start)+"-"+strconv.Itoa(end)+"/"+strconv.Itoa(len(data)))
				return c.Status(fiber.StatusPartialContent).Send(data[start : end+1])
			}
			return c.Send(data)
		}
	}
	api.Get("/public/clips/:id/video", dbRequired, public(false))
	api.Get("/public/clips/:id/poster", dbRequired, public(true))

	cl := api.Group("/clips", middleware.AuthRequired(), dbRequired)

	cl.Get("/", func(c *fiber.Ctx) error {
		list, err := services.ClipFeed(c.Context(), middleware.GetUID(c), c.Query("sort", "new"), c.Query("game"), 40)
		if err != nil {
			return fail(c, err)
		}
		return utils.SendSuccess(c, fiber.Map{"clips": list, "reward": services.ClipReward, "weekly": services.ClipWeeklyReward})
	})
	cl.Get("/mine", func(c *fiber.Ctx) error {
		list, err := services.MyClips(c.Context(), middleware.GetUID(c))
		if err != nil {
			return fail(c, err)
		}
		return utils.SendSuccess(c, fiber.Map{"clips": list})
	})
	cl.Post("/", middleware.RateLimitOCR(), func(c *fiber.Ctx) error {
		fh, err := c.FormFile("video")
		if err != nil {
			return utils.SendError(c, 400, "Choose a video")
		}
		if fh.Size > services.ClipMaxBytes {
			return utils.SendError(c, 400, "Clips can be up to 25 MB")
		}
		read := func(name string) []byte {
			f, err := c.FormFile(name)
			if err != nil {
				return nil
			}
			r, err := f.Open()
			if err != nil {
				return nil
			}
			defer r.Close()
			b, _ := io.ReadAll(io.LimitReader(r, services.ClipMaxBytes+1))
			return b
		}
		secs, _ := strconv.Atoi(c.FormValue("seconds"))
		id, err := services.UploadClip(c.Context(), middleware.GetUID(c), services.ClipInput{
			Game: c.FormValue("game"), Title: c.FormValue("title"), Seconds: secs, Video: read("video"), Poster: read("poster"),
		})
		if err != nil {
			return fail(c, err)
		}
		return utils.SendSuccess(c, fiber.Map{"id": id})
	})
	media := func(poster bool) fiber.Handler {
		return func(c *fiber.Ctx) error {
			data, ctype, key, err := services.ClipVideo(c.Context(), c.Params("id"), middleware.GetUID(c), middleware.HasPerm(c, services.PermClips), poster)
			if err != nil {
				return fail(c, err)
			}
			if key != "" { // in Cloudflare R2: videos stream from there (it handles byte ranges)
				c.Set("Cache-Control", "private, max-age=3600")
				return c.Redirect(services.MediaURL(key), fiber.StatusFound)
			}
			c.Set("Content-Type", ctype)
			c.Set("X-Content-Type-Options", "nosniff")
			c.Set("Cache-Control", "private, max-age=3600")
			c.Set("Accept-Ranges", "bytes")
			if start, end, ok := byteRange(c.Get("Range"), len(data)); ok {
				c.Set("Content-Range", "bytes "+strconv.Itoa(start)+"-"+strconv.Itoa(end)+"/"+strconv.Itoa(len(data)))
				return c.Status(fiber.StatusPartialContent).Send(data[start : end+1])
			}
			return c.Send(data)
		}
	}
	cl.Get("/:id/video", media(false))
	cl.Get("/:id/poster", media(true))
	cl.Post("/:id/like", func(c *fiber.Ctx) error {
		liked, n, err := services.ToggleClipLike(c.Context(), c.Params("id"), middleware.GetUID(c))
		if err != nil {
			return fail(c, err)
		}
		return utils.SendSuccess(c, fiber.Map{"liked": liked, "likes": n})
	})
	cl.Delete("/:id", func(c *fiber.Ctx) error {
		if err := services.DeleteClip(c.Context(), c.Params("id"), middleware.GetUID(c), middleware.HasPerm(c, services.PermClips)); err != nil {
			return fail(c, err)
		}
		return utils.SendSuccess(c, fiber.Map{})
	})

	adm := api.Group("/admin/clips", middleware.AuthRequired(), middleware.RequirePerm(services.PermClips), dbRequired)
	adm.Get("/", func(c *fiber.Ctx) error {
		list, err := services.AdminClips(c.Context(), c.Query("status", "pending"))
		if err != nil {
			return fail(c, err)
		}
		return utils.SendSuccess(c, fiber.Map{"clips": list, "reward": services.ClipReward})
	})
	adm.Post("/:id/review", func(c *fiber.Ctx) error {
		var in struct {
			Action string `json:"action"` // approve reject feature unfeature
			Reason string `json:"reason"`
		}
		c.BodyParser(&in)
		if err := services.ReviewClip(c.Context(), middleware.GetUID(c), c.Params("id"), in.Action, in.Reason); err != nil {
			return fail(c, err)
		}
		return utils.SendSuccess(c, fiber.Map{})
	})
	adm.Post("/:id/reward", func(c *fiber.Ctx) error {
		if err := services.RewardClip(c.Context(), middleware.GetUID(c), c.Params("id")); err != nil {
			return fail(c, err)
		}
		return utils.SendSuccess(c, fiber.Map{})
	})
}
