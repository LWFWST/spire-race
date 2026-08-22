using System.Net;
using System.Net.Http.Headers;
using System.Net.Security;
using System.Net.WebSockets;
using System.Security.Cryptography;
using System.Security.Cryptography.X509Certificates;
using System.Diagnostics;
using System.Text;
using System.Text.Json;
using HarmonyLib;
using MegaCrit.Sts2.Core.Modding;
using MegaCrit.Sts2.Core.Nodes.Screens.MainMenu;
using SpireRace.Models;

namespace SpireRace.Infrastructure;

public sealed class RaceApiClient : IDisposable
{
    private static readonly JsonSerializerOptions Json = new()
    {
        PropertyNameCaseInsensitive = true,
        PropertyNamingPolicy = JsonNamingPolicy.SnakeCaseLower
    };

    private readonly HttpClient _http;
    private readonly CancellationTokenSource _shutdown = new();
    private readonly SemaphoreSlim _refreshLock = new(1, 1);
    private ClientWebSocket? _socket;
    private Task? _socketTask;
    private long _serverOffsetTicks;
    private long _clockUncertaintyTicks = TimeSpan.TicksPerSecond;
    private long _lastRoundTripTicks = TimeSpan.TicksPerSecond * 2;
    private int _hasPreciseClock;
    private int _connectionGeneration;

    public RaceSettings Settings { get; }
    public bool IsAuthenticated => !string.IsNullOrWhiteSpace(Settings.AccessToken);
    public DateTimeOffset ServerNow => DateTimeOffset.UtcNow + TimeSpan.FromTicks(Interlocked.Read(ref _serverOffsetTicks));
    public double ClockUncertaintyMilliseconds => TimeSpan.FromTicks(Interlocked.Read(ref _clockUncertaintyTicks)).TotalMilliseconds;
    public double LastRoundTripMilliseconds => TimeSpan.FromTicks(Interlocked.Read(ref _lastRoundTripTicks)).TotalMilliseconds;
    public event Action<RealtimeEnvelope>? RealtimeMessage;
    public event Action<string>? ConnectionStatus;
    public event Action<string>? AuthenticationChanged;

    public RaceApiClient(RaceSettings settings)
    {
        Settings = settings;
        _http = OfficialTlsPolicy.CreateHttpClient(TimeSpan.FromSeconds(15));
        UpdateAuthorization();
    }

    public void ObserveServerTime(DateTimeOffset serverTime)
    {
        if (Volatile.Read(ref _hasPreciseClock) == 0)
            Interlocked.Exchange(ref _serverOffsetTicks, (serverTime - DateTimeOffset.UtcNow).Ticks);
    }

    public async Task SynchronizeClockAsync(int samples = 3, CancellationToken cancellationToken = default)
    {
        samples = Math.Clamp(samples, 1, 8);
        TimeSpan bestRoundTrip = TimeSpan.MaxValue;
        TimeSpan bestOffset = TimeSpan.Zero;
        for (int index = 0; index < samples; index++)
        {
            DateTimeOffset sentAt = DateTimeOffset.UtcNow;
            long started = Stopwatch.GetTimestamp();
            JsonElement response = await SendAsync<JsonElement>(HttpMethod.Get, "/v1/time", null, false, cancellationToken);
            TimeSpan roundTrip = Stopwatch.GetElapsedTime(started);
            DateTimeOffset serverTime = response.GetProperty("server_time").GetDateTimeOffset();
            DateTimeOffset midpoint = sentAt + TimeSpan.FromTicks(roundTrip.Ticks / 2);
            if (roundTrip < bestRoundTrip)
            {
                bestRoundTrip = roundTrip;
                bestOffset = serverTime - midpoint;
            }
            if (index + 1 < samples) await Task.Delay(40, cancellationToken);
        }
        Interlocked.Exchange(ref _serverOffsetTicks, bestOffset.Ticks);
        Interlocked.Exchange(ref _lastRoundTripTicks, bestRoundTrip.Ticks);
        Interlocked.Exchange(ref _clockUncertaintyTicks, Math.Max(1, bestRoundTrip.Ticks / 2));
        Volatile.Write(ref _hasPreciseClock, 1);
    }

