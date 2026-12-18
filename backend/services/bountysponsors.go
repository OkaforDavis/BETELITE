package services

// Co-sponsored bounties. People who are NOT playing a bounty 1v1 (friends,
// fans, a business) can add money to its prize. The two players never pay to
// play, so nobody risks money on their own result:
//
//   - The winner of the match gets the whole sponsor pot (split equally across
//     a team's line-up in team matches).
//   - A draw: sponsors get their money back; the sponsor fee is kept, because
//     the match was played.
//   - The match isn't played (cancelled, expired, ended, voided): sponsors get
//     everything back, fee included.
//
// A sponsor can never play in the match: players and line-up members can't
// sponsor, and a sponsor can't accept the challenge.

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"betelite-go/db"
)

// MinSponsor is the smallest amount one sponsor can add (minor units).
var MinSponsor = map[string]int64{"NGN": 200_00, "GHS": 2_00}

// BountySponsor is one sponsor of a bounty, as shown in the app.
type BountySponsor struct {
	UserID string `json:"userId"`
	Name   string `json:"name"`
	Amount int64  `json:"amount"`
}

// SponsorPot is the money sponsors added to a bounty that is still held.
func SponsorPot(ctx context.Context, q querier, challengeID string) int64 {
	var pot int64
	q.QueryRow(ctx, "SELECT COALESCE(SUM(amount),0) FROM bounty_sponsors WHERE challenge_id = $1 AND status = 'held'", challengeID).Scan(&pot)
	return pot
}

// BountySponsors lists a bounty's sponsors, biggest first (one line per person).
func BountySponsors(ctx context.Context, challengeID string) []BountySponsor {
	list := []BountySponsor{}
	rows, err := db.Pool.Query(ctx, `SELECT s.user_id, u.username, SUM(s.amount) FROM bounty_sponsors s JOIN users u ON u.id = s.user_id
		WHERE s.challenge_id = $1 AND s.status IN ('held','paid') GROUP BY 1,2 ORDER BY 3 DESC LIMIT 20`, challengeID)
	if err != nil {
		return list
	}
	defer rows.Close()
	for rows.Next() {
		var s BountySponsor
		if rows.Scan(&s.UserID, &s.Name, &s.Amount) == nil {
			list = append(list, s)
		}
	}
	return list
}

// IsBountySponsor reports whether any of these players sponsored the bounty
// (they then can't play in it).
func IsBountySponsor(ctx context.Context, q querier, challengeID string, ids ...string) string {
	for _, id := range ids {
		var yes bool
		q.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM bounty_sponsors WHERE challenge_id = $1 AND user_id = $2 AND status = 'held')", challengeID, id).Scan(&yes)
		if yes {
			return id
		}
	}
	return ""
}

// SponsorResult is what the app shows after sponsoring.
type SponsorResult struct {
	Amount   int64  `json:"amount"`
	Fee      int64  `json:"fee"`
	Pot      int64  `json:"pot"`
	Currency string `json:"currency"`
}

