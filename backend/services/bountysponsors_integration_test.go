package services

import (
	"context"
	"fmt"
	"os"
	"testing"

	"betelite-go/db"
)

// Runs only with a real database: TEST_DATABASE_URL=postgres://... go test ./services/
func TestBountySponsors(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	if err := db.Connect(ctx, url); err != nil {
		t.Fatal(err)
	}
	if err := db.RunMigrations(ctx); err != nil {
		t.Fatal(err)
	}
	p := fmt.Sprintf("test-bs-%d", os.Getpid())
	host, chal, fan, ghFan := p+"-h", p+"-c", p+"-f", p+"-g"
	for _, u := range []string{host, chal, fan, ghFan} {
		cur := "NGN"
		if u == ghFan {
			cur = "GHS"
		}
		db.Pool.Exec(ctx, `INSERT INTO users (id, email, username, currency, balance) VALUES ($1, $1 || '@t.io', $1, $2, 0) ON CONFLICT DO NOTHING`, u, cur)
		db.Pool.Exec(ctx, "UPDATE users SET balance = 1000000 WHERE id = $1", u) // ₦10,000
	}
	bal := func(u string) int64 {
		var b int64
		db.Pool.QueryRow(ctx, "SELECT balance FROM users WHERE id = $1", u).Scan(&b)
		return b
	}
	// A bounty already accepted: host's ₦1,000 is held, match is ready.
	newMatch := func(name string) (mid, cid string) {
		mid, cid = p+name, p+name+"-c"
		db.Pool.Exec(ctx, `INSERT INTO escrow (challenge_id, creator_id, acceptor_id, amount, pool, status, game, currency, kind, fee, match_id)
			VALUES ($1,$2,$3,100000,100000,'held','dls','NGN','bounty',20000,$4)`, cid, host, chal, mid)
		db.Pool.Exec(ctx, `INSERT INTO matches (id, kind, game, home_id, away_id, challenge_id, status) VALUES ($1,'p2p','dls',$2,$3,$4,'ready')`, mid, host, chal, cid)
		return
	}
	settle := func(cid, winner string) {
		tx, err := db.Pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if err := settleEscrow(ctx, tx, cid, winner, host, chal); err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
	}

	// 1. Players can't sponsor their own match; other currencies can't sponsor.
	mid, cid := newMatch("-win")
	if _, err := SponsorBounty(ctx, host, cid, 50000); err == nil {
		t.Fatal("host sponsored their own match")
	}
	if _, err := SponsorBounty(ctx, chal, mid, 50000); err == nil {
		t.Fatal("challenger sponsored their own match")
	}
	if _, err := SponsorBounty(ctx, ghFan, cid, 500); err == nil {
		t.Fatal("a cedi wallet sponsored a naira bounty")
	}
	if _, err := SponsorBounty(ctx, fan, cid, 100); err == nil {
		t.Fatal("below the minimum was accepted")
	}

	// 2. A fan adds ₦500 (by match id, like the match page): pays ₦500 + ₦100 fee.
	before := bal(fan)
	res, err := SponsorBounty(ctx, fan, mid, 50000)
	if err != nil {
		t.Fatal(err)
	}
	if res.Fee != 10000 || res.Pot != 50000 || before-bal(fan) != 60000 {
		t.Fatalf("sponsor: %+v, paid %d", res, before-bal(fan))
	}
	if m, err := GetMatch(ctx, mid); err != nil || m.SponsorPot != 50000 || len(m.Sponsors) != 1 {
		t.Fatalf("match view: %+v %v", m, err)
	}
	if IsBountySponsor(ctx, db.Pool, cid, chal, fan) != fan {
		t.Fatal("sponsor not recognised (would be allowed to play)")
	}
	// The host wins: their own bounty comes back AND they get the sponsor pot.
	hostBefore := bal(host)
	settle(cid, host)
	if got := bal(host) - hostBefore; got != 100000+50000 {
		t.Fatalf("host win: got %d, want bounty back + sponsor pot", got)
	}
	if _, err := SponsorBounty(ctx, fan, cid, 50000); err == nil {
		t.Fatal("sponsored a finished bounty")
	}

	// 3. The challenger wins: bounty + sponsor pot.
	_, cid2 := newMatch("-chal")
	SponsorBounty(ctx, fan, cid2, 30000)
	chalBefore := bal(chal)
	settle(cid2, chal)
	if got := bal(chal) - chalBefore; got != 100000+30000 {
		t.Fatalf("challenger win: got %d", got)
	}

	// 4. A draw: the sponsor gets the amount back, not the fee.
	_, cid3 := newMatch("-draw")
	fanBefore := bal(fan)
	SponsorBounty(ctx, fan, cid3, 40000)
	settle(cid3, "")
	if lost := fanBefore - bal(fan); lost != 8000 {
		t.Fatalf("draw: sponsor lost %d, want only the ₦80 fee", lost)
	}

	// 5. Not played (voided): everything back, fee included.
	mid4, cid4 := newMatch("-void")
	fanBefore = bal(fan)
	SponsorBounty(ctx, fan, cid4, 40000)
	if err := VoidMatch(ctx, mid4, "test", "test"); err != nil {
		t.Fatal(err)
	}
	if bal(fan) != fanBefore {
		t.Fatalf("void: sponsor lost %d", fanBefore-bal(fan))
	}
	var left int
	db.Pool.QueryRow(ctx, "SELECT COUNT(*) FROM bounty_sponsors WHERE challenge_id = ANY($1) AND status = 'held'", []string{cid, cid2, cid3, cid4}).Scan(&left)
	if left != 0 {
		t.Fatalf("%d sponsorships still held", left)
	}
}
