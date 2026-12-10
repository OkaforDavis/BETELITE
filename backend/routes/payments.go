package routes

import (
	"context"
	"crypto/hmac"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"regexp"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"

	"betelite-go/config"
	"betelite-go/db"
	"betelite-go/middleware"
	"betelite-go/services"
	"betelite-go/utils"
)

// Wallet limits in minor units (kobo / pesewas).
var (
	minDeposit    = map[string]int64{"NGN": 100_00, "GHS": 10_00}
	maxDeposit    = map[string]int64{"NGN": 1_000_000_00, "GHS": 50_000_00}
	minWithdrawal = map[string]int64{"NGN": 500_00, "GHS": 5_00}
)

var accountNumberRe = regexp.MustCompile(`^[0-9]{6,20}$`)

func SetupPaymentRoutes(api fiber.Router) {
	// Public: geo hint for picking a currency at sign-up.
	api.Get("/payments/geo", func(c *fiber.Ctx) error {
		country, currency := requestCountry(c)
		return utils.SendSuccess(c, fiber.Map{"currency": currency, "country": country, "payCurrencies": services.PayCurrencies()})
	})

	// Paystack webhook (HMAC-signed) and Flutterwave webhook (secret hash).
	api.Post("/payments/webhook", paystackWebhook)
	api.Post("/payments/flutterwave/webhook", flutterwaveWebhook)
	// Paystack "transfer approval" URL: set it in the Paystack dashboard
	// (Settings → Preferences → Transfer approval) to
	// https://crestarena.com/api/payments/paystack/approve. Paystack asks before
	// every transfer; 200 approves, 400 refuses. Must answer within seconds.
	api.Post("/payments/paystack/approve", paystackApprove)

	wallet := api.Group("/wallet", middleware.AuthRequired(), dbRequired)

	wallet.Get("/", func(c *fiber.Ctx) error {
		uid := middleware.GetUID(c)
		var balance, held int64
		var currency string
		ctx := c.Context()
		if err := db.Pool.QueryRow(ctx, "SELECT balance, COALESCE(currency,'NGN') FROM users WHERE id = $1", uid).Scan(&balance, &currency); err != nil {
			return fail(c, err)
		}
		db.Pool.QueryRow(ctx, `SELECT COALESCE(SUM(amount),0) FROM escrow WHERE status IN ('waiting','held') AND (creator_id = $1 OR acceptor_id = $1)`, uid).Scan(&held)
		feeRule := services.CollectionFees[currency]
		if list := services.ProvidersFor(currency); len(list) > 0 {
			feeRule = services.FeeRuleFor(list[0], currency)
		}
		_, detected := requestCountry(c)
		freeLeft, _ := services.FreeWithdrawalsLeft(ctx, db.Pool, uid)
		return utils.SendSuccess(c, fiber.Map{
			"freeWithdrawals": freeLeft, "freeWithdrawalsMax": services.EliteFreeWithdrawals,
			"balance": balance, "inPlay": held, "currency": currency,
			"limits":           fiber.Map{"minDeposit": minDeposit[currency], "maxDeposit": maxDeposit[currency], "minWithdrawal": minWithdrawal[currency]},
			"feeRule":          feeRule,
			"payCurrencies":    services.PayCurrencies(),
			"detectedCurrency": detected,
			"payoutProvider":   services.PayoutProvider(currency),
		})
	})

	// Preview a top-up: what the player pays (in payCurrency) for amount to reach
	// the wallet, including the exchange margin and the provider's fee.
	wallet.Get("/quote", func(c *fiber.Ctx) error {
		var currency string
		db.Pool.QueryRow(c.Context(), "SELECT COALESCE(currency,'NGN') FROM users WHERE id = $1", middleware.GetUID(c)).Scan(&currency)
		q, err := depositQuote(c, int64(c.QueryInt("amount")), currency, c.Query("payCurrency"))
		if err != nil {
			return fail(c, err)
		}
		return utils.SendSuccess(c, q)
	})

	// Start a deposit. The wallet is credited only after Paystack confirms it.
	wallet.Post("/deposit", func(c *fiber.Ctx) error {
		var req struct {
			Amount      int64  `json:"amount"`
			PayCurrency string `json:"payCurrency"` // optional: pay in another currency (e.g. naira into a cedi wallet)
		}
		if err := c.BodyParser(&req); err != nil {
			return utils.SendError(c, 400, "Invalid request")
		}
		uid, email := middleware.GetUID(c), middleware.GetEmail(c)
		ctx := c.Context()
		if err := services.RequireMoneyAccess(ctx, uid); err != nil {
			return fail(c, err)
		}
		if email == "" {
			return utils.SendError(c, 400, "Add an email address to your account to make deposits")
		}
		var currency string
		db.Pool.QueryRow(ctx, "SELECT COALESCE(currency,'NGN') FROM users WHERE id = $1", uid).Scan(&currency)
		if req.Amount < minDeposit[currency] || req.Amount > maxDeposit[currency] {
			return utils.SendError(c, 400, fmt.Sprintf("Deposits must be between %s and %s",
				services.FormatMoney(minDeposit[currency], currency), services.FormatMoney(maxDeposit[currency], currency)))
		}
		checkout, err := startDeposit(c, uid, email, req.Amount, currency, req.PayCurrency, "")
		if err != nil {
			return fail(c, err)
		}
		return utils.SendSuccess(c, checkout)
	})

	// Called by the app after checkout; safe to call repeatedly.
	wallet.Post("/deposit/verify", func(c *fiber.Ctx) error {
		var req struct {
			Reference string `json:"reference"`
		}
		if err := c.BodyParser(&req); err != nil || req.Reference == "" {
			return utils.SendError(c, 400, "Missing reference")
		}
		var owner string
		db.Pool.QueryRow(c.Context(), "SELECT user_id FROM deposits WHERE reference = $1", req.Reference).Scan(&owner)
		if owner != middleware.GetUID(c) {
			return utils.SendError(c, 404, "Deposit not found")
		}
		status, err := services.CreditDeposit(c.Context(), req.Reference)
		if err != nil {
			return fail(c, err)
		}
		return utils.SendSuccess(c, fiber.Map{"status": status})
	})

	wallet.Get("/banks", func(c *fiber.Ctx) error {
		var currency string
		db.Pool.QueryRow(c.Context(), "SELECT COALESCE(currency,'NGN') FROM users WHERE id = $1", middleware.GetUID(c)).Scan(&currency)
		provider := services.PayoutProvider(currency)
		var banks []services.Bank
		var err error
		if provider == services.ProviderFlutterwave {
			banks, err = services.FlutterwaveBanks(c.Context(), currency)
		} else {
			banks, err = services.PaystackBanks(c.Context(), currency)
		}
		if err != nil {
			return fail(c, err)
		}
		return utils.SendSuccess(c, fiber.Map{"banks": banks, "provider": provider})
	})

	// Look up the account holder's name before withdrawing (Nigeria).
	wallet.Post("/resolve", func(c *fiber.Ctx) error {
		var req struct {
			AccountNumber string `json:"accountNumber"`
			BankCode      string `json:"bankCode"`
		}
		if err := c.BodyParser(&req); err != nil || !accountNumberRe.MatchString(req.AccountNumber) || req.BankCode == "" {
			return utils.SendError(c, 400, "Enter a valid account number and bank")
		}
		name, err := resolveAccount(c, services.PayoutProvider("NGN"), req.AccountNumber, req.BankCode)
		if err != nil {
			return utils.SendError(c, 400, "We couldn't find that account. Check the number and bank.")
		}
		return utils.SendSuccess(c, fiber.Map{"accountName": name})
	})

	// Request a withdrawal. Money is held immediately; an admin approves the payout.
	wallet.Post("/withdraw", func(c *fiber.Ctx) error {
		var req struct {
			Amount        int64  `json:"amount"`
			BankCode      string `json:"bankCode"`
			BankName      string `json:"bankName"`
			BankType      string `json:"bankType"`
			AccountNumber string `json:"accountNumber"`
			AccountName   string `json:"accountName"`
			// FeeOnTop: Amount is what the player receives and the fee is added
			// on top. Older app versions (still open during an update) send the
			// total instead, with the fee taken out of it.
			FeeOnTop bool `json:"feeOnTop"`
		}
		if err := c.BodyParser(&req); err != nil {
			return utils.SendError(c, 400, "Invalid request")
		}
		uid := middleware.GetUID(c)
		ctx := c.Context()
		if err := services.RequireMoneyAccess(ctx, uid); err != nil {
			return fail(c, err)
		}
		if !accountNumberRe.MatchString(req.AccountNumber) || req.BankCode == "" {
			return utils.SendError(c, 400, "Enter a valid account number and bank")
		}
		var currency string
		db.Pool.QueryRow(ctx, "SELECT COALESCE(currency,'NGN') FROM users WHERE id = $1", uid).Scan(&currency)
		if req.Amount < minWithdrawal[currency] {
			return utils.SendError(c, 400, "The minimum withdrawal is "+services.FormatMoney(minWithdrawal[currency], currency))
		}
		provider := services.PayoutProvider(currency)
		if currency == "NGN" {
			name, err := resolveAccount(c, provider, req.AccountNumber, req.BankCode)
			if err != nil {
				return utils.SendError(c, 400, "We couldn't verify that bank account")
			}
			req.AccountName = name
		}
		if strings.TrimSpace(req.AccountName) == "" {
			return utils.SendError(c, 400, "Enter the account holder's name")
		}

		// The player gets exactly what they asked for: the provider's transfer
		// fee is added on top, unless they're on Elite with free withdrawals
		// left (then CrestArena pays it).
		fee := services.TransferFeeFor(provider, req.Amount, currency, req.BankType)

		id := "wd_" + utils.GenerateBaseID()
		tx, err := db.Pool.Begin(ctx)
		if err != nil {
			return fail(c, err)
		}
		defer tx.Rollback(ctx)
		// Lock the player so two quick withdrawals can't both use the last free one.
		if _, err := tx.Exec(ctx, "SELECT 1 FROM users WHERE id = $1 FOR UPDATE", uid); err != nil {
			return fail(c, err)
		}
		var waived int64
		if left, err := services.FreeWithdrawalsLeft(ctx, tx, uid); err != nil {
			return fail(c, err)
		} else if left > 0 {
			waived, fee = fee, 0
		}
		// total is what leaves the wallet; total - fee is what is sent.
		total := req.Amount
		if req.FeeOnTop {
			total = req.Amount + fee
		} else if req.Amount <= fee {
			return utils.SendError(c, 400, "The amount must be more than the transfer fee of "+services.FormatMoney(fee, currency))
		}
		if err := services.AdjustBalance(ctx, tx, uid, -total, "withdrawal_hold", id); err != nil {
			if errors.Is(err, services.ErrInsufficientFunds) {
				if fee > 0 {
					return utils.SendError(c, 400, "You need "+services.FormatMoney(total, currency)+" in your wallet for this (including the "+services.FormatMoney(fee, currency)+" transfer fee)")
				}
				return utils.SendError(c, 400, "Insufficient balance")
			}
			return fail(c, err)
		}
		_, err = tx.Exec(ctx, `INSERT INTO withdrawals (id, user_id, amount, currency, bank_code, bank_name, account_number, account_name, note, fee, provider, fee_waived)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`, id, uid, total, currency, req.BankCode, req.BankName, req.AccountNumber, req.AccountName, req.BankType, fee, provider, waived)
		if err != nil {
			return fail(c, err)
		}
		if err := tx.Commit(ctx); err != nil {
			return fail(c, err)
		}
		if limit := config.Cfg.AutoPayoutLimit[currency]; limit > 0 && total <= limit {
			// Small withdrawals go out by themselves; admins hear only if it fails.
			services.Background(func() { services.AutoApproveWithdrawal(context.Background(), id, total, currency) })
		} else {
			services.NotifyAdminsAt(ctx, services.PermWithdrawals, "Withdrawal request", fmt.Sprintf("Send %s to %s (%s). Waiting for approval.",
				services.FormatMoney(total-fee, currency), req.AccountName, req.BankName), services.AdminLink("withdrawals", id, "pending"))
		}
		return utils.SendSuccess(c, fiber.Map{"withdrawalId": id, "fee": fee, "feeWaived": waived, "payout": total - fee, "total": total})
	})

	wallet.Get("/withdrawals", func(c *fiber.Ctx) error {
		rows, err := db.Pool.Query(c.Context(), `SELECT id, amount, currency, COALESCE(bank_name,''), account_number, status, created_at
			FROM withdrawals WHERE user_id = $1 ORDER BY created_at DESC LIMIT 20`, middleware.GetUID(c))
		if err != nil {
			return fail(c, err)
		}
		defer rows.Close()
		list := []fiber.Map{}
		for rows.Next() {
			var id, cur, bank, acct, status string
			var amount int64
			var at time.Time
			if rows.Scan(&id, &amount, &cur, &bank, &acct, &status, &at) == nil {
				if len(acct) > 4 {
					acct = "••••" + acct[len(acct)-4:]
				}
				list = append(list, fiber.Map{"id": id, "amount": amount, "currency": cur, "bankName": bank, "account": acct, "status": status, "createdAt": at})
			}
		}
		return utils.SendSuccess(c, fiber.Map{"withdrawals": list})
	})
}

