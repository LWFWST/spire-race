using System.Reflection;
using System.Text.Json;
using Godot;
using HarmonyLib;
using MegaCrit.Sts2.Core.Helpers;
using MegaCrit.Sts2.Core.Models;
using MegaCrit.Sts2.Core.Models.Characters;
using MegaCrit.Sts2.Core.Entities.Multiplayer;
using MegaCrit.Sts2.Core.Multiplayer.Connection;
using MegaCrit.Sts2.Core.Multiplayer.Game;
using MegaCrit.Sts2.Core.Multiplayer.Game.Lobby;
using MegaCrit.Sts2.Core.Nodes;
using MegaCrit.Sts2.Core.Nodes.Screens.CharacterSelect;
using MegaCrit.Sts2.Core.Nodes.Screens.MainMenu;
using MegaCrit.Sts2.Core.Platform;
using MegaCrit.Sts2.Core.Runs;
using MegaCrit.Sts2.Core.Rooms;
using MegaCrit.Sts2.Core.Saves;
using SpireRace.Infrastructure;
using SpireRace.Models;
using SpireRace.UI;

namespace SpireRace;

public static class RaceCoordinator
{
    private static readonly JsonSerializerOptions Json = new() { PropertyNameCaseInsensitive = true };
    private static readonly List<TelemetryEventDto> PendingTelemetry = [];
    private static readonly object TelemetryLock = new();
    private static readonly SemaphoreSlim FlushLock = new(1, 1);
    private static readonly SemaphoreSlim ProgressLock = new(1, 1);
    private static readonly SemaphoreSlim IntegrityLock = new(1, 1);
    private static TelemetryChain _telemetry = null!;
    private static RunState? _runState;
    private static StartRunLobby? _activeLobby;
    private static ulong _progressSequence;
    private static int _lastFloor = -1;
    private static ChecksumTracker? _checksumTracker;
    private static string _latestChecksum = "";
    private static bool _runEnded;
    private static bool _lastRunVictory;
    private static bool _startScheduled;
    private static bool _officialAbandonInProgress;
    private static string _pendingOfficialSlKind = "";
    private static int _combatSlRemaining;
    private static int _roomSlRemaining;
    private static bool _integrityCertified;
    private static JsonElement? _latestMatchSnapshot;

    public static RaceApiClient Api { get; private set; } = null!;
    public static MatchAssignmentDto? Assignment { get; private set; }
    public static NMainMenu? MainMenu { get; private set; }
    public static int Attempt { get; private set; } = 1;
    public static bool HasActiveMatch => Assignment != null;
    public static bool StartScheduled => _startScheduled;
    public static int CombatSlRemaining => _combatSlRemaining;
    public static int RoomSlRemaining => _roomSlRemaining;
    public static event Action? StateChanged;
    public static event Action? SocialChanged;
    public static event Action<JsonElement>? RoomInviteReceived;
    public static event Action<JsonElement>? RoomChanged;
    public static event Action<JsonElement>? PartyChanged;
    public static event Action<JsonElement>? PartyInviteReceived;
    public static event Action<JsonElement>? PartyQueueChanged;
    public static event Action<string>? Notice;