// SponsorBounty adds money to a bounty's prize. Allowed while the challenge
// is open or the match hasn't had a result uploaded yet.
func SponsorBounty(ctx context.Context, uid, challengeID string, amount int64) (*SponsorResult, error) {
	tx, err := db.Pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	// The match page sends its match id; the lobby sends the challenge id.
	var viaMatch string
	if tx.QueryRow(ctx, "SELECT challenge_id FROM matches WHERE id = $1 AND kind = 'p2p' AND challenge_id IS NOT NULL", challengeID).Scan(&viaMatch) == nil && viaMatch != "" {
		challengeID = viaMatch
	}
	var creator, acceptor, kind, status, currency string
	err = tx.QueryRow(ctx, `SELECT creator_id, COALESCE(acceptor_id,''), kind, status, COALESCE(currency,'NGN') FROM escrow
		WHERE challenge_id = $1 FOR UPDATE`, challengeID).Scan(&creator, &acceptor, &kind, &status, &currency)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, userErr(404, "Bounty not found")
	}
	if err != nil {
		return nil, err
	}
	if kind != "bounty" {
		return nil, userErr(400, "Only bounty matches can be sponsored")
	}
	switch status {
	case "waiting":
	case "held":
		var mstatus string
		tx.QueryRow(ctx, "SELECT status FROM matches WHERE challenge_id = $1", challengeID).Scan(&mstatus)
		if mstatus != StatusReady {
			return nil, userErr(409, "This match already has a result, so it can't be sponsored any more")
		}
	default:
		return nil, userErr(409, "This bounty is over")
	}
	if uid == creator || uid == acceptor {
		return nil, userErr(400, "Players can't sponsor their own match")
	}
	var inLineup bool
	tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM lineups WHERE ref = $1 AND user_id = $2)", challengeID, uid).Scan(&inLineup)
	if inLineup {
		return nil, userErr(400, "You're playing in this match, so you can't sponsor it")
	}
	var myCurrency string
	if err := tx.QueryRow(ctx, "SELECT COALESCE(currency,'NGN') FROM users WHERE id = $1 FOR UPDATE", uid).Scan(&myCurrency); err != nil {
		return nil, err
	}
	if myCurrency != currency {
		return nil, userErr(400, "This bounty is in %s. Only players with a %s wallet can sponsor it.", currency, currency)
	}
	if amount < MinSponsor[currency] {
		return nil, userErr(400, "The smallest amount is %s", FormatMoney(MinSponsor[currency], currency))
	}
	pot := SponsorPot(ctx, tx, challengeID)
	if pot+amount > MaxBounty[currency] {
		left := MaxBounty[currency] - pot
		if left < MinSponsor[currency] {
			return nil, userErr(409, "This bounty's sponsor pot is full")
		}
		return nil, userErr(400, "Sponsors can add up to %s more to this bounty", FormatMoney(left, currency))
	}
	fee := HostFee(amount)
	if err := AdjustBalance(ctx, tx, uid, -amount, "bounty_sponsor", challengeID); err == nil {
		err = AdjustBalance(ctx, tx, uid, -fee, "bounty_sponsor_fee", challengeID)
		if err != nil {
			return nil, sponsorFundsErr(err, amount, fee, currency)
		}
	} else {
		return nil, sponsorFundsErr(err, amount, fee, currency)
	}
	if _, err := tx.Exec(ctx, "INSERT INTO bounty_sponsors (challenge_id, user_id, amount, fee, currency) VALUES ($1,$2,$3,$4,$5)",
		challengeID, uid, amount, fee, currency); err != nil {
		return nil, err
	}
	var matchID string
	tx.QueryRow(ctx, "SELECT id FROM matches WHERE challenge_id = $1", challengeID).Scan(&matchID)
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	pot += amount

	name := Username(ctx, uid)
	msg := fmt.Sprintf("%s added %s to the prize. The winner now also gets %s from sponsors.", name, FormatMoney(amount, currency), FormatMoney(pot, currency))
	link := "/play"
	if matchID != "" {
		link = "/match/" + matchID
	}
	for _, p := range []string{creator, acceptor} {
		if p != "" {
			Notify(p, "bounty_sponsor", "Your bounty got a sponsor 💰", msg, link, map[string]any{"matchId": matchID})
		}
	}
	if matchID != "" {
		if m, err := GetMatch(ctx, matchID); err == nil {
			broadcastMatch(m)
		}
	}
	return &SponsorResult{Amount: amount, Fee: fee, Pot: pot, Currency: currency}, nil
}

func sponsorFundsErr(err error, amount, fee int64, currency string) error {
	if errors.Is(err, ErrInsufficientFunds) {
		return userErr(400, "You need %s (%s for the prize + %s sponsor fee). Top up first.",
			FormatMoney(amount+fee, currency), FormatMoney(amount, currency), FormatMoney(fee, currency))
	}
	return err
}

// RefundBountySponsors gives sponsors their money back: with the fee when the
// match never happened, without it after a draw.
func RefundBountySponsors(ctx context.Context, tx pgx.Tx, challengeID string, withFee bool, why string) error {
	type row struct {
		id          int64
		user        string
		amount, fee int64
		currency    string
	}
	rows, err := tx.Query(ctx, "SELECT id, user_id, amount, fee, currency FROM bounty_sponsors WHERE challenge_id = $1 AND status = 'held' FOR UPDATE", challengeID)
	if err != nil {
		return err
	}
	var list []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.id, &r.user, &r.amount, &r.fee, &r.currency); err != nil {
			rows.Close()
			return err
		}
		list = append(list, r)
	}
	rows.Close()
	for _, r := range list {
		back := r.amount
		if withFee {
			back += r.fee
		}
		if err := AdjustBalance(ctx, tx, r.user, back, "bounty_sponsor_refund", challengeID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "UPDATE bounty_sponsors SET status = 'refunded' WHERE id = $1", r.id); err != nil {
			return err
		}
		Notify(r.user, "bounty_sponsor", "Sponsor money returned", fmt.Sprintf("%s %s is back in your wallet.", why, FormatMoney(back, r.currency)), "/wallet", nil)
	}
	return nil
}

// paySponsorPot settles the sponsors' money when a bounty match ends:
// winners share the pot; a draw returns it to the sponsors (fee kept).
func paySponsorPot(ctx context.Context, tx pgx.Tx, challengeID, winner string, winners []string, currency string) error {
	if winner == "" {
		return RefundBountySponsors(ctx, tx, challengeID, false, "The match was a draw, so your sponsorship came back (the fee is kept).")
	}
	pot := SponsorPot(ctx, tx, challengeID)
	if pot == 0 {
		return nil
	}
	if err := splitPrize(ctx, tx, winners, pot, currency, "bounty_sponsor_win", challengeID, fmt.Sprintf(`{"sponsorPot": %d, "currency": %q}`, pot, currency)); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, "UPDATE bounty_sponsors SET status = 'paid' WHERE challenge_id = $1 AND status = 'held'", challengeID)
	return err
}
