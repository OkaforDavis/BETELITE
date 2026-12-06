package services

// Game describes a title CrestArena supports for verified matches, plus the
// hints the OCR prompt needs to recognise a valid player-vs-player result.
type Game struct {
	ID           string        `json:"id"`
	Name         string        `json:"name"`
	Short        string        `json:"short"`
	NameHint     string        `json:"nameHint"`            // shown in the profile form
	IDHint       string        `json:"idHint"`              // where to find the in-game ID number
	Football     bool          `json:"football"`            // draws in knockouts go to penalties
	ResultScreen string        `json:"resultScreen"`        // what to screenshot, in plain words
	ModeHint     string        `json:"modeHint"`            // which game mode counts
	Room         RoomSpec      `json:"room"`                // how the two players meet in the game
	Settings     *SettingsSpec `json:"settings,omitempty"`  // room settings players pick (CODM)
	FFA          bool          `json:"ffa,omitempty"`       // can run Free-for-All cups (everyone in one room)
	FFAMax       int           `json:"ffaMax,omitempty"`    // most players in one Free-for-All room
	Formats      []string      `json:"formats"`             // cup formats that suit this game, in display order
	TeamSizes    []int         `json:"teamSizes,omitempty"` // team match sizes besides 1v1 (2 = 2v2, ...)
	ocrHints     string
}

// RoomSpec says how two players get into the same game room.
//
//   - Mode "host": one player creates a room in the game and posts its number
//     (and password or join link) on the match page; the other player joins.
//   - Mode "shared": CrestArena makes up the code and both players type it.
//
// Host "home" means the first-named player hosts and only they can post the
// room. Host "either" means whoever posts first becomes the host (Free Fire:
// only players with a Custom Room Card can create a room).
type RoomSpec struct {
	Mode      string   `json:"mode"`
	Host      string   `json:"host,omitempty"`
	CodeLabel string   `json:"codeLabel"`
	Password  bool     `json:"password,omitempty"`
	Link      bool     `json:"link,omitempty"` // the host may paste the game's join link
	HostSteps []string `json:"hostSteps"`      // for the host, or for both in "shared" mode
	JoinSteps []string `json:"joinSteps,omitempty"`
	Warning   string   `json:"warning,omitempty"`
}

// Cup formats. Football games play knockouts (with penalties), leagues and
// points tables; shooters play brackets, Swiss rounds and Free-for-All rooms
// (a league of everyone-plays-everyone makes little sense there).
var (
	footballFormats = []string{"knockout", "league", "swiss"}
	shooterFormats  = []string{"knockout", "swiss", "ffa"}
	mobaFormats     = []string{"knockout", "league", "swiss"}
)

// HasFormat reports whether cups of this game may use the format.
func (g *Game) HasFormat(f string) bool {
	if f == "ffa" && !g.FFA {
		return false
	}
	for _, x := range g.Formats {
		if x == f {
			return true
		}
	}
	return false
}

// FFALimit is the most players one Free-for-All room of this game takes.
func (g *Game) FFALimit() int {
	if g.FFAMax > 0 {
		return g.FFAMax
	}
	return FFAMaxPlayers
}