    public static void Initialize()
    {
        RaceSettings settings = SettingsStore.Load();
        Api = new RaceApiClient(settings);
        _telemetry = new TelemetryChain(settings);
        Assignment = settings.ActiveMatch;
        if (Assignment != null && string.IsNullOrWhiteSpace(Assignment.AssignedPlayerId)) Assignment.AssignedPlayerId = settings.PlayerId;
        if (Assignment != null && !string.Equals(Assignment.AssignedPlayerId, settings.PlayerId, StringComparison.Ordinal))
        {
            Assignment = null;
            settings.ActiveMatch = null;
            settings.PendingOfficialSlKind = "";
            SettingsStore.Save(settings);
        }
        _pendingOfficialSlKind = settings.PendingOfficialSlKind;
        _combatSlRemaining = settings.CombatSlRemaining;
        _roomSlRemaining = settings.RoomSlRemaining;
        Api.RealtimeMessage += envelope => Dispatch(() => HandleRealtime(envelope));
        Api.ConnectionStatus += message =>
        {
            Dispatch(() => Notice?.Invoke(message));
            if (message == "实时连接已建立" && Assignment != null) _ = RefreshMatchSnapshotAsync(Assignment.MatchId);
        };
        Api.AuthenticationChanged += playerId => Dispatch(() => HandleAuthenticationChanged(playerId));
        RunManager.Instance.RunStarted += OnRunStarted;
        RunManager.Instance.RoomEntered += OnRoomEntered;
        string? testAccountName = System.Environment.GetEnvironmentVariable("SPIRE_RACE_TEST_ACCOUNT_NAME");
        if (!string.IsNullOrWhiteSpace(testAccountName))
        {
            if (Api.IsAuthenticated) Api.Logout();
            _ = SignInLocalTestAccountAsync(testAccountName.Trim());
        }
        else if (Api.IsAuthenticated) _ = Api.ConnectRealtimeAsync();
        if (Assignment != null && string.IsNullOrWhiteSpace(testAccountName)) _ = HeartbeatLoopAsync(Assignment.MatchId, Assignment.TeamId);
    }

    private static async Task SignInLocalTestAccountAsync(string displayName)
    {
        try
        {
            await Api.DevLoginAsync(displayName);
            Notice?.Invoke($"本地测试账号已登录：{displayName}");
        }
        catch (Exception exception)
        {
            Notice?.Invoke("本地测试账号登录失败：" + exception.Message);
        }
    }

    public static void CaptureMainMenu(NMainMenu menu)
    {
        MainMenu = menu;
        if (Assignment != null && string.IsNullOrEmpty(_pendingOfficialSlKind) && _runState == null)
            Notice?.Invoke("检测到未完成的竞技比赛，可继续官方存档或选择放弃游戏");
        if (HasActiveMatch && Assignment!.TeamSize == 1 && _runState == null && Attempt > 1)
            Dispatch(StartAssignedGame);
    }

    public static void Open()
    {
        if (MainMenu == null || !GodotObject.IsInstanceValid(MainMenu))
        {
            GD.PushError("[尖塔竞速] 点击已收到，但主菜单引用无效");
            return;
        }

        GD.Print("[尖塔竞速] 正在打开竞技界面");
        RaceOverlay.Open(MainMenu);
    }

    public static void CaptureCompetitionLobby(NCharacterSelectScreen screen, INetGameService gameService, bool singleplayer)
    {
        if (Assignment == null) return;
        StartRunLobby? lobby = AccessTools.Field(typeof(NCharacterSelectScreen), "_lobby").GetValue(screen) as StartRunLobby;
        if (lobby == null) return;
        _activeLobby = lobby;
        screen.Visible = false;
        RaceReadyOverlay.Show();
        if (gameService.Type != NetGameType.Client)
        {
            string canonicalSeed = SeedHelper.CanonicalizeSeed(Assignment.Rules.Seed);
            NGame.Instance!.DebugSeedOverride = canonicalSeed;
            lobby.SyncAscensionChange(Assignment.Rules.Ascension);
            GD.Print($"[尖塔竞速] 标准模式比赛种子已锁定：{canonicalSeed}");
        }
        SelectAssignedHero(lobby);
        _ = AnnounceReadyAsync(Assignment.MatchId);
        if (!singleplayer && gameService.Type == NetGameType.Host)
        {
            string? lobbyId = gameService.GetRawLobbyIdentifier();
            if (!string.IsNullOrWhiteSpace(lobbyId)) _ = Api.PublishLobbyAsync(Assignment.MatchId, Assignment.TeamId, lobbyId);
        }
        _ = RetriggerReadyAtStartAsync(lobby);
        Notice?.Invoke($"比赛规则已锁定：种子 {Assignment.Rules.Seed}，进阶 {Assignment.Rules.Ascension}");
    }

    public static void CaptureLoadLobby(INetGameService gameService)
    {
        if (Assignment == null || gameService.Type != NetGameType.Host) return;
        string? lobbyId = gameService.GetRawLobbyIdentifier();
        if (!string.IsNullOrWhiteSpace(lobbyId)) _ = Api.PublishLobbyAsync(Assignment.MatchId, Assignment.TeamId, lobbyId);
    }

