package services

import (
	"context"
	"errors"
	"log"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"betelite-go/db"
)

// CreditDeposit asks Paystack for the authoritative state of a deposit and
// credits the wallet exactly once when it succeeded. It is safe to call from
// the app, the webhook and the background reconciler at the same time.
//
// Paystack reports "abandoned" for a checkout the customer hasn't finished
// yet, so only a confirmed failure/reversal marks a deposit failed — and even
// then a later success is still credited (customers can retry a declined card
// on the same checkout).
func CreditDeposit(ctx context.Context, reference string) (string, error) {
	return creditDeposit(ctx, reference, nil)
}

// CreditDepositFromWebhook credits a Flutterwave deposit from its signed
// "charge.completed" message when the server can't reach Flutterwave to
// double-check (e.g. the IP whitelist refuses it). The message is signed with
// our secret hash; the amount and currency must still match the checkout.
func CreditDepositFromWebhook(ctx context.Context, reference, status string, amount float64, currency string) (string, error) {
	st := "abandoned"
	switch strings.ToLower(status) {
	case "successful":
		st = "success"
	case "failed", "cancelled":
		st = "failed"
	}
	log.Printf("[PAYMENTS] deposit %s: using Flutterwave's signed webhook (%s %.2f %s)", reference, status, amount, currency)
	return creditDeposit(ctx, reference, &PaystackTxn{Status: st, Reference: reference, Amount: toMinor(amount), Currency: strings.ToUpper(currency)})
}

func creditDeposit(ctx context.Context, reference string, known *PaystackTxn) (string, error) {
	var uid, currency, status, purpose, provider, payCurrency string
	var amount, charged int64
	err := db.Pool.QueryRow(ctx, `SELECT user_id, currency, amount, status, COALESCE(purpose,''), COALESCE(charged, amount),
		provider, COALESCE(pay_currency, currency) FROM deposits WHERE reference = $1`, reference).
		Scan(&uid, &currency, &amount, &status, &purpose, &charged, &provider, &payCurrency)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", &UserError{Status: 404, Msg: "Deposit not found"}
	}
	if err != nil {
		return "", err
	}
	if status == "paid" {
		return "paid", nil
	}

	// "charged" is in the currency the player paid in (it may differ from the
	// wallet currency for cross-currency top-ups); "amount" is what the wallet gets.
	txn := known
	if known != nil {
		if provider != ProviderFlutterwave {
			return "", &UserError{Status: 400, Msg: "Not a Flutterwave deposit"}
		}
	} else if provider == ProviderFlutterwave {
		txn, err = FlutterwaveVerify(ctx, reference)
	} else {
		txn, err = PaystackVerify(ctx, payCurrency, reference)
	}
	db.Pool.Exec(ctx, "UPDATE deposits SET checked_at = NOW(), gateway_status = $2 WHERE reference = $1", reference, txnStatus(txn, err))
	if err != nil {
		return "", err
	}
	if provider == ProviderPaystack && txn.Domain == "test" && liveSite() {
		// Paid with a test key: no real money moved. Never credit it.
		db.Pool.Exec(ctx, "UPDATE deposits SET status = 'failed', gateway_status = 'test_mode' WHERE reference = $1 AND status = 'pending'", reference)
		log.Printf("[PAYMENTS] deposit %s refused: Paystack test payment", reference)
		NotifyAdminsAt(ctx, PermMoney, "Test payment refused", "Deposit "+reference+" was paid in Paystack TEST mode, so it was not credited. Put the LIVE Paystack key in Render.", AdminLink("withdrawals", "tp-card", ""))
		return "", &UserError{Status: 402, Msg: "This payment was made in test mode, so no real money was paid. Please try again."}
	}
	switch txn.Status {
	case "success":
	case "failed", "reversed":
		db.Pool.Exec(ctx, "UPDATE deposits SET status = 'failed' WHERE reference = $1 AND status = 'pending'", reference)
		return "failed", nil
	default: // abandoned (not finished yet), ongoing, pending, processing, queued
		return status, nil
	}
	if txn.Currency != payCurrency || txn.Amount < charged {
		log.Printf("[PAYMENTS] deposit %s mismatch: paid %d %s, expected %d %s", reference, txn.Amount, txn.Currency, charged, payCurrency)
		NotifyAdminsAt(ctx, PermMoney, "Deposit needs review", "Deposit "+reference+" was paid with a different amount or currency.", "/admin/users/"+uid)
		return "", &UserError{Status: 409, Msg: "Payment amount mismatch. Please contact support."}
	}

	tx, err := db.Pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx, "UPDATE deposits SET status = 'paid', paid_at = NOW() WHERE reference = $1 AND status <> 'paid'", reference)
	if err != nil {
		return "", err
	}
	if tag.RowsAffected() == 0 {
		return "paid", nil // credited by a concurrent call
	}
	if err := AdjustBalance(ctx, tx, uid, amount, "deposit", reference); err != nil {
		return "", err
	}
	if err := tx.Commit(ctx); err != nil {
		return "", err
	}
	log.Printf("[PAYMENTS] credited deposit %s (%d %s) to %s", reference, amount, currency, uid)
	if purpose == "upgrade:elite" {
		if _, err := UpgradeToElite(ctx, uid); err != nil {
			log.Printf("[PAYMENTS] elite upgrade after deposit %s: %v", reference, err)
			Notify(uid, "deposit", "Payment received", FormatMoney(amount, currency)+" is in your wallet. We couldn't complete the Elite upgrade automatically; open Membership to try again.", "/membership", nil)
		}
		return "paid", nil
	}
	if tier, ok := strings.CutPrefix(purpose, "membership:"); ok {
		// A checkout started from the membership page buys the plan right away.
		if _, err := BuyMembership(ctx, uid, tier); err != nil {
			log.Printf("[PAYMENTS] membership after deposit %s: %v", reference, err)
			Notify(uid, "deposit", "Payment received", FormatMoney(amount, currency)+" is in your wallet. We couldn't start the plan automatically; open Membership to try again.", "/membership", nil)
		}
		return "paid", nil
	}
	Notify(uid, "deposit", "Deposit received", FormatMoney(amount, currency)+" has been added to your wallet.", "/wallet", nil)
	return "paid", nil
}