    public async Task<AuthResponse> DevLoginAsync(string displayName, CancellationToken cancellationToken = default)
    {
        using ECDsa deviceKey = SettingsStore.LoadDeviceKey(Settings);
        string localKey = Convert.ToHexString(SHA256.HashData(deviceKey.ExportSubjectPublicKeyInfo())).ToLowerInvariant();
        AuthResponse response = await SendAsync<AuthResponse>(HttpMethod.Post, "/v1/auth/dev", new { display_name = displayName, local_key = localKey }, false, cancellationToken);
        ApplyAuthentication(response);
        return response;
    }

    public Task<SteamStartResponse> BeginSteamAsync(CancellationToken cancellationToken = default) =>
        SendAsync<SteamStartResponse>(HttpMethod.Post, "/v1/auth/steam/start", new { }, false, cancellationToken);

    public async Task<AuthResponse?> PollSteamAsync(string deviceCode, CancellationToken cancellationToken = default)
    {
        AuthResponse response = await SendAsync<AuthResponse>(HttpMethod.Post, "/v1/auth/steam/poll", new { device_code = deviceCode }, false, cancellationToken);
        if (!string.Equals(response.Status, "complete", StringComparison.OrdinalIgnoreCase)) return null;
        ApplyAuthentication(response);
        return response;
    }

    public Task<ProfileDto> GetProfileAsync(CancellationToken cancellationToken = default) => SendAsync<ProfileDto>(HttpMethod.Get, "/v1/me", null, true, cancellationToken);
    public Task<ProfileDto> UpdateProfileAsync(string displayName, CancellationToken cancellationToken = default) =>
        SendAsync<ProfileDto>(HttpMethod.Patch, "/v1/me", new { display_name = displayName }, true, cancellationToken);
    public Task<ProfileDto> GetPlayerProfileAsync(string playerId, CancellationToken cancellationToken = default) =>
        SendAsync<ProfileDto>(HttpMethod.Get, $"/v1/players/{Uri.EscapeDataString(playerId)}/profile", null, true, cancellationToken);
    public Task<JsonElement> GetPlayerHistoryAsync(string playerId, CancellationToken cancellationToken = default) =>
        GetJsonAsync($"/v1/players/{Uri.EscapeDataString(playerId)}/matches", cancellationToken);
    public Task<JsonElement> GetRoomsAsync(CancellationToken cancellationToken = default) => GetJsonAsync("/v1/rooms", cancellationToken);
    public Task<JsonElement> GetHistoryAsync(CancellationToken cancellationToken = default) => GetJsonAsync("/v1/matches/history", cancellationToken);
    public Task<JsonElement> GetQueueStatusAsync(CancellationToken cancellationToken = default) => GetJsonAsync("/v1/queue", cancellationToken);
    public Task<JsonElement> GetMatchAsync(string matchId, CancellationToken cancellationToken = default) => GetJsonAsync($"/v1/matches/{Uri.EscapeDataString(matchId)}", cancellationToken);
    public Task<JsonElement> GetLeaderboardAsync(string scope, string hero, bool lifetime, CancellationToken cancellationToken = default) => GetJsonAsync($"/v1/leaderboards?scope={Uri.EscapeDataString(scope)}&hero_id={Uri.EscapeDataString(hero)}&season_id={(lifetime ? "lifetime" : "")}&limit=500", cancellationToken);