    public static bool MayBeginRun() => Assignment == null || Api.ServerNow >= Assignment.StartAt;

    public static bool BeforeOfficialSaveAndQuit()
    {
        if (Assignment == null) return true;
        bool combat = _runState?.CurrentRoom is CombatRoom;
        int remaining = combat ? _combatSlRemaining : _roomSlRemaining;
        if (remaining <= 0)
        {
            string kindName = combat ? "战斗" : "非战斗";
            RaceRiskOverlay.Show(
                "SL 次数已耗尽",
                $"当前{kindName} SL 已为 0。继续保存并退出会结束本方游戏并冻结当前成绩。",
                () => RunManager.Instance.Abandon());
            return false;
        }

        _pendingOfficialSlKind = combat ? "combat" : "room";
        AddTelemetry("official_save_quit", new() { ["attempt"] = Attempt, ["floor"] = _runState?.TotalFloor ?? 0, ["kind"] = _pendingOfficialSlKind });
        PersistCompetitionState();
        Notice?.Invoke($"已记录{(combat ? "战斗" : "非战斗")} SL；继续该存档后扣除次数");
        return true;
    }

    public static async Task AfterOfficialSaveAndQuitAsync(Task original)
    {
        try
        {
            await original;
            _runState = null;
            RaceHud.Hide();
            PersistCompetitionState();
        }
        catch
        {
            _pendingOfficialSlKind = "";
            PersistCompetitionState();
            throw;
        }
    }

    public static void OnOfficialAbandon()
    {
        if (Assignment == null || _officialAbandonInProgress) return;
        _officialAbandonInProgress = true;
        string matchId = Assignment.MatchId;
        string teamId = Assignment.TeamId;
        AddTelemetry("official_abandon", new() { ["attempt"] = Attempt, ["floor"] = _runState?.TotalFloor ?? 0 });
        _ = NotifyOfficialAbandonAsync(matchId, teamId);
    }

    public static async Task ObserveOfficialMultiplayerAbandonAsync(Task original, bool hadSave)
    {
        await original;
        if (hadSave && !SaveManager.Instance.HasMultiplayerRunSave) OnOfficialAbandon();
    }

    public static async Task RequestRetryAsync()
    {
        if (Assignment == null || !Assignment.Rules.RetryEnabled) return;
        if (!_runEnded || _lastRunVictory) { Notice?.Invoke("只有本次尝试死亡后才能重开"); return; }
        Attempt++;
        AddTelemetry("retry", new() { ["attempt"] = Attempt });
        await NGame.Instance!.ReturnToMainMenuAfterRun();
        await Task.Delay(250);
        Dispatch(StartAssignedGame);
    }

    public static void OnRunEnded(bool victory)
    {
        if (Assignment == null || _officialAbandonInProgress) return;
        _runEnded = true;
        _lastRunVictory = victory;
        int floor = _runState?.TotalFloor ?? Math.Max(_lastFloor, 0);
        _ = ReportProgressAsync(floor, victory ? "victory" : "dead");
        AddTelemetry(victory ? "victory" : "death", new() { ["attempt"] = Attempt, ["floor"] = floor });
        _ = FlushTelemetryAsync();
        Dispatch(() => RaceHud.EnsureVisible());
        DetachChecksumTracker();
    }

