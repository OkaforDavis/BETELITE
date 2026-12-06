package services

import "testing"

func TestGameFormats(t *testing.T) {
	cases := []struct {
		game, format string
		ok           bool
	}{
		{"fc_mobile", "knockout", true}, {"fc_mobile", "league", true}, {"fc_mobile", "ffa", false},
		{"codm", "knockout", true}, {"codm", "swiss", true}, {"codm", "ffa", true}, {"codm", "league", false},
		{"free_fire", "ffa", true}, {"free_fire", "league", false},
		{"pubg", "ffa", true}, {"pubg", "league", false},
		{"mlbb", "league", true}, {"mlbb", "knockout", true}, {"mlbb", "ffa", false},
		{"blood_strike", "ffa", true}, {"blood_strike", "swiss", true}, {"blood_strike", "league", false},
	}
	for _, c := range cases {
		if got := GameByID(c.game).HasFormat(c.format); got != c.ok {
			t.Errorf("%s %s: got %v want %v", c.game, c.format, got, c.ok)
		}
	}
	for _, g := range Games() {
		if len(g.Formats) == 0 {
			t.Errorf("%s has no cup formats", g.ID)
		}
	}
}

func TestFreeFireBattleRoyale(t *testing.T) {
	s, err := CheckFFA("free_fire", 20, &MatchSettings{Mode: "br", ScoreLimit: 50, Map: "Bermuda"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if s.ScoreLimit != 0 {
		t.Fatalf("Battle Royale has no score limit, got %d", s.ScoreLimit)
	}
	if got := SettingsSummary("free_fire", s); got != "Battle Royale · Most points wins · Bermuda" {
		t.Fatalf("summary = %q", got)
	}
	if _, err := CheckFFA("free_fire", 21, &MatchSettings{Mode: "br"}, nil); err == nil {
		t.Fatal("21 players should be refused")
	}
	if _, err := CheckFFA("codm", 9, &MatchSettings{Mode: "ffa"}, nil); err == nil {
		t.Fatal("CODM rooms take 8 at most")
	}
	if _, err := CleanSettings("free_fire", &MatchSettings{Mode: "br"}, "1v1"); err == nil {
		t.Fatal("Battle Royale can't be a 1v1")
	}
	if s, err := CleanSettings("free_fire", &MatchSettings{Mode: "clash_squad"}, "1v1"); err != nil || s.ScoreLimit != 4 {
		t.Fatalf("clash squad: %v %v", s, err)
	}
}
