package domain

import "time"

type QueueMode string

const (
	ModeCasual QueueMode = "casual"
	ModeRanked QueueMode = "ranked"
	ModeCustom QueueMode = "custom"
)

type HeroID string

const (
	HeroIronclad    HeroID = "ironclad"
	HeroSilent      HeroID = "silent"
	HeroNecrobinder HeroID = "necrobinder"
	HeroRegent      HeroID = "regent"
	HeroDefect      HeroID = "defect"
)

var PlayableHeroes = map[HeroID]struct{}{
	HeroIronclad: {}, HeroSilent: {}, HeroNecrobinder: {}, HeroRegent: {}, HeroDefect: {},
}

type RunStatus string

const (
	StatusReady     RunStatus = "ready"
	StatusRunning   RunStatus = "running"
	StatusDead      RunStatus = "dead"
	StatusVictory   RunStatus = "victory"
	StatusAbandoned RunStatus = "abandoned"
)

type VerificationState string

const (
	VerificationPending  VerificationState = "pending"
	VerificationVerified VerificationState = "verified"
	VerificationReview   VerificationState = "under_review"
	VerificationRejected VerificationState = "rejected"
)

type RuleSet struct {
	Seed            string `json:"seed"`
	Ascension       int    `json:"ascension"`
	CombatSL        int    `json:"combat_sl"`
	RoomSL          int    `json:"room_sl"`
	RetryEnabled    bool   `json:"retry_enabled"`
	DurationSeconds int    `json:"duration_seconds"`
}

type QueueRequest struct {
	Mode     QueueMode `json:"mode"`
	TeamSize int       `json:"team_size"`
	HeroID   HeroID    `json:"hero_id,omitempty"`
	PartyID  string    `json:"party_id,omitempty"`
	PingMS   int       `json:"ping_ms"`
}

type Party struct {
	ID        string    `json:"id"`
	Code      string    `json:"code"`
	OwnerID   string    `json:"owner_id"`
	Members   []string  `json:"members"`
	CreatedAt time.Time `json:"created_at"`
}

type Player struct {
	ID          string    `json:"id"`
	SteamID     string    `json:"steam_id,omitempty"`
	DisplayName string    `json:"display_name"`
	CreatedAt   time.Time `json:"created_at"`
	BannedUntil time.Time `json:"banned_until,omitempty"`
}