    private static void HandleRealtime(RealtimeEnvelope envelope)
    {
        if (envelope.Payload.ValueKind == JsonValueKind.Object && envelope.Payload.TryGetProperty("server_time", out JsonElement observedServerTime)) Api.ObserveServerTime(observedServerTime.GetDateTimeOffset());
        switch (envelope.Type)
        {
            case "match_found":
                Assignment = envelope.Payload.Deserialize<MatchAssignmentDto>(Json);
                if (Assignment == null) { Notice?.Invoke("服务器返回了无效的比赛分配"); break; }
                Assignment.AssignedPlayerId = Api.Settings.PlayerId;
                Attempt = 1;
                _startScheduled = false;
                _officialAbandonInProgress = false;
                _pendingOfficialSlKind = "";
                _combatSlRemaining = Assignment.Rules.CombatSl;
                _roomSlRemaining = Assignment.Rules.RoomSl;
                _progressSequence = 0;
                _lastFloor = -1;
                _telemetry.Reset();
                _integrityCertified = false;
                _latestMatchSnapshot = null;
                lock (TelemetryLock) PendingTelemetry.Clear();
                Notice?.Invoke("匹配成功，正在准备官方游戏房间");
                PersistCompetitionState();
                StateChanged?.Invoke();
                RaceOverlay.CloseCurrent();
                RaceReadyOverlay.Show();
                StartAssignedGame();
                _ = PrepareMatchServicesAsync(Assignment.MatchId);
                _ = HeartbeatLoopAsync(Assignment.MatchId, Assignment.TeamId);
                break;
            case "lobby_ready":
                if (Assignment?.SteamLobbyRole != "join" || MainMenu == null) return;
                if (envelope.Payload.TryGetProperty("lobby_id", out JsonElement lobbyElement) && ulong.TryParse(lobbyElement.GetString(), out ulong lobbyId))
                    _ = MainMenu.JoinGame(SteamClientConnectionInitializer.FromLobby(lobbyId));
                break;
            case "sl_vote":
                if (envelope.Payload.TryGetProperty("votes", out JsonElement votes) && envelope.Payload.TryGetProperty("required", out JsonElement required))
                    Notice?.Invoke($"队友发起 SL：{votes.GetInt32()}/{required.GetInt32()} 已确认");
                break;
            case "start_scheduled":
                if (Assignment != null && envelope.Payload.TryGetProperty("start_at", out JsonElement startAt))
                {
                    Assignment.StartAt = startAt.GetDateTimeOffset();
                    _startScheduled = true;
                    PersistCompetitionState();
                    RaceReadyOverlay.Refresh();
                    Notice?.Invoke("全员就绪，10 秒后统一开赛");
                }
                break;
            case "ready_status":
                if (envelope.Payload.TryGetProperty("ready", out JsonElement ready) && envelope.Payload.TryGetProperty("required", out JsonElement total))
                    Notice?.Invoke($"等待玩家进入大厅：{ready.GetInt32()}/{total.GetInt32()}");
                break;
            case "progress":
            case "abandon_pending":
                CacheMatchSnapshot(envelope.Payload);
                RaceHud.ApplyServerSnapshot(envelope.Payload);
                StateChanged?.Invoke();
                break;
            case "match_finished":
                CacheMatchSnapshot(envelope.Payload);
                RaceHud.ApplyServerSnapshot(envelope.Payload);
                if (Assignment != null) RaceResultOverlay.Show(envelope.Payload, Assignment.TeamId);
                StateChanged?.Invoke();
                break;
            case "sl_consumed":
                CacheMatchSnapshot(envelope.Payload);
                ApplySlSnapshot(envelope.Payload);
                RaceHud.ApplyServerSnapshot(envelope.Payload);
                StateChanged?.Invoke();
                break;
            case "result_verified":
                string? completedTeamId = Assignment?.TeamId;
                CacheMatchSnapshot(envelope.Payload);
                RaceHud.ApplyServerSnapshot(envelope.Payload);
                if (!string.IsNullOrWhiteSpace(completedTeamId)) RaceResultOverlay.Show(envelope.Payload, completedTeamId);
                Notice?.Invoke("比赛结果已完成认证");
                ClearActiveMatch();
                break;
            case "friend_request":
            case "friend_accepted":
            case "friend_removed":
            case "friend_blocked":
            case "friend_unblocked":
            case "profile_updated":
                SocialChanged?.Invoke();
                break;
            case "party_updated":
                PartyChanged?.Invoke(envelope.Payload.Clone());
                SocialChanged?.Invoke();
                break;
            case "party_disbanded":
                PartyChanged?.Invoke(envelope.Payload.Clone());
                SocialChanged?.Invoke();
                break;
            case "party_invite":
                PartyInviteReceived?.Invoke(envelope.Payload.Clone());
                SocialChanged?.Invoke();
                break;
            case "party_queued":
            case "party_queue_cancelled":
                PartyQueueChanged?.Invoke(envelope.Payload.Clone());
                break;
            case "room_invite":
                RoomInviteReceived?.Invoke(envelope.Payload.Clone());
                SocialChanged?.Invoke();
                break;
            case "room_updated":
            case "room_disbanded":
            case "room_left":
            case "room_started":
                RoomChanged?.Invoke(envelope.Payload.Clone());
                SocialChanged?.Invoke();
                break;
        }
    }

