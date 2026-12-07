package services

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"betelite-go/config"
	"betelite-go/db"
)

// On the live site a Paystack TEST payment is never credited, a test key
// isn't offered at checkout, and test payments credited before can be found
// and taken back. Runs only with TEST_DATABASE_URL.
func TestTestPaymentsRefusedAndUndone(t *testing.T) {
	ctx := testDB(t)
	old, oldURL := config.Cfg, paystackBaseURL
	t.Cleanup(func() { config.Cfg = old; paystackBaseURL = oldURL })
	config.Cfg.Env = "production"
	config.Cfg.AllowTestPayments = false
	config.Cfg.PaystackSecretKey = "sk_live_x"
	config.Cfg.PaystackSecretKeyGH = "sk_test_gh"

	p := fmt.Sprintf("tp%d", os.Getpid())
	testRefs := map[string]bool{}
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ref := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
		domain := "live"
		if testRefs[ref] {
			domain = "test"
		}
		json.NewEncoder(w).Encode(map[string]any{"status": true, "message": "ok",
			"data": map[string]any{"status": "success", "reference": ref, "amount": 5100, "currency": "GHS", "domain": domain}})
	}))
	defer fake.Close()
	paystackBaseURL = fake.URL

	// A test key is "not set up" on the live site.
	if providerSupports(ProviderPaystack, "GHS") {
		t.Fatal("GHS test key offered at checkout")
	}
	if !providerSupports(ProviderPaystack, "NGN") {
		t.Fatal("NGN live key not offered")
	}

	u := makeUsers(ctx, p, 1)[0]
	db.Pool.Exec(ctx, "UPDATE users SET currency = 'GHS', balance = 0 WHERE id = $1", u)
	ins := func(ref, status string) {
		db.Pool.Exec(ctx, `INSERT INTO deposits (reference, user_id, amount, currency, charged, provider, status, created_at)
			VALUES ($1,$2,5000,'GHS',5100,'paystack',$3, NOW() - INTERVAL '5 minutes')`, ref, u, status)
	}

	// New test payment: refused, nothing credited.
	ref1 := "dep_" + p + "_new"
	testRefs[ref1] = true
	ins(ref1, "pending")
	if _, err := CreditDeposit(ctx, ref1); err == nil {
		t.Fatal("test payment credited")
	}
	if b := balanceOf(ctx, u); b != 0 {
		t.Fatalf("balance %d after refused test payment", b)
	}

	// Credited before the fix: one test, one real. Player spent part of it.
	ref2, ref3 := "dep_"+p+"_old", "dep_"+p+"_real"
	testRefs[ref2] = true
	ins(ref2, "paid")
	ins(ref3, "paid")
	db.Pool.Exec(ctx, "UPDATE users SET balance = 7000 WHERE id = $1", u) // 5000 test + 5000 real - 3000 spent

	list, err := FindTestDeposits(ctx)
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, d := range list {
		found[d.Reference] = true
	}
	if !found[ref2] || found[ref3] || found[ref1] {
		t.Fatalf("found %v", found)
	}
	if _, _, err := UndoTestDeposit(ctx, "admin", ref3); err == nil {
		t.Fatal("real payment undone")
	}
	removed, short, err := UndoTestDeposit(ctx, "admin", ref2)
	if err != nil || removed != 5000 || short != 0 {
		t.Fatalf("undo: %d %d %v", removed, short, err)
	}
	if b := balanceOf(ctx, u); b != 2000 {
		t.Fatalf("balance %d, want 2000", b)
	}
	if _, _, err := UndoTestDeposit(ctx, "admin", ref2); err == nil {
		t.Fatal("undone twice")
	}

	// Not enough left: takes what is there.
	ref4 := "dep_" + p + "_spent"
	testRefs[ref4] = true
	ins(ref4, "paid")
	if removed, short, err := UndoTestDeposit(ctx, "admin", ref4); err != nil || removed != 2000 || short != 3000 {
		t.Fatalf("undo spent: %d %d %v", removed, short, err)
	}
	var status string
	db.Pool.QueryRow(ctx, "SELECT status FROM deposits WHERE reference = $1", ref4).Scan(&status)
	if status != "test_undone" {
		t.Fatalf("status %s", status)
	}
}