    public async Task ChangeServerAsync(string address, CancellationToken cancellationToken = default)
    {
        address = address.Trim();
        if (!Uri.TryCreate(address, UriKind.Absolute, out Uri? uri) || (uri.Scheme != Uri.UriSchemeHttp && uri.Scheme != Uri.UriSchemeHttps))
            throw new InvalidOperationException("服务器地址必须是 HTTP 或 HTTPS 网址");
        if (!string.IsNullOrEmpty(uri.Query) || !string.IsNullOrEmpty(uri.Fragment))
            throw new InvalidOperationException("服务器地址不能包含查询参数或片段");
        string normalized = uri.AbsoluteUri.TrimEnd('/');
        using HttpClient probe = OfficialTlsPolicy.CreateHttpClient(TimeSpan.FromSeconds(8));
        using HttpResponseMessage response = await probe.GetAsync(normalized + "/healthz", cancellationToken);
        if (!response.IsSuccessStatusCode) throw new InvalidOperationException($"服务器健康检查失败：{(int)response.StatusCode}");
        byte[] payload = await response.Content.ReadAsByteArrayAsync(cancellationToken);
        JsonElement health = JsonSerializer.Deserialize<JsonElement>(payload, Json);
        if (!health.TryGetProperty("status", out JsonElement status) || status.GetString() != "ok")
            throw new InvalidOperationException("目标不是兼容的尖塔竞速服务器");
        Logout();
        Settings.ApiUrl = normalized;
        SettingsStore.Save(Settings);
        Interlocked.Exchange(ref _serverOffsetTicks, 0);
        Volatile.Write(ref _hasPreciseClock, 0);
        ConnectionStatus?.Invoke("服务器已切换");
    }

    public Task<JsonElement> EnqueueAsync(QueueRequestDto request, CancellationToken cancellationToken = default) =>
        SendAsync<JsonElement>(HttpMethod.Post, "/v1/queue", request, true, cancellationToken);

    public Task CancelQueueAsync(CancellationToken cancellationToken = default) =>
        SendNoContentAsync(HttpMethod.Delete, "/v1/queue", null, true, cancellationToken);

    public Task<List<FriendViewDto>> GetFriendsAsync(CancellationToken cancellationToken = default) =>
        SendAsync<List<FriendViewDto>>(HttpMethod.Get, "/v1/friends", null, true, cancellationToken);

    public Task<List<FriendViewDto>> SearchPlayersAsync(string query, CancellationToken cancellationToken = default) =>
        SendAsync<List<FriendViewDto>>(HttpMethod.Get, $"/v1/players/search?q={Uri.EscapeDataString(query)}", null, true, cancellationToken);

    public Task<FriendViewDto> RequestFriendAsync(string playerId, CancellationToken cancellationToken = default) =>
        SendAsync<FriendViewDto>(HttpMethod.Post, "/v1/friends/requests", new { player_id = playerId }, true, cancellationToken);

    public Task<FriendViewDto> AcceptFriendAsync(string playerId, CancellationToken cancellationToken = default) =>
        SendAsync<FriendViewDto>(HttpMethod.Post, $"/v1/friends/{Uri.EscapeDataString(playerId)}/accept", new { }, true, cancellationToken);

    public Task DeleteFriendAsync(string playerId, CancellationToken cancellationToken = default) =>
        SendNoContentAsync(HttpMethod.Delete, $"/v1/friends/{Uri.EscapeDataString(playerId)}", null, true, cancellationToken);

    public Task<FriendViewDto> BlockFriendAsync(string playerId, CancellationToken cancellationToken = default) =>
        SendAsync<FriendViewDto>(HttpMethod.Post, $"/v1/friends/{Uri.EscapeDataString(playerId)}/block", new { }, true, cancellationToken);

    public Task UnblockFriendAsync(string playerId, CancellationToken cancellationToken = default) =>
        SendNoContentAsync(HttpMethod.Delete, $"/v1/friends/{Uri.EscapeDataString(playerId)}/block", null, true, cancellationToken);

    public Task<JsonElement> InviteFriendAsync(string playerId, string roomId, CancellationToken cancellationToken = default) =>
        SendAsync<JsonElement>(HttpMethod.Post, $"/v1/friends/{Uri.EscapeDataString(playerId)}/invite", new { room_id = roomId }, true, cancellationToken);

    public Task<PartyViewDto> CreatePartyAsync(CancellationToken cancellationToken = default) =>
        SendAsync<PartyViewDto>(HttpMethod.Post, "/v1/parties", new { }, true, cancellationToken);

