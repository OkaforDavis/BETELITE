package routes

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"slices"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"

	"betelite-go/config"
	"betelite-go/db"
	"betelite-go/middleware"
	"betelite-go/services"
	"betelite-go/utils"
)

func SetupAdminRoutes(api fiber.Router) {
	admin := api.Group("/admin", middleware.AuthRequired(), middleware.AdminRequired(), dbRequired)
	setupAdminSupport(admin)
	setupAdminMoney(admin)
	setupAdminTools(admin)

	// ── Admins (owner only) ─────────────────────────────────────────
	owner := middleware.RequirePerm(services.PermAdmins)
	admin.Get("/admins", owner, func(c *fiber.Ctx) error {
		list, err := services.ListAdmins(c.Context())
		if err != nil {
			return fail(c, err)
		}
		logs, err := services.RecentAdminLog(c.Context(), 50)
		if err != nil {
			return fail(c, err)
		}
		return utils.SendSuccess(c, fiber.Map{"admins": list, "log": logs, "perms": services.AdminPermList,
			"withdrawalLimit": services.AdminWithdrawalLimit, "ownerId": middleware.GetUID(c)})
	})
	admin.Post("/admins", owner, func(c *fiber.Ctx) error {
		var req struct {
			Who   string   `json:"who"` // email or username
			Perms []string `json:"perms"`
		}
		if err := c.BodyParser(&req); err != nil {
			return utils.SendError(c, 400, "Invalid request")
		}
		a, err := services.SetAdmin(c.Context(), middleware.GetUID(c), req.Who, req.Perms)
		if err != nil {
			return fail(c, err)
		}
		return utils.SendSuccess(c, fiber.Map{"admin": a})
	})
	admin.Delete("/admins/:uid", owner, func(c *fiber.Ctx) error {
		if err := services.RemoveAdmin(c.Context(), middleware.GetUID(c), c.Params("uid")); err != nil {
			return fail(c, err)
		}
		return utils.SendSuccess(c, fiber.Map{})
	})

	admin.Get("/stats", func(c *fiber.Ctx) error {
		ctx := c.Context()
		var users, activeMatches, needsReview, pendingWithdrawals int
		db.Pool.QueryRow(ctx, "SELECT COUNT(*) FROM users WHERE deleted_at IS NULL").Scan(&users)
		db.Pool.QueryRow(ctx, "SELECT COUNT(*) FILTER (WHERE status IN ('ready','submitted')), COUNT(*) FILTER (WHERE status IN ('disputed','review')) FROM matches").Scan(&activeMatches, &needsReview)
		db.Pool.QueryRow(ctx, "SELECT COUNT(*) FROM withdrawals WHERE status = 'pending'").Scan(&pendingWithdrawals)
		stats := fiber.Map{"users": users, "activeMatches": activeMatches, "needsReview": needsReview, "pendingWithdrawals": pendingWithdrawals}
		if middleware.HasPerm(c, services.PermMoney) {
			// Naira and cedis are never added together: one figure per currency.
			sums := func(sql string) map[string]int64 {
				out := map[string]int64{"NGN": 0, "GHS": 0}
				rows, err := db.Pool.Query(ctx, sql)
				if err != nil {
					return out
				}
				defer rows.Close()
				for rows.Next() {
					var cur string
					var v int64
					if rows.Scan(&cur, &v) == nil {
						out[cur] += v
					}
				}
				return out
			}
			stats["walletTotal"] = sums("SELECT COALESCE(currency,'NGN'), COALESCE(SUM(balance),0) FROM users WHERE deleted_at IS NULL GROUP BY 1")
			stats["inEscrow"] = sums("SELECT COALESCE(currency,'NGN'), COALESCE(SUM(pool),0) FROM escrow WHERE status IN ('waiting','held') GROUP BY 1")
			// What CrestArena earned in the last 24 hours: hosting and bounty
			// fees, memberships (less cashback) and withdrawal fees. Refunds of
			// unfilled cups are not taken off here.
			income := sums(`SELECT COALESCE(u.currency,'NGN'), -SUM(t.amount) FROM transactions t JOIN users u ON u.id = t.user_id
				WHERE t.type IN ('cup_host_fee','bounty_fee','membership','membership_upgrade','membership_cashback')
				  AND t.created_at > NOW() - INTERVAL '1 day' GROUP BY 1`)
			for cur, v := range sums(`SELECT COALESCE(currency,'NGN'), COALESCE(SUM(fee),0) FROM withdrawals
				WHERE status = 'paid' AND created_at > NOW() - INTERVAL '1 day' GROUP BY 1`) {
				income[cur] += v
			}
			stats["feesToday"] = income
		}
		return utils.SendSuccess(c, fiber.Map{"stats": stats})
	})

	admin.Get("/transactions", middleware.RequirePerm(services.PermMoney), func(c *fiber.Ctx) error {
		rows, err := db.Pool.Query(c.Context(), `SELECT t.id, t.user_id, COALESCE(u.username,''), t.type, t.amount, COALESCE(t.ref_id,''), t.created_at
			FROM transactions t LEFT JOIN users u ON u.id = t.user_id ORDER BY t.created_at DESC LIMIT 100`)
		if err != nil {
			return fail(c, err)
		}
		defer rows.Close()
		list := []fiber.Map{}
		for rows.Next() {
			var id, amount int64
			var uid, name, typ, ref string
			var at time.Time
			if rows.Scan(&id, &uid, &name, &typ, &amount, &ref, &at) == nil {
				list = append(list, fiber.Map{"id": id, "userId": uid, "username": name, "type": typ, "amount": amount, "ref": ref, "createdAt": at})
			}
		}
		return utils.SendSuccess(c, fiber.Map{"transactions": list})
	})

	// Find users by email / username (for balance adjustments and support).
	admin.Get("/users", middleware.RequirePerm(services.PermUsers), func(c *fiber.Ctx) error {
		// Search as you type: names starting with the text come first, then
		// names, emails and game IDs containing it. Empty search lists everyone.
		raw := strings.TrimSpace(c.Query("q"))
		esc := strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(strings.ToLower(raw))
		order := map[string]string{
			"balance": "balance DESC, created_at DESC",
			"name":    "lower(username), created_at DESC",
		}[c.Query("sort")]
		if order == "" {
			order = "created_at DESC"
		}
		if raw != "" && c.Query("sort") == "" {
			order = "(lower(username) LIKE $2 || '%') DESC, " + order
		}
		offset := max(c.QueryInt("offset"), 0)
		where := `deleted_at IS NULL AND ($1 = '' OR lower(username) LIKE '%' || $2 || '%' OR lower(email) LIKE '%' || $2 || '%' OR id = $1
			OR EXISTS (SELECT 1 FROM game_profiles g WHERE g.user_id = users.id AND (lower(g.gamertag) LIKE '%' || $2 || '%' OR lower(COALESCE(g.ingame_id,'')) LIKE '%' || $2 || '%')))`
		var total int
		db.Pool.QueryRow(c.Context(), "SELECT COUNT(*) FROM users WHERE "+where, raw, esc).Scan(&total)
		rows, err := db.Pool.Query(c.Context(), `SELECT id, email, username, balance, COALESCE(currency,'NGN'), is_admin, created_at, COALESCE(avatar_url,'') FROM users
			WHERE `+where+` ORDER BY `+order+` LIMIT 30 OFFSET $3`, raw, esc, offset)
		if err != nil {
			return fail(c, err)
		}
		defer rows.Close()
		list := []fiber.Map{}
		for rows.Next() {
			var id, email, name, cur, avatar string
			var bal int64
			var isAdmin bool
			var at time.Time
			if rows.Scan(&id, &email, &name, &bal, &cur, &isAdmin, &at, &avatar) == nil {
				list = append(list, fiber.Map{"id": id, "email": email, "username": name, "balance": bal, "currency": cur, "isAdmin": isAdmin, "createdAt": at, "avatarUrl": avatar})
			}
		}
		return utils.SendSuccess(c, fiber.Map{"users": list, "total": total})
	})

	// Test payments credited as real money: find them, and take them back.
	admin.Get("/test-payments", middleware.RequirePerm(services.PermMoney), func(c *fiber.Ctx) error {
		list, err := services.FindTestDeposits(c.Context())
		if err != nil {
			return utils.SendError(c, 500, err.Error())
		}
		return utils.SendSuccess(c, fiber.Map{"deposits": list, "testKeys": services.PaystackTestKeys()})
	})
	admin.Post("/test-payments/undo", middleware.RequirePerm(services.PermMoney), func(c *fiber.Ctx) error {
		var req struct {
			References []string `json:"references"`
		}
		if err := c.BodyParser(&req); err != nil || len(req.References) == 0 || len(req.References) > 100 {
			return utils.SendError(c, 400, "Pick the payments to remove")
		}
		results := []fiber.Map{}
		for _, ref := range req.References {
			removed, short, err := services.UndoTestDeposit(c.Context(), middleware.GetUID(c), ref)
			r := fiber.Map{"reference": ref, "removed": removed, "short": short}
			if err != nil {
				r["error"] = err.Error()
			}
			results = append(results, r)
		}
		return utils.SendSuccess(c, fiber.Map{"results": results})
	})

	// Manual balance correction (always logged with the admin and reason).
	admin.Post("/balance", middleware.RequirePerm(services.PermMoney), func(c *fiber.Ctx) error {
		var req struct {
			UserID string `json:"userId"`
			Amount int64  `json:"amount"`
			Reason string `json:"reason"`
		}
		if err := c.BodyParser(&req); err != nil || req.UserID == "" || req.Amount == 0 {
			return utils.SendError(c, 400, "User, amount and reason are required")
		}
		if len(strings.TrimSpace(req.Reason)) < 5 {
			return utils.SendError(c, 400, "Give a reason (at least 5 characters)")
		}
		ctx := c.Context()
		tx, err := db.Pool.Begin(ctx)
		if err != nil {
			return fail(c, err)
		}
		defer tx.Rollback(ctx)
		meta, _ := json.Marshal(map[string]string{"admin": middleware.GetUID(c), "reason": req.Reason})
		if err := services.AdjustBalance(ctx, tx, req.UserID, req.Amount, "admin_adjustment", "admin", string(meta)); err != nil {
			return fail(c, err)
		}
		if err := tx.Commit(ctx); err != nil {
			return fail(c, err)
		}
		log.Printf("[ADMIN] %s adjusted %s by %d: %s", middleware.GetEmail(c), req.UserID, req.Amount, req.Reason)
		services.AdminLog(ctx, middleware.GetUID(c), "wallet_adjusted", req.UserID, fmt.Sprintf("%d: %s", req.Amount, req.Reason))
		return utils.SendSuccess(c, fiber.Map{})
	})

	// Remove an offensive profile photo.
	admin.Delete("/users/:id/avatar", middleware.RequirePerm(services.PermUsers), func(c *fiber.Ctx) error {
		if err := services.RemoveAvatar(c.Context(), c.Params("id")); err != nil {
			return fail(c, err)
		}
		log.Printf("[ADMIN] %s removed the profile photo of %s", middleware.GetEmail(c), c.Params("id"))
		services.Notify(c.Params("id"), "photo_removed", "Profile photo removed", "Your profile photo was removed because it broke our rules. You can upload a different one.", "/profile?section=photo", nil)
		return utils.SendSuccess(c, fiber.Map{})
	})

	// ── Disputes & reviews ──────────────────────────────────────────

	admin.Get("/matches/review", middleware.RequirePerm(services.PermDisputes), func(c *fiber.Ctx) error {
		list, err := services.MatchesNeedingAdmin(c.Context())
		if err != nil {
			return fail(c, err)
		}
		return utils.SendSuccess(c, fiber.Map{"matches": list})
	})

	// What the AI read from the submitted screenshot (for the review screen).
	admin.Get("/matches/:id/ocr", middleware.RequirePerm(services.PermDisputes), func(c *fiber.Ctx) error {
		var raw []byte
		db.Pool.QueryRow(c.Context(), "SELECT ocr_result FROM matches WHERE id = $1", c.Params("id")).Scan(&raw)
		return utils.SendSuccess(c, fiber.Map{"ocr": json.RawMessage(nonNullJSON(raw))})
	})

	admin.Post("/matches/:id/resolve", middleware.RequirePerm(services.PermDisputes), func(c *fiber.Ctx) error {
		var req struct {
			ScoreHome *int `json:"scoreHome"`
			ScoreAway *int `json:"scoreAway"`
			PensHome  *int `json:"pensHome"`
			PensAway  *int `json:"pensAway"`
		}
		if err := c.BodyParser(&req); err != nil || req.ScoreHome == nil || req.ScoreAway == nil || *req.ScoreHome < 0 || *req.ScoreAway < 0 {
			return utils.SendError(c, 400, "Enter both scores")
		}
		if err := services.AdminResolve(c.Context(), c.Params("id"), middleware.GetUID(c), *req.ScoreHome, *req.ScoreAway, req.PensHome, req.PensAway); err != nil {
			return fail(c, err)
		}
		return utils.SendSuccess(c, fiber.Map{})
	})

	// Void: 1v1 → refund both; tournament → reset for a replay.
	admin.Post("/matches/:id/void", middleware.RequirePerm(services.PermDisputes), func(c *fiber.Ctx) error {
		var req struct {
			Reason string `json:"reason"`
		}
		c.BodyParser(&req)
		if err := services.VoidMatch(c.Context(), c.Params("id"), middleware.GetUID(c), req.Reason); err != nil {
			return fail(c, err)
		}
		return utils.SendSuccess(c, fiber.Map{})
	})

	// ── Withdrawals ─────────────────────────────────────────────────

	admin.Get("/withdrawals", middleware.RequirePerm(services.PermWithdrawals), func(c *fiber.Ctx) error {
		status := c.Query("status", "pending")
		order := "w.created_at" // oldest first: the approval queue
		if status != "pending" {
			order = "w.updated_at DESC"
		}
		rows, err := db.Pool.Query(c.Context(), `SELECT w.id, w.user_id, COALESCE(u.username,''), COALESCE(u.email,''), w.amount, w.fee, w.currency,
			COALESCE(w.bank_name,''), w.account_number, COALESCE(w.account_name,''), w.status, COALESCE(w.note,''), w.created_at,
			w.provider, w.provider_status, w.provider_message, w.checked_at, w.confirmed_at, w.confirmed_via, w.updated_at
			FROM withdrawals w LEFT JOIN users u ON u.id = w.user_id WHERE w.status = $1 ORDER BY `+order+` LIMIT 100`, status)
		if err != nil {
			return fail(c, err)
		}
		defer rows.Close()
		list := []fiber.Map{}
		for rows.Next() {
			var id, uid, name, email, cur, bank, acct, acctName, st, note, provider, pStatus, pMsg, via string
			var amount, fee int64
			var at, updated time.Time
			var checked, confirmed *time.Time
			if rows.Scan(&id, &uid, &name, &email, &amount, &fee, &cur, &bank, &acct, &acctName, &st, &note, &at,
				&provider, &pStatus, &pMsg, &checked, &confirmed, &via, &updated) == nil {
				list = append(list, fiber.Map{"id": id, "userId": uid, "username": name, "email": email, "amount": amount, "fee": fee, "payout": amount - fee, "currency": cur,
					"bankName": bank, "accountNumber": acct, "accountName": acctName, "status": st, "note": note, "createdAt": at, "updatedAt": updated,
					"provider": provider, "providerStatus": pStatus, "providerMessage": pMsg, "checkedAt": checked, "confirmedAt": confirmed, "confirmedVia": via})
			}
		}
		return utils.SendSuccess(c, fiber.Map{"withdrawals": list})
	})

	// Ask Flutterwave/Paystack right now what happened to a payout.
	admin.Post("/withdrawals/:id/check", middleware.RequirePerm(services.PermWithdrawals), func(c *fiber.Ctx) error {
		r, err := services.CheckWithdrawal(c.Context(), c.Params("id"))
		if err != nil {
			return fail(c, err)
		}
		return utils.SendSuccess(c, fiber.Map{"check": r})
	})
	// Are the providers' webhooks arriving, and how many payouts are still sending?
	admin.Get("/payout-health", middleware.RequirePerm(services.PermWithdrawals), func(c *fiber.Ctx) error {
		h, err := services.GetPayoutHealth(c.Context())
		if err != nil {
			return fail(c, err)
		}
		return utils.SendSuccess(c, fiber.Map{"health": h, "flutterwave": services.FlutterwaveReady(), "paystack": services.PaystackSecret("NGN") != "" || services.PaystackSecret("GHS") != ""})
	})

	// The server's public address(es) for Flutterwave's IP whitelist.
	admin.Get("/server-ips", middleware.RequirePerm(services.PermWithdrawals), func(c *fiber.Ctx) error {
		current, list, err := services.ServerIPs(c.Context())
		if err != nil {
			return fail(c, err)
		}
		if list == nil {
			list = []services.ServerIP{}
		}
		return utils.SendSuccess(c, fiber.Map{"current": current, "ips": list, "relay": services.FlutterwaveRelay()})
	})
	admin.Post("/server-ips/:ip/added", middleware.RequirePerm(services.PermWithdrawals), func(c *fiber.Ctx) error {
		var in struct {
			Added bool `json:"added"`
		}
		c.BodyParser(&in)
		if err := services.MarkServerIPAdded(c.Context(), c.Params("ip"), in.Added); err != nil {
			return fail(c, err)
		}
		return utils.SendSuccess(c, fiber.Map{})
	})

	admin.Post("/withdrawals/:id/approve", middleware.RequirePerm(services.PermWithdrawals), func(c *fiber.Ctx) error {
		if !middleware.HasPerm(c, services.PermMoney) {
			if err := services.CheckWithdrawalLimit(c.Context(), c.Params("id")); err != nil {
				return fail(c, err)
			}
		}
		if err := services.ApproveWithdrawal(c.Context(), c.Params("id"), middleware.GetUID(c)); err != nil {
			return fail(c, err)
		}
		services.AdminLog(c.Context(), middleware.GetUID(c), "withdrawal_approved", c.Params("id"), "")
		return utils.SendSuccess(c, fiber.Map{})
	})

	// Record a withdrawal paid by hand (bank transfer) instead of through Paystack.
	admin.Post("/withdrawals/:id/mark-paid", middleware.RequirePerm(services.PermWithdrawals), func(c *fiber.Ctx) error {
		var req struct {
			Note string `json:"note"`
		}
		c.BodyParser(&req)
		if len(strings.TrimSpace(req.Note)) < 3 {
			return utils.SendError(c, 400, "Add the bank transfer reference")
		}
		if !middleware.HasPerm(c, services.PermMoney) {
			if err := services.CheckWithdrawalLimit(c.Context(), c.Params("id")); err != nil {
				return fail(c, err)
			}
		}
		services.AdminLog(c.Context(), middleware.GetUID(c), "withdrawal_marked_paid", c.Params("id"), req.Note)
		if err := services.MarkWithdrawalPaid(c.Context(), c.Params("id"), middleware.GetUID(c), req.Note); err != nil {
			return fail(c, err)
		}
		log.Printf("[ADMIN] %s marked withdrawal %s paid manually (%s)", middleware.GetEmail(c), c.Params("id"), req.Note)
		return utils.SendSuccess(c, fiber.Map{})
	})

	admin.Post("/withdrawals/:id/reject", middleware.RequirePerm(services.PermWithdrawals), func(c *fiber.Ctx) error {
		var req struct {
			Reason string `json:"reason"`
		}
		c.BodyParser(&req)
		if strings.TrimSpace(req.Reason) == "" {
			return utils.SendError(c, 400, "Give the user a reason")
		}
		if err := services.RefundWithdrawal(c.Context(), c.Params("id"), req.Reason, "pending"); err != nil {
			return fail(c, err)
		}
		services.AdminLog(c.Context(), middleware.GetUID(c), "withdrawal_rejected", c.Params("id"), req.Reason)
		return utils.SendSuccess(c, fiber.Map{})
	})

	// Give the money back for a payout that is stuck ("processing") or that the
	// bank returned after it showed as paid. Never for money that really arrived.
	admin.Post("/withdrawals/:id/refund", middleware.RequirePerm(services.PermMoney), func(c *fiber.Ctx) error {
		var req struct {
			Reason string `json:"reason"`
		}
		c.BodyParser(&req)
		if len(strings.TrimSpace(req.Reason)) < 3 {
			return utils.SendError(c, 400, "Say why (the player sees it)")
		}
		var status string
		if err := db.Pool.QueryRow(c.Context(), "SELECT status FROM withdrawals WHERE id = $1", c.Params("id")).Scan(&status); err != nil {
			return utils.SendError(c, 404, "Withdrawal not found")
		}
		var err error
		switch status {
		case "processing":
			err = services.RefundWithdrawal(c.Context(), c.Params("id"), req.Reason, "processing")
		case "paid":
			err = services.RefundReversedWithdrawal(c.Context(), c.Params("id"), req.Reason)
		default:
			return utils.SendError(c, 409, "Only sending or paid withdrawals can be refunded here")
		}
		if err != nil {
			return fail(c, err)
		}
		log.Printf("[ADMIN] %s refunded withdrawal %s (%s): %s", middleware.GetEmail(c), c.Params("id"), status, req.Reason)
		return utils.SendSuccess(c, fiber.Map{})
	})

	// ── Tournaments ─────────────────────────────────────────────────

	admin.Post("/tournaments", middleware.RequirePerm(services.PermCups), func(c *fiber.Ctx) error {
		var req struct {
			Name       string                  `json:"name"`
			Game       string                  `json:"game"`
			Format     string                  `json:"format"` // knockout | league | swiss
			Icon       string                  `json:"icon"`
			EntryFee   int64                   `json:"entryFee"` // only when staking is enabled
			Currency   string                  `json:"currency"` // entry fee currency
			MaxPlayers int                     `json:"maxPlayers"`
			Prizes     services.FixedPrizes    `json:"prizes"`     // fixed prizes per currency, minor units
			PrizeSplit []float64               `json:"prizeSplit"` // paid-entry tournaments only
			RoundHours int                     `json:"roundHours"`
			EarlyHours int                     `json:"earlyHours"` // members-only sign-up window
			EarlyTier  string                  `json:"earlyTier"`  // "pro" (any plan) or "elite"
			FreeSeats  *int                    `json:"freeSeats"`  // max free-plan seats; default 25%
			Settings   *services.MatchSettings `json:"settings"`   // room settings (CODM)
			StartsAt   *time.Time              `json:"startsAt"`   // when it starts (required for Free-for-All)
			Checkin    bool                    `json:"checkin"`    // scheduled bracket/league cups: players check in before the start
			TeamSize   int                     `json:"teamSize"`   // team cups: 2 = 2v2 ... (prizes are per player)
			MVPPrizes  services.FixedPrizes    `json:"mvpPrizes"`  // team cups: what the MVP gets instead of their share
		}
		if err := c.BodyParser(&req); err != nil {
			return utils.SendError(c, 400, "Invalid request")
		}
		req.Name = strings.TrimSpace(req.Name)
		if req.Name == "" || services.GameByID(req.Game) == nil {
			return utils.SendError(c, 400, "Name and a supported game are required")
		}
		switch req.Format {
		case "league", "swiss", "ffa":
		default:
			req.Format = "knockout"
		}
		if g := services.GameByID(req.Game); !g.HasFormat(req.Format) {
			return utils.SendError(c, 400, g.Short+" tournaments can't use that format")
		}
		if req.Format == "ffa" {
			s, err := services.CheckFFA(req.Game, req.MaxPlayers, req.Settings, req.StartsAt)
			if err != nil {
				return fail(c, err)
			}
			req.Settings = s
		} else {
			size := ""
			if req.TeamSize > 1 {
				size = fmt.Sprintf("%dv%d", req.TeamSize, req.TeamSize)
			}
			s, err := services.CleanSettings(req.Game, req.Settings, size)
			if err != nil {
				return fail(c, err)
			}
			req.Settings = s
			// Optional for bracket and league cups: shown on the cup and used
			// for the 15-minute reminder. The admin still starts the cup.
			if req.StartsAt != nil && (req.StartsAt.Before(time.Now().Add(-time.Minute)) || req.StartsAt.After(time.Now().Add(30*24*time.Hour))) {
				return utils.SendError(c, 400, "Pick a start time in the next 30 days")
			}
		}
		if req.Currency != "GHS" {
			req.Currency = "NGN"
		}
		if req.TeamSize <= 1 {
			req.TeamSize, req.MVPPrizes = 1, nil
		} else {
			if !slices.Contains(services.TeamSizesFor(req.Game), req.TeamSize) {
				return utils.SendError(c, 400, fmt.Sprintf("%s has no %dv%d", services.GameByID(req.Game).Short, req.TeamSize, req.TeamSize))
			}
			if req.Format == "ffa" {
				return utils.SendError(c, 400, "Team cups are played as matches between teams, not Free-for-All")
			}
			if req.EntryFee != 0 {
				return utils.SendError(c, 400, "Team cups are free to enter")
			}
		}
		if req.MaxPlayers < 2 || req.MaxPlayers > 64 {
			return utils.SendError(c, 400, "Players must be between 2 and 64")
		}
		if req.Format == "league" && req.MaxPlayers > 20 {
			return utils.SendError(c, 400, "Leagues are limited to 20 players (everyone plays everyone)")
		}
		if req.Format == "swiss" && (req.MaxPlayers < 4 || req.MaxPlayers%2 == 1) {
			return utils.SendError(c, 400, "Swiss tournaments need an even number of players (4 or more)")
		}
		if req.RoundHours <= 0 {
			req.RoundHours = 24
		}
		if req.EarlyHours < 0 || req.EarlyHours > 72 {
			return utils.SendError(c, 400, "Early sign-up must be between 0 and 72 hours")
		}
		if req.EntryFee < 0 {
			return utils.SendError(c, 400, "Amounts can't be negative")
		}
		if req.EarlyTier != "elite" {
			req.EarlyTier = "pro"
		}
		// Free-plan seats are capped (25% by default) so each tournament is
		// mostly members; the free route always keeps at least one seat.
		freeSeats := req.MaxPlayers / 4
		if req.FreeSeats != nil {
			freeSeats = *req.FreeSeats
		}
		if req.TeamSize > 1 {
			freeSeats = req.MaxPlayers // seat caps are for solo cups; every team player uses an entry
		}
		if freeSeats < 1 || freeSeats > req.MaxPlayers {
			return utils.SendError(c, 400, "Free seats must be between 1 and the number of players")
		}
		if !config.Cfg.StakingEnabled {
			req.EntryFee = 0
		}

		var prizesJSON, splitJSON, mvpJSON any
		if req.EntryFee == 0 {
			// Prize tournament: fixed prizes in both currencies, paid by us.
			places := req.Prizes.Places()
			if places == 0 || len(req.Prizes["GHS"]) != places || len(req.Prizes["NGN"]) != places {
				return utils.SendError(c, 400, "Set the prizes in both cedis and naira, one amount per paid place")
			}
			for _, list := range req.Prizes {
				for _, p := range list {
					if p <= 0 {
						return utils.SendError(c, 400, "Every paid place needs a prize above zero")
					}
				}
			}
			if places > req.MaxPlayers {
				return utils.SendError(c, 400, "More paid places than players")
			}
			if req.Format == "knockout" && places > 3 {
				return utils.SendError(c, 400, "Knockouts can pay up to 3 places (the 3rd-place match decides 3rd). Use Swiss or League to pay more.")
			}
			b, _ := json.Marshal(map[string][]int64{"GHS": req.Prizes["GHS"], "NGN": req.Prizes["NGN"]})
			prizesJSON = string(b)
			if len(req.MVPPrizes) > 0 {
				for _, cur := range []string{"GHS", "NGN"} {
					m := req.MVPPrizes[cur]
					if len(m) != 1 || m[0] < req.Prizes[cur][0] {
						return utils.SendError(c, 400, "Set one MVP prize in both cedis and naira, at least the 1st-place share")
					}
				}
				b, _ := json.Marshal(map[string][]int64{"GHS": req.MVPPrizes["GHS"], "NGN": req.MVPPrizes["NGN"]})
				mvpJSON = string(b)
			}
		} else {
			if len(req.PrizeSplit) == 0 {
				req.PrizeSplit = services.DefaultSplit(req.Format)
				if len(req.PrizeSplit) > req.MaxPlayers {
					req.PrizeSplit = req.PrizeSplit[:req.MaxPlayers]
				}
			}
			var total float64
			for _, p := range req.PrizeSplit {
				if p < 0 {
					return utils.SendError(c, 400, "Prize percentages can't be negative")
				}
				total += p
			}
			if total > 100 || len(req.PrizeSplit) > req.MaxPlayers {
				return utils.SendError(c, 400, "Prize split must add up to 100% or less and not exceed the number of players")
			}
			b, _ := json.Marshal(req.PrizeSplit)
			splitJSON = string(b)
		}

		var membersUntil any
		if req.EarlyHours > 0 {
			membersUntil = time.Now().Add(time.Duration(req.EarlyHours) * time.Hour)
		}
		ctx := c.Context()
		id := utils.GenerateTournamentID()
		_, err := db.Pool.Exec(ctx, `INSERT INTO tournaments (id, name, game, mode, format, icon, entry_fee, currency, max_players, prize_pool, prize_split, prizes, round_hours, members_only_until, created_by, status, early_tier, free_seats, settings, starts_at, team_size, mvp_prizes, checkin)
			VALUES ($1,$2,$3,$4,$4,$5,$6,$7,$8,0,$9::jsonb,$10::jsonb,$11,$12,$13,'open',$14,$15,$16::jsonb,$17,$18,$19::jsonb,$20)`,
			id, req.Name, req.Game, req.Format, req.Icon, req.EntryFee, req.Currency, req.MaxPlayers, splitJSON, prizesJSON, req.RoundHours, membersUntil, middleware.GetUID(c),
			req.EarlyTier, freeSeats, services.SettingsJSON(req.Settings), req.StartsAt, req.TeamSize, mvpJSON, req.Checkin && req.StartsAt != nil && req.Format != "ffa")
		if err != nil {
			return fail(c, err)
		}
		log.Printf("[ADMIN] tournament %s created: %s %s fee=%d players=%d prizes=%v", id, req.Format, req.Game, req.EntryFee, req.MaxPlayers, req.Prizes)
		if req.EntryFee == 0 && req.EarlyHours > 0 {
			go announceEarlySignup(id, req.Name, req.EarlyTier)
		}
		return utils.SendSuccess(c, fiber.Map{"tournamentId": id})
	})

	// Team cups: pick the winning team's MVP (paid the MVP prize instead of their share).
	admin.Post("/tournaments/:id/mvp", middleware.RequirePerm(services.PermCups), func(c *fiber.Ctx) error {
		var in struct {
			UserID string `json:"userId"`
		}
		c.BodyParser(&in)
		if err := services.SetCupMVP(c.Context(), middleware.GetUID(c), c.Params("id"), in.UserID); err != nil {
			return fail(c, err)
		}
		return utils.SendSuccess(c, fiber.Map{})
	})

	// Cancel an open tournament: entries, and a host's pool and fee, are refunded.
	admin.Delete("/tournaments/:id", middleware.RequirePerm(services.PermCups), func(c *fiber.Ctx) error {
		if err := services.CancelTournament(c.Context(), c.Params("id"), middleware.GetUID(c), "Cancelled by an admin."); err != nil {
			return fail(c, err)
		}
		return utils.SendSuccess(c, fiber.Map{})
	})

	// Test the OCR on a screenshot without touching any match.
	admin.Post("/ocr-test", middleware.RequirePerm(services.PermDisputes), func(c *fiber.Ctx) error {
		game := services.GameByID(c.FormValue("game"))
		if game == nil {
			return utils.SendError(c, 400, "Choose a game")
		}
		fh, err := c.FormFile("image")
		if err != nil {
			return utils.SendError(c, 400, "Attach a screenshot")
		}
		f, err := fh.Open()
		if err != nil {
			return fail(c, err)
		}
		img, _ := io.ReadAll(io.LimitReader(f, services.MaxScreenshotLen))
		f.Close()
		var expected []services.ExpectedPlayer
		for _, n := range []string{c.FormValue("player1"), c.FormValue("player2")} {
			if n = strings.TrimSpace(n); n != "" {
				expected = append(expected, services.ExpectedPlayer{Gamertag: n})
			}
		}
		res, err := services.AnalyzeScreenshot(c.Context(), img, game, expected)
		if err != nil {
			return utils.SendError(c, 502, fmt.Sprintf("OCR failed: %v", err))
		}
		verdict := "accepted"
		switch {
		case !res.IsVersusHuman:
			verdict = "rejected: not a player-vs-player match"
		case !res.IsResultScreen:
			verdict = "rejected: not a final result screen"
		case res.Confidence < services.MinOCRConfidence:
			verdict = "rejected: low confidence"
		case len(expected) == 2:
			if _, _, err := services.MatchPlayers(res, expected[0], expected[1]); err != nil {
				verdict = "rejected: " + err.Error()
			}
		}
		return utils.SendSuccess(c, fiber.Map{"ocr": res, "verdict": verdict})
	})
}

func nonNullJSON(b []byte) []byte {
	if len(b) == 0 {
		return []byte("null")
	}
	return b
}

// startOfWeek returns Monday 00:00 UTC of the current week.
func startOfWeek() time.Time {
	now := time.Now().UTC()
	wd := int(now.Weekday())
	if wd == 0 {
		wd = 7
	}
	return time.Date(now.Year(), now.Month(), now.Day()-(wd-1), 0, 0, 0, 0, time.UTC)
}

// announceEarlySignup tells current members a tournament is open to them first.
func announceEarlySignup(tid, name, earlyTier string) {
	ctx := context.Background()
	rows, err := db.Pool.Query(ctx, "SELECT DISTINCT user_id FROM memberships WHERE starts_at <= NOW() AND ends_at > NOW() AND ($1 <> 'elite' OR tier = 'elite')", earlyTier)
	if err != nil {
		return
	}
	var ids []string
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	rows.Close()
	for _, id := range ids {
		services.Notify(id, "tournament_new", "Early sign-up: "+name, "Members can join before everyone else. Grab your spot.", "/tournaments/"+tid, map[string]any{"tournamentId": tid})
	}
}