    private static void StartAssignedGame()
    {
        if (Assignment == null || MainMenu == null) return;
        if (Assignment.TeamSize == 1)
        {
            NSingleplayerSubmenu submenu = MainMenu.OpenSingleplayerSubmenu();
            MethodInfo method = AccessTools.Method(typeof(NSingleplayerSubmenu), "OpenCharacterSelect");
            method.Invoke(submenu, [null]);
        }
        else if (Assignment.SteamLobbyRole == "host")
        {
            MainMenu.OpenMultiplayerSubmenu().FastHost(GameMode.Standard);
        }
        else
        {
            Notice?.Invoke("等待队长创建 Steam 合作房间…");
        }
    }

    private static void SelectAssignedHero(StartRunLobby lobby)
    {
        if (Assignment == null) return;
        switch (Assignment.HeroId)
        {
            case "silent": lobby.SetLocalCharacter(ModelDb.Character<Silent>()); break;
            case "necrobinder": lobby.SetLocalCharacter(ModelDb.Character<Necrobinder>()); break;
            case "regent": lobby.SetLocalCharacter(ModelDb.Character<Regent>()); break;
            case "defect": lobby.SetLocalCharacter(ModelDb.Character<Defect>()); break;
            default: lobby.SetLocalCharacter(ModelDb.Character<Ironclad>()); break;
        }
    }

    private static async Task RetriggerReadyAtStartAsync(StartRunLobby lobby)
    {
        if (Assignment == null) return;
        string matchId = Assignment.MatchId;
        while (Assignment?.MatchId == matchId && Api.ServerNow < Assignment.StartAt)
        {
            TimeSpan remaining = Assignment.StartAt - Api.ServerNow;
            await Task.Delay(remaining > TimeSpan.FromSeconds(1) ? TimeSpan.FromSeconds(1) : remaining);
        }
        Dispatch(() =>
        {
            if (_activeLobby != lobby) return;
            try
            {
                if (lobby.LocalPlayer.isReady) lobby.SetReady(false);
                lobby.SetReady(true);
            }
            catch { }
        });
    }

    private static async Task AnnounceReadyAsync(string matchId)
    {
        try
        {
            JsonElement result = await Api.ReadyAsync(matchId);
            if (result.TryGetProperty("server_time", out JsonElement serverTime)) Api.ObserveServerTime(serverTime.GetDateTimeOffset());
            if (Assignment?.MatchId == matchId && result.TryGetProperty("scheduled", out JsonElement scheduled) && scheduled.GetBoolean() && result.TryGetProperty("start_at", out JsonElement startAt))
            {
                Assignment.StartAt = startAt.GetDateTimeOffset();
                _startScheduled = true;
                PersistCompetitionState();
                Dispatch(RaceReadyOverlay.Refresh);
            }
        }
        catch (Exception exception) { Notice?.Invoke("大厅就绪上报失败：" + exception.Message); }
    }

    private static void OnRunStarted(RunState state)
    {
        if (Assignment == null) return;
        _runState = state;
        _runEnded = false;
        _lastRunVictory = false;
        _lastFloor = state.TotalFloor;
        _latestChecksum = "";
        DetachChecksumTracker();
        _checksumTracker = RunManager.Instance.ChecksumTracker;
        _checksumTracker.ChecksumGenerated += OnChecksumGenerated;
        _checksumTracker.StateDiverged += OnStateDiverged;
        AddTelemetry("run_started", new() { ["attempt"] = Attempt, ["seed"] = Assignment.Rules.Seed, ["ascension"] = Assignment.Rules.Ascension });
        _ = ReportProgressAsync(state.TotalFloor, "running");
        RaceReadyOverlay.CloseCurrent();
        RaceHud.EnsureVisible();
        if (_latestMatchSnapshot.HasValue) RaceHud.ApplyServerSnapshot(_latestMatchSnapshot.Value);
        _ = RefreshMatchSnapshotAsync(Assignment.MatchId);
        if (!string.IsNullOrEmpty(_pendingOfficialSlKind)) _ = CompletePendingOfficialSlAsync();
    }