    public Task<PartyViewDto> JoinPartyAsync(string code, CancellationToken cancellationToken = default) =>
        SendAsync<PartyViewDto>(HttpMethod.Post, "/v1/parties/join", new { code }, true, cancellationToken);

    public Task<PartyViewDto> GetPartyAsync(string partyId, CancellationToken cancellationToken = default) =>
        SendAsync<PartyViewDto>(HttpMethod.Get, $"/v1/parties/{Uri.EscapeDataString(partyId)}", null, true, cancellationToken);

    public Task<JsonElement> InvitePartyFriendAsync(string partyId, string playerId, CancellationToken cancellationToken = default) =>
        SendAsync<JsonElement>(HttpMethod.Post, $"/v1/parties/{Uri.EscapeDataString(partyId)}/invite", new { player_id = playerId }, true, cancellationToken);

    public Task LeavePartyAsync(string partyId, CancellationToken cancellationToken = default) =>
        SendNoContentAsync(HttpMethod.Delete, $"/v1/parties/{Uri.EscapeDataString(partyId)}", null, true, cancellationToken);

    public Task<JsonElement> SubmitAppealAsync(string matchId, string kind, string message, CancellationToken cancellationToken = default) =>
        SendAsync<JsonElement>(HttpMethod.Post, "/v1/appeals", new { match_id = matchId, kind, message }, true, cancellationToken);

    public Task<RoomViewDto> CreateRoomAsync(string name, int teamSize, int ascensionMax, RuleSetDto rules, CancellationToken cancellationToken = default) =>
        SendAsync<RoomViewDto>(HttpMethod.Post, "/v1/rooms", new { name, team_size = teamSize, ascension_max = ascensionMax, rules }, true, cancellationToken);

    public Task<RoomViewDto> JoinRoomAsync(string code, CancellationToken cancellationToken = default) =>
        SendAsync<RoomViewDto>(HttpMethod.Post, "/v1/rooms/join", new { code }, true, cancellationToken);

    public Task<RoomViewDto> GetRoomAsync(string roomId, CancellationToken cancellationToken = default) =>
        SendAsync<RoomViewDto>(HttpMethod.Get, $"/v1/rooms/{Uri.EscapeDataString(roomId)}", null, true, cancellationToken);

    public Task<RoomViewDto> UpdateRoomAsync(string roomId, string name, int teamSize, RuleSetDto rules, CancellationToken cancellationToken = default) =>
        SendAsync<RoomViewDto>(HttpMethod.Patch, $"/v1/rooms/{Uri.EscapeDataString(roomId)}", new { name, team_size = teamSize, rules }, true, cancellationToken);

    public Task<RoomViewDto> SetRoomReadyAsync(string roomId, bool ready, CancellationToken cancellationToken = default) =>
        SendAsync<RoomViewDto>(HttpMethod.Post, $"/v1/rooms/{Uri.EscapeDataString(roomId)}/ready", new { ready }, true, cancellationToken);

    public Task<RoomViewDto> SwitchRoomTeamAsync(string roomId, int teamIndex, CancellationToken cancellationToken = default) =>
        SendAsync<RoomViewDto>(HttpMethod.Post, $"/v1/rooms/{Uri.EscapeDataString(roomId)}/team", new { team_index = teamIndex }, true, cancellationToken);

    public Task LeaveRoomAsync(string roomId, CancellationToken cancellationToken = default) =>
        SendNoContentAsync(HttpMethod.Delete, $"/v1/rooms/{Uri.EscapeDataString(roomId)}", null, true, cancellationToken);

    public Task<JsonElement> StartRoomAsync(string roomId, CancellationToken cancellationToken = default) =>
        SendAsync<JsonElement>(HttpMethod.Post, $"/v1/rooms/{roomId}/start", new { }, true, cancellationToken);

    public Task PublishLobbyAsync(string matchId, string teamId, string lobbyId, CancellationToken cancellationToken = default) =>
        SendNoContentAsync(HttpMethod.Post, $"/v1/matches/{matchId}/lobby", new { team_id = teamId, lobby_id = lobbyId }, true, cancellationToken, acceptsJson: true);

