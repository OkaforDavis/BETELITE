package db

import (
	"context"
	"fmt"
	"log"
)

// migrations are applied in order, each exactly once, and recorded in
// schema_migrations. Never edit a migration that has shipped — append a new one.
var migrations = []string{
	// 1: original schema (idempotent so existing databases adopt it cleanly)
	`CREATE TABLE IF NOT EXISTS users (
		id TEXT PRIMARY KEY,
		email TEXT UNIQUE NOT NULL,
		username TEXT NOT NULL,
		avatar_url TEXT,
		balance BIGINT DEFAULT 0,
		country TEXT DEFAULT 'NG',
		currency TEXT DEFAULT 'NGN',
		push_sub JSONB,
		pending_referral TEXT,
		referral_code TEXT UNIQUE,
		referred_by TEXT,
		push_notifications BOOLEAN DEFAULT TRUE,
		email_notifications BOOLEAN DEFAULT TRUE,
		created_at TIMESTAMPTZ DEFAULT NOW()
	);
	CREATE TABLE IF NOT EXISTS transactions (
		id SERIAL PRIMARY KEY,
		user_id TEXT REFERENCES users(id),
		type TEXT NOT NULL,
		amount BIGINT NOT NULL,
		ref_id TEXT,
		metadata JSONB,
		created_at TIMESTAMPTZ DEFAULT NOW()
	);
	CREATE TABLE IF NOT EXISTS escrow (
		id SERIAL PRIMARY KEY,
		challenge_id TEXT NOT NULL,
		creator_id TEXT REFERENCES users(id),
		acceptor_id TEXT REFERENCES users(id),
		amount BIGINT NOT NULL,
		pool BIGINT NOT NULL,
		status TEXT DEFAULT 'held',
		match_id TEXT,
		created_at TIMESTAMPTZ DEFAULT NOW()
	);
	CREATE TABLE IF NOT EXISTS bets (
		id TEXT PRIMARY KEY,
		user_id TEXT REFERENCES users(id),
		match_id TEXT NOT NULL,
		pick TEXT NOT NULL,
		odds REAL NOT NULL,
		amount BIGINT NOT NULL,
		potential_win BIGINT NOT NULL,
		currency TEXT DEFAULT 'NGN',
		status TEXT DEFAULT 'live',
		placed_at TIMESTAMPTZ DEFAULT NOW()
	);
	CREATE TABLE IF NOT EXISTS tournaments (
		id TEXT PRIMARY KEY,
		name TEXT NOT NULL,
		game TEXT NOT NULL,
		mode TEXT,
		icon TEXT,
		entry_fee BIGINT DEFAULT 0,
		max_players INT DEFAULT 8,
		prize_pool BIGINT DEFAULT 0,
		status TEXT DEFAULT 'open',
		current_round INT DEFAULT 0,
		winner_id TEXT,
		created_by TEXT,
		created_at TIMESTAMPTZ DEFAULT NOW()
	);
	CREATE TABLE IF NOT EXISTS tournament_players (
		id SERIAL PRIMARY KEY,
		tournament_id TEXT REFERENCES tournaments(id),
		user_id TEXT REFERENCES users(id),
		wins INT DEFAULT 0,
		losses INT DEFAULT 0,
		goals INT DEFAULT 0,
		points INT DEFAULT 0,
		UNIQUE(tournament_id, user_id)
	);
	CREATE TABLE IF NOT EXISTS fixtures (
		id TEXT PRIMARY KEY,
		tournament_id TEXT REFERENCES tournaments(id),
		round INT NOT NULL,
		home_id TEXT REFERENCES users(id),
		home_name TEXT,
		away_id TEXT REFERENCES users(id),
		away_name TEXT,
		score_home INT,
		score_away INT,
		status TEXT DEFAULT 'pending',
		ai_verified BOOLEAN DEFAULT FALSE,
		submitted_by TEXT,
		created_at TIMESTAMPTZ DEFAULT NOW()
	);
	CREATE TABLE IF NOT EXISTS notifications (
		id TEXT PRIMARY KEY,
		user_id TEXT REFERENCES users(id),
		type TEXT NOT NULL,
		title TEXT NOT NULL,
		message TEXT NOT NULL,
		metadata JSONB,
		read BOOLEAN DEFAULT FALSE,
		created_at TIMESTAMPTZ DEFAULT NOW()
	);
	CREATE TABLE IF NOT EXISTS push_subscriptions (
		id SERIAL PRIMARY KEY,
		user_id TEXT REFERENCES users(id),
		endpoint TEXT NOT NULL UNIQUE,
		p256dh TEXT NOT NULL,
		auth TEXT NOT NULL,
		created_at TIMESTAMPTZ DEFAULT NOW()
	);`,

	// 2: single wallet, game profiles, persistent matches, deposits/withdrawals,
	// tournament formats, legal consent fields.
	`ALTER TABLE users ADD COLUMN IF NOT EXISTS is_admin BOOLEAN NOT NULL DEFAULT FALSE;
	ALTER TABLE users ADD COLUMN IF NOT EXISTS birth_date DATE;
	ALTER TABLE users ADD COLUMN IF NOT EXISTS terms_version TEXT;
	ALTER TABLE users ADD COLUMN IF NOT EXISTS terms_accepted_at TIMESTAMPTZ;
	ALTER TABLE users ADD COLUMN IF NOT EXISTS marketing_consent BOOLEAN NOT NULL DEFAULT FALSE;
	ALTER TABLE users ADD COLUMN IF NOT EXISTS deleted_at TIMESTAMPTZ;
	ALTER TABLE users ADD COLUMN IF NOT EXISTS updated_at TIMESTAMPTZ DEFAULT NOW();
	DO $$ BEGIN
		ALTER TABLE users ADD CONSTRAINT users_balance_nonneg CHECK (balance >= 0);
	EXCEPTION WHEN duplicate_object THEN NULL; END $$;

	CREATE INDEX IF NOT EXISTS transactions_user_idx ON transactions(user_id, created_at DESC);

	CREATE TABLE IF NOT EXISTS game_profiles (
		user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		game TEXT NOT NULL,
		gamertag TEXT NOT NULL,
		ingame_id TEXT,
		locked BOOLEAN NOT NULL DEFAULT FALSE,
		updated_at TIMESTAMPTZ DEFAULT NOW(),
		PRIMARY KEY (user_id, game)
	);
	CREATE UNIQUE INDEX IF NOT EXISTS game_profiles_tag_uniq ON game_profiles(game, lower(gamertag));

	ALTER TABLE escrow ADD COLUMN IF NOT EXISTS game TEXT;
	ALTER TABLE escrow ADD COLUMN IF NOT EXISTS currency TEXT DEFAULT 'NGN';
	CREATE UNIQUE INDEX IF NOT EXISTS escrow_challenge_uniq ON escrow(challenge_id);

	ALTER TABLE tournaments ADD COLUMN IF NOT EXISTS format TEXT NOT NULL DEFAULT 'knockout';
	ALTER TABLE tournaments ADD COLUMN IF NOT EXISTS prize_split JSONB;
	ALTER TABLE tournaments ADD COLUMN IF NOT EXISTS round_hours INT NOT NULL DEFAULT 24;
	ALTER TABLE tournaments ADD COLUMN IF NOT EXISTS currency TEXT NOT NULL DEFAULT 'NGN';
	ALTER TABLE tournaments ADD COLUMN IF NOT EXISTS started_at TIMESTAMPTZ;
	ALTER TABLE tournaments ADD COLUMN IF NOT EXISTS finished_at TIMESTAMPTZ;
	ALTER TABLE tournament_players ADD COLUMN IF NOT EXISTS draws INT NOT NULL DEFAULT 0;
	ALTER TABLE tournament_players ADD COLUMN IF NOT EXISTS goals_against INT NOT NULL DEFAULT 0;
	ALTER TABLE tournament_players ADD COLUMN IF NOT EXISTS eliminated BOOLEAN NOT NULL DEFAULT FALSE;
	ALTER TABLE tournament_players ADD COLUMN IF NOT EXISTS final_position INT;
	ALTER TABLE tournament_players ADD COLUMN IF NOT EXISTS joined_at TIMESTAMPTZ DEFAULT NOW();

	CREATE TABLE IF NOT EXISTS matches (
		id TEXT PRIMARY KEY,
		kind TEXT NOT NULL,
		game TEXT NOT NULL,
		home_id TEXT NOT NULL REFERENCES users(id),
		away_id TEXT REFERENCES users(id),
		challenge_id TEXT,
		tournament_id TEXT REFERENCES tournaments(id),
		round INT,
		slot INT,
		status TEXT NOT NULL DEFAULT 'ready',
		score_home INT,
		score_away INT,
		pens_home INT,
		pens_away INT,
		winner_id TEXT,
		submitted_by TEXT,
		submitted_at TIMESTAMPTZ,
		dispute_deadline TIMESTAMPTZ,
		disputed_by TEXT,
		dispute_reason TEXT,
		dispute_ocr JSONB,
		ingame_match_id TEXT,
		screenshot_hash TEXT,
		ocr_result JSONB,
		play_deadline TIMESTAMPTZ,
		resolved_by TEXT,
		created_at TIMESTAMPTZ DEFAULT NOW(),
		settled_at TIMESTAMPTZ
	);
	CREATE INDEX IF NOT EXISTS matches_home_idx ON matches(home_id, status);
	CREATE INDEX IF NOT EXISTS matches_away_idx ON matches(away_id, status);
	CREATE INDEX IF NOT EXISTS matches_status_idx ON matches(status, dispute_deadline);
	CREATE INDEX IF NOT EXISTS matches_tournament_idx ON matches(tournament_id, round);
	CREATE UNIQUE INDEX IF NOT EXISTS matches_ingame_uniq ON matches(game, ingame_match_id) WHERE ingame_match_id IS NOT NULL;
	CREATE UNIQUE INDEX IF NOT EXISTS matches_shot_uniq ON matches(screenshot_hash) WHERE screenshot_hash IS NOT NULL;

	CREATE TABLE IF NOT EXISTS deposits (
		reference TEXT PRIMARY KEY,
		user_id TEXT NOT NULL REFERENCES users(id),
		amount BIGINT NOT NULL,
		currency TEXT NOT NULL,
		status TEXT NOT NULL DEFAULT 'pending',
		created_at TIMESTAMPTZ DEFAULT NOW(),
		paid_at TIMESTAMPTZ
	);

	CREATE TABLE IF NOT EXISTS withdrawals (
		id TEXT PRIMARY KEY,
		user_id TEXT NOT NULL REFERENCES users(id),
		amount BIGINT NOT NULL,
		currency TEXT NOT NULL,
		bank_code TEXT NOT NULL,
		bank_name TEXT,
		account_number TEXT NOT NULL,
		account_name TEXT,
		status TEXT NOT NULL DEFAULT 'pending',
		recipient_code TEXT,
		transfer_code TEXT,
		reviewed_by TEXT,
		note TEXT,
		created_at TIMESTAMPTZ DEFAULT NOW(),
		updated_at TIMESTAMPTZ DEFAULT NOW()
	);
	CREATE INDEX IF NOT EXISTS withdrawals_status_idx ON withdrawals(status, created_at);

	CREATE INDEX IF NOT EXISTS notifications_user_idx ON notifications(user_id, created_at DESC);`,

	// 3: profile photos (stored in the DB so they survive redeploys and host moves).
	`CREATE TABLE IF NOT EXISTS avatars (
		user_id TEXT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
		image BYTEA NOT NULL,
		content_type TEXT NOT NULL,
		updated_at TIMESTAMPTZ DEFAULT NOW()
	);`,

	// 4: deposit reconciliation bookkeeping.
	`ALTER TABLE deposits ADD COLUMN IF NOT EXISTS checked_at TIMESTAMPTZ;
	ALTER TABLE deposits ADD COLUMN IF NOT EXISTS gateway_status TEXT;
	CREATE INDEX IF NOT EXISTS deposits_status_idx ON deposits(status, created_at);`,

	// 5: match screenshot evidence, kept 30 days after a match is final.
	`CREATE TABLE IF NOT EXISTS match_screenshots (
		id BIGSERIAL PRIMARY KEY,
		match_id TEXT NOT NULL REFERENCES matches(id) ON DELETE CASCADE,
		uploaded_by TEXT NOT NULL REFERENCES users(id),
		kind TEXT NOT NULL,
		image BYTEA NOT NULL,
		content_type TEXT NOT NULL DEFAULT 'image/jpeg',
		created_at TIMESTAMPTZ DEFAULT NOW()
	);
	CREATE INDEX IF NOT EXISTS match_screenshots_match_idx ON match_screenshots(match_id);
	CREATE INDEX IF NOT EXISTS match_screenshots_created_idx ON match_screenshots(created_at);`,

	// 6: referral rewards are paid once, after the invited friend's first paid match.
	`ALTER TABLE users ADD COLUMN IF NOT EXISTS referral_rewarded_at TIMESTAMPTZ;
	CREATE INDEX IF NOT EXISTS users_referred_by_idx ON users(referred_by);`,

	// 7: memberships (monthly plans that set how many tournaments a player can
	// enter), fixed per-currency tournament prizes, members-only early sign-up,
	// and deposits that buy a plan as soon as they are paid.
	`CREATE TABLE IF NOT EXISTS memberships (
		id TEXT PRIMARY KEY,
		user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		tier TEXT NOT NULL,
		price BIGINT NOT NULL,
		currency TEXT NOT NULL,
		starts_at TIMESTAMPTZ NOT NULL,
		ends_at TIMESTAMPTZ NOT NULL,
		reminded BOOLEAN NOT NULL DEFAULT FALSE,
		created_at TIMESTAMPTZ DEFAULT NOW()
	);
	CREATE INDEX IF NOT EXISTS memberships_user_idx ON memberships(user_id, ends_at DESC);
	ALTER TABLE tournaments ADD COLUMN IF NOT EXISTS prizes JSONB;
	ALTER TABLE tournaments ADD COLUMN IF NOT EXISTS members_only_until TIMESTAMPTZ;
	ALTER TABLE deposits ADD COLUMN IF NOT EXISTS purpose TEXT;`,

	// 8: payment fees passed on to players: what the checkout charged (amount +
	// Paystack fee) and the transfer fee taken from a withdrawal.
	`ALTER TABLE deposits ADD COLUMN IF NOT EXISTS charged BIGINT;
	ALTER TABLE withdrawals ADD COLUMN IF NOT EXISTS fee BIGINT NOT NULL DEFAULT 0;`,

	// 9: free-seat cap and which plan gets early sign-up per tournament;
	// whether each entry was a paid-plan seat; support tickets (complaints to admin).
	`ALTER TABLE tournaments ADD COLUMN IF NOT EXISTS free_seats INT;
	ALTER TABLE tournaments ADD COLUMN IF NOT EXISTS early_tier TEXT NOT NULL DEFAULT 'pro';
	ALTER TABLE tournament_players ADD COLUMN IF NOT EXISTS free_entry BOOLEAN NOT NULL DEFAULT FALSE;
	CREATE TABLE IF NOT EXISTS support_tickets (
		id TEXT PRIMARY KEY,
		user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		category TEXT NOT NULL,
		subject TEXT NOT NULL,
		message TEXT NOT NULL,
		ref_id TEXT,
		status TEXT NOT NULL DEFAULT 'open',
		admin_reply TEXT,
		replied_by TEXT,
		replied_at TIMESTAMPTZ,
		created_at TIMESTAMPTZ DEFAULT NOW()
	);
	CREATE INDEX IF NOT EXISTS support_tickets_user_idx ON support_tickets(user_id, created_at DESC);
	CREATE INDEX IF NOT EXISTS support_tickets_status_idx ON support_tickets(status, created_at);`,

	// 10: payment provider per deposit/withdrawal (Flutterwave or Paystack),
	// the currency a deposit was paid in (cross-currency top-ups), and where a
	// player has been seen recently (for moving their wallet to a new country).
	`ALTER TABLE deposits ADD COLUMN IF NOT EXISTS provider TEXT NOT NULL DEFAULT 'paystack';
	ALTER TABLE deposits ADD COLUMN IF NOT EXISTS pay_currency TEXT;
	ALTER TABLE withdrawals ADD COLUMN IF NOT EXISTS provider TEXT NOT NULL DEFAULT 'paystack';
	ALTER TABLE users ADD COLUMN IF NOT EXISTS seen_country TEXT;
	ALTER TABLE users ADD COLUMN IF NOT EXISTS seen_country_since TIMESTAMPTZ;
	ALTER TABLE users ADD COLUMN IF NOT EXISTS currency_changed_at TIMESTAMPTZ;`,

	// 11: player-hosted cups (the host funds the prize pool and pays a hosting
	// fee; players join free) and bounty 1v1s (only the host puts up a prize).
	`ALTER TABLE tournaments ADD COLUMN IF NOT EXISTS host_id TEXT REFERENCES users(id);
	ALTER TABLE tournaments ADD COLUMN IF NOT EXISTS host_pool BIGINT NOT NULL DEFAULT 0;
	ALTER TABLE tournaments ADD COLUMN IF NOT EXISTS host_fee BIGINT NOT NULL DEFAULT 0;
	ALTER TABLE tournaments ADD COLUMN IF NOT EXISTS host_fee_waived BOOLEAN NOT NULL DEFAULT FALSE;
	ALTER TABLE tournaments ADD COLUMN IF NOT EXISTS fill_deadline TIMESTAMPTZ;
	CREATE INDEX IF NOT EXISTS tournaments_host_idx ON tournaments(host_id, created_at DESC);
	ALTER TABLE escrow ADD COLUMN IF NOT EXISTS kind TEXT NOT NULL DEFAULT 'stake';
	ALTER TABLE escrow ADD COLUMN IF NOT EXISTS fee BIGINT NOT NULL DEFAULT 0;`,

	// 12: tips (free: the full amount goes to the player tipped).
	`CREATE TABLE IF NOT EXISTS tips (
		id TEXT PRIMARY KEY,
		from_id TEXT NOT NULL REFERENCES users(id),
		to_id TEXT NOT NULL REFERENCES users(id),
		amount BIGINT NOT NULL,
		currency TEXT NOT NULL,
		received BIGINT NOT NULL,
		received_currency TEXT NOT NULL,
		context TEXT NOT NULL,
		ref_id TEXT NOT NULL,
		created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
	);
	CREATE INDEX IF NOT EXISTS tips_from_idx ON tips(from_id, created_at DESC);
	CREATE INDEX IF NOT EXISTS tips_to_idx ON tips(to_id, created_at DESC);`,

	// 13: members-only host cups, and the host commission on a new player's
	// first membership (host_ref = the host whose cup brought them in).
	`ALTER TABLE tournaments ADD COLUMN IF NOT EXISTS members_only BOOLEAN NOT NULL DEFAULT FALSE;
	ALTER TABLE users ADD COLUMN IF NOT EXISTS host_ref TEXT REFERENCES users(id);
	ALTER TABLE users ADD COLUMN IF NOT EXISTS host_ref_at TIMESTAMPTZ;
	ALTER TABLE users ADD COLUMN IF NOT EXISTS host_commission_at TIMESTAMPTZ;`,

	// 14: cup sponsors (approved by an admin; deleted a day after the cup ends).
	`CREATE TABLE IF NOT EXISTS cup_sponsors (
		tournament_id TEXT PRIMARY KEY REFERENCES tournaments(id) ON DELETE CASCADE,
		name TEXT NOT NULL,
		link TEXT NOT NULL DEFAULT '',
		status TEXT NOT NULL DEFAULT 'pending',
		reason TEXT NOT NULL DEFAULT '',
		reviewed_by TEXT,
		reviewed_at TIMESTAMPTZ,
		created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
	);
	CREATE TABLE IF NOT EXISTS cup_sponsor_media (
		id BIGSERIAL PRIMARY KEY,
		tournament_id TEXT NOT NULL REFERENCES cup_sponsors(tournament_id) ON DELETE CASCADE,
		kind TEXT NOT NULL,
		content_type TEXT NOT NULL,
		data BYTEA NOT NULL,
		position INT NOT NULL DEFAULT 0
	);
	CREATE INDEX IF NOT EXISTS cup_sponsor_media_idx ON cup_sponsor_media(tournament_id, position);`,

	// 15: the in-game room for a match (room number / code, password or join
	// link) that one player posts for the other, or that CrestArena makes up.
	`ALTER TABLE matches ADD COLUMN IF NOT EXISTS room_code TEXT;
	ALTER TABLE matches ADD COLUMN IF NOT EXISTS room_pass TEXT;
	ALTER TABLE matches ADD COLUMN IF NOT EXISTS room_link TEXT;
	ALTER TABLE matches ADD COLUMN IF NOT EXISTS room_by TEXT;
	ALTER TABLE matches ADD COLUMN IF NOT EXISTS room_at TIMESTAMPTZ;`,

	// 16: Elite members' free withdrawals. fee_waived is the transfer fee
	// CrestArena paid instead of the player (0 = the player paid it).
	`ALTER TABLE withdrawals ADD COLUMN IF NOT EXISTS fee_waived BIGINT NOT NULL DEFAULT 0;`,

	// 17: a cup's description / rules, written by the host and editable later.
	`ALTER TABLE tournaments ADD COLUMN IF NOT EXISTS description TEXT;`,

	// 18: a cup's cover picture (16:9 banner).
	`ALTER TABLE tournaments ADD COLUMN IF NOT EXISTS cover_url TEXT;
	CREATE TABLE IF NOT EXISTS tournament_covers (
		tournament_id TEXT PRIMARY KEY REFERENCES tournaments(id) ON DELETE CASCADE,
		image BYTEA NOT NULL,
		updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
	);`,

	// 19: knockout 3rd-place match (the two semi-final losers), played
	// alongside the final.
	`ALTER TABLE matches ADD COLUMN IF NOT EXISTS third_place BOOLEAN NOT NULL DEFAULT FALSE;`,

	// 20: match chat between the two players, and "I'm ready" alerts (kind 'ping').
	`CREATE TABLE IF NOT EXISTS match_messages (
		id TEXT PRIMARY KEY,
		match_id TEXT NOT NULL REFERENCES matches(id) ON DELETE CASCADE,
		user_id TEXT NOT NULL,
		kind TEXT NOT NULL DEFAULT 'text',
		body TEXT NOT NULL DEFAULT '',
		created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
	);
	CREATE INDEX IF NOT EXISTS idx_match_messages_match ON match_messages (match_id, created_at);`,

	// 21: a player asked to end an unplayed 1v1 (the other player agrees, or it
	// ends by itself if they don't answer).
	`ALTER TABLE matches ADD COLUMN IF NOT EXISTS end_requested_by TEXT;
	ALTER TABLE matches ADD COLUMN IF NOT EXISTS end_requested_at TIMESTAMPTZ;
	ALTER TABLE matches ADD COLUMN IF NOT EXISTS end_reason TEXT;`,

	// 22: match settings (CODM mode, map, score/time limit, loadout rules) for
	// cups, challenges and matches; Free-for-All cups (everyone in one game
	// room: a start time, the room the host posts, and the result).
	`ALTER TABLE tournaments ADD COLUMN IF NOT EXISTS settings JSONB;
	ALTER TABLE tournaments ADD COLUMN IF NOT EXISTS starts_at TIMESTAMPTZ;
	ALTER TABLE tournaments ADD COLUMN IF NOT EXISTS room_code TEXT;
	ALTER TABLE tournaments ADD COLUMN IF NOT EXISTS room_pass TEXT;
	ALTER TABLE tournaments ADD COLUMN IF NOT EXISTS room_note TEXT;
	ALTER TABLE tournaments ADD COLUMN IF NOT EXISTS room_at TIMESTAMPTZ;
	ALTER TABLE tournaments ADD COLUMN IF NOT EXISTS reminded_at TIMESTAMPTZ;
	ALTER TABLE tournaments ADD COLUMN IF NOT EXISTS host_alerted_at TIMESTAMPTZ;
	ALTER TABLE tournament_players ADD COLUMN IF NOT EXISTS score INT;
	ALTER TABLE escrow ADD COLUMN IF NOT EXISTS settings JSONB;
	ALTER TABLE matches ADD COLUMN IF NOT EXISTS settings JSONB;
	CREATE TABLE IF NOT EXISTS tournament_results (
		tournament_id TEXT PRIMARY KEY REFERENCES tournaments(id) ON DELETE CASCADE,
		image BYTEA,
		submitted_by TEXT,
		created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
	);`,

	// 23: admin roles. Each admin has a list of powers (cups, disputes,
	// withdrawals, support, users, money). The owner (ADMIN_EMAIL) has all of
	// them and is the only one who can add or remove admins. Existing admins
	// keep full powers. admin_log records who did what.
	`CREATE TABLE IF NOT EXISTS admin_roles (
		user_id TEXT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
		perms TEXT[] NOT NULL DEFAULT '{}',
		added_by TEXT,
		created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
		updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
	);
	INSERT INTO admin_roles (user_id, perms, added_by)
		SELECT id, ARRAY['cups','disputes','withdrawals','support','users','money'], 'migration' FROM users WHERE is_admin
		ON CONFLICT DO NOTHING;
	CREATE TABLE IF NOT EXISTS admin_log (
		id BIGSERIAL PRIMARY KEY,
		actor_id TEXT,
		action TEXT NOT NULL,
		target TEXT,
		detail TEXT,
		created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
	);
	CREATE INDEX IF NOT EXISTS idx_admin_log_time ON admin_log (created_at DESC);`,

	// 24: teams (2v2 to 5v5). Saved teams with a captain and members; line-ups
	// per challenge (ref = challenge id); a team challenge records its size and
	// team names on the escrow row.
	`CREATE TABLE IF NOT EXISTS teams (
		id TEXT PRIMARY KEY,
		name TEXT NOT NULL,
		tag TEXT NOT NULL,
		game TEXT NOT NULL,
		captain_id TEXT NOT NULL REFERENCES users(id),
		created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
		deleted_at TIMESTAMPTZ
	);
	CREATE UNIQUE INDEX IF NOT EXISTS idx_teams_name ON teams (game, LOWER(name)) WHERE deleted_at IS NULL;
	CREATE TABLE IF NOT EXISTS team_members (
		team_id TEXT NOT NULL REFERENCES teams(id) ON DELETE CASCADE,
		user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		status TEXT NOT NULL DEFAULT 'invited',
		invited_by TEXT,
		created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
		joined_at TIMESTAMPTZ,
		PRIMARY KEY (team_id, user_id)
	);
	CREATE INDEX IF NOT EXISTS idx_team_members_user ON team_members (user_id);
	CREATE TABLE IF NOT EXISTS lineups (
		ref TEXT NOT NULL,
		side TEXT NOT NULL,
		user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		created_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
		PRIMARY KEY (ref, user_id)
	);
	CREATE INDEX IF NOT EXISTS idx_lineups_user ON lineups (user_id);
	ALTER TABLE escrow ADD COLUMN IF NOT EXISTS team_size INT NOT NULL DEFAULT 1;
	ALTER TABLE escrow ADD COLUMN IF NOT EXISTS home_team TEXT;
	ALTER TABLE escrow ADD COLUMN IF NOT EXISTS away_team TEXT;`,

	// 25: admin tools. Ban / suspend / mute, forced sign-out, last seen,
	// private admin notes on players, and on/off switches the owner can change.
	`ALTER TABLE users ADD COLUMN IF NOT EXISTS banned BOOLEAN NOT NULL DEFAULT FALSE;
	ALTER TABLE users ADD COLUMN IF NOT EXISTS suspended_until TIMESTAMPTZ;
	ALTER TABLE users ADD COLUMN IF NOT EXISTS muted_until TIMESTAMPTZ;
	ALTER TABLE users ADD COLUMN IF NOT EXISTS restrict_reason TEXT;
	ALTER TABLE users ADD COLUMN IF NOT EXISTS sessions_revoked_at TIMESTAMPTZ;
	ALTER TABLE users ADD COLUMN IF NOT EXISTS last_seen_at TIMESTAMPTZ;
	CREATE TABLE IF NOT EXISTS admin_notes (
		id BIGSERIAL PRIMARY KEY,
		user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		author_id TEXT,
		body TEXT NOT NULL,
		created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
	);
	CREATE INDEX IF NOT EXISTS idx_admin_notes_user ON admin_notes (user_id, created_at DESC);
	CREATE TABLE IF NOT EXISTS app_settings (
		key TEXT PRIMARY KEY,
		value TEXT NOT NULL,
		updated_by TEXT,
		updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
	);`,

	// 26: gameplay clips (video kept separately so lists stay light), likes,
	// rewards and the weekly winner. Owners keep admin roles: the owner row
	// gets the new "clips" power on next sign-in.
	`CREATE TABLE IF NOT EXISTS clips (
		id TEXT PRIMARY KEY,
		user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		game TEXT NOT NULL,
		title TEXT NOT NULL,
		seconds INT NOT NULL DEFAULT 0,
		content_type TEXT NOT NULL,
		size_bytes INT NOT NULL DEFAULT 0,
		poster BYTEA,
		status TEXT NOT NULL DEFAULT 'pending',
		reason TEXT,
		featured BOOLEAN NOT NULL DEFAULT FALSE,
		rewarded BIGINT NOT NULL DEFAULT 0,
		rewarded_at TIMESTAMPTZ,
		week_win TIMESTAMPTZ,
		reviewed_by TEXT,
		reviewed_at TIMESTAMPTZ,
		media_deleted BOOLEAN NOT NULL DEFAULT FALSE,
		created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
	);
	CREATE INDEX IF NOT EXISTS idx_clips_status ON clips (status, created_at DESC);
	CREATE INDEX IF NOT EXISTS idx_clips_user ON clips (user_id, created_at DESC);
	CREATE TABLE IF NOT EXISTS clip_media (
		clip_id TEXT PRIMARY KEY REFERENCES clips(id) ON DELETE CASCADE,
		data BYTEA NOT NULL
	);
	CREATE TABLE IF NOT EXISTS clip_likes (
		clip_id TEXT NOT NULL REFERENCES clips(id) ON DELETE CASCADE,
		user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
		PRIMARY KEY (clip_id, user_id)
	);`,

	// 27: cup chat rooms, direct messages and blocks.
	`CREATE TABLE IF NOT EXISTS cup_messages (
		id TEXT PRIMARY KEY,
		tournament_id TEXT NOT NULL REFERENCES tournaments(id) ON DELETE CASCADE,
		user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		body TEXT NOT NULL,
		created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
	);
	CREATE INDEX IF NOT EXISTS idx_cup_messages ON cup_messages (tournament_id, created_at DESC);
	CREATE TABLE IF NOT EXISTS dm_messages (
		id TEXT PRIMARY KEY,
		from_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		to_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		body TEXT NOT NULL,
		read_at TIMESTAMPTZ,
		created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
	);
	CREATE INDEX IF NOT EXISTS idx_dm_pair ON dm_messages (from_id, to_id, created_at DESC);
	CREATE INDEX IF NOT EXISTS idx_dm_to ON dm_messages (to_id, read_at);
	CREATE TABLE IF NOT EXISTS dm_blocks (
		blocker TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		blocked TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
		PRIMARY KEY (blocker, blocked)
	);`,

	// 28: admin watch list (alert when a starred player comes online).
	`CREATE TABLE IF NOT EXISTS admin_watch (
		admin_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
		PRIMARY KEY (admin_id, user_id)
	);`,

	// 29: Android app installs: Firebase Cloud Messaging tokens ("fcm") and
	// backup-connection keys ("socket") for phones without Google services.
	`CREATE TABLE IF NOT EXISTS device_tokens (
		token TEXT PRIMARY KEY,
		user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		kind TEXT NOT NULL,
		created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
		last_seen TIMESTAMPTZ NOT NULL DEFAULT NOW()
	);
	CREATE INDEX IF NOT EXISTS device_tokens_user ON device_tokens (user_id);`,

	// 30: the public addresses the server has sent from (Flutterwave's
	// transfer whitelist), which update used each one, and transfer results.
	`CREATE TABLE IF NOT EXISTS server_ips (
		ip TEXT PRIMARY KEY,
		first_seen TIMESTAMPTZ NOT NULL DEFAULT NOW(),
		last_seen TIMESTAMPTZ NOT NULL DEFAULT NOW(),
		versions TEXT[] NOT NULL DEFAULT '{}',
		ok INT NOT NULL DEFAULT 0,
		refused INT NOT NULL DEFAULT 0,
		added BOOLEAN NOT NULL DEFAULT FALSE
	);
	CREATE TABLE IF NOT EXISTS server_ip_events (
		id BIGSERIAL PRIMARY KEY,
		ip TEXT NOT NULL,
		version TEXT NOT NULL DEFAULT '',
		event TEXT NOT NULL,
		at TIMESTAMPTZ NOT NULL DEFAULT NOW()
	);`,

	// 31: what the payment provider says about each payout (checked by the
	// server, not only by webhook), and when each provider's webhook last arrived.
	`ALTER TABLE withdrawals
		ADD COLUMN IF NOT EXISTS provider_status TEXT NOT NULL DEFAULT '',
		ADD COLUMN IF NOT EXISTS provider_message TEXT NOT NULL DEFAULT '',
		ADD COLUMN IF NOT EXISTS checked_at TIMESTAMPTZ,
		ADD COLUMN IF NOT EXISTS confirmed_at TIMESTAMPTZ,
		ADD COLUMN IF NOT EXISTS confirmed_via TEXT NOT NULL DEFAULT '';
	CREATE TABLE IF NOT EXISTS webhook_seen (
		provider TEXT PRIMARY KEY,
		last_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
		last_event TEXT NOT NULL DEFAULT '',
		count BIGINT NOT NULL DEFAULT 0
	);`,

	// 32: Free-for-All cups hosted by a player: who runs the game room (a
	// volunteer, or picked when nobody does), who already missed their turn,
	// and each player's own result report (paid when reports agree).
	`ALTER TABLE tournaments
		ADD COLUMN IF NOT EXISTS room_host_id TEXT,
		ADD COLUMN IF NOT EXISTS room_host_since TIMESTAMPTZ,
		ADD COLUMN IF NOT EXISTS room_host_skipped TEXT[] NOT NULL DEFAULT '{}',
		ADD COLUMN IF NOT EXISTS ffa_disputed_at TIMESTAMPTZ;
	CREATE TABLE IF NOT EXISTS ffa_reports (
		tournament_id TEXT NOT NULL REFERENCES tournaments(id) ON DELETE CASCADE,
		user_id TEXT NOT NULL,
		scores JSONB NOT NULL,
		winner TEXT NOT NULL,
		image BYTEA NOT NULL,
		created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
		PRIMARY KEY (tournament_id, user_id)
	);`,

	// 33: game communities: members (and mods), live chat, squad posts and
	// announcements, and reports on chat messages.
	`CREATE TABLE IF NOT EXISTS community_members (
		game TEXT NOT NULL,
		user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		role TEXT NOT NULL DEFAULT 'member',
		muted_until TIMESTAMPTZ,
		joined_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
		PRIMARY KEY (game, user_id)
	);
	CREATE INDEX IF NOT EXISTS idx_community_members_user ON community_members (user_id);
	CREATE TABLE IF NOT EXISTS community_messages (
		id TEXT PRIMARY KEY,
		game TEXT NOT NULL,
		user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		body TEXT NOT NULL,
		reply_to TEXT,
		deleted_by TEXT,
		created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
	);
	CREATE INDEX IF NOT EXISTS idx_community_messages ON community_messages (game, created_at DESC);
	CREATE TABLE IF NOT EXISTS community_posts (
		id TEXT PRIMARY KEY,
		game TEXT NOT NULL,
		user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		kind TEXT NOT NULL,
		body TEXT NOT NULL,
		mode TEXT NOT NULL DEFAULT '',
		game_rank TEXT NOT NULL DEFAULT '',
		slots INT NOT NULL DEFAULT 0,
		closed BOOLEAN NOT NULL DEFAULT FALSE,
		expires_at TIMESTAMPTZ,
		created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
	);
	CREATE INDEX IF NOT EXISTS idx_community_posts ON community_posts (game, created_at DESC);
	CREATE TABLE IF NOT EXISTS community_post_joins (
		post_id TEXT NOT NULL REFERENCES community_posts(id) ON DELETE CASCADE,
		user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
		PRIMARY KEY (post_id, user_id)
	);
	CREATE TABLE IF NOT EXISTS community_reports (
		message_id TEXT NOT NULL REFERENCES community_messages(id) ON DELETE CASCADE,
		reporter TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		reason TEXT NOT NULL DEFAULT '',
		created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
		PRIMARY KEY (message_id, reporter)
	);`,

	// 34: team cups (2v2 ... 5v5). A saved team enters through its captain, or
	// solo players wait in a pool and are grouped into "Mix" teams. Only
	// captains are in tournament_players (the bracket); every player is here.
	// Prizes are per player; the MVP of the winning team gets mvp_prizes
	// instead of their share.
	`ALTER TABLE tournaments ADD COLUMN IF NOT EXISTS team_size INT NOT NULL DEFAULT 1;
	ALTER TABLE tournaments ADD COLUMN IF NOT EXISTS mvp_prizes JSONB;
	ALTER TABLE tournaments ADD COLUMN IF NOT EXISTS mvp_id TEXT;
	CREATE TABLE IF NOT EXISTS tournament_team_players (
		tournament_id TEXT NOT NULL REFERENCES tournaments(id) ON DELETE CASCADE,
		user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		captain_id TEXT,
		team_name TEXT NOT NULL DEFAULT '',
		team_id TEXT,
		joined_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
		PRIMARY KEY (tournament_id, user_id)
	);
	CREATE INDEX IF NOT EXISTS idx_tournament_team_players ON tournament_team_players (tournament_id, captain_id);
	CREATE INDEX IF NOT EXISTS idx_tournament_team_players_user ON tournament_team_players (user_id);`,

	// 35: scheduled cups. A cup with a start time waits for it (it doesn't
	// start the moment it fills). checkin: players (captains for team cups)
	// tap "I'm here" in the 30 minutes before; no-shows are replaced from the
	// waitlist at start time. daily_reminded_on: one countdown a day.
	`ALTER TABLE tournaments ADD COLUMN IF NOT EXISTS checkin BOOLEAN NOT NULL DEFAULT FALSE;
	ALTER TABLE tournaments ADD COLUMN IF NOT EXISTS daily_reminded_on DATE;
	ALTER TABLE tournaments ADD COLUMN IF NOT EXISTS checkin_alerted_at TIMESTAMPTZ;
	ALTER TABLE tournament_players ADD COLUMN IF NOT EXISTS checked_in_at TIMESTAMPTZ;
	CREATE TABLE IF NOT EXISTS tournament_waitlist (
		tournament_id TEXT NOT NULL REFERENCES tournaments(id) ON DELETE CASCADE,
		user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		joined_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
		checked_in_at TIMESTAMPTZ,
		PRIMARY KEY (tournament_id, user_id)
	);`,
	// 36: live streams are remembered across updates (they used to live only
	// in memory, so every deploy ended them).
	`CREATE TABLE IF NOT EXISTS live_streams (
		id TEXT PRIMARY KEY,
		host_id TEXT NOT NULL,
		host_name TEXT NOT NULL DEFAULT '',
		title TEXT NOT NULL DEFAULT '',
		game TEXT NOT NULL DEFAULT '',
		match_id TEXT NOT NULL DEFAULT '',
		started_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
		app_key TEXT NOT NULL DEFAULT ''
	);`,
	// 37: big public files can live in Cloudflare R2 (services/media.go).
	// r2_objects lists every uploaded key so unused ones can be deleted.
	`CREATE TABLE IF NOT EXISTS r2_objects (
		key TEXT PRIMARY KEY,
		created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
	);
	ALTER TABLE avatars ADD COLUMN IF NOT EXISTS r2_key TEXT;
	ALTER TABLE avatars ALTER COLUMN image DROP NOT NULL;
	ALTER TABLE tournament_covers ADD COLUMN IF NOT EXISTS r2_key TEXT;
	ALTER TABLE tournament_covers ALTER COLUMN image DROP NOT NULL;
	ALTER TABLE cup_sponsor_media ADD COLUMN IF NOT EXISTS r2_key TEXT;
	ALTER TABLE cup_sponsor_media ALTER COLUMN data DROP NOT NULL;
	ALTER TABLE clip_media ADD COLUMN IF NOT EXISTS r2_key TEXT;
	ALTER TABLE clip_media ALTER COLUMN data DROP NOT NULL;
	ALTER TABLE clips ADD COLUMN IF NOT EXISTS poster_key TEXT;
	CREATE INDEX IF NOT EXISTS idx_avatars_r2 ON avatars (r2_key) WHERE r2_key IS NOT NULL;
	CREATE INDEX IF NOT EXISTS idx_covers_r2 ON tournament_covers (r2_key) WHERE r2_key IS NOT NULL;
	CREATE INDEX IF NOT EXISTS idx_sponsor_media_r2 ON cup_sponsor_media (r2_key) WHERE r2_key IS NOT NULL;
	CREATE INDEX IF NOT EXISTS idx_clip_media_r2 ON clip_media (r2_key) WHERE r2_key IS NOT NULL;
	CREATE INDEX IF NOT EXISTS idx_clips_poster_r2 ON clips (poster_key) WHERE poster_key IS NOT NULL;`,
	// 38: co-sponsored bounties: people not playing add to a bounty's prize
	// (services/bountysponsors.go). status: held | paid | refunded.
	`CREATE TABLE IF NOT EXISTS bounty_sponsors (
		id BIGSERIAL PRIMARY KEY,
		challenge_id TEXT NOT NULL,
		user_id TEXT NOT NULL REFERENCES users(id),
		amount BIGINT NOT NULL,
		fee BIGINT NOT NULL DEFAULT 0,
		currency TEXT NOT NULL,
		status TEXT NOT NULL DEFAULT 'held',
		created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
	);
	CREATE INDEX IF NOT EXISTS idx_bounty_sponsors_challenge ON bounty_sponsors (challenge_id, status);
	CREATE INDEX IF NOT EXISTS idx_bounty_sponsors_user ON bounty_sponsors (user_id, created_at DESC);`,
}