var supportedGames = []Game{
	{
		ID:       "fc_mobile",
		Formats:  footballFormats,
		Name:     "EA SPORTS FC Mobile",
		Short:    "FC Mobile",
		NameHint: "Your FC Mobile username, exactly as it appears on the Head-to-Head result screen.",
		IDHint:   "Optional. Lets your opponent find you in the game's Friends list.",
		Football: true, ResultScreen: "full-time result screen", ModeHint: "Quick Match, Head-to-Head or VS Attack vs a real player",
		Room: RoomSpec{
			Mode: "host", Host: "home", CodeLabel: "Room code", Link: true,
			HostSteps: []string{
				"Open FC Mobile and go to Play → Division Rivals → Quick Match.",
				"Create a lobby. Pick the mode your match uses (Head to Head unless the cup says VS Attack).",
				"Copy the room code (or the invite link) and paste it below.",
				"Wait in the lobby until your opponent joins, then start.",
			},
			JoinSteps: []string{
				"Wait for your opponent to post the room code here. You'll get a notification.",
				"Open FC Mobile and go to Play → Division Rivals → Quick Match.",
				"Join with the code (or tap the link below).",
			},
			Warning: "Both of you must use the same mode. Draws in a cup go to extra time and penalties, so turn those on.",
		},
		ocrHints: `EA SPORTS FC Mobile. Valid: Quick Match / Head-to-Head / VS Attack / friendly match against another human, on the FULL TIME result screen showing both usernames and the final score.
Reject: Scenario / Events / Campaign / "TARGET:" objectives, any match vs CPU/AI, the pause menu (RESUME / QUIT buttons, a running clock), replays, and screens that only show national/club team names without usernames.`,
	},
	{
		ID:       "efootball",
		Formats:  footballFormats,
		Name:     "eFootball",
		Short:    "eFootball",
		NameHint: "Your eFootball user name, exactly as it appears on the match result screen.",
		IDHint:   "Optional. Your eFootball User ID, so your opponent can add you as a friend.",
		Football: true, ResultScreen: "full-time result screen", ModeHint: "Friend Match vs a real player",
		TeamSizes: []int{2},
		Room: RoomSpec{
			Mode: "host", Host: "home", CodeLabel: "Match Room No.",
			HostSteps: []string{
				"Open eFootball and go to Match → Friend Match.",
				"Tap Create 1 vs 1 Match Room.",
				"Type the Match Room No. it shows into the box below.",
				"Stay in the room until your opponent joins, then start.",
			},
			JoinSteps: []string{
				"Wait for your opponent to post the Match Room No. here. You'll get a notification.",
				"Open eFootball and go to Match → Friend Match.",
				"Tap Search Match Room, enter the number and join.",
			},
		},
		ocrHints: `eFootball (Konami). Valid: Friend Match / online match against another human, on the full-time result screen showing both user names and the final score (with penalty shoot-out score if any).
Reject: matches vs COM/AI, Tour/Campaign events vs AI, pause menus, highlights, and screens without user names.`,
	},
	{
		ID:       "dls",
		Formats:  footballFormats,
		Name:     "Dream League Soccer",
		Short:    "DLS",
		NameHint: "Your DLS club name, exactly as it appears on the online match result screen.",
		IDHint:   "Optional. Your DLS friend code, if you have one.",
		Football: true, ResultScreen: "full-time result screen", ModeHint: "a Friend Match vs a real player",
		Room: RoomSpec{
			Mode: "shared", CodeLabel: "Friend Match code",
			HostSteps: []string{
				"Copy the code below. It's the same for both of you.",
				"Open DLS and go to Dream League Live → Friend Match.",
				"Type the code and tap OK. When you both have, the game connects you.",
			},
			Warning: "Friend Match (in the Dream League Live tab) unlocks after your first few Career matches (3 to 6, depending on the game version). Play those first if you haven't.",
		},
		ocrHints: `Dream League Soccer. Valid: Online / Friendly match against another human, on the full-time result screen showing both club names and the final score.
Reject: Career / Season / Cup matches vs AI, pause menus, replays, and screens without both club names.`,
	},
	{
		ID:           "codm",
		Name:         "Call of Duty: Mobile",
		Short:        "CODM",
		NameHint:     "Your Call of Duty: Mobile name, exactly as it shows on the match scoreboard.",
		IDHint:       "Optional. Your CODM UID, so your opponent can invite you.",
		ResultScreen: "final scoreboard (Victory / Defeat screen)",
		ModeHint:     "a 1v1 private room or Gunfight 1v1 vs a real player",
		Settings:     codmSettings,
		FFA:          true,
		FFAMax:       8,
		Formats:      shooterFormats,
		TeamSizes:    []int{2, 3, 5},
		Room: RoomSpec{
			Mode: "host", Host: "home", CodeLabel: "Room ID", Password: true,
			HostSteps: []string{
				"Open CODM and go to Multiplayer → the ≡ menu (top right) → Private.",
				"Set a password, and choose a 1v1 mode in the mode settings (bottom right).",
				"Type the Room ID and password below. Don't leave the room: the ID changes if you do.",
				"When your opponent joins, tap Start.",
			},
			JoinSteps: []string{
				"Wait for your opponent to post the Room ID here. You'll get a notification.",
				"Open CODM and go to Multiplayer → ≡ → Private → the home icon.",
				"Search the Room ID, enter the password and join.",
			},
		},
		ocrHints: `Call of Duty: Mobile (multiplayer). Valid: a finished 1v1 match against another human (private/custom room, or Gunfight 1v1), on the final MATCH RESULT / scoreboard screen (VICTORY or DEFEAT) showing both players' in-game names and the final team score.
Scoring: "score" is each side's final team score as shown at the top of the scoreboard (rounds won in Gunfight, points/kills in Team Deathmatch). There are no penalty shoot-outs: penalty_score must be null. List the side shown first (top or left) as LEFT.
Reject: Battle Royale results or placements, matches vs bots/AI or training, in-match HUD screens, kill-cams, lobby or loading screens, and scoreboards that don't show both players' names.`,
	},
	{
		ID:           "free_fire",
		Name:         "Free Fire",
		Short:        "Free Fire",
		NameHint:     "Your Free Fire nickname, exactly as it shows on the match result screen.",
		IDHint:       "Optional. Your Free Fire UID, so your opponent can add you.",
		ResultScreen: "final result screen (Booyah / Victory / Defeat)",
		ModeHint:     "a 1v1 custom room (Lone Wolf) vs a real player",
		Settings:     ffSettings,
		FFA:          true,
		FFAMax:       20,
		Formats:      shooterFormats,
		TeamSizes:    []int{2, 4},
		Room: RoomSpec{
			Mode: "host", Host: "either", CodeLabel: "Room ID", Password: true,
			HostSteps: []string{
				"Creating a room needs a Custom Room Card. If you have one, you host.",
				"Open Free Fire, tap the mode selector (top right) → Custom → Create. Choose Clash Squad (or Lone Wolf if your game lists it), set it to 1v1 and add a password.",
				"Type the Room ID and password below. The first player to post becomes the host.",
				"When your opponent joins, start the match.",
			},
			JoinSteps: []string{
				"Your opponent is hosting. Open Free Fire and go to Custom → Join.",
				"Enter the Room ID and password shown below.",
			},
			Warning: "One of you needs a Custom Room Card (from events, or bought in the game). If neither of you has one, report the match before the time runs out.",
		},
		ocrHints: `Garena Free Fire / Free Fire MAX. Valid: a finished 1v1 match against another human, in Lone Wolf mode or a 1v1 custom room (Clash Squad rules), on the final result screen (BOOYAH! / VICTORY or DEFEAT) showing both players' nicknames and the rounds each player won.
Scoring: "score" is the number of rounds each player won. There are no penalty shoot-outs: penalty_score must be null. List the side shown first (top or left) as LEFT.
Reject: Battle Royale placements (e.g. a "#1 BOOYAH" ranking of squads), training ground or bot matches, screens during a round, lobby screens, and screens without both nicknames.`,
	},
	{
		ID:           "pubg",
		Name:         "PUBG MOBILE",
		Short:        "PUBG Mobile",
		NameHint:     "Your PUBG Mobile name, exactly as it shows on the match result screen.",
		IDHint:       "Optional. Your PUBG Mobile Character ID, so your opponent can add you.",
		ResultScreen: "final result screen (Team Deathmatch scoreboard)",
		ModeHint:     "a 1v1 Team Deathmatch custom room vs a real player",
		Settings:     pubgSettings,
		FFA:          true,
		FFAMax:       20,
		Formats:      shooterFormats,
		TeamSizes:    []int{2, 4},
		Room: RoomSpec{
			Mode: "host", Host: "either", CodeLabel: "Room ID", Password: true,
			HostSteps: []string{
				"Creating a custom room needs a Room Card (from events or the shop). If you have one, you host.",
				"Open PUBG Mobile, tap the mode selector above Start, then Room (Custom Room) → Create.",
				"For a 1v1 choose Arena → Team Deathmatch (e.g. Warehouse) and set a password.",
				"Type the Room ID and password below. The first player to post becomes the host.",
				"When your opponent joins, start the match.",
			},
			JoinSteps: []string{
				"Your opponent is hosting. Open PUBG Mobile and go to Room (Custom Room).",
				"Search the Room ID, enter the password and join.",
			},
			Warning: "One of you needs a Room Card to create the room. If neither of you has one, report the match before the time runs out.",
		},
		ocrHints: `PUBG MOBILE. Valid: a finished Team Deathmatch / Arena match against another human in a custom room, on the final result screen showing both players' (or both teams') names and the final kill score of each side.
Scoring: "score" is each side's final team kill score as shown on the result screen. There are no penalty shoot-outs: penalty_score must be null. List the side shown first (top or left) as LEFT.
Reject: Classic / Battle Royale placement screens ("WINNER WINNER CHICKEN DINNER", rank #N of 100), matches vs bots or training grounds, in-match HUD screens, spectator views, lobby screens, and screens without both names.`,
	},
	{
		ID:           "mlbb",
		Name:         "Mobile Legends: Bang Bang",
		Short:        "MLBB",
		NameHint:     "Your Mobile Legends name, exactly as it shows on the match result screen.",
		IDHint:       "Your MLBB ID and Zone ID, like 123456789 (1234), so your opponent can add you as a friend and invite you.",
		ResultScreen: "final result screen (Victory / Defeat with both teams)",
		ModeHint:     "a 1v1 or 5v5 Custom match vs real players",
		Settings:     mlbbSettings,
		Formats:      mobaFormats,
		TeamSizes:    []int{5},
		Room: RoomSpec{
			Mode: "host", Host: "home", CodeLabel: "Room ID", Password: true,
			HostSteps: []string{
				"Open Mobile Legends and tap Custom (next to Classic and Rank) → Create Room.",
				"Pick the mode (Classic for a 1v1 duel or 5v5, or Brawl), turn bots off and set a password.",
				"Type the Room ID and password below. Keep the room open.",
				"When your opponent joins on the other side, start the match.",
			},
			JoinSteps: []string{
				"Wait for your opponent to post the Room ID here. You'll get a notification.",
				"Open Mobile Legends, tap Custom → Join Room, enter the Room ID and password.",
			},
			Warning: "Custom matches don't affect your rank. Menu names can differ slightly between game versions.",
		},
		ocrHints: `Mobile Legends: Bang Bang. Valid: a finished Custom match (Classic, Brawl or a 1v1 duel) between real players, on the final result screen showing VICTORY or DEFEAT and both teams' player names.
Scoring: give the side that won (VICTORY) score 1 and the side that lost (DEFEAT) score 0, even if the losing side had more kills (destroying the base wins). There are no penalty shoot-outs: penalty_score must be null. List the side shown first (top or left) as LEFT.
Reject: matches vs AI / bots or Practice mode, hero loading or draft screens, in-match screens, replays, and screens without both teams' names.`,
	},
	{
		ID:           "blood_strike",
		Name:         "Blood Strike",
		Short:        "Blood Strike",
		NameHint:     "Your Blood Strike name, exactly as it shows on the match result screen.",
		IDHint:       "Optional. Your Blood Strike player ID (on your profile), so your opponent can add you.",
		ResultScreen: "final result screen (Victory / Defeat scoreboard)",
		ModeHint:     "a 1v1 Squad Fight custom room vs a real player",
		Settings:     bloodStrikeSettings,
		FFA:          true,
		FFAMax:       20,
		Formats:      shooterFormats,
		TeamSizes:    []int{2, 4},
		Room: RoomSpec{
			Mode: "host", Host: "either", CodeLabel: "Room ID", Password: true,
			HostSteps: []string{
				"Creating a room needs a Room Card. If you have one, you host.",
				"Open Blood Strike, pick Squad Fight in the mode list, then tap Room (bottom left) → Create.",
				"Set it to 1v1 (or your team size), pick the map and set a password.",
				"Type the Room ID and password below. The first player to post becomes the host.",
				"When your opponent joins, start the match.",
			},
			JoinSteps: []string{
				"Your opponent is hosting. Open Blood Strike and tap Room (bottom left).",
				"Search the Room ID, enter the password and join.",
			},
			Warning: "One of you needs a Room Card to create the room. If neither of you has one, report the match before the time runs out.",
		},
		ocrHints: `Blood Strike (NetEase). Valid: a finished Squad Fight / Weapon Master match against another human in a custom room, on the final result screen (VICTORY or DEFEAT) showing both players' (or both teams') names and each side's final score (rounds won in Squad Fight, kills in Weapon Master).
Scoring: "score" is each side's final score as shown on the result screen. There are no penalty shoot-outs: penalty_score must be null. List the side shown first (top or left) as LEFT.
Reject: Battle Royale placement screens (rank #N), matches vs bots or training, in-match HUD screens, kill-cams, lobby screens, and screens without both names.`,
	},
}

// Games returns the supported games in display order.
func Games() []Game { return supportedGames }

// GameByID returns the game with the given id, or nil if unsupported.
func GameByID(id string) *Game {
	for i := range supportedGames {
		if supportedGames[i].ID == id {
			return &supportedGames[i]
		}
	}
	return nil
}
