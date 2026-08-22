using System.Text.Json;
using System.Text.Json.Serialization;

namespace SpireRace.Models;

public sealed class ApiError
{
    [JsonPropertyName("error")] public ApiErrorBody? Error { get; set; }
}

public sealed class ApiErrorBody
{
    [JsonPropertyName("code")] public string Code { get; set; } = "error";
    [JsonPropertyName("message")] public string Message { get; set; } = "请求失败";
}

public sealed class AuthResponse
{
    [JsonPropertyName("access_token")] public string AccessToken { get; set; } = "";
    [JsonPropertyName("refresh_token")] public string RefreshToken { get; set; } = "";
    [JsonPropertyName("player")] public PlayerDto? Player { get; set; }
    [JsonPropertyName("status")] public string Status { get; set; } = "";
}

public sealed class SteamStartResponse
{
    [JsonPropertyName("device_code")] public string DeviceCode { get; set; } = "";
    [JsonPropertyName("verification_url")] public string VerificationUrl { get; set; } = "";
    [JsonPropertyName("poll_interval")] public int PollInterval { get; set; } = 2;
}

public sealed class PlayerDto
{
    [JsonPropertyName("id")] public string Id { get; set; } = "";
    [JsonPropertyName("display_name")] public string DisplayName { get; set; } = "";
    [JsonPropertyName("steam_id")] public string SteamId { get; set; } = "";
}

public sealed class RatingDto
{
    [JsonPropertyName("player_id")] public string PlayerId { get; set; } = "";
    [JsonPropertyName("season_id")] public string SeasonId { get; set; } = "";
    [JsonPropertyName("scope")] public string Scope { get; set; } = "";
    [JsonPropertyName("hero_id")] public string HeroId { get; set; } = "";
    [JsonPropertyName("value")] public int Value { get; set; } = 1000;
    [JsonPropertyName("games")] public int Games { get; set; }
    [JsonPropertyName("wins")] public int Wins { get; set; }
    [JsonPropertyName("losses")] public int Losses { get; set; }
}

public sealed class ProfileSummaryDto
{
    [JsonPropertyName("rating")] public int Rating { get; set; } = 1000;
    [JsonPropertyName("rank_name")] public string RankName { get; set; } = "涅奥试炼";
    [JsonPropertyName("games")] public int Games { get; set; }
    [JsonPropertyName("wins")] public int Wins { get; set; }
    [JsonPropertyName("losses")] public int Losses { get; set; }
    [JsonPropertyName("win_rate")] public double WinRate { get; set; }
}

public sealed class ProfileDto
{
    [JsonPropertyName("player")] public PlayerDto Player { get; set; } = new();
    [JsonPropertyName("season_id")] public string SeasonId { get; set; } = "";
    [JsonPropertyName("team_rating")] public RatingDto TeamRating { get; set; } = new();
    [JsonPropertyName("hero_ratings")] public Dictionary<string, RatingDto> HeroRatings { get; set; } = new();
    [JsonPropertyName("summary")] public ProfileSummaryDto Summary { get; set; } = new();
}

public sealed class FriendViewDto
{
    [JsonPropertyName("player_id")] public string PlayerId { get; set; } = "";
    [JsonPropertyName("display_name")] public string DisplayName { get; set; } = "";
    [JsonPropertyName("status")] public string Status { get; set; } = "";
    [JsonPropertyName("online")] public bool Online { get; set; }
    [JsonPropertyName("rating")] public int Rating { get; set; }
    [JsonPropertyName("rank_name")] public string RankName { get; set; } = "";
    [JsonPropertyName("games")] public int Games { get; set; }
    [JsonPropertyName("wins")] public int Wins { get; set; }
    [JsonPropertyName("win_rate")] public double WinRate { get; set; }
}

public sealed class PartyViewDto
{
    [JsonPropertyName("id")] public string Id { get; set; } = "";
    [JsonPropertyName("code")] public string Code { get; set; } = "";
    [JsonPropertyName("owner_id")] public string OwnerId { get; set; } = "";
    [JsonPropertyName("members")] public List<FriendViewDto> Members { get; set; } = [];
    [JsonPropertyName("created_at")] public DateTimeOffset CreatedAt { get; set; }
}

public sealed class RoomMemberViewDto
{
    [JsonPropertyName("player_id")] public string PlayerId { get; set; } = "";
    [JsonPropertyName("display_name")] public string DisplayName { get; set; } = "";
    [JsonPropertyName("online")] public bool Online { get; set; }
    [JsonPropertyName("rating")] public int Rating { get; set; }
    [JsonPropertyName("rank_name")] public string RankName { get; set; } = "";
    [JsonPropertyName("team_index")] public int TeamIndex { get; set; }
    [JsonPropertyName("ready")] public bool Ready { get; set; }
    [JsonPropertyName("owner")] public bool Owner { get; set; }
}

public sealed class RoomViewDto
{
    [JsonPropertyName("id")] public string Id { get; set; } = "";
    [JsonPropertyName("code")] public string Code { get; set; } = "";
    [JsonPropertyName("owner_id")] public string OwnerId { get; set; } = "";
    [JsonPropertyName("name")] public string Name { get; set; } = "";
    [JsonPropertyName("team_size")] public int TeamSize { get; set; }
    [JsonPropertyName("rules")] public RuleSetDto Rules { get; set; } = new();
    [JsonPropertyName("members")] public List<RoomMemberViewDto> Members { get; set; } = [];
    [JsonPropertyName("created_at")] public DateTimeOffset CreatedAt { get; set; }
}

