package services

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"betelite-go/db"
)

// Payout confirmation. Flutterwave and Paystack report a transfer's result by
// webhook, but a webhook can be missing (not set up in the dashboard) or lost
// (e.g. during an update). So the server also asks the provider itself about
// every payout still "sending", and settles it the same way the webhook would.

// PayoutCheck is what the provider says about one payout.
type PayoutCheck struct {
	Status          string     `json:"status"`          // our status after the check
	ProviderStatus  string     `json:"providerStatus"`  // e.g. SUCCESSFUL, PENDING, FAILED
	ProviderMessage string     `json:"providerMessage"` // the provider's own words
	CheckedAt       *time.Time `json:"checkedAt"`
	ConfirmedAt     *time.Time `json:"confirmedAt"`
	ConfirmedVia    string     `json:"confirmedVia"` // webhook, check or admin
}

// outcome of a provider status: paid, failed, reversed or pending.
func payoutOutcome(provider, status string) string {
	s := strings.ToLower(status)
	switch provider {
	case ProviderFlutterwave:
		switch s {
		case "successful", "success":
			return "paid"
		case "failed":
			return "failed"
		}
	default: // Paystack
		switch s {
		case "success":
			return "paid"
		case "failed", "abandoned", "rejected", "blocked":
			return "failed"
		case "reversed":
			return "reversed"
		}
	}
	return "pending"
}

// NoteWebhook records that a provider's webhook reached us (Admin shows it).
func NoteWebhook(ctx context.Context, provider, event string) {
	if db.Pool == nil {
		return
	}
	db.Pool.Exec(ctx, `INSERT INTO webhook_seen (provider, last_event, count) VALUES ($1, $2, 1)
		ON CONFLICT (provider) DO UPDATE SET last_at = NOW(), last_event = $2, count = webhook_seen.count + 1`, provider, event)
}

// SettleWithdrawal applies a provider's final answer to a payout that is
// being sent: paid, failed (money back to the wallet) or reversed. via says
// who told us ("webhook" or "check"). Safe to call twice: only the first
// call changes anything and sends notifications.
func SettleWithdrawal(ctx context.Context, id, outcome, providerStatus, message, via string) error {
	switch outcome {
	case "paid":
		var uid, cur, name, bank string
		var amount int64
		err := db.Pool.QueryRow(ctx, `UPDATE withdrawals SET status = 'paid', provider_status = $2, provider_message = $3,
			confirmed_at = NOW(), confirmed_via = $4, updated_at = NOW()
			WHERE id = $1 AND status = 'processing' RETURNING user_id, amount - fee, currency, COALESCE(account_name,''), COALESCE(bank_name,'')`,
			id, providerStatus, message, via).Scan(&uid, &amount, &cur, &name, &bank)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil // already settled
		}
		if err != nil {
			return err
		}
		Notify(uid, "withdrawal", "Withdrawal sent", FormatMoney(amount, cur)+" has been sent to your account.", "/wallet", nil)
		alertPayoutAdmins(ctx, "Payout confirmed ✓", fmt.Sprintf("%s to %s (%s) arrived. Confirmed by the payment provider.", FormatMoney(amount, cur), name, bank), AdminLink("withdrawals", id, "paid"))
	case "failed", "reversed":
		var status string
		var amount int64
		var cur, name string
		if err := db.Pool.QueryRow(ctx, "SELECT status, amount - fee, currency, COALESCE(account_name,'') FROM withdrawals WHERE id = $1", id).
			Scan(&status, &amount, &cur, &name); err != nil {
			return err
		}
		reason := "The transfer failed"
		if message != "" {
			reason += ": " + message
		}
		var err error
		if outcome == "reversed" {
			err = RefundReversedWithdrawal(ctx, id, reversalReasonText(message))
		} else {
			err = RefundWithdrawal(ctx, id, reason+".", "processing")
		}
		if err != nil {
			return err
		}
		db.Pool.Exec(ctx, "UPDATE withdrawals SET provider_status = $2, provider_message = $3, confirmed_at = NOW(), confirmed_via = $4 WHERE id = $1",
			id, providerStatus, message, via)
		if status == "processing" || (outcome == "reversed" && status == "paid") {
			alertPayoutAdmins(ctx, "Payout failed, money returned", fmt.Sprintf("%s to %s did not go through (%s). The player has the money back in their wallet.",
				FormatMoney(amount, cur), name, firstNonEmpty(message, providerStatus)), AdminLink("withdrawals", id, map[bool]string{true: "reversed", false: "failed"}[outcome == "reversed"]))
		}
	}
	return nil
}