    public Task<JsonElement> ReportProgressAsync(string matchId, string teamId, int attempt, int floor, string state, ulong sequence, string checksum, CancellationToken cancellationToken = default) =>
        SendAsync<JsonElement>(HttpMethod.Post, $"/v1/matches/{matchId}/progress", new { team_id = teamId, attempt, floor, state, sequence, state_checksum = checksum }, true, cancellationToken);

    public Task HeartbeatAsync(string matchId, string teamId, CancellationToken cancellationToken = default) =>
        SendNoContentAsync(HttpMethod.Post, $"/v1/matches/{matchId}/heartbeat", new { team_id = teamId }, true, cancellationToken);

    public Task<JsonElement> ReadyAsync(string matchId, CancellationToken cancellationToken = default) =>
        SendAsync<JsonElement>(HttpMethod.Post, $"/v1/matches/{matchId}/ready", new { }, true, cancellationToken);

    public Task<JsonElement> ConsumeSlAsync(string matchId, string teamId, bool combat, CancellationToken cancellationToken = default) =>
        SendAsync<JsonElement>(HttpMethod.Post, $"/v1/matches/{matchId}/sl", new { team_id = teamId, kind = combat ? "combat" : "room" }, true, cancellationToken);

    public Task<JsonElement> ConsumeOfficialSlAsync(string matchId, string teamId, bool combat, CancellationToken cancellationToken = default) =>
        SendAsync<JsonElement>(HttpMethod.Post, $"/v1/matches/{matchId}/sl", new { team_id = teamId, kind = combat ? "combat" : "room", official = true }, true, cancellationToken);

    public Task<JsonElement> AbandonAsync(string matchId, string teamId, CancellationToken cancellationToken = default) =>
        SendAsync<JsonElement>(HttpMethod.Post, $"/v1/matches/{matchId}/abandon", new { team_id = teamId }, true, cancellationToken);

    public async Task<IntegrityDecisionDto> SubmitIntegrityAsync(CancellationToken cancellationToken = default)
    {
        IntegrityReportDto report = IntegrityScanner.CreateReport(Settings);
        return await SendAsync<IntegrityDecisionDto>(HttpMethod.Post, "/v1/integrity/report", report, true, cancellationToken, allowForbiddenBody: true);
    }

    public Task SubmitTelemetryAsync(IReadOnlyList<TelemetryEventDto> events, string idempotencyKey, CancellationToken cancellationToken = default) =>
        SendNoContentAsync(HttpMethod.Post, "/v1/telemetry", events, true, cancellationToken, idempotencyKey, acceptsJson: true);

    public async Task ConnectRealtimeAsync()
    {
        if (!IsAuthenticated || _socketTask is { IsCompleted: false }) return;
        int generation = Volatile.Read(ref _connectionGeneration);
        _socketTask = RunSocketAsync(generation, _shutdown.Token);
        await Task.Yield();
    }

    private async Task RunSocketAsync(int generation, CancellationToken cancellationToken)
    {
        TimeSpan retry = TimeSpan.FromSeconds(1);
        while (!cancellationToken.IsCancellationRequested && IsAuthenticated && generation == Volatile.Read(ref _connectionGeneration))
        {
            try
            {
                _socket?.Dispose();
                _socket = new ClientWebSocket();
                _socket.Options.SetRequestHeader("Authorization", "Bearer " + Settings.AccessToken);
                Uri endpoint = BuildWebSocketUri();
                _socket.Options.RemoteCertificateValidationCallback = (_, certificate, _, errors) =>
                    OfficialTlsPolicy.Validate(endpoint, certificate, errors);
                await _socket.ConnectAsync(endpoint, cancellationToken);
                ConnectionStatus?.Invoke("实时连接已建立");
                retry = TimeSpan.FromSeconds(1);
                await ReceiveLoopAsync(_socket, cancellationToken);
            }
            catch (OperationCanceledException) when (cancellationToken.IsCancellationRequested) { return; }
            catch (Exception exception)
            {
                ConnectionStatus?.Invoke("实时连接中断：" + exception.Message);
                await Task.Delay(retry, cancellationToken);
                retry = TimeSpan.FromSeconds(Math.Min(retry.TotalSeconds * 2, 30));
            }
        }
    }