public sealed class QueueRequestDto
{
    [JsonPropertyName("mode")] public string Mode { get; set; } = "casual";
    [JsonPropertyName("team_size")] public int TeamSize { get; set; } = 1;
    [JsonPropertyName("hero_id")] public string HeroId { get; set; } = "ironclad";
    [JsonPropertyName("party_id")] public string PartyId { get; set; } = "";
    [JsonPropertyName("ping_ms")] public int PingMs { get; set; } = 30;
}

public sealed class RuleSetDto
{
    [JsonPropertyName("seed")] public string Seed { get; set; } = "";
    [JsonPropertyName("ascension")] public int Ascension { get; set; }
    [JsonPropertyName("combat_sl")] public int CombatSl { get; set; }
    [JsonPropertyName("room_sl")] public int RoomSl { get; set; }
    [JsonPropertyName("retry_enabled")] public bool RetryEnabled { get; set; }
    [JsonPropertyName("duration_seconds")] public int DurationSeconds { get; set; }
}

public sealed class MatchAssignmentDto
{
    [JsonPropertyName("match_id")] public string MatchId { get; set; } = "";
    [JsonPropertyName("team_id")] public string TeamId { get; set; } = "";
    [JsonPropertyName("team_index")] public int TeamIndex { get; set; }
    [JsonPropertyName("team_size")] public int TeamSize { get; set; }
    [JsonPropertyName("hero_id")] public string HeroId { get; set; } = "";
    [JsonPropertyName("steam_lobby_role")] public string SteamLobbyRole { get; set; } = "join";
    [JsonPropertyName("start_at")] public DateTimeOffset StartAt { get; set; }
    [JsonPropertyName("rules")] public RuleSetDto Rules { get; set; } = new();
    [JsonPropertyName("assigned_player_id")] public string AssignedPlayerId { get; set; } = "";
}

public sealed class RealtimeEnvelope
{
    [JsonPropertyName("type")] public string Type { get; set; } = "";
    [JsonPropertyName("request_id")] public string RequestId { get; set; } = "";
    [JsonPropertyName("payload")] public JsonElement Payload { get; set; }
}

public sealed class IntegrityReportDto
{
    [JsonPropertyName("game_version")] public string GameVersion { get; set; } = "";
    [JsonPropertyName("game_sha256")] public string GameSha256 { get; set; } = "";
    [JsonPropertyName("pck_sha256")] public string PckSha256 { get; set; } = "";
    [JsonPropertyName("mod_sha256")] public string ModSha256 { get; set; } = "";
    [JsonPropertyName("loaded_assemblies")] public List<string> LoadedAssemblies { get; set; } = [];
    [JsonPropertyName("harmony_patch_owners")] public List<string> HarmonyPatchOwners { get; set; } = [];
    [JsonPropertyName("native_modules")] public Dictionary<string, string> NativeModules { get; set; } = new();
    [JsonPropertyName("device_public_key")] public string DevicePublicKey { get; set; } = "";
}

public sealed class IntegrityDecisionDto
{
    [JsonPropertyName("certified")] public bool Certified { get; set; }
    [JsonPropertyName("risk_score")] public int RiskScore { get; set; }
    [JsonPropertyName("reasons")] public List<string> Reasons { get; set; } = [];
}

public sealed class TelemetryEventDto
{
    [JsonPropertyName("match_id")] public string MatchId { get; set; } = "";
    [JsonPropertyName("team_id")] public string TeamId { get; set; } = "";
    [JsonPropertyName("sequence")] public ulong Sequence { get; set; }
    [JsonPropertyName("client_unix_ms")] public long ClientUnixMs { get; set; }
    [JsonPropertyName("event_type")] public string EventType { get; set; } = "";
    [JsonPropertyName("payload")] public Dictionary<string, object?> Payload { get; set; } = new();
    [JsonPropertyName("previous_hash")] public string PreviousHash { get; set; } = "";
    [JsonPropertyName("hash")] public string Hash { get; set; } = "";
    [JsonPropertyName("signature")] public string Signature { get; set; } = "";
}

public sealed class RaceSettings
{
    public const string OfficialApiUrl = "https://spirerace.site";
    public string ApiUrl { get; set; } = OfficialApiUrl;
    [JsonIgnore] public string AccessToken { get; set; } = "";
    [JsonIgnore] public string RefreshToken { get; set; } = "";
    public string ProtectedAccessToken { get; set; } = "";
    public string ProtectedRefreshToken { get; set; } = "";
    public string PlayerId { get; set; } = "";
    public string DisplayName { get; set; } = "本地攀塔者";
    public string PartyId { get; set; } = "";
    public string RoomId { get; set; } = "";
    [JsonIgnore] public string DevicePrivateKey { get; set; } = "";
    public string ProtectedDevicePrivateKey { get; set; } = "";
    public string PckSha256 { get; set; } = "";
    public long PckSize { get; set; }
    public long PckWriteTicks { get; set; }
    public MatchAssignmentDto? ActiveMatch { get; set; }
    public string PendingOfficialSlKind { get; set; } = "";
    public int CombatSlRemaining { get; set; }
    public int RoomSlRemaining { get; set; }
    public float MenuButtonX { get; set; } = 48;
    public float MenuButtonY { get; set; } = 48;
    public float HudX { get; set; } = 24;
    public float HudY { get; set; } = 170;
    public int LayoutVersion { get; set; }
}
