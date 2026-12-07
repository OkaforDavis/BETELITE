package services

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"betelite-go/config"
	"betelite-go/db"
)

// While Flutterwave refuses the server (IP whitelist, 403 HTML page), a paid
// deposit is credited from the signed webhook, and only with the right amount.
// Runs only with TEST_DATABASE_URL.
func TestDepositFromWebhookWhenBlocked(t *testing.T) {
	ctx := testDB(t)
	old := config.Cfg
	t.Cleanup(func() { config.Cfg = old; flutterwaveOnce = sync.Once{}; flutterwaveHTTP = &http.Client{} })
	config.Cfg.FlutterwaveSecretKey = "FLWSECK-test"
	config.Cfg.FlutterwaveProxyURL = ""
	flutterwaveOnce = sync.Once{}

	blocked := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(403)
		w.Write([]byte("<!DOCTYPE html><html class=\"no-js ie6 oldie\">Access denied</html>"))
	}))
	defer blocked.Close()
	flutterwaveBaseURL = blocked.URL

	u := makeUsers(ctx, fmt.Sprintf("rl%d", os.Getpid()), 1)[0]
	db.Pool.Exec(ctx, "UPDATE users SET currency = 'NGN' WHERE id = $1", u)
	ref := "dep_rl_" + u
	db.Pool.Exec(ctx, `INSERT INTO deposits (reference, user_id, amount, currency, charged, provider, created_at)
		VALUES ($1,$2,500000,'NGN',507000,'flutterwave', NOW() - INTERVAL '2 minutes')`, ref, u)

	_, err := CreditDeposit(ctx, ref)
	if !FlutterwaveBlocked(err) {
		t.Fatalf("expected blocked, got %v", err)
	}
	// Less than was charged: refused.
	if _, err := CreditDepositFromWebhook(ctx, ref, "successful", 4000, "NGN"); err == nil {
		t.Fatal("underpaid webhook credited")
	}
	before := balanceOf(ctx, u)
	if s, err := CreditDepositFromWebhook(ctx, ref, "successful", 5070, "NGN"); err != nil || s != "paid" {
		t.Fatalf("webhook credit: %s %v", s, err)
	}
	CreditDepositFromWebhook(ctx, ref, "successful", 5070, "NGN") // retried webhook: once only
	if b := balanceOf(ctx, u); b-before != 500000 {
		t.Fatalf("credited %d, want 500000", b-before)
	}
}

// With FLUTTERWAVE_PROXY_URL set, Flutterwave calls go through the relay.
func TestFlutterwaveThroughRelay(t *testing.T) {
	old := config.Cfg
	t.Cleanup(func() { config.Cfg = old; flutterwaveOnce = sync.Once{}; flutterwaveHTTP = &http.Client{} })
	var hits atomic.Int32
	relay := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.Header.Get("Proxy-Authorization") == "" || !strings.HasPrefix(r.URL.String(), "http://flutterwave.test/") {
			w.WriteHeader(407)
			return
		}
		w.Write([]byte(`{"status":"success","data":{"currency":"NGN","available_balance":1234.5}}`))
	}))
	defer relay.Close()
	config.Cfg.FlutterwaveSecretKey = "FLWSECK-test"
	config.Cfg.FlutterwaveProxyURL = "http://crest:secret@" + strings.TrimPrefix(relay.URL, "http://")
	flutterwaveOnce = sync.Once{}
	flutterwaveBaseURL = "http://flutterwave.test/v3"
	bal, err := FlutterwaveBalance(t.Context(), "NGN")
	if err != nil || bal != 123450 || hits.Load() != 1 {
		t.Fatalf("balance through relay: %d %v (relay hits %d)", bal, err, hits.Load())
	}
}