func txnStatus(t *PaystackTxn, err error) string {
	if err != nil || t == nil {
		return "error"
	}
	return t.Status
}

// ReconcileDeposits re-checks unconfirmed deposits with Paystack so a paid
// deposit is credited even if the customer closed the app and the webhook
// never arrived. Fresh deposits are checked every minute, older ones every
// 15 minutes, for up to 7 days.
func ReconcileDeposits(ctx context.Context) {
	// At most ~45 seconds per round, so a slow payment company can't pile up.
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	// Checkouts marked failed are re-checked for a day only (most are people
	// who closed the payment page); pending ones for 7 days.
	rows, err := db.Pool.Query(ctx, `SELECT reference FROM deposits
		WHERE (status = 'pending' OR (status = 'failed' AND created_at > NOW() - INTERVAL '1 day'))
		  AND created_at > NOW() - INTERVAL '7 days'
		  AND created_at < NOW() - INTERVAL '30 seconds'
		  AND (checked_at IS NULL
		       OR (created_at > NOW() - INTERVAL '2 hours' AND checked_at < NOW() - INTERVAL '50 seconds')
		       OR checked_at < NOW() - INTERVAL '15 minutes')
		ORDER BY created_at DESC LIMIT 50`)
	if err != nil {
		log.Printf("[PAYMENTS] reconcile query: %v", err)
		return
	}
	var refs []string
	for rows.Next() {
		var r string
		if rows.Scan(&r) == nil {
			refs = append(refs, r)
		}
	}
	rows.Close()
	for _, ref := range refs {
		if ctx.Err() != nil {
			return // the rest wait for the next round
		}
		if _, err := CreditDeposit(ctx, ref); err != nil {
			log.Printf("[PAYMENTS] reconcile %s: %v", ref, err)
		}
	}
}