    private static void OnRoomEntered()
    {
        if (Assignment == null || _runState == null) return;
        int floor = _runState.TotalFloor;
        if (floor != _lastFloor)
        {
            _lastFloor = floor;
            _ = ReportProgressAsync(floor, "running");
        }
        AddTelemetry("room_entered", new() { ["attempt"] = Attempt, ["floor"] = floor, ["room_type"] = _runState.CurrentRoom?.GetType().Name ?? "unknown" });
    }

    private static async Task ReportProgressAsync(int floor, string state)
    {
        if (Assignment == null) return;
        if (Assignment.TeamSize > 1 && Assignment.SteamLobbyRole != "host") return;
        await ProgressLock.WaitAsync();
        try
        {
            ulong nextSequence = _progressSequence + 1;
            await Api.ReportProgressAsync(Assignment.MatchId, Assignment.TeamId, Attempt, floor, state, nextSequence, _latestChecksum);
            _progressSequence = nextSequence;
        }
        catch (Exception exception) { Notice?.Invoke("进度上报失败，将继续重试：" + exception.Message); }
        finally { ProgressLock.Release(); }
    }

    private static void OnChecksumGenerated(NetChecksumData checksum, string context, NetFullCombatState fullState)
    {
        _ = fullState;
        _latestChecksum = $"{checksum.id}:{checksum.checksum}";
        AddTelemetry("official_checksum", new() { ["attempt"] = Attempt, ["floor"] = _runState?.TotalFloor ?? 0, ["checksum_id"] = checksum.id, ["checksum"] = checksum.checksum, ["context"] = context });
    }

    private static void OnStateDiverged(ulong remoteId, NetFullCombatState state)
    {
        _ = state;
        AddTelemetry("official_state_diverged", new() { ["attempt"] = Attempt, ["remote_id"] = remoteId, ["checksum"] = _latestChecksum });
        Notice?.Invoke("官方状态校验发现队内分歧，比赛结果将进入复核");
    }

    private static void DetachChecksumTracker()
    {
        if (_checksumTracker == null) return;
        _checksumTracker.ChecksumGenerated -= OnChecksumGenerated;
        _checksumTracker.StateDiverged -= OnStateDiverged;
        _checksumTracker = null;
    }

    private static void ClearActiveMatch()
    {
        DetachChecksumTracker();
        if (NGame.Instance != null) NGame.Instance.DebugSeedOverride = null;
        Assignment = null;
        _activeLobby = null;
        _runState = null;
        _startScheduled = false;
        _officialAbandonInProgress = false;
        _pendingOfficialSlKind = "";
        _combatSlRemaining = 0;
        _roomSlRemaining = 0;
        _integrityCertified = false;
        _latestMatchSnapshot = null;
        PersistCompetitionState();
        RaceReadyOverlay.CloseCurrent();
        RaceHud.Hide();
        StateChanged?.Invoke();
    }

    private static async Task HeartbeatLoopAsync(string matchId, string teamId)
    {
        int cycle = 0;
        while (Assignment?.MatchId == matchId && Assignment.TeamId == teamId &&
               string.Equals(Assignment.AssignedPlayerId, Api.Settings.PlayerId, StringComparison.Ordinal))
        {
            try { await Api.HeartbeatAsync(matchId, teamId); }
            catch (Exception exception) { Notice?.Invoke("比赛心跳暂时中断：" + exception.Message); }
            await FlushTelemetryAsync();
            cycle++;
            if (cycle % 3 == 0)
            {
                try { await Api.SynchronizeClockAsync(2); }
                catch (Exception exception) { Notice?.Invoke("服务器校时暂时失败：" + exception.Message); }
                await RefreshMatchSnapshotAsync(matchId);
                Dispatch(RaceHud.RefreshState);
            }
            await Task.Delay(TimeSpan.FromSeconds(10));
        }
    }

