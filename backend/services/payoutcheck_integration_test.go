package services

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"betelite-go/config"
	"betelite-go/db"
)

// The server asks Flutterwave about payouts still sending: successful ones
// become paid, failed ones are refunded, pending ones wait. Runs only with
// TEST_DATABASE_URL.
func TestPayoutCheckWithFlutterwave(t *testing.T) {
	ctx := testDB(t)
	old := config.Cfg
	t.Cleanup(func() { config.Cfg = old })
	config.Cfg.FlutterwaveSecretKey = "FLWSECK-test"

	answers := map[string][2]string{ // transfer id -> status, message
		"101": {"SUCCESSFUL", "Transaction was successful"},
		"102": {"FAILED", "Invalid account"},
		"103": {"PENDING", ""},
	}
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimPrefix(r.URL.Path, "/transfers/")
		a, ok := answers[id]
		if !ok {
			json.NewEncoder(w).Encode(map[string]any{"status": "error", "message": "Transfer not found"})
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"status": "success", "data": map[string]any{"id": id, "status": a[0], "complete_message": a[1]}})
	}))
	defer fake.Close()
	flutterwaveBaseURL = fake.URL

	p := fmt.Sprintf("pc%d", os.Getpid())
	u := makeUsers(ctx, p, 1)[0]
	mk := func(id, code string) {
		db.Pool.Exec(ctx, `INSERT INTO withdrawals (id, user_id, amount, currency, bank_code, account_number, account_name, status, provider, transfer_code, updated_at)
			VALUES ($1,$2,5000,'GHS','MTN','0240000000','Ama','processing','flutterwave',$3, NOW() - INTERVAL '10 minutes')`, id, u, code)
	}
	mk("wd_ok_"+p, "101")
	mk("wd_bad_"+p, "102")
	mk("wd_wait_"+p, "103")
	before := balanceOf(ctx, u)

	payoutCheckLast = time.Time{}
	checkSendingWithdrawals(ctx)

	status := func(id string) (st, ps, via string) {
		db.Pool.QueryRow(ctx, "SELECT status, provider_status, confirmed_via FROM withdrawals WHERE id = $1", id).Scan(&st, &ps, &via)
		return
	}
	if st, ps, via := status("wd_ok_" + p); st != "paid" || ps != "SUCCESSFUL" || via != "check" {
		t.Fatalf("successful transfer: %s %s %s", st, ps, via)
	}
	if st, ps, _ := status("wd_bad_" + p); st != "failed" || ps != "FAILED" {
		t.Fatalf("failed transfer: %s %s", st, ps)
	}
	if b := balanceOf(ctx, u); b != before+5000 {
		t.Fatalf("failed payout not refunded: balance %d, want %d", b, before+5000)
	}
	if st, ps, _ := status("wd_wait_" + p); st != "processing" || ps != "PENDING" {
		t.Fatalf("pending transfer: %s %s", st, ps)
	}

	// The webhook arriving later changes nothing and doesn't refund twice.
	if err := SettleWithdrawal(ctx, "wd_bad_"+p, "failed", "FAILED", "Invalid account", "webhook"); err != nil {
		t.Fatal(err)
	}
	if b := balanceOf(ctx, u); b != before+5000 {
		t.Fatalf("refunded twice: %d", b)
	}

	// "Check now" after the bank finishes.
	answers["103"] = [2]string{"SUCCESSFUL", "Transaction was successful"}
	r, err := CheckWithdrawal(ctx, "wd_wait_"+p)
	if err != nil || r.Status != "paid" || r.ConfirmedAt == nil {
		t.Fatalf("check now: %+v %v", r, err)
	}

	// Webhook health.
	NoteWebhook(ctx, ProviderFlutterwave, "transfer.completed")
	h, err := GetPayoutHealth(ctx)
	if err != nil || len(h.Webhooks) == 0 {
		t.Fatalf("health: %+v %v", h, err)
	}
}