type Friendship struct {
	PlayerA     string    `json:"player_a"`
	PlayerB     string    `json:"player_b"`
	RequestedBy string    `json:"requested_by"`
	Status      string    `json:"status"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

type FriendView struct {
	PlayerID    string  `json:"player_id"`
	DisplayName string  `json:"display_name"`
	Status      string  `json:"status"`
	Online      bool    `json:"online"`
	Rating      int     `json:"rating"`
	RankName    string  `json:"rank_name"`
	Games       int     `json:"games"`
	Wins        int     `json:"wins"`
	WinRate     float64 `json:"win_rate"`
}

type RatingScope string

const (
	ScopeTeam       RatingScope = "team"
	Scope1v1        RatingScope = "1v1"
	ScopeCasualTeam RatingScope = "casual_team"
	ScopeCasual1v1  RatingScope = "casual_1v1"
)

type Rating struct {
	PlayerID  string      `json:"player_id"`
	SeasonID  string      `json:"season_id"`
	Scope     RatingScope `json:"scope"`
	HeroID    HeroID      `json:"hero_id,omitempty"`
	Value     int         `json:"value"`
	Games     int         `json:"games"`
	Wins      int         `json:"wins"`
	Losses    int         `json:"losses"`
	UpdatedAt time.Time   `json:"updated_at"`
}

type TeamProgress struct {
	TeamID             string    `json:"team_id"`
	Attempt            int       `json:"attempt"`
	CurrentFloor       int       `json:"current_floor"`
	BestFloor          int       `json:"best_floor"`
	BestFloorElapsedMS int64     `json:"best_floor_elapsed_ms"`
	VictoryElapsedMS   int64     `json:"victory_elapsed_ms,omitempty"`
	Status             RunStatus `json:"status"`
	CombatSLRemaining  int       `json:"combat_sl_remaining"`
	RoomSLRemaining    int       `json:"room_sl_remaining"`
	LastSequence       uint64    `json:"last_sequence"`
	StateChecksum      string    `json:"state_checksum,omitempty"`
	LastEventAt        time.Time `json:"last_event_at"`
	AbandonedAt        time.Time `json:"abandoned_at,omitempty"`
}

type Team struct {
	ID        string       `json:"id"`
	LobbyID   string       `json:"lobby_id,omitempty"`
	PlayerIDs []string     `json:"player_ids"`
	Heroes    []HeroID     `json:"heroes"`
	Rating    int          `json:"rating"`
	Progress  TeamProgress `json:"progress"`
}

type Match struct {
	ID                  string            `json:"id"`
	Mode                QueueMode         `json:"mode"`
	TeamSize            int               `json:"team_size"`
	Rules               RuleSet           `json:"rules"`
	Teams               [2]Team           `json:"teams"`
	CreatedAt           time.Time         `json:"created_at"`
	StartAt             time.Time         `json:"start_at"`
	StartScheduled      bool              `json:"start_scheduled"`
	CompletedAt         time.Time         `json:"completed_at,omitempty"`
	Verification        VerificationState `json:"verification"`
	WinnerTeamID        string            `json:"winner_team_id,omitempty"`
	Draw                bool              `json:"draw"`
	RatingDelta         int               `json:"rating_delta,omitempty"`
	InternalRatingDelta int               `json:"internal_rating_delta,omitempty"`
}

type IntegrityReport struct {
	GameVersion       string            `json:"game_version"`
	GameSHA256        string            `json:"game_sha256"`
	PckSHA256         string            `json:"pck_sha256"`
	ModSHA256         string            `json:"mod_sha256"`
	LoadedAssemblies  []string          `json:"loaded_assemblies"`
	HarmonyPatchOwner []string          `json:"harmony_patch_owners"`
	NativeModules     map[string]string `json:"native_modules"`
	DevicePublicKey   string            `json:"device_public_key"`
}

type IntegrityDecision struct {
	Certified bool     `json:"certified"`
	RiskScore int      `json:"risk_score"`
	Reasons   []string `json:"reasons"`
}

type TelemetryEvent struct {
	PlayerID     string         `json:"player_id,omitempty"`
	MatchID      string         `json:"match_id"`
	TeamID       string         `json:"team_id"`
	Sequence     uint64         `json:"sequence"`
	ClientUnixMS int64          `json:"client_unix_ms"`
	Type         string         `json:"event_type"`
	Payload      map[string]any `json:"payload"`
	PreviousHash string         `json:"previous_hash"`
	Hash         string         `json:"hash"`
	Signature    string         `json:"signature"`
}

type Room struct {
	ID        string       `json:"id"`
	Code      string       `json:"code"`
	OwnerID   string       `json:"owner_id"`
	Name      string       `json:"name"`
	TeamSize  int          `json:"team_size"`
	Rules     RuleSet      `json:"rules"`
	PlayerIDs []string     `json:"player_ids"`
	Members   []RoomMember `json:"members,omitempty"`
	CreatedAt time.Time    `json:"created_at"`
}

type RoomMember struct {
	PlayerID  string `json:"player_id"`
	TeamIndex int    `json:"team_index"`
	Ready     bool   `json:"ready"`
}

type Appeal struct {
	ID        string    `json:"id"`
	PlayerID  string    `json:"player_id"`
	MatchID   string    `json:"match_id,omitempty"`
	Kind      string    `json:"kind"`
	Message   string    `json:"message"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"created_at"`
}

type LeaderboardEntry struct {
	Position    int    `json:"position"`
	PlayerID    string `json:"player_id"`
	DisplayName string `json:"display_name"`
	Rating      int    `json:"rating"`
	Games       int    `json:"games"`
	Wins        int    `json:"wins"`
	RankName    string `json:"rank_name"`
}