    private static async Task PrepareMatchServicesAsync(string matchId)
    {
        try { await Api.SynchronizeClockAsync(5); }
        catch (Exception exception) { Notice?.Invoke("初始服务器校时失败：" + exception.Message); }
        await EnsureIntegrityAsync();
        await RefreshMatchSnapshotAsync(matchId);
        Dispatch(() => { RaceReadyOverlay.Refresh(); RaceHud.RefreshState(); });
    }

    private static async Task RefreshMatchSnapshotAsync(string matchId)
    {
        if (Assignment?.MatchId != matchId) return;
        try
        {
            JsonElement snapshot = await Api.GetMatchAsync(matchId);
            if (Assignment?.MatchId != matchId) return;
            CacheMatchSnapshot(snapshot);
            RaceHud.ApplyServerSnapshot(snapshot);
        }
        catch (Exception exception)
        {
            if (exception.Message.Contains("not a match participant", StringComparison.OrdinalIgnoreCase) ||
                exception.Message.Contains("match not found", StringComparison.OrdinalIgnoreCase) ||
                exception.Message.Contains("player no longer exists", StringComparison.OrdinalIgnoreCase))
            {
                Dispatch(() =>
                {
                    Notice?.Invoke("当前账号无法恢复旧比赛，已清除过期竞技状态");
                    ClearActiveMatch();
                });
                return;
            }
            Notice?.Invoke("对手状态同步失败：" + exception.Message);
        }
    }

    private static void CacheMatchSnapshot(JsonElement payload)
    {
        try
        {
            JsonElement match = payload;
            if (payload.ValueKind == JsonValueKind.Object && payload.TryGetProperty("match", out JsonElement nested)) match = nested;
            if (match.ValueKind == JsonValueKind.Object && match.TryGetProperty("teams", out _)) _latestMatchSnapshot = match.Clone();
        }
        catch { }
    }

    private static async Task<bool> EnsureIntegrityAsync()
    {
        if (_integrityCertified) return true;
        await IntegrityLock.WaitAsync();
        try
        {
            if (_integrityCertified) return true;
            IntegrityDecisionDto decision = await Api.SubmitIntegrityAsync();
            _integrityCertified = decision.Certified;
            if (!_integrityCertified)
                Notice?.Invoke("完整性认证未通过：" + string.Join("、", decision.Reasons));
            else
                Notice?.Invoke("完整性认证通过，遥测上传已启用");
            return _integrityCertified;
        }
        catch (Exception exception)
        {
            Notice?.Invoke("完整性认证暂时失败：" + exception.Message);
            return false;
        }
        finally { IntegrityLock.Release(); }
    }

    private static void HandleAuthenticationChanged(string playerId)
    {
        if (Assignment == null || string.Equals(Assignment.AssignedPlayerId, playerId, StringComparison.Ordinal)) return;
        lock (TelemetryLock) PendingTelemetry.Clear();
        Notice?.Invoke("账号已切换，旧账号比赛和遥测已安全解除绑定");
        ClearActiveMatch();
    }

    private static async Task CompletePendingOfficialSlAsync()
    {
        if (Assignment == null || string.IsNullOrEmpty(_pendingOfficialSlKind)) return;
        string kind = _pendingOfficialSlKind;
        string matchId = Assignment.MatchId;
        string teamId = Assignment.TeamId;
        try
        {
            JsonElement result = await Api.ConsumeOfficialSlAsync(matchId, teamId, kind == "combat");
            if (Assignment?.MatchId != matchId || _pendingOfficialSlKind != kind) return;
            if (kind == "combat") _combatSlRemaining = Math.Max(0, _combatSlRemaining - 1);
            else _roomSlRemaining = Math.Max(0, _roomSlRemaining - 1);
            _pendingOfficialSlKind = "";
            AddTelemetry("official_sl_completed", new() { ["attempt"] = Attempt, ["floor"] = _runState?.TotalFloor ?? 0, ["kind"] = kind });
            ApplySlSnapshot(result);
            PersistCompetitionState();
            RaceHud.RefreshState();
            Notice?.Invoke($"已使用一次{(kind == "combat" ? "战斗" : "非战斗")} SL");
        }
        catch (Exception exception)
        {
            Notice?.Invoke("SL 次数同步失败，已保留待处理状态：" + exception.Message);
            PersistCompetitionState();
        }
    }