// RunMigrations applies any migrations not yet recorded in schema_migrations.
func RunMigrations(ctx context.Context) error {
	if Pool == nil {
		log.Println("[INFO] Skipping migrations, no database connection")
		return nil
	}

	if _, err := Pool.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version INT PRIMARY KEY,
		applied_at TIMESTAMPTZ DEFAULT NOW()
	)`); err != nil {
		return fmt.Errorf("create schema_migrations: %w", err)
	}

	for i, sql := range migrations {
		version := i + 1
		var exists bool
		if err := Pool.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM schema_migrations WHERE version = $1)", version).Scan(&exists); err != nil {
			return fmt.Errorf("check migration %d: %w", version, err)
		}
		if exists {
			continue
		}

		tx, err := Pool.Begin(ctx)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, sql); err != nil {
			tx.Rollback(ctx)
			return fmt.Errorf("migration %d: %w", version, err)
		}
		if _, err := tx.Exec(ctx, "INSERT INTO schema_migrations (version) VALUES ($1)", version); err != nil {
			tx.Rollback(ctx)
			return fmt.Errorf("record migration %d: %w", version, err)
		}
		if err := tx.Commit(ctx); err != nil {
			return err
		}
		log.Printf("[INFO] Applied migration %d", version)
	}

	log.Println("[INFO] Database migrations up to date")
	return nil
}