func reversalReasonText(msg string) string {
	r := "Your bank sent the transfer back. Check the account number and name, or try another bank."
	if m := strings.TrimSpace(msg); m != "" {
		r += " (" + m + ")"
	}
	return r
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}

// askProvider returns the provider's status and message for one transfer.
func askProvider(ctx context.Context, provider, currency, id, transferCode string) (string, string, error) {
	if provider == ProviderFlutterwave {
		if transferCode == "" || transferCode == "0" {
			return "", "", userErr(409, "This transfer has no Flutterwave ID (the server stopped while sending). Look up reference %s on the Flutterwave dashboard.", id)
		}
		var d struct {
			Status          string `json:"status"`
			CompleteMessage string `json:"complete_message"`
		}
		if err := flutterwave(ctx, "GET", "/transfers/"+transferCode, nil, &d); err != nil {
			return "", "", err
		}
		return strings.ToUpper(d.Status), d.CompleteMessage, nil
	}
	// Paystack looks transfers up by our reference.
	var d struct {
		Status   string `json:"status"`
		Reason   string `json:"reason"`
		Failures any    `json:"failures"`
	}
	if err := paystack(ctx, currency, "GET", "/transfer/verify/"+id, nil, &d); err != nil {
		return "", "", err
	}
	msg := ""
	if f, ok := d.Failures.(map[string]any); ok {
		msg, _ = f["reason"].(string)
	}
	return strings.ToUpper(d.Status), msg, nil
}

// CheckWithdrawal asks the provider what happened to a payout and settles it
// when the answer is final. Used by the background check and "Check now".
func CheckWithdrawal(ctx context.Context, id string) (*PayoutCheck, error) {
	return checkWithdrawal(ctx, id, "check")
}

// CheckWithdrawalFromWebhook re-checks a payout the provider's webhook told
// us about (the webhook body is never trusted on its own for money).
func CheckWithdrawalFromWebhook(ctx context.Context, id string) (*PayoutCheck, error) {
	return checkWithdrawal(ctx, id, "webhook")
}

func checkWithdrawal(ctx context.Context, id, via string) (*PayoutCheck, error) {
	var provider, currency, status, code string
	err := db.Pool.QueryRow(ctx, "SELECT provider, currency, status, COALESCE(transfer_code,'') FROM withdrawals WHERE id = $1", id).
		Scan(&provider, &currency, &status, &code)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, userErr(404, "Withdrawal not found")
	}
	if err != nil {
		return nil, err
	}
	if status == "processing" || status == "paid" {
		pStatus, msg, err := askProvider(ctx, provider, currency, id, code)
		db.Pool.Exec(ctx, "UPDATE withdrawals SET checked_at = NOW() WHERE id = $1", id)
		if err != nil {
			var ue *UserError
			if errors.As(err, &ue) && ue.Status == 409 {
				return nil, err
			}
			return nil, userErr(502, "Couldn't reach %s right now: %v. Try again in a minute.", capitalize(provider), err)
		}
		db.Pool.Exec(ctx, "UPDATE withdrawals SET provider_status = $2, provider_message = $3 WHERE id = $1", id, pStatus, msg)
		switch out := payoutOutcome(provider, pStatus); {
		case status == "processing" && out != "pending":
			if err := SettleWithdrawal(ctx, id, out, pStatus, msg, via); err != nil {
				return nil, err
			}
		case status == "paid" && out == "reversed":
			if err := SettleWithdrawal(ctx, id, out, pStatus, msg, via); err != nil {
				return nil, err
			}
		}
	}
	return withdrawalCheck(ctx, id)
}