    private static async Task NotifyOfficialAbandonAsync(string matchId, string teamId)
    {
        try
        {
            JsonElement result = await Api.AbandonAsync(matchId, teamId);
            CacheMatchSnapshot(result);
            Dispatch(() => RaceResultOverlay.Show(result, teamId));
            await FlushTelemetryAsync();
            if (Assignment?.MatchId == matchId) ClearActiveMatch();
        }
        catch (Exception exception)
        {
            _officialAbandonInProgress = false;
            Notice?.Invoke("放弃状态上报失败，将保留比赛以便重试：" + exception.Message);
        }
    }

    private static void ApplySlSnapshot(JsonElement payload)
    {
        try
        {
            JsonElement match = payload;
            if (payload.ValueKind == JsonValueKind.Object && payload.TryGetProperty("match", out JsonElement nested)) match = nested;
            if (!match.TryGetProperty("teams", out JsonElement teams)) return;
            foreach (JsonElement team in teams.EnumerateArray())
            {
                if (!team.TryGetProperty("id", out JsonElement id) || id.GetString() != Assignment?.TeamId) continue;
                if (!team.TryGetProperty("progress", out JsonElement progress)) return;
                if (progress.TryGetProperty("combat_sl_remaining", out JsonElement combat)) _combatSlRemaining = combat.GetInt32();
                if (progress.TryGetProperty("room_sl_remaining", out JsonElement room)) _roomSlRemaining = room.GetInt32();
                PersistCompetitionState();
                return;
            }
        }
        catch { }
    }

    private static void PersistCompetitionState()
    {
        if (Api == null) return;
        RaceSettings settings = Api.Settings;
        settings.ActiveMatch = Assignment;
        settings.PendingOfficialSlKind = _pendingOfficialSlKind;
        settings.CombatSlRemaining = _combatSlRemaining;
        settings.RoomSlRemaining = _roomSlRemaining;
        SettingsStore.Save(settings);
    }

    private static void AddTelemetry(string type, Dictionary<string, object?> payload)
    {
        if (Assignment == null) return;
        bool flush;
        lock (TelemetryLock)
        {
            PendingTelemetry.Add(_telemetry.Create(Assignment.MatchId, Assignment.TeamId, type, payload));
            flush = PendingTelemetry.Count >= 16;
        }
        if (flush) _ = FlushTelemetryAsync();
    }

    private static async Task FlushTelemetryAsync()
    {
        if (!await FlushLock.WaitAsync(0)) return;
        try
        {
            if (Assignment != null && !string.Equals(Assignment.AssignedPlayerId, Api.Settings.PlayerId, StringComparison.Ordinal))
            {
                lock (TelemetryLock) PendingTelemetry.Clear();
                Dispatch(() =>
                {
                    Notice?.Invoke("遥测账号与比赛归属不一致，已停止旧比赛上传");
                    ClearActiveMatch();
                });
                return;
            }
            if (!await EnsureIntegrityAsync()) return;
            List<TelemetryEventDto> batch;
            lock (TelemetryLock)
            {
                if (PendingTelemetry.Count == 0) return;
                batch = [.. PendingTelemetry];
            }
            await Api.SubmitTelemetryAsync(batch, Guid.NewGuid().ToString("N"));
            lock (TelemetryLock) PendingTelemetry.RemoveRange(0, batch.Count);
        }
        catch (Exception exception)
        {
            if (exception.Message.Contains("device key has not been certified", StringComparison.OrdinalIgnoreCase)) _integrityCertified = false;
            if (exception.Message.Contains("telemetry does not belong to player", StringComparison.OrdinalIgnoreCase))
            {
                lock (TelemetryLock) PendingTelemetry.Clear();
                Dispatch(() =>
                {
                    Notice?.Invoke("后端拒绝了旧账号遥测，已清除过期比赛绑定");
                    ClearActiveMatch();
                });
                return;
            }
            Notice?.Invoke("遥测暂存：" + exception.Message);
        }
        finally { FlushLock.Release(); }
    }

    private static void Dispatch(Action action) => Callable.From(action).CallDeferred();
}