    private async Task ReceiveLoopAsync(ClientWebSocket socket, CancellationToken cancellationToken)
    {
        byte[] buffer = new byte[64 * 1024];
        while (socket.State == WebSocketState.Open && !cancellationToken.IsCancellationRequested)
        {
            using MemoryStream stream = new();
            WebSocketReceiveResult result;
            do
            {
                result = await socket.ReceiveAsync(buffer, cancellationToken);
                if (result.MessageType == WebSocketMessageType.Close) return;
                stream.Write(buffer, 0, result.Count);
            } while (!result.EndOfMessage);
            RealtimeEnvelope? envelope = JsonSerializer.Deserialize<RealtimeEnvelope>(stream.ToArray(), Json);
            if (envelope != null) RealtimeMessage?.Invoke(envelope);
        }
    }

    private async Task<JsonElement> GetJsonAsync(string path, CancellationToken cancellationToken) =>
        await SendAsync<JsonElement>(HttpMethod.Get, path, null, true, cancellationToken);

    private async Task<T> SendAsync<T>(HttpMethod method, string path, object? body, bool authenticated, CancellationToken cancellationToken, bool allowForbiddenBody = false)
    {
        for (int attempt = 0; attempt < 2; attempt++)
        {
            using HttpRequestMessage request = BuildRequest(method, path, body, authenticated);
            using HttpResponseMessage response = await _http.SendAsync(request, cancellationToken);
            byte[] payload = await response.Content.ReadAsByteArrayAsync(cancellationToken);
            if (authenticated && response.StatusCode == HttpStatusCode.Unauthorized && attempt == 0 && !string.IsNullOrWhiteSpace(Settings.RefreshToken)) { await RefreshAccessAsync(cancellationToken); continue; }
            if (!response.IsSuccessStatusCode && !(allowForbiddenBody && response.StatusCode == HttpStatusCode.Forbidden)) throw CreateApiException(response.StatusCode, payload);
            T? value = JsonSerializer.Deserialize<T>(payload, Json);
            return value ?? throw new InvalidOperationException("服务器返回了空响应");
        }
        throw new InvalidOperationException("登录状态已失效");
    }

    private async Task SendNoContentAsync(HttpMethod method, string path, object? body, bool authenticated, CancellationToken cancellationToken, string? idempotencyKey = null, bool acceptsJson = false)
    {
        for (int attempt = 0; attempt < 2; attempt++)
        {
            using HttpRequestMessage request = BuildRequest(method, path, body, authenticated);
            if (!string.IsNullOrWhiteSpace(idempotencyKey)) request.Headers.TryAddWithoutValidation("Idempotency-Key", idempotencyKey);
            using HttpResponseMessage response = await _http.SendAsync(request, cancellationToken);
            byte[] payload = await response.Content.ReadAsByteArrayAsync(cancellationToken);
            if (authenticated && response.StatusCode == HttpStatusCode.Unauthorized && attempt == 0 && !string.IsNullOrWhiteSpace(Settings.RefreshToken)) { await RefreshAccessAsync(cancellationToken); continue; }
            if (!response.IsSuccessStatusCode) throw CreateApiException(response.StatusCode, payload);
            _ = acceptsJson; return;
        }
        throw new InvalidOperationException("登录状态已失效");
    }

    private async Task RefreshAccessAsync(CancellationToken cancellationToken)
    {
        await _refreshLock.WaitAsync(cancellationToken);
        try
        {
            using HttpRequestMessage request = BuildRequest(HttpMethod.Post, "/v1/auth/refresh", new { refresh_token = Settings.RefreshToken }, false);
            using HttpResponseMessage response = await _http.SendAsync(request, cancellationToken);
            byte[] payload = await response.Content.ReadAsByteArrayAsync(cancellationToken);
            if (!response.IsSuccessStatusCode) throw CreateApiException(response.StatusCode, payload);
            AuthResponse value = JsonSerializer.Deserialize<AuthResponse>(payload, Json) ?? throw new InvalidOperationException("刷新令牌响应为空");
            Settings.AccessToken = value.AccessToken;
            SettingsStore.Save(Settings);
            UpdateAuthorization();
        }
        finally { _refreshLock.Release(); }
    }