func withdrawalCheck(ctx context.Context, id string) (*PayoutCheck, error) {
	r := &PayoutCheck{}
	err := db.Pool.QueryRow(ctx, "SELECT status, provider_status, provider_message, checked_at, confirmed_at, confirmed_via FROM withdrawals WHERE id = $1", id).
		Scan(&r.Status, &r.ProviderStatus, &r.ProviderMessage, &r.CheckedAt, &r.ConfirmedAt, &r.ConfirmedVia)
	return r, err
}

var (
	payoutCheckMu   sync.Mutex
	payoutCheckLast time.Time
	slowAlerted     sync.Map
)

// checkSendingWithdrawals runs from automation (every minute) but does its
// work every 3 minutes: payouts still sending are checked with the provider,
// often while new and less often as they get older.
func checkSendingWithdrawals(ctx context.Context) {
	payoutCheckMu.Lock()
	if time.Since(payoutCheckLast) < 3*time.Minute {
		payoutCheckMu.Unlock()
		return
	}
	payoutCheckLast = time.Now()
	payoutCheckMu.Unlock()

	rows, err := db.Pool.Query(ctx, `SELECT id, updated_at FROM withdrawals
		WHERE status = 'processing' AND COALESCE(transfer_code,'') NOT IN ('', '0') AND updated_at < NOW() - INTERVAL '2 minutes'
		AND (checked_at IS NULL OR checked_at < NOW() - CASE WHEN updated_at > NOW() - INTERVAL '1 hour' THEN INTERVAL '3 minutes' ELSE INTERVAL '30 minutes' END)
		ORDER BY checked_at NULLS FIRST LIMIT 20`)
	if err != nil {
		return
	}
	type item struct {
		id string
		at time.Time
	}
	var list []item
	for rows.Next() {
		var it item
		if rows.Scan(&it.id, &it.at) == nil {
			list = append(list, it)
		}
	}
	rows.Close()
	for _, it := range list {
		r, err := CheckWithdrawal(ctx, it.id)
		if err != nil {
			log.Printf("[PAYOUTS] check %s: %v", it.id, err)
			continue
		}
		// Still not final after a day: someone should look.
		if r.Status == "processing" && time.Since(it.at) > 24*time.Hour {
			if _, seen := slowAlerted.LoadOrStore(it.id, true); !seen {
				alertPayoutAdmins(ctx, "Payout still not confirmed", fmt.Sprintf("Withdrawal %s has been sending for over a day (provider says %s). Check it in Admin → Withdrawals → Sending.",
					it.id, firstNonEmpty(r.ProviderStatus, "nothing yet")), AdminLink("withdrawals", it.id, "processing"))
			}
		}
	}
}

// PayoutHealth: when each provider's webhook last arrived, and how many
// payouts are waiting for the bank's answer.
type PayoutHealth struct {
	Webhooks []WebhookSeen `json:"webhooks"`
	Sending  int           `json:"sending"`
	Oldest   *time.Time    `json:"oldest"`
}

type WebhookSeen struct {
	Provider  string    `json:"provider"`
	LastAt    time.Time `json:"lastAt"`
	LastEvent string    `json:"lastEvent"`
	Count     int64     `json:"count"`
}

func GetPayoutHealth(ctx context.Context) (*PayoutHealth, error) {
	h := &PayoutHealth{Webhooks: []WebhookSeen{}}
	rows, err := db.Pool.Query(ctx, "SELECT provider, last_at, last_event, count FROM webhook_seen ORDER BY provider")
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var w WebhookSeen
		if rows.Scan(&w.Provider, &w.LastAt, &w.LastEvent, &w.Count) == nil {
			h.Webhooks = append(h.Webhooks, w)
		}
	}
	rows.Close()
	db.Pool.QueryRow(ctx, "SELECT COUNT(*), MIN(updated_at) FROM withdrawals WHERE status = 'processing'").Scan(&h.Sending, &h.Oldest)
	return h, nil
}