// paystackApprove approves a transfer only when it matches a withdrawal we
// are sending right now. Paystack's request is signed like a webhook when
// a signature is present; the database check is what really protects us.
func paystackApprove(c *fiber.Ctx) error {
	body := c.Body()
	if sig := c.Get("x-paystack-signature"); sig != "" && !paystackSigned(body, sig) {
		log.Printf("[PAYMENTS] transfer approval: bad signature")
		return c.Status(400).JSON(fiber.Map{"status": false, "message": "bad signature"})
	}
	var req struct {
		Reference string `json:"reference"`
		Amount    int64  `json:"amount"`
		Currency  string `json:"currency"`
		Recipient struct {
			Details struct {
				AccountNumber string `json:"account_number"`
			} `json:"details"`
		} `json:"recipient"`
		Data *struct { // some payloads wrap the transfer in "data"
			Reference string `json:"reference"`
			Amount    int64  `json:"amount"`
			Currency  string `json:"currency"`
			Recipient struct {
				Details struct {
					AccountNumber string `json:"account_number"`
				} `json:"details"`
			} `json:"recipient"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &req); err != nil || db.Pool == nil {
		return c.Status(400).JSON(fiber.Map{"status": false, "message": "bad request"})
	}
	ref, amount, cur, acct := req.Reference, req.Amount, req.Currency, req.Recipient.Details.AccountNumber
	if ref == "" && req.Data != nil {
		ref, amount, cur, acct = req.Data.Reference, req.Data.Amount, req.Data.Currency, req.Data.Recipient.Details.AccountNumber
	}
	if err := services.ApproveTransferRequest(c.Context(), ref, amount, cur, acct); err != nil {
		log.Printf("[PAYMENTS] transfer approval REFUSED %s: %v", ref, err)
		return c.Status(400).JSON(fiber.Map{"status": false, "message": "not an expected transfer"})
	}
	log.Printf("[PAYMENTS] transfer approval ok %s", ref)
	return c.Status(200).JSON(fiber.Map{"status": true})
}

// paystackSigned checks Paystack's HMAC-SHA512 signature with either business key.
func paystackSigned(body []byte, sig string) bool {
	for _, key := range []string{config.Cfg.PaystackSecretKey, config.Cfg.PaystackSecretKeyGH} {
		if key == "" {
			continue
		}
		mac := hmac.New(sha512.New, []byte(key))
		mac.Write(body)
		if hmac.Equal([]byte(hex.EncodeToString(mac.Sum(nil))), []byte(sig)) {
			return true
		}
	}
	return false
}

func paystackWebhook(c *fiber.Ctx) error {
	body := c.Body()
	if !paystackSigned(body, c.Get("x-paystack-signature")) {
		return c.SendStatus(401)
	}

	var ev struct {
		Event string `json:"event"`
		Data  struct {
			Reference string `json:"reference"`
			Reason    string `json:"reason"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &ev); err != nil {
		return c.SendStatus(400)
	}
	if db.Pool == nil {
		return c.SendStatus(503)
	}
	ctx := context.Background()
	services.NoteWebhook(ctx, services.ProviderPaystack, ev.Event)

	switch ev.Event {
	case "charge.success":
		if _, err := services.CreditDeposit(ctx, ev.Data.Reference); err != nil {
			log.Printf("[PAYMENTS] webhook credit %s: %v", ev.Data.Reference, err)
			return c.SendStatus(500) // Paystack retries
		}
	case "transfer.success", "transfer.failed", "transfer.reversed":
		outcome := map[string]string{"transfer.success": "paid", "transfer.failed": "failed", "transfer.reversed": "reversed"}[ev.Event]
		status := strings.ToUpper(strings.TrimPrefix(ev.Event, "transfer."))
		if err := services.SettleWithdrawal(ctx, ev.Data.Reference, outcome, status, ev.Data.Reason, "webhook"); err != nil {
			log.Printf("[PAYMENTS] settle withdrawal %s: %v", ev.Data.Reference, err)
			return c.SendStatus(500) // Paystack retries
		}
	}
	return c.SendStatus(200)
}

// reversalReason is what the player reads when their bank sent a payout back.
// appURL is the public base URL used for Paystack redirects.
func appURL(c *fiber.Ctx) string {
	if config.Cfg.AppURL != "" {
		return strings.TrimRight(config.Cfg.AppURL, "/")
	}
	return c.BaseURL()
}

// startDeposit records a pending deposit and opens a checkout with the first
// working provider (Flutterwave, then Paystack). amount is what the wallet gets,
// in the wallet currency; the player may pay in another currency (payCurrency)
// at the day's rate plus the FX margin, and always covers the provider's fee.
// A purpose such as "membership:pro" is acted on once the payment is confirmed.
func startDeposit(c *fiber.Ctx, uid, email string, amount int64, currency, payCurrency, purpose string) (fiber.Map, error) {
	ctx := c.Context()
	if payCurrency == "" {
		payCurrency = currency
	}
	providers := services.ProvidersFor(payCurrency)
	if len(providers) == 0 {
		return nil, &services.UserError{Status: 400, Msg: "Payments in " + payCurrency + " aren't available yet"}
	}
	payAmount, rate, err := services.PayAmount(ctx, amount, currency, payCurrency)
	if err != nil {
		return nil, err
	}
	name := services.Username(ctx, uid)
	var lastErr error
	for _, provider := range providers {
		ref := "dep_" + utils.GenerateBaseID()
		charged := services.GrossUpFor(provider, payAmount, payCurrency)
		if _, err := db.Pool.Exec(ctx, `INSERT INTO deposits (reference, user_id, amount, currency, purpose, charged, provider, pay_currency)
			VALUES ($1,$2,$3,$4,NULLIF($5,''),$6,$7,NULLIF($8,$4))`, ref, uid, amount, currency, purpose, charged, provider, payCurrency); err != nil {
			return nil, err
		}
		redirect := appURL(c) + "/?deposit=" + ref
		out := fiber.Map{
			"provider": provider, "reference": ref, "email": email,
			"amount": amount, "currency": currency, "payCurrency": payCurrency, "payAmount": payAmount,
			"fee": charged - payAmount, "charged": charged, "rate": rate,
		}
		if provider == services.ProviderFlutterwave {
			link, err := services.FlutterwaveInit(ctx, email, name, charged, payCurrency, ref, uid, redirect)
			if err == nil {
				out["authorizationUrl"] = link
				return out, nil
			}
			lastErr = err
		} else {
			authURL, accessCode, err := services.PaystackInit(ctx, email, charged, payCurrency, ref, uid, redirect)
			if err == nil {
				publicKey := config.Cfg.PaystackPublicKey
				if payCurrency == "GHS" && config.Cfg.PaystackPublicKeyGH != "" {
					publicKey = config.Cfg.PaystackPublicKeyGH
				}
				out["authorizationUrl"], out["accessCode"], out["publicKey"] = authURL, accessCode, publicKey
				return out, nil
			}
			lastErr = err
		}
		// This provider failed to open a checkout: drop the attempt and try the next one.
		log.Printf("[PAYMENTS] %s checkout failed for %s: %v", provider, ref, lastErr)
		db.Pool.Exec(ctx, "UPDATE deposits SET status = 'failed', gateway_status = 'init_failed' WHERE reference = $1", ref)
	}
	return nil, lastErr
}

// depositQuote previews a payment: what the player pays (in payCurrency) for
// amount to reach the wallet, with the provider's fee and the rate used.
func depositQuote(c *fiber.Ctx, amount int64, currency, payCurrency string) (fiber.Map, error) {
	if payCurrency == "" {
		payCurrency = currency
	}
	providers := services.ProvidersFor(payCurrency)
	if len(providers) == 0 {
		return nil, &services.UserError{Status: 400, Msg: "Payments in " + payCurrency + " aren't available yet"}
	}
	payAmount, rate, err := services.PayAmount(c.Context(), amount, currency, payCurrency)
	if err != nil {
		return nil, err
	}
	charged := services.GrossUpFor(providers[0], payAmount, payCurrency)
	return fiber.Map{"amount": amount, "currency": currency, "payCurrency": payCurrency, "payAmount": payAmount,
		"fee": charged - payAmount, "charged": charged, "rate": rate, "provider": providers[0]}, nil
}

// resolveAccount looks up a Nigerian account holder's name with the payout provider.
func resolveAccount(c *fiber.Ctx, provider, accountNumber, bankCode string) (string, error) {
	if provider == services.ProviderFlutterwave {
		return services.FlutterwaveResolve(c.Context(), accountNumber, bankCode)
	}
	return services.PaystackResolve(c.Context(), accountNumber, bankCode)
}

// requestCountry finds where a request comes from: Cloudflare's CF-IPCountry
// header when the site is proxied through Cloudflare, else an IP lookup.
func requestCountry(c *fiber.Ctx) (string, string) {
	country := strings.ToUpper(strings.TrimSpace(c.Get("CF-IPCountry")))
	if country == "" || country == "XX" || country == "T1" {
		geo, _ := services.DetectCurrency(c.IP())
		return geo.CountryCode, geo.Currency
	}
	return country, services.CurrencyForCountry(country)
}

// flutterwaveWebhook handles Flutterwave events. Flutterwave sends the secret
// hash set in its dashboard in the verif-hash header.
func flutterwaveWebhook(c *fiber.Ctx) error {
	hash := config.Cfg.FlutterwaveWebhookHash
	if hash == "" || !hmac.Equal([]byte(c.Get("verif-hash")), []byte(hash)) {
		return c.SendStatus(401)
	}
	var ev struct {
		Event string `json:"event"`
		Data  struct {
			TxRef           string  `json:"tx_ref"`
			Reference       string  `json:"reference"`
			Status          string  `json:"status"`
			CompleteMessage string  `json:"complete_message"`
			Amount          float64 `json:"amount"`
			Currency        string  `json:"currency"`
		} `json:"data"`
	}
	if err := json.Unmarshal(c.Body(), &ev); err != nil {
		return c.SendStatus(400)
	}
	if db.Pool == nil {
		return c.SendStatus(503)
	}
	ctx := context.Background()
	services.NoteWebhook(ctx, services.ProviderFlutterwave, ev.Event)
	switch ev.Event {
	case "charge.completed":
		// Re-check with Flutterwave. If Flutterwave refuses or can't be reached,
		// use this message: it is signed with our secret hash.
		_, err := services.CreditDeposit(ctx, ev.Data.TxRef)
		if services.FlutterwaveBlocked(err) {
			_, err = services.CreditDepositFromWebhook(ctx, ev.Data.TxRef, ev.Data.Status, ev.Data.Amount, ev.Data.Currency)
		}
		if err != nil {
			log.Printf("[PAYMENTS] flutterwave webhook credit %s: %v", ev.Data.TxRef, err)
			var ue *services.UserError
			if errors.As(err, &ue) && ue.Status == 404 {
				break // not one of our checkouts
			}
			return c.SendStatus(500)
		}
	case "transfer.completed":
		// Re-check with Flutterwave rather than trusting the body alone.
		if _, err := services.CheckWithdrawalFromWebhook(ctx, ev.Data.Reference); err != nil {
			var ue *services.UserError
			if errors.As(err, &ue) && ue.Status == 404 {
				break // not one of our withdrawals
			}
			// Flutterwave can't be reached from here: the webhook is signed
			// with our secret hash, so use its answer.
			log.Printf("[PAYMENTS] flutterwave transfer %s re-check: %v (using webhook)", ev.Data.Reference, err)
			outcome := map[string]string{"SUCCESSFUL": "paid", "FAILED": "failed"}[strings.ToUpper(ev.Data.Status)]
			if outcome != "" {
				if err := services.SettleWithdrawal(ctx, ev.Data.Reference, outcome, strings.ToUpper(ev.Data.Status), ev.Data.CompleteMessage, "webhook"); err != nil {
					log.Printf("[PAYMENTS] settle withdrawal %s: %v", ev.Data.Reference, err)
					return c.SendStatus(500)
				}
			}
		}
	}
	return c.SendStatus(200)
}

// feeRuleFor is the collection fee of the first provider for a currency.
func feeRuleFor(currency string) services.FeeRule {
	if list := services.ProvidersFor(currency); len(list) > 0 {
		return services.FeeRuleFor(list[0], currency)
	}
	return services.CollectionFees[currency]
}