    private HttpRequestMessage BuildRequest(HttpMethod method, string path, object? body, bool authenticated)
    {
        HttpRequestMessage request = new(method, Settings.ApiUrl.TrimEnd('/') + path);
        if (body != null) request.Content = new StringContent(JsonSerializer.Serialize(body, Json), Encoding.UTF8, "application/json");
        if (authenticated && IsAuthenticated) request.Headers.Authorization = new AuthenticationHeaderValue("Bearer", Settings.AccessToken);
        return request;
    }

    private Uri BuildWebSocketUri()
    {
        Uri endpoint = new(new Uri(Settings.ApiUrl.TrimEnd('/') + "/"), "v1/ws");
        UriBuilder builder = new(endpoint) { Scheme = endpoint.Scheme == "https" ? "wss" : "ws" };
        return builder.Uri;
    }

    private static Exception CreateApiException(HttpStatusCode status, byte[] payload)
    {
        try
        {
            ApiError? error = JsonSerializer.Deserialize<ApiError>(payload, Json);
            return new InvalidOperationException(error?.Error?.Message ?? $"服务器错误 {(int)status}");
        }
        catch { return new InvalidOperationException($"服务器错误 {(int)status}"); }
    }

    private void ApplyAuthentication(AuthResponse response)
    {
        Settings.AccessToken = response.AccessToken;
        Settings.RefreshToken = response.RefreshToken;
        Settings.PlayerId = response.Player?.Id ?? "";
        Settings.DisplayName = response.Player?.DisplayName ?? Settings.DisplayName;
        SettingsStore.Save(Settings);
        UpdateAuthorization();
        AuthenticationChanged?.Invoke(Settings.PlayerId);
        _ = ConnectRealtimeAsync();
    }

    public void Logout()
    {
        Interlocked.Increment(ref _connectionGeneration);
        Settings.AccessToken = "";
        Settings.RefreshToken = "";
        Settings.ProtectedAccessToken = "";
        Settings.ProtectedRefreshToken = "";
        Settings.PlayerId = "";
        Settings.PartyId = "";
        Settings.RoomId = "";
        _socket?.Abort();
        _socketTask = null;
        SettingsStore.Save(Settings);
        UpdateAuthorization();
        AuthenticationChanged?.Invoke("");
    }

    private void UpdateAuthorization() => _http.DefaultRequestHeaders.Authorization = IsAuthenticated ? new AuthenticationHeaderValue("Bearer", Settings.AccessToken) : null;

    public void Dispose()
    {
        _shutdown.Cancel();
        _socket?.Dispose();
        _http.Dispose();
        _refreshLock.Dispose();
        _shutdown.Dispose();
    }
}

internal static class OfficialTlsPolicy
{
    // SHA-256 of the official certificate's SubjectPublicKeyInfo. This allows the
    // bundled RSA certificate to work on clients whose root store cannot build the
    // TrustAsia chain, without weakening TLS for third-party servers.
    private static readonly byte[] OfficialPublicKeySha256 =
        Convert.FromHexString("b94aad0507a2c40fee303adf741e04308b4cee0b4e43af95e9d121336e35df61");

    public static HttpClient CreateHttpClient(TimeSpan timeout)
    {
        HttpClientHandler handler = new()
        {
            ServerCertificateCustomValidationCallback = (request, certificate, _, errors) =>
                Validate(request.RequestUri, certificate, errors)
        };
        return new HttpClient(handler) { Timeout = timeout };
    }

