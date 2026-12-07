package services

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"betelite-go/config"
	"betelite-go/db"
)

// Test payments. A Paystack TEST key opens a checkout where anyone can "pay"
// with a test card or test mobile-money number: no real money moves. The live
// site must never credit those. PAYMENTS_TEST_MODE=1 allows them (staging).

// liveSite is true on the real site, where only real money may be credited.
func liveSite() bool {
	return config.Cfg.Env == "production" && !config.Cfg.AllowTestPayments
}

// refuseTestKey: on the live site a test key counts as "not set up", so
// checkouts and payouts never use it.
func refuseTestKey(secret string) bool {
	return liveSite() && strings.HasPrefix(secret, "sk_test_")
}

// PaystackTestKeys lists the currencies whose Paystack key in Render is a
// TEST key (Admin warns about it).
func PaystackTestKeys() []string {
	var out []string
	if strings.HasPrefix(config.Cfg.PaystackSecretKey, "sk_test_") {
		out = append(out, "NGN")
	}
	if strings.HasPrefix(PaystackSecret("GHS"), "sk_test_") && config.Cfg.PaystackSecretKeyGH != "" {
		out = append(out, "GHS")
	}
	return out
}

// TestDeposit is a credited deposit that Paystack says was not real money.
type TestDeposit struct {
	Reference string    `json:"reference"`
	UserID    string    `json:"userId"`
	Username  string    `json:"username"`
	Amount    int64     `json:"amount"` // what the wallet got
	Currency  string    `json:"currency"`
	Balance   int64     `json:"balance"` // the player's wallet now
	PaidAt    time.Time `json:"paidAt"`
	Reason    string    `json:"reason"` // test or missing
}

// classifyTestDeposit asks Paystack about one credited deposit: "test" when
// it was paid in test mode, "missing" when a LIVE key can't find it (so it was
// never a real payment), "" when it was real (or Paystack can't be reached).
func classifyTestDeposit(ctx context.Context, payCurrency, ref string) string {
	txn, err := PaystackVerify(ctx, payCurrency, ref)
	if err == nil {
		if txn.Domain == "test" {
			return "test"
		}
		return ""
	}
	var ue *UserError
	if errors.As(err, &ue) && strings.Contains(strings.ToLower(ue.Msg), "not found") && strings.HasPrefix(PaystackSecret(payCurrency), "sk_live_") {
		return "missing"
	}
	return ""
}

// FindTestDeposits checks the Paystack deposits credited in the last 90 days
// and returns the ones that were not real money.
func FindTestDeposits(ctx context.Context) ([]TestDeposit, error) {
	rows, err := db.Pool.Query(ctx, `SELECT d.reference, d.user_id, COALESCE(u.username,''), d.amount, d.currency, u.balance,
		COALESCE(d.paid_at, d.created_at), COALESCE(d.pay_currency, d.currency)
		FROM deposits d JOIN users u ON u.id = d.user_id
		WHERE d.provider = 'paystack' AND d.status = 'paid' AND d.created_at > NOW() - INTERVAL '90 days'
		ORDER BY d.created_at DESC LIMIT 300`)
	if err != nil {
		return nil, err
	}
	type cand struct {
		d   TestDeposit
		pay string
	}
	var list []cand
	for rows.Next() {
		var c cand
		if rows.Scan(&c.d.Reference, &c.d.UserID, &c.d.Username, &c.d.Amount, &c.d.Currency, &c.d.Balance, &c.d.PaidAt, &c.pay) == nil {
			list = append(list, c)
		}
	}
	rows.Close()
	out := []TestDeposit{}
	for _, c := range list {
		if r := classifyTestDeposit(ctx, c.pay, c.d.Reference); r != "" {
			c.d.Reason = r
			out = append(out, c.d)
		}
	}
	return out, nil
}

// UndoTestDeposit takes a test payment back out of the player's wallet (as
// much as is still there) after checking with Paystack again. It returns how
// much was removed and how much was already spent.
func UndoTestDeposit(ctx context.Context, adminUID, ref string) (removed, short int64, err error) {
	var uid, cur, pay string
	var amount int64
	err = db.Pool.QueryRow(ctx, `SELECT user_id, currency, amount, COALESCE(pay_currency, currency) FROM deposits
		WHERE reference = $1 AND provider = 'paystack' AND status = 'paid'`, ref).Scan(&uid, &cur, &amount, &pay)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, 0, userErr(404, "Deposit %s isn't a credited Paystack payment (maybe already removed)", ref)
	}
	if err != nil {
		return 0, 0, err
	}
	reason := classifyTestDeposit(ctx, pay, ref)
	if reason == "" {
		return 0, 0, userErr(409, "Paystack says %s was a real payment, so it was left alone", ref)
	}
	tx, err := db.Pool.Begin(ctx)
	if err != nil {
		return 0, 0, err
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx, "UPDATE deposits SET status = 'test_undone', gateway_status = $2 WHERE reference = $1 AND status = 'paid'", ref, "test_"+reason)
	if err != nil {
		return 0, 0, err
	}
	if tag.RowsAffected() == 0 {
		return 0, 0, userErr(409, "Already removed")
	}
	var bal int64
	if err := tx.QueryRow(ctx, "SELECT balance FROM users WHERE id = $1 FOR UPDATE", uid).Scan(&bal); err != nil {
		return 0, 0, err
	}
	removed = min(amount, max(bal, 0))
	short = amount - removed
	if removed > 0 {
		meta := fmt.Sprintf(`{"reason":"test payment","deposit":%q,"by":%q}`, ref, adminUID)
		if err := AdjustBalance(ctx, tx, uid, -removed, "test_payment_removed", ref, meta); err != nil {
			return 0, 0, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, 0, err
	}
	log.Printf("[PAYMENTS] test deposit %s undone by %s: removed %d, short %d", ref, adminUID, removed, short)
	AdminLog(ctx, adminUID, "test_payment_removed", uid, fmt.Sprintf("%s: removed %s, already spent %s", ref, FormatMoney(removed, cur), FormatMoney(short, cur)))
	Notify(uid, "wallet", "Test payment removed", FormatMoney(amount, cur)+" came from a test payment (not real money), so it was taken out of your wallet. Contact support if you think this is wrong.", "/wallet", nil)
	return removed, short, nil
}