    public static bool Validate(Uri? endpoint, X509Certificate? certificate, SslPolicyErrors errors)
    {
        if (errors == SslPolicyErrors.None) return true;
        if (endpoint == null || !string.Equals(endpoint.Host, "spirerace.site", StringComparison.OrdinalIgnoreCase)) return false;
        if (certificate == null || (errors & (SslPolicyErrors.RemoteCertificateNameMismatch | SslPolicyErrors.RemoteCertificateNotAvailable)) != 0) return false;

        X509Certificate2? ownedCertificate = null;
        try
        {
            X509Certificate2 certificate2 = certificate as X509Certificate2 ?? (ownedCertificate = new X509Certificate2(certificate));
            DateTime utcNow = DateTime.UtcNow;
            if (utcNow < certificate2.NotBefore.ToUniversalTime() || utcNow > certificate2.NotAfter.ToUniversalTime()) return false;
            byte[] publicKeyHash = SHA256.HashData(certificate2.PublicKey.ExportSubjectPublicKeyInfo());
            return CryptographicOperations.FixedTimeEquals(publicKeyHash, OfficialPublicKeySha256);
        }
        catch (CryptographicException)
        {
            return false;
        }
        finally
        {
            ownedCertificate?.Dispose();
        }
    }
}

public static class IntegrityScanner
{
    public static IntegrityReportDto CreateReport(RaceSettings settings)
    {
        string gamePath = typeof(NMainMenu).Assembly.Location;
        string modPath = typeof(IntegrityScanner).Assembly.Location;
        string gameRoot = Directory.GetParent(Path.GetDirectoryName(gamePath)!)!.FullName;
        string pckPath = Path.Combine(gameRoot, "SlayTheSpire2.pck");
        using ECDsa key = SettingsStore.LoadDeviceKey(settings);
        List<string> mods = ModManager.Mods
            .Where(mod => mod.state == ModLoadState.Loaded && mod.manifest?.id != null)
            .Select(mod => mod.manifest!.id!.ToLowerInvariant())
            .OrderBy(value => value, StringComparer.Ordinal)
            .ToList();
        List<string> owners = Harmony.GetAllPatchedMethods()
            .SelectMany(method => Harmony.GetPatchInfo(method)?.Owners.AsEnumerable() ?? Enumerable.Empty<string>())
            .Distinct(StringComparer.OrdinalIgnoreCase)
            .OrderBy(value => value, StringComparer.OrdinalIgnoreCase)
            .ToList();
        return new IntegrityReportDto
        {
            GameVersion = "0.111.0",
            GameSha256 = FileHash(gamePath),
            PckSha256 = CachedPckHash(settings, pckPath),
            ModSha256 = FileHash(modPath),
            LoadedAssemblies = mods,
            HarmonyPatchOwners = owners,
            NativeModules = NativeModuleHashes(gameRoot),
            DevicePublicKey = Convert.ToBase64String(key.ExportSubjectPublicKeyInfo())
        };
    }

    private static string CachedPckHash(RaceSettings settings, string path)
    {
        FileInfo file = new(path);
        if (settings.PckSha256.Length == 64 && settings.PckSize == file.Length && settings.PckWriteTicks == file.LastWriteTimeUtc.Ticks) return settings.PckSha256;
        settings.PckSha256 = FileHash(path);
        settings.PckSize = file.Length;
        settings.PckWriteTicks = file.LastWriteTimeUtc.Ticks;
        SettingsStore.Save(settings);
        return settings.PckSha256;
    }

    private static Dictionary<string, string> NativeModuleHashes(string gameRoot)
    {
        Dictionary<string, string> result = new(StringComparer.OrdinalIgnoreCase);
        try
        {
            foreach (ProcessModule module in Process.GetCurrentProcess().Modules)
            {
                string path = module.FileName;
                if (!path.StartsWith(gameRoot, StringComparison.OrdinalIgnoreCase) || !path.EndsWith(".dll", StringComparison.OrdinalIgnoreCase)) continue;
                FileInfo file = new(path);
                if (file.Length > 64L * 1024 * 1024) continue;
                result[Path.GetFileName(path)] = FileHash(path);
            }
        }
        catch { }
        return result;
    }

    private static string FileHash(string path)
    {
        using FileStream stream = File.OpenRead(path);
        return Convert.ToHexString(SHA256.HashData(stream)).ToLowerInvariant();
    }
}
