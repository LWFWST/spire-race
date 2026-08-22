using System.Text.Json;
using Godot;
using MegaCrit.Sts2.Core.Nodes;
using MegaCrit.Sts2.Core.Nodes.Screens.MainMenu;
using SpireRace.Infrastructure;
using SpireRace.Models;

namespace SpireRace.UI;

public sealed class RaceOverlay
{
    private static readonly JsonSerializerOptions Json = new() { PropertyNameCaseInsensitive = true };
    private static RaceOverlay? _current;
    private CanvasLayer _layer = null!;
    private VBoxContainer _content = null!;
    private VBoxContainer _friends = null!;
    private Label _status = null!;
    private Control _profile = null!;
    private Control _account = null!;
    private Godot.Timer _queueTimer = null!;
    private Label? _queueElapsed;
    private CancellationTokenSource _lifetime = new();
    private ProfileDto? _profileData;
    private string _partyId = "";
    private PartyViewDto? _party;
    private VBoxContainer? _partyPanelHost;
    private string _partyPanelMode = "casual";
    private string _partyInviteCode = "";
    private string _partyInviteFrom = "";
    private string _ownedRoomId = "";
    private string _ownedRoomCode = "";
    private RoomViewDto? _room;
    private Control? _roomLobbyMarker;
    private string _inviteCode = "";
    private string _inviteFrom = "";
    private bool _queued;
    private DateTimeOffset _queueStartedAt;
    private string _queueMode = "casual";

    public static void Open(NMainMenu menu)
    {
        try
        {
            CloseCurrent();
            if (!GodotObject.IsInstanceValid(menu) || NGame.Instance == null) return;
            _current = new RaceOverlay();
            _current.Initialize();
        }
        catch (Exception exception)
        {
            _current = null;
            GD.PushError("[尖塔竞速] 打开竞技界面失败：" + exception);
        }
    }

    public static void CloseCurrent()
    {
        if (_current == null) return;
        _current.Dispose();
        _current = null;
    }

    private void Initialize()
    {
        _layer = new CanvasLayer { Name = "SpireRaceOverlay", Layer = 100, ProcessMode = Node.ProcessModeEnum.Always };
        NGame.Instance!.AddChild(_layer);
        BuildLayout();
        RaceCoordinator.Notice += OnNotice;
        RaceCoordinator.StateChanged += RefreshHeader;
        RaceCoordinator.SocialChanged += RefreshFriends;
        RaceCoordinator.RoomInviteReceived += OnRoomInvite;
        RaceCoordinator.RoomChanged += OnRoomChanged;
        RaceCoordinator.PartyChanged += OnPartyChanged;
        RaceCoordinator.PartyInviteReceived += OnPartyInvite;
        RaceCoordinator.PartyQueueChanged += OnPartyQueueChanged;
        ShowLobby();
        if (RaceCoordinator.Api.IsAuthenticated)
        {
            RunUiTask(LoadProfileAsync);
            RunUiTask(RestorePartyAsync);
            RunUiTask(RestoreRoomAsync);
            RunUiTask(RestoreQueueAsync);
            RefreshFriends();
        }
    }

    private void Dispose()
    {
        RaceCoordinator.Notice -= OnNotice;
        RaceCoordinator.StateChanged -= RefreshHeader;
        RaceCoordinator.SocialChanged -= RefreshFriends;
        RaceCoordinator.RoomInviteReceived -= OnRoomInvite;
        RaceCoordinator.RoomChanged -= OnRoomChanged;
        RaceCoordinator.PartyChanged -= OnPartyChanged;
        RaceCoordinator.PartyInviteReceived -= OnPartyInvite;
        RaceCoordinator.PartyQueueChanged -= OnPartyQueueChanged;
        _lifetime.Cancel();
        _lifetime.Dispose();
        if (GodotObject.IsInstanceValid(_layer)) _layer.QueueFree();
    }

    private void BuildLayout()
    {
        Control surface = new() { MouseFilter = Control.MouseFilterEnum.Stop };
        surface.SetAnchorsAndOffsetsPreset(Control.LayoutPreset.FullRect);
        _layer.AddChild(surface);
        ColorRect shade = new() { Color = new Color(0.008f, 0.006f, 0.012f, 0.92f), MouseFilter = Control.MouseFilterEnum.Stop };
        shade.SetAnchorsAndOffsetsPreset(Control.LayoutPreset.FullRect);
        surface.AddChild(shade);

        MarginContainer margin = new();
        margin.SetAnchorsAndOffsetsPreset(Control.LayoutPreset.FullRect);
        foreach ((string key, int value) in new[] { ("margin_left", 28), ("margin_right", 28), ("margin_top", 24), ("margin_bottom", 24) })
            margin.AddThemeConstantOverride(key, value);
        surface.AddChild(margin);
        VBoxContainer root = new(); root.AddThemeConstantOverride("separation", 12); margin.AddChild(root);

        HBoxContainer header = new() { CustomMinimumSize = new Vector2(0, 76) }; header.AddThemeConstantOverride("separation", 10); root.AddChild(header);
        _profile = Button("未登录", ShowProfile); _profile.CustomMinimumSize = new Vector2(285, 64); header.AddChild(_profile);
        Label brand = ThemeFactory.Label("尖塔竞速", 36, ThemeFactory.Gold); brand.HorizontalAlignment = HorizontalAlignment.Center; brand.SizeFlagsHorizontal = Control.SizeFlags.ExpandFill; header.AddChild(brand);
        _status = ThemeFactory.Label("", 16, new Color("aaa4b3")); _status.HorizontalAlignment = HorizontalAlignment.Right; _status.CustomMinimumSize = new Vector2(190, 0); header.AddChild(_status);
        header.AddChild(SmallButton("?", ShowHelp));
        _account = SmallButton("登录", ShowAccount); _account.CustomMinimumSize = new Vector2(100, 44); header.AddChild(_account);
        header.AddChild(SmallButton("关闭", CloseCurrent)); root.AddChild(new HSeparator());

        HBoxContainer body = new() { SizeFlagsVertical = Control.SizeFlags.ExpandFill }; body.AddThemeConstantOverride("separation", 14); root.AddChild(body);
        VBoxContainer nav = new() { CustomMinimumSize = new Vector2(142, 0) }; nav.AddThemeConstantOverride("separation", 8); body.AddChild(nav);
        nav.AddChild(Nav("大厅", ShowLobby)); nav.AddChild(Nav("战绩", ShowHistory)); nav.AddChild(Nav("排行榜", ShowLeaderboard)); nav.AddChild(Nav("个人", ShowProfile));
        nav.AddChild(new Control { SizeFlagsVertical = Control.SizeFlags.ExpandFill });

        PanelContainer center = new() { SizeFlagsHorizontal = Control.SizeFlags.ExpandFill, SizeFlagsVertical = Control.SizeFlags.ExpandFill };
        center.AddThemeStyleboxOverride("panel", ThemeFactory.Panel(new Color(0.035f, 0.032f, 0.045f, 0.78f), 10, 1)); body.AddChild(center);
        _content = new VBoxContainer { SizeFlagsHorizontal = Control.SizeFlags.ExpandFill, SizeFlagsVertical = Control.SizeFlags.ExpandFill };
        _content.AddThemeConstantOverride("separation", 12); center.AddChild(_content);

        PanelContainer social = new() { CustomMinimumSize = new Vector2(292, 0) };
        social.AddThemeStyleboxOverride("panel", ThemeFactory.Panel(new Color(0.035f, 0.032f, 0.045f, 0.92f), 10, 1)); body.AddChild(social);
        _friends = new VBoxContainer(); _friends.AddThemeConstantOverride("separation", 8); social.AddChild(_friends);

        _queueTimer = new Godot.Timer { WaitTime = 0.1, OneShot = false, ProcessCallback = Godot.Timer.TimerProcessCallback.Physics };
        _queueTimer.Timeout += UpdateQueueClock; _layer.AddChild(_queueTimer);
        RefreshHeader(); BuildFriendsShell();
    }

    private void ShowLobby()
    {
        ClearContent();
        if (_queued) { ShowQueueState(); return; }
        CenterTitle("竞技");
        HBoxContainer cards = new() { SizeFlagsHorizontal = Control.SizeFlags.ExpandFill, SizeFlagsVertical = Control.SizeFlags.ExpandFill, Alignment = BoxContainer.AlignmentMode.Center };
        cards.AddThemeConstantOverride("separation", 12);
        cards.AddChild(OriginalUi.ModeCard("匹配", "1v1  ·  2v2  ·  3v3  ·  4v4", () => ShowQueueSetup("casual")));
        cards.AddChild(OriginalUi.ModeCard("排位", "赛季排位  ·  Elo", () => ShowQueueSetup("ranked")));
        cards.AddChild(OriginalUi.ModeCard("房间", "好友邀请  ·  邀请码", ShowRooms));
        _content.AddChild(cards);
    }

    private void ShowAccount()
    {
        ClearContent(); CenterTitle("账号");
        PanelContainer serverCard = CardPanel(); VBoxContainer serverBox = new() { Alignment = BoxContainer.AlignmentMode.Center }; serverBox.AddThemeConstantOverride("separation", 10); serverCard.AddChild(serverBox);
        serverBox.AddChild(Centered("服务器", 23, ThemeFactory.Gold));
        LineEdit address = OriginalUi.LineEdit("https://server.example.com", RaceCoordinator.Api.Settings.ApiUrl, 560); serverBox.AddChild(address);
        HBoxContainer serverActions = new() { Alignment = BoxContainer.AlignmentMode.Center };
        serverActions.AddChild(Button("连接", () => RunUiTask(async () =>
        {
            if (RaceCoordinator.HasActiveMatch || _queued) throw new InvalidOperationException("请先结束比赛或取消匹配");
            await RaceCoordinator.Api.ChangeServerAsync(address.Text, _lifetime.Token);
            _profileData = null; RefreshHeader(); BuildFriendsShell(); ShowAccount();
        }), true));
        serverActions.AddChild(Button("官方默认", () =>
        {
            address.Text = RaceSettings.OfficialApiUrl;
            RunUiTask(async () =>
            {
                if (RaceCoordinator.HasActiveMatch || _queued) throw new InvalidOperationException("请先结束比赛或取消匹配");
                await RaceCoordinator.Api.ChangeServerAsync(RaceSettings.OfficialApiUrl, _lifetime.Token);
                _profileData = null; RefreshHeader(); BuildFriendsShell(); ShowAccount();
            });
        }));
        serverBox.AddChild(serverActions); _content.AddChild(serverCard);

        PanelContainer accountCard = CardPanel(); VBoxContainer accountBox = new() { Alignment = BoxContainer.AlignmentMode.Center }; accountBox.AddThemeConstantOverride("separation", 12); accountCard.AddChild(accountBox);
        if (RaceCoordinator.Api.IsAuthenticated)
        {
            accountBox.AddChild(Centered(RaceCoordinator.Api.Settings.DisplayName, 28, ThemeFactory.Gold));
            Control logout = Button("退出登录", () => RunUiTask(async () =>
            {
                if (RaceCoordinator.HasActiveMatch) { SetStatus("比赛进行中"); return; }
                if (_room != null) { await RaceCoordinator.Api.LeaveRoomAsync(_room.Id, _lifetime.Token); StoreRoom(null); }
                RaceCoordinator.Api.Logout(); _profileData = null; _queued = false; _queueTimer.Stop(); RefreshHeader(); BuildFriendsShell(); ShowAccount();
            }), true);
            logout.SizeFlagsHorizontal = Control.SizeFlags.ShrinkCenter; accountBox.AddChild(logout);
        }
        else accountBox.AddChild(Button("登录", ShowLogin, true));
        _content.AddChild(accountCard);
    }

    private void ShowLogin()
    {
        ClearContent(); CenterTitle("登录");
        VBoxContainer form = new() { Alignment = BoxContainer.AlignmentMode.Center }; form.AddThemeConstantOverride("separation", 14); _content.AddChild(form);
        LineEdit name = OriginalUi.LineEdit("名称", RaceCoordinator.Api.Settings.DisplayName, 420); form.AddChild(name);
        form.AddChild(Button($"本地账号 {SettingsStore.LocalSlotLabel}", () => RunUiTask(async () =>
        {
            await RaceCoordinator.Api.DevLoginAsync(name.Text.Trim(), _lifetime.Token); await LoadProfileAsync(); RefreshHeader(); RefreshFriends(); ShowLobby();
        }), true));
        form.AddChild(Button("Steam", () => RunUiTask(async () =>
        {
            SteamStartResponse start = await RaceCoordinator.Api.BeginSteamAsync(_lifetime.Token); OS.ShellOpen(start.VerificationUrl);
            while (!_lifetime.IsCancellationRequested)
            {
                await Task.Delay(TimeSpan.FromSeconds(Math.Max(2, start.PollInterval)), _lifetime.Token);
                AuthResponse? response = await RaceCoordinator.Api.PollSteamAsync(start.DeviceCode, _lifetime.Token);
                if (response == null) continue;
                await LoadProfileAsync(); RefreshHeader(); RefreshFriends(); ShowLobby(); return;
            }
        })));
    }

    private void ShowQueueSetup(string mode)
    {
        if (!RequireLogin()) return;
        if (_queued) { ShowQueueState(); return; }
        _queueMode = mode; ClearContent(); CenterTitle(mode == "ranked" ? "排位" : "匹配");
        HBoxContainer form = new() { Alignment = BoxContainer.AlignmentMode.Center }; form.AddThemeConstantOverride("separation", 14); _content.AddChild(form);
        int minimumSize = _party == null ? 1 : Math.Max(2, _party.Members.Count);
        string[] sizes = Enumerable.Range(minimumSize, 5 - minimumSize).Select(value => $"{value}v{value}").ToArray();
        OriginalSelector teamSize = new(sizes, 0, 110);
        OriginalSelector hero = new(Heroes().Select(value => value.label), 0, 180);
        form.AddChild(teamSize); form.AddChild(hero);
        VBoxContainer partyArea = new() { Alignment = BoxContainer.AlignmentMode.Center };
        _content.AddChild(partyArea);
        _partyPanelHost = partyArea; _partyPanelMode = mode;
        RenderPartyPanel(partyArea, mode);
        Control start = Button(_party != null && _party.OwnerId != RaceCoordinator.Api.Settings.PlayerId ? "等待队长" : "开始匹配", () => RunUiTask(async () =>
        {
            if (_queued) return;
            if (_party != null && _party.OwnerId != RaceCoordinator.Api.Settings.PlayerId) { SetStatus("等待队长开始匹配"); return; }
            IntegrityDecisionDto integrity = await RaceCoordinator.Api.SubmitIntegrityAsync(_lifetime.Token);
            if (!integrity.Certified) throw new InvalidOperationException(string.Join("、", integrity.Reasons));
            string heroId = Heroes()[hero.Index].id;
            int selectedSize = minimumSize + teamSize.Index;
            JsonElement ticket = await RaceCoordinator.Api.EnqueueAsync(new QueueRequestDto { Mode = _queueMode, TeamSize = selectedSize, HeroId = heroId, PartyId = _partyId, PingMs = 30 }, _lifetime.Token);
            _queued = true; _queueStartedAt = ReadTime(ticket, "queued_at", RaceCoordinator.Api.ServerNow); ShowQueueState();
        }), true);
        start.SizeFlagsHorizontal = Control.SizeFlags.ShrinkCenter; _content.AddChild(start);
    }

    private void RenderPartyPanel(VBoxContainer host, string mode)
    {
        ClearChildren(host);
        if (_party == null)
        {
            HBoxContainer joinActions = new() { Alignment = BoxContainer.AlignmentMode.Center }; host.AddChild(joinActions);
            joinActions.AddChild(Button("创建队伍", () => RunUiTask(async () =>
            {
                StoreParty(await RaceCoordinator.Api.CreatePartyAsync(_lifetime.Token));
                ShowQueueSetup(mode);
            }), true));
            VBoxContainer codeJoin = new() { Visible = false, Alignment = BoxContainer.AlignmentMode.Center }; host.AddChild(codeJoin);
            LineEdit code = OriginalUi.LineEdit("邀请码", _partyInviteCode, 210);
            HBoxContainer joinRow = new() { Alignment = BoxContainer.AlignmentMode.Center }; joinRow.AddChild(code);
            joinRow.AddChild(SmallButton("加入", () => RunUiTask(async () =>
            {
                StoreParty(await RaceCoordinator.Api.JoinPartyAsync(code.Text.Trim(), _lifetime.Token));
                _partyInviteCode = ""; _partyInviteFrom = ""; ShowQueueSetup(mode);
            })));
            codeJoin.AddChild(joinRow);
            joinActions.AddChild(Button("通过邀请码加入", () => codeJoin.Visible = !codeJoin.Visible));
            return;
        }

        PanelContainer panel = CardPanel(); VBoxContainer box = new(); box.AddThemeConstantOverride("separation", 9); panel.AddChild(box); host.AddChild(panel);
        GridContainer slots = new() { Columns = 2, SizeFlagsHorizontal = Control.SizeFlags.ShrinkCenter }; slots.AddThemeConstantOverride("h_separation", 8); slots.AddThemeConstantOverride("v_separation", 8); box.AddChild(slots);
        for (int index = 0; index < 4; index++)
        {
            PanelContainer slot = CardPanel(); slot.CustomMinimumSize = new Vector2(175, 86); VBoxContainer slotBox = new() { Alignment = BoxContainer.AlignmentMode.Center }; slot.AddChild(slotBox);
            if (index < _party.Members.Count)
            {
                FriendViewDto member = _party.Members[index];
                Control memberButton = OriginalUi.Button(member.DisplayName, () => ShowPlayerProfile(member.PlayerId), new Vector2(155, 42));
                slotBox.AddChild(memberButton);
                slotBox.AddChild(Centered(member.PlayerId == _party.OwnerId ? $"队长 · {member.RankName}" : member.RankName, 14, new Color("aaa4b3")));
            }
            else slotBox.AddChild(Centered("空位", 18, new Color("77717f")));
            slots.AddChild(slot);
        }
        HBoxContainer actions = new() { Alignment = BoxContainer.AlignmentMode.Center }; box.AddChild(actions);
        if (_party.OwnerId == RaceCoordinator.Api.Settings.PlayerId)
            actions.AddChild(Button("邀请好友", () => { SetStatus("请在好友栏选择邀请入队"); RefreshFriends(); }));
        VBoxContainer codeBox = new() { Visible = false, Alignment = BoxContainer.AlignmentMode.Center }; box.AddChild(codeBox);
        Control codeButton = Button(_party.Code, () => { DisplayServer.ClipboardSet(_party.Code); SetStatus("邀请码已复制"); }); codeBox.AddChild(codeButton);
        actions.AddChild(Button("邀请码", () => codeBox.Visible = !codeBox.Visible));
        actions.AddChild(Button("离开队伍", () => RunUiTask(async () =>
        {
            await RaceCoordinator.Api.LeavePartyAsync(_party.Id, _lifetime.Token);
            StoreParty(null); ShowQueueSetup(mode);
        })));
    }

    private void StoreParty(PartyViewDto? party)
    {
        _party = party;
        _partyId = party?.Id ?? "";
        RaceCoordinator.Api.Settings.PartyId = _partyId;
        SettingsStore.Save(RaceCoordinator.Api.Settings);
        RefreshFriends();
    }

    private async Task RestorePartyAsync()
    {
        string id = RaceCoordinator.Api.Settings.PartyId;
        if (id.Length == 0) return;
        try { StoreParty(await RaceCoordinator.Api.GetPartyAsync(id, _lifetime.Token)); }
        catch { StoreParty(null); }
    }

    private void ShowQueueState()
    {
        ClearContent(); CenterTitle("正在匹配");
        _queueElapsed = Centered("00:00.000", 48, ThemeFactory.Gold); _queueElapsed.SizeFlagsVertical = Control.SizeFlags.ExpandFill; _queueElapsed.VerticalAlignment = VerticalAlignment.Center; _content.AddChild(_queueElapsed);
        _content.AddChild(Centered(_queueMode == "ranked" ? "排位" : "匹配", 23, ThemeFactory.Cream));
        bool mayCancel = _party == null || _party.OwnerId == RaceCoordinator.Api.Settings.PlayerId;
        Control cancel = Button(mayCancel ? "取消匹配" : "等待队长", () =>
        {
            if (!mayCancel) { SetStatus("等待队长取消匹配"); return; }
            RunUiTask(async () => { await RaceCoordinator.Api.CancelQueueAsync(_lifetime.Token); _queued = false; _queueTimer.Stop(); _queueElapsed = null; ShowLobby(); });
        }, true);
        cancel.SizeFlagsHorizontal = Control.SizeFlags.ShrinkCenter; _content.AddChild(cancel); UpdateQueueClock(); _queueTimer.Start(); RefreshHeader();
    }

    private async Task RestoreQueueAsync()
    {
        JsonElement status = await RaceCoordinator.Api.GetQueueStatusAsync(_lifetime.Token);
        if (!status.TryGetProperty("queued", out JsonElement queued) || !queued.GetBoolean()) return;
        JsonElement ticket = status.GetProperty("ticket"); _queued = true; _queueStartedAt = ReadTime(ticket, "queued_at", RaceCoordinator.Api.ServerNow);
        if (ticket.TryGetProperty("request", out JsonElement request)) _queueMode = Text(request, "mode") == "ranked" ? "ranked" : "casual";
        ShowQueueState();
    }

    private void UpdateQueueClock()
    {
        if (!_queued || _queueElapsed == null || !GodotObject.IsInstanceValid(_queueElapsed)) return;
        TimeSpan elapsed = RaceCoordinator.Api.ServerNow - _queueStartedAt; if (elapsed < TimeSpan.Zero) elapsed = TimeSpan.Zero;
        _queueElapsed.Text = $"{(int)elapsed.TotalMinutes:00}:{elapsed.Seconds:00}.{elapsed.Milliseconds:000}";
    }

    private void ShowRooms()
    {
        if (!RequireLogin()) return;
        ClearContent(); CenterTitle("房间");
        if (_room != null) { RenderRoomLobby(); return; }
        GridContainer create = new() { Columns = 4 }; create.AddThemeConstantOverride("h_separation", 10); create.AddThemeConstantOverride("v_separation", 10); _content.AddChild(create);
        LineEdit name = OriginalUi.LineEdit("房间名", "好友竞速", 210);
        OriginalSelector size = new(["1v1", "2v2", "3v3", "4v4"], 1, 90);
        OriginalSelector ascension = new(Enumerable.Range(0, 11).Select(value => $"A{value}"), 5, 80);
        OriginalSelector duration = new(["15 分", "30 分", "60 分", "90 分", "120 分", "180 分", "240 分", "360 分"], 5, 110);
        OriginalSelector combat = new(Enumerable.Range(0, 100).Select(value => $"战斗 {value}"), 3, 110);
        OriginalSelector room = new(Enumerable.Range(0, 100).Select(value => $"房间 {value}"), 3, 110);
        LineEdit seed = OriginalUi.LineEdit("种子", width: 210);
        OriginalSelector retry = new(["重开：开", "重开：关"], 0, 110);
        foreach (Control control in new Control[] { name, size, ascension, duration, combat, room, seed, retry }) create.AddChild(control);
        HBoxContainer actions = new() { Alignment = BoxContainer.AlignmentMode.Center };
        actions.AddChild(Button("创建", () => RunUiTask(async () =>
        {
            int minutes = int.Parse(duration.Current.Split(' ')[0]);
            RuleSetDto rules = new() { Seed = seed.Text.Trim(), Ascension = ascension.Index, CombatSl = combat.Index, RoomSl = room.Index, RetryEnabled = retry.Index == 0, DurationSeconds = minutes * 60 };
            StoreRoom(await RaceCoordinator.Api.CreateRoomAsync(name.Text.Trim(), size.Index + 1, ascension.Index, rules, _lifetime.Token));
            ShowRooms();
        }), true));
        VBoxContainer codeJoin = new() { Visible = false, Alignment = BoxContainer.AlignmentMode.Center };
        LineEdit code = OriginalUi.LineEdit("邀请码", _inviteCode, 180); codeJoin.AddChild(code);
        codeJoin.AddChild(Button("加入", () => RunUiTask(async () => { StoreRoom(await RaceCoordinator.Api.JoinRoomAsync(code.Text.Trim(), _lifetime.Token)); _inviteCode = ""; _inviteFrom = ""; ShowRooms(); })));
        actions.AddChild(Button("通过邀请码加入", () => codeJoin.Visible = !codeJoin.Visible));
        _content.AddChild(actions);
        _content.AddChild(codeJoin);
    }

    private void RenderRoomLobby()
    {
        if (_room == null) return;
        HBoxContainer heading = new() { Alignment = BoxContainer.AlignmentMode.Center };
        _roomLobbyMarker = heading;
        heading.AddChild(ThemeFactory.Label(_room.Name, 26, ThemeFactory.Cream));
        heading.AddChild(ThemeFactory.Label($"{_room.TeamSize}v{_room.TeamSize} · A{_room.Rules.Ascension} · SL {_room.Rules.CombatSl}/{_room.Rules.RoomSl}", 17, new Color("aaa4b3")));
        heading.AddChild(Button(_room.Code, () => { DisplayServer.ClipboardSet(_room.Code); SetStatus("邀请码已复制"); }));
        _content.AddChild(heading);

        HBoxContainer teams = new() { Alignment = BoxContainer.AlignmentMode.Center }; teams.AddThemeConstantOverride("separation", 18); _content.AddChild(teams);
        teams.AddChild(RoomTeamPanel(0, "阵营一"));
        teams.AddChild(RoomTeamPanel(1, "阵营二"));

        RoomMemberViewDto? me = _room.Members.FirstOrDefault(member => member.PlayerId == RaceCoordinator.Api.Settings.PlayerId);
        HBoxContainer actions = new() { Alignment = BoxContainer.AlignmentMode.Center }; actions.AddThemeConstantOverride("separation", 8); _content.AddChild(actions);
        VBoxContainer ruleEditor = RoomRuleEditor(); ruleEditor.Visible = false;
        if (me != null)
        {
            int targetTeam = me.TeamIndex == 0 ? 1 : 0;
            actions.AddChild(Button(targetTeam == 0 ? "加入阵营一" : "加入阵营二", () => RunUiTask(async () => { StoreRoom(await RaceCoordinator.Api.SwitchRoomTeamAsync(_room.Id, targetTeam, _lifetime.Token)); ShowRooms(); })));
            if (me.Owner)
            {
                actions.AddChild(Button("调整规则", () => ruleEditor.Visible = !ruleEditor.Visible));
                bool full = _room.Members.Count == _room.TeamSize * 2 && _room.Members.Count(member => member.TeamIndex == 0) == _room.TeamSize && _room.Members.Count(member => member.TeamIndex == 1) == _room.TeamSize;
                bool ready = _room.Members.Where(member => !member.Owner).All(member => member.Ready);
                actions.AddChild(Button(full && ready ? "开始游戏" : "等待玩家准备", () => RunUiTask(async () =>
                {
                    if (!full || !ready) { SetStatus("所有栏位满员且其他玩家准备后才能开始"); return; }
                    await RaceCoordinator.Api.StartRoomAsync(_room.Id, _lifetime.Token);
                    StoreRoom(null);
                }), true));
            }
            else actions.AddChild(Button(me.Ready ? "取消准备" : "准备", () => RunUiTask(async () => { StoreRoom(await RaceCoordinator.Api.SetRoomReadyAsync(_room.Id, !me.Ready, _lifetime.Token)); ShowRooms(); }), true));
        }
        actions.AddChild(Button("邀请好友", () => { SetStatus("请在好友栏选择邀请房间"); RefreshFriends(); }));
        actions.AddChild(Button("退出房间", () => RunUiTask(async () => { await RaceCoordinator.Api.LeaveRoomAsync(_room.Id, _lifetime.Token); StoreRoom(null); ShowRooms(); })));
        _content.AddChild(ruleEditor);
    }

    private VBoxContainer RoomRuleEditor()
    {
        VBoxContainer root = new() { Alignment = BoxContainer.AlignmentMode.Center }; root.AddThemeConstantOverride("separation", 8);
        if (_room == null) return root;
        GridContainer fields = new() { Columns = 4 }; fields.AddThemeConstantOverride("h_separation", 8); fields.AddThemeConstantOverride("v_separation", 8); root.AddChild(fields);
        int[] durationMinutes = [15, 30, 60, 90, 120, 180, 240, 360];
        int currentMinutes = Math.Max(1, _room.Rules.DurationSeconds / 60);
        int durationIndex = Array.IndexOf(durationMinutes, currentMinutes);
        if (durationIndex < 0) durationIndex = Enumerable.Range(0, durationMinutes.Length).MinBy(index => Math.Abs(durationMinutes[index] - currentMinutes));
        LineEdit name = OriginalUi.LineEdit("房间名", _room.Name, 210);
        OriginalSelector size = new(["1v1", "2v2", "3v3", "4v4"], Math.Clamp(_room.TeamSize - 1, 0, 3), 90);
        OriginalSelector ascension = new(Enumerable.Range(0, 11).Select(value => $"A{value}"), Math.Clamp(_room.Rules.Ascension, 0, 10), 80);
        OriginalSelector duration = new(durationMinutes.Select(value => $"{value} 分"), durationIndex, 110);
        OriginalSelector combat = new(Enumerable.Range(0, 100).Select(value => $"战斗 {value}"), Math.Clamp(_room.Rules.CombatSl, 0, 99), 110);
        OriginalSelector roomSl = new(Enumerable.Range(0, 100).Select(value => $"房间 {value}"), Math.Clamp(_room.Rules.RoomSl, 0, 99), 110);
        LineEdit seed = OriginalUi.LineEdit("种子", _room.Rules.Seed, 210);
        OriginalSelector retry = new(["重开：开", "重开：关"], _room.Rules.RetryEnabled ? 0 : 1, 110);
        foreach (Control control in new Control[] { name, size, ascension, duration, combat, roomSl, seed, retry }) fields.AddChild(control);
        Control save = Button("保存规则", () => RunUiTask(async () =>
        {
            RuleSetDto rules = new() { Seed = seed.Text.Trim(), Ascension = ascension.Index, CombatSl = combat.Index, RoomSl = roomSl.Index, RetryEnabled = retry.Index == 0, DurationSeconds = durationMinutes[duration.Index] * 60 };
            StoreRoom(await RaceCoordinator.Api.UpdateRoomAsync(_room.Id, name.Text.Trim(), size.Index + 1, rules, _lifetime.Token));
            ShowRooms();
        }), true);
        save.SizeFlagsHorizontal = Control.SizeFlags.ShrinkCenter; root.AddChild(save);
        return root;
    }

    private PanelContainer RoomTeamPanel(int teamIndex, string title)
    {
        PanelContainer panel = CardPanel(); panel.CustomMinimumSize = new Vector2(350, 0); VBoxContainer box = new(); box.AddThemeConstantOverride("separation", 8); panel.AddChild(box);
        box.AddChild(Centered(title, 23, teamIndex == 0 ? new Color("74a8e8") : new Color("df7079")));
        List<RoomMemberViewDto> members = _room!.Members.Where(member => member.TeamIndex == teamIndex).ToList();
        for (int index = 0; index < _room.TeamSize; index++)
        {
            PanelContainer slot = CardPanel(); slot.CustomMinimumSize = new Vector2(320, 62); HBoxContainer row = new(); slot.AddChild(row);
            if (index < members.Count)
            {
                RoomMemberViewDto member = members[index];
                Control player = OriginalUi.Button(member.DisplayName, () => ShowPlayerProfile(member.PlayerId), new Vector2(190, 42)); player.SizeFlagsHorizontal = Control.SizeFlags.ExpandFill; row.AddChild(player);
                string state = member.Owner ? "房主" : member.Ready ? "已准备" : "未准备";
                row.AddChild(ThemeFactory.Label(state, 16, member.Owner ? ThemeFactory.Gold : member.Ready ? new Color("75d395") : new Color("aaa4b3")));
            }
            else row.AddChild(Centered("空位", 18, new Color("77717f")));
            box.AddChild(slot);
        }
        return panel;
    }

    private void StoreRoom(RoomViewDto? room)
    {
        _room = room; _ownedRoomId = room?.Id ?? ""; _ownedRoomCode = room?.Code ?? "";
        RaceCoordinator.Api.Settings.RoomId = _ownedRoomId; SettingsStore.Save(RaceCoordinator.Api.Settings); RefreshFriends();
    }

    private async Task RestoreRoomAsync()
    {
        string id = RaceCoordinator.Api.Settings.RoomId;
        if (id.Length == 0) return;
        try { StoreRoom(await RaceCoordinator.Api.GetRoomAsync(id, _lifetime.Token)); }
        catch { StoreRoom(null); }
    }

    private void ShowProfile()
    {
        if (!RequireLogin()) return;
        ClearContent(); CenterTitle("个人");
        if (_profileData == null) { RunUiTask(async () => { await LoadProfileAsync(); ShowProfile(); }); return; }
        RenderProfile(_profileData);
        HBoxContainer edit = new() { Alignment = BoxContainer.AlignmentMode.Center }; edit.AddThemeConstantOverride("separation", 8);
        LineEdit name = OriginalUi.LineEdit("名称", _profileData.Player.DisplayName, 300); edit.AddChild(name);
        edit.AddChild(Button("保存", () => RunUiTask(async () =>
        {
            ProfileDto updated = await RaceCoordinator.Api.UpdateProfileAsync(name.Text.Trim(), _lifetime.Token);
            _profileData = updated;
            RaceCoordinator.Api.Settings.DisplayName = updated.Player.DisplayName;
            SettingsStore.Save(RaceCoordinator.Api.Settings);
            RefreshHeader(); RefreshFriends(); ShowProfile();
        }), true));
        _content.AddChild(edit);
    }

    private void RenderProfile(ProfileDto profile)
    {
        _content.AddChild(Centered(profile.Player.DisplayName, 28, ThemeFactory.Cream));
        ProfileSummaryDto summary = profile.Summary;
        HBoxContainer row = new() { Alignment = BoxContainer.AlignmentMode.Center }; row.AddThemeConstantOverride("separation", 14);
        row.AddChild(ProfileStat("段位", summary.RankName)); row.AddChild(ProfileStat("Elo", summary.Rating.ToString()));
        row.AddChild(ProfileStat("胜率", $"{summary.WinRate:P1}")); row.AddChild(ProfileStat("场次", summary.Games.ToString())); _content.AddChild(row);
        CenterTitle("1v1");
        GridContainer heroes = new() { Columns = 5, SizeFlagsHorizontal = Control.SizeFlags.ExpandFill };
        foreach ((string id, string label) in Heroes())
        {
            profile.HeroRatings.TryGetValue(id, out RatingDto? rating);
            heroes.AddChild(ProfileStat(label, rating == null ? "1000" : $"{rating.Value}\n{Rate(rating.Wins, rating.Games)}"));
        }
        _content.AddChild(heroes);
    }

    private void ShowPlayerProfile(string playerId)
    {
        if (!RequireLogin()) return;
        if (playerId == RaceCoordinator.Api.Settings.PlayerId) { ShowProfile(); return; }
        ClearContent(); CenterTitle("玩家资料");
        RunUiTask(async () =>
        {
            ProfileDto profile = await RaceCoordinator.Api.GetPlayerProfileAsync(playerId, _lifetime.Token);
            JsonElement history = await RaceCoordinator.Api.GetPlayerHistoryAsync(playerId, _lifetime.Token);
            RenderProfile(profile);
            HBoxContainer actions = new() { Alignment = BoxContainer.AlignmentMode.Center };
            actions.AddChild(Button("添加好友", () => RunUiTask(async () => { await RaceCoordinator.Api.RequestFriendAsync(playerId, _lifetime.Token); RefreshFriends(); })));
            actions.AddChild(Button("拉黑", () => RunUiTask(async () => { await RaceCoordinator.Api.BlockFriendAsync(playerId, _lifetime.Token); RefreshFriends(); ShowLobby(); })));
            _content.AddChild(actions);
            CenterTitle("战绩");
            ScrollContainer scroll = new() { SizeFlagsVertical = Control.SizeFlags.ExpandFill };
            VBoxContainer list = new() { SizeFlagsHorizontal = Control.SizeFlags.ExpandFill }; scroll.AddChild(list); _content.AddChild(scroll);
            if (history.ValueKind != JsonValueKind.Array || history.GetArrayLength() == 0) list.AddChild(Centered("暂无战绩", 20, new Color("aaa4b3")));
            else foreach (JsonElement match in history.EnumerateArray()) list.AddChild(HistoryCard(match.Clone(), playerId));
        });
    }

    private async Task LoadProfileAsync()
    {
        _profileData = await RaceCoordinator.Api.GetProfileAsync(_lifetime.Token);
        RefreshHeader();
    }

    private void ShowHistory()
    {
        if (!RequireLogin()) return;
        ClearContent(); CenterTitle("战绩");
        ScrollContainer scroll = new() { SizeFlagsVertical = Control.SizeFlags.ExpandFill };
        VBoxContainer list = new() { SizeFlagsHorizontal = Control.SizeFlags.ExpandFill }; list.AddThemeConstantOverride("separation", 8);
        scroll.AddChild(list); _content.AddChild(scroll);
        RunUiTask(async () =>
        {
            JsonElement history = await RaceCoordinator.Api.GetHistoryAsync(_lifetime.Token);
            if (history.ValueKind != JsonValueKind.Array || history.GetArrayLength() == 0) { list.AddChild(Centered("暂无战绩", 22, new Color("aaa4b3"))); return; }
            foreach (JsonElement match in history.EnumerateArray()) list.AddChild(HistoryCard(match.Clone(), RaceCoordinator.Api.Settings.PlayerId));
        });
    }

    private PanelContainer HistoryCard(JsonElement match, string viewedPlayerId)
    {
        string myTeam = FindPlayerTeam(match, viewedPlayerId);
        bool complete = HasCompletion(match); bool draw = Bool(match, "draw"); string winner = Text(match, "winner_team_id");
        string outcome = !complete ? "进行中" : draw ? "平局" : winner == myTeam ? "胜利" : "失败";
        Color color = !complete ? ThemeFactory.Gold : draw ? new Color("c5c2ca") : winner == myTeam ? new Color("75d395") : new Color("df7079");
        PanelContainer panel = CardPanel(); HBoxContainer row = new(); row.AddThemeConstantOverride("separation", 16); panel.AddChild(row);
        Label result = ThemeFactory.Label(outcome, 28, color); result.CustomMinimumSize = new Vector2(105, 0); row.AddChild(result);
        VBoxContainer text = new() { SizeFlagsHorizontal = Control.SizeFlags.ExpandFill };
        string mode = Text(match, "mode") == "ranked" ? "排位" : Text(match, "mode") == "custom" ? "房间" : "匹配";
        int teamSize = Number(match, "team_size"); int ascension = match.TryGetProperty("rules", out JsonElement rules) ? Number(rules, "ascension") : 0;
        text.AddChild(ThemeFactory.Label($"{mode}  ·  {teamSize}v{teamSize}  ·  A{ascension}", 20));
        if (TryTeam(match, myTeam, out JsonElement mine) && mine.TryGetProperty("progress", out JsonElement progress))
        {
            long elapsed = Long(progress, "victory_elapsed_ms"); if (elapsed == 0) elapsed = Long(progress, "best_floor_elapsed_ms");
            text.AddChild(ThemeFactory.Label($"最高层 {Number(progress, "best_floor")}    {FormatElapsed(elapsed)}    {StatusName(Text(progress, "status"))}", 17, new Color("aaa4b3")));
        }
        row.AddChild(text);
        VBoxContainer meta = new(); meta.AddChild(ThemeFactory.Label(VerificationName(Text(match, "verification")), 16, new Color("aaa4b3")));
        int delta = Number(match, "rating_delta");
        if (Text(match, "mode") == "ranked" && complete && !draw && delta != 0)
        {
            int signed = winner == myTeam ? Math.Abs(delta) : -Math.Abs(delta);
            meta.AddChild(ThemeFactory.Label($"{(signed > 0 ? "+" : "")}{signed}", 20, signed > 0 ? new Color("75d395") : new Color("df7079")));
        }
        meta.AddChild(SmallButton("详情", () => RaceResultOverlay.Show(match, myTeam))); row.AddChild(meta);
        return panel;
    }

    private void ShowLeaderboard()
    {
        if (!RequireLogin()) return;
        ClearContent(); CenterTitle("排行榜");
        OriginalSelector scope = new(new[] { "团队竞速" }.Concat(Heroes().Select(value => value.label)), 0, 190); _content.AddChild(scope);
        ScrollContainer scroll = new() { SizeFlagsVertical = Control.SizeFlags.ExpandFill }; VBoxContainer list = new() { SizeFlagsHorizontal = Control.SizeFlags.ExpandFill };
        scroll.AddChild(list); _content.AddChild(scroll);
        void Load() => RunUiTask(async () =>
        {
            ClearChildren(list); string hero = scope.Index == 0 ? "" : Heroes()[scope.Index - 1].id;
            JsonElement board = await RaceCoordinator.Api.GetLeaderboardAsync(scope.Index == 0 ? "team" : "1v1", hero, false, _lifetime.Token);
            if (!board.TryGetProperty("entries", out JsonElement entries)) return;
            foreach (JsonElement entry in entries.EnumerateArray()) list.AddChild(LeaderboardRow(entry));
        });
        scope.Changed += _ => Load(); Load();
    }

    private PanelContainer LeaderboardRow(JsonElement entry)
    {
        PanelContainer panel = CardPanel(); HBoxContainer row = new(); panel.AddChild(row);
        Label pos = ThemeFactory.Label(Number(entry, "position").ToString(), 23, ThemeFactory.Gold); pos.CustomMinimumSize = new Vector2(70, 0); row.AddChild(pos);
        Control name = OriginalUi.Button(Text(entry, "display_name"), () => ShowPlayerProfile(Text(entry, "player_id")), new Vector2(280, 42)); name.SizeFlagsHorizontal = Control.SizeFlags.ExpandFill; row.AddChild(name);
        row.AddChild(ThemeFactory.Label(Text(entry, "rank_name"), 18, new Color("aaa4b3")));
        Label rating = ThemeFactory.Label(Number(entry, "rating").ToString(), 22); rating.CustomMinimumSize = new Vector2(90, 0); rating.HorizontalAlignment = HorizontalAlignment.Right; row.AddChild(rating);
        return panel;
    }

    private void BuildFriendsShell()
    {
        ClearChildren(_friends);
        HBoxContainer head = new(); Label title = ThemeFactory.Label("好友", 25, ThemeFactory.Gold); title.SizeFlagsHorizontal = Control.SizeFlags.ExpandFill; head.AddChild(title); head.AddChild(SmallButton("↻", RefreshFriends)); _friends.AddChild(head);
        if (!RaceCoordinator.Api.IsAuthenticated) { _friends.AddChild(Centered("未登录", 18, new Color("8f8998"))); return; }
        if (_inviteCode.Length > 0)
        {
            PanelContainer invite = CardPanel(); VBoxContainer box = new(); invite.AddChild(box); box.AddChild(ThemeFactory.Label(_inviteFrom, 18));
            box.AddChild(SmallButton("加入房间", () => RunUiTask(async () => { StoreRoom(await RaceCoordinator.Api.JoinRoomAsync(_inviteCode, _lifetime.Token)); _inviteCode = ""; _inviteFrom = ""; ShowRooms(); })));
            _friends.AddChild(invite);
        }
        if (_partyInviteCode.Length > 0)
        {
            PanelContainer invite = CardPanel(); VBoxContainer box = new(); invite.AddChild(box); box.AddChild(ThemeFactory.Label(_partyInviteFrom, 18));
            box.AddChild(SmallButton("加入队伍", () => RunUiTask(async () =>
            {
                StoreParty(await RaceCoordinator.Api.JoinPartyAsync(_partyInviteCode, _lifetime.Token));
                _partyInviteCode = ""; _partyInviteFrom = ""; ShowQueueSetup("casual");
            })));
            _friends.AddChild(invite);
        }
        HBoxContainer search = new(); LineEdit query = OriginalUi.LineEdit("查找", width: 180); query.SizeFlagsHorizontal = Control.SizeFlags.ExpandFill;
        search.AddChild(query); search.AddChild(SmallButton("+", () => SearchFriends(query.Text.Trim()))); _friends.AddChild(search);
        VBoxContainer list = new() { SizeFlagsHorizontal = Control.SizeFlags.ExpandFill }; ScrollContainer scroll = new() { SizeFlagsVertical = Control.SizeFlags.ExpandFill };
        scroll.AddChild(list); _friends.AddChild(scroll);
        RunUiTask(async () => RenderFriends(list, await RaceCoordinator.Api.GetFriendsAsync(_lifetime.Token), false));
    }

    private void RefreshFriends()
    {
        if (GodotObject.IsInstanceValid(_friends)) Callable.From(BuildFriendsShell).CallDeferred();
    }

    private void SearchFriends(string query)
    {
        if (query.Length < 2) return;
        Node? scroll = _friends.GetChildren().FirstOrDefault(node => node is ScrollContainer);
        if (scroll is not ScrollContainer container || container.GetChildCount() == 0 || container.GetChild(0) is not VBoxContainer list) return;
        RunUiTask(async () => RenderFriends(list, await RaceCoordinator.Api.SearchPlayersAsync(query, _lifetime.Token), true));
    }

    private void RenderFriends(VBoxContainer list, IEnumerable<FriendViewDto> friends, bool search)
    {
        ClearChildren(list);
        foreach (FriendViewDto friend in friends)
        {
            PanelContainer panel = CardPanel(8); VBoxContainer box = new(); panel.AddChild(box); HBoxContainer line = new();
            line.AddChild(ThemeFactory.Label(friend.Online ? "●" : "○", 16, friend.Online ? new Color("68d88e") : new Color("77717f")));
            Control name = OriginalUi.Button(friend.DisplayName, () => ShowPlayerProfile(friend.PlayerId), new Vector2(150, 40)); name.SizeFlagsHorizontal = Control.SizeFlags.ExpandFill; line.AddChild(name); line.AddChild(ThemeFactory.Label(friend.RankName, 14, new Color("aaa4b3"))); box.AddChild(line);
            GridContainer actions = new() { Columns = 2 };
            if (friend.Status == "incoming")
            {
                actions.AddChild(SmallButton("接受", () => RunUiTask(async () => { await RaceCoordinator.Api.AcceptFriendAsync(friend.PlayerId, _lifetime.Token); RefreshFriends(); })));
                actions.AddChild(SmallButton("拒绝", () => RunUiTask(async () => { await RaceCoordinator.Api.DeleteFriendAsync(friend.PlayerId, _lifetime.Token); RefreshFriends(); })));
                actions.AddChild(SmallButton("拉黑", () => RunUiTask(async () => { await RaceCoordinator.Api.BlockFriendAsync(friend.PlayerId, _lifetime.Token); RefreshFriends(); })));
            }
            else if (friend.Status == "accepted")
            {
                if (_party != null && _party.OwnerId == RaceCoordinator.Api.Settings.PlayerId && _party.Members.All(member => member.PlayerId != friend.PlayerId))
                    actions.AddChild(SmallButton("邀请入队", () => RunUiTask(async () => { await RaceCoordinator.Api.InvitePartyFriendAsync(_party.Id, friend.PlayerId, _lifetime.Token); SetStatus("队伍邀请已发送"); })));
                if (_ownedRoomId.Length > 0) actions.AddChild(SmallButton("邀请房间", () => RunUiTask(async () => { await RaceCoordinator.Api.InviteFriendAsync(friend.PlayerId, _ownedRoomId, _lifetime.Token); SetStatus("房间邀请已发送"); })));
                actions.AddChild(SmallButton("删除", () => RunUiTask(async () => { await RaceCoordinator.Api.DeleteFriendAsync(friend.PlayerId, _lifetime.Token); RefreshFriends(); })));
                actions.AddChild(SmallButton("拉黑", () => RunUiTask(async () => { await RaceCoordinator.Api.BlockFriendAsync(friend.PlayerId, _lifetime.Token); RefreshFriends(); })));
            }
            else if (friend.Status == "outgoing")
            {
                actions.AddChild(SmallButton("取消", () => RunUiTask(async () => { await RaceCoordinator.Api.DeleteFriendAsync(friend.PlayerId, _lifetime.Token); RefreshFriends(); })));
                actions.AddChild(SmallButton("拉黑", () => RunUiTask(async () => { await RaceCoordinator.Api.BlockFriendAsync(friend.PlayerId, _lifetime.Token); RefreshFriends(); })));
            }
            else if (friend.Status == "blocked") actions.AddChild(SmallButton("解除拉黑", () => RunUiTask(async () => { await RaceCoordinator.Api.UnblockFriendAsync(friend.PlayerId, _lifetime.Token); RefreshFriends(); })));
            else if (friend.Status != "blocked_by" && search)
            {
                actions.AddChild(SmallButton("添加", () => RunUiTask(async () => { await RaceCoordinator.Api.RequestFriendAsync(friend.PlayerId, _lifetime.Token); RefreshFriends(); })));
                actions.AddChild(SmallButton("拉黑", () => RunUiTask(async () => { await RaceCoordinator.Api.BlockFriendAsync(friend.PlayerId, _lifetime.Token); RefreshFriends(); })));
            }
            if (actions.GetChildCount() > 0) box.AddChild(actions); list.AddChild(panel);
        }
    }

    private void OnRoomInvite(JsonElement payload)
    {
        _inviteCode = Text(payload, "code"); _inviteFrom = Text(payload, "from_display_name"); SetStatus("收到房间邀请"); RefreshFriends();
    }

    private void OnRoomChanged(JsonElement payload)
    {
        if (payload.TryGetProperty("members", out _))
        {
            RoomViewDto? room = payload.Deserialize<RoomViewDto>(Json);
            if (room != null) StoreRoom(room);
            if (_roomLobbyMarker != null && GodotObject.IsInstanceValid(_roomLobbyMarker)) ShowRooms();
        }
        else if (Text(payload, "room_id") == _ownedRoomId)
        {
            StoreRoom(null);
            if (!RaceCoordinator.HasActiveMatch && _roomLobbyMarker != null && GodotObject.IsInstanceValid(_roomLobbyMarker)) ShowRooms();
        }
    }

    private void OnPartyInvite(JsonElement payload)
    {
        _partyInviteCode = Text(payload, "code"); _partyInviteFrom = Text(payload, "from_display_name"); SetStatus("收到队伍邀请"); RefreshFriends();
    }

    private void OnPartyChanged(JsonElement payload)
    {
        if (payload.TryGetProperty("members", out _))
        {
            PartyViewDto? party = payload.Deserialize<PartyViewDto>(Json);
            if (party != null) StoreParty(party);
        }
        else if (Text(payload, "party_id") == _partyId) StoreParty(null);
        if (_partyPanelHost != null && GodotObject.IsInstanceValid(_partyPanelHost) && !_queued) ShowQueueSetup(_partyPanelMode);
        RefreshFriends();
    }

    private void OnPartyQueueChanged(JsonElement payload)
    {
        if (payload.TryGetProperty("queued_at", out _))
        {
            _queued = true;
            _queueStartedAt = ReadTime(payload, "queued_at", RaceCoordinator.Api.ServerNow);
            if (payload.TryGetProperty("request", out JsonElement request)) _queueMode = Text(request, "mode") == "ranked" ? "ranked" : "casual";
            ShowQueueState();
        }
        else
        {
            _queued = false; _queueTimer.Stop(); _queueElapsed = null; ShowLobby();
        }
    }

    private void ShowHelp()
    {
        ClearContent(); CenterTitle("帮助");
        RichTextLabel text = new() { BbcodeEnabled = true, SizeFlagsVertical = Control.SizeFlags.ExpandFill, FitContent = false,
            Text = "[font_size=22][color=#e7bd73]胜负[/color][/font_size]\n通关优先；未通关比较最高层，再比较首次到达时间。放弃游戏会冻结本方成绩，对方须通关、超过该最高层、也放弃或等待时限结束后才结算。\n\n[font_size=22][color=#e7bd73]SL[/color][/font_size]\n保存并退出后继续游戏计为一次 SL。次数耗尽后继续会放弃本局并冻结成绩。\n\n[font_size=22][color=#e7bd73]重开[/color][/font_size]\n种子、进阶和阵容不变，比赛时间持续累计。\n\n[font_size=22][color=#e7bd73]服务器[/color][/font_size]\n账号页可以连接官方默认或兼容的第三方服务器。\n\n[font_size=22][color=#e7bd73]认证[/color][/font_size]\n结果认证后更新 Elo。" };
        text.AddThemeFontSizeOverride("normal_font_size", 18); _content.AddChild(text);
        Control verify = Button("完整性认证", () => RunUiTask(async () => { IntegrityDecisionDto result = await RaceCoordinator.Api.SubmitIntegrityAsync(_lifetime.Token); SetStatus(result.Certified ? "认证通过" : string.Join("、", result.Reasons)); }), true);
        verify.SizeFlagsHorizontal = Control.SizeFlags.ShrinkCenter; _content.AddChild(verify);
    }

    private bool RequireLogin() { if (RaceCoordinator.Api.IsAuthenticated) return true; ShowLogin(); return false; }
    private void RefreshHeader()
    {
        if (!GodotObject.IsInstanceValid(_profile)) return;
        if (!RaceCoordinator.Api.IsAuthenticated) { OriginalUi.SetButtonText(_profile, "未登录"); OriginalUi.SetButtonText(_account, "账号"); _status.Text = SettingsStore.LocalSlotLabel; return; }
        OriginalUi.SetButtonText(_account, "账号"); ProfileSummaryDto? summary = _profileData?.Summary;
        OriginalUi.SetButtonText(_profile, summary == null ? RaceCoordinator.Api.Settings.DisplayName : $"{RaceCoordinator.Api.Settings.DisplayName}\n{summary.RankName} · {summary.Rating} · {summary.WinRate:P0}");
        _status.Text = RaceCoordinator.HasActiveMatch ? "比赛进行中" : _queued ? "正在匹配" : "在线";
    }

    private void OnNotice(string message) => SetStatus(message);
    private void SetStatus(string message) { if (GodotObject.IsInstanceValid(_status)) Callable.From(() => _status.Text = message).CallDeferred(); }
    private void RunUiTask(Func<Task> task) => _ = RunUiTaskCore(task);
    private async Task RunUiTaskCore(Func<Task> task) { try { await task(); } catch (OperationCanceledException) { } catch (Exception exception) { SetStatus(exception.Message); } }
    private void ClearContent() => ClearChildren(_content);
    private static void ClearChildren(Node node) { foreach (Node child in node.GetChildren()) child.QueueFree(); }
    private void CenterTitle(string title) => _content.AddChild(Centered(title, 29, ThemeFactory.Gold));
    private static Label Centered(string text, int size, Color color) { Label label = ThemeFactory.Label(text, size, color); label.HorizontalAlignment = HorizontalAlignment.Center; return label; }
    private static Control Button(string text, Action action, bool primary = false) => OriginalUi.Button(text, action, primary ? new Vector2(230, 58) : new Vector2(190, 50));
    private static Control SmallButton(string text, Action action) => OriginalUi.Button(text, action, new Vector2(94, 42));
    private static Control Nav(string text, Action action) { Control button = OriginalUi.Button(text, action, new Vector2(142, 52)); button.SizeFlagsHorizontal = Control.SizeFlags.ExpandFill; return button; }
    private static PanelContainer CardPanel(int radius = 10) { PanelContainer panel = new(); panel.AddThemeStyleboxOverride("panel", ThemeFactory.Panel(new Color("24212d"), radius)); return panel; }
    private static PanelContainer ProfileStat(string name, string value) { PanelContainer panel = CardPanel(); panel.SizeFlagsHorizontal = Control.SizeFlags.ExpandFill; panel.CustomMinimumSize = new Vector2(145, 115); VBoxContainer box = new(); panel.AddChild(box); box.AddChild(Centered(name, 17, new Color("aaa4b3"))); box.AddChild(Centered(value, 24, ThemeFactory.Gold)); return panel; }
    private static (string id, string label)[] Heroes() => [("ironclad", "铁甲战士"), ("silent", "静默猎手"), ("necrobinder", "亡灵契约师"), ("regent", "储君"), ("defect", "故障机器人")];
    private static string Rate(int wins, int games) => games == 0 ? "—" : $"{(double)wins / games:P0}";
    private static string Text(JsonElement value, string name) => value.ValueKind == JsonValueKind.Object && value.TryGetProperty(name, out JsonElement property) ? property.GetString() ?? "" : "";
    private static int Number(JsonElement value, string name) => value.ValueKind == JsonValueKind.Object && value.TryGetProperty(name, out JsonElement property) && property.TryGetInt32(out int number) ? number : 0;
    private static long Long(JsonElement value, string name) => value.ValueKind == JsonValueKind.Object && value.TryGetProperty(name, out JsonElement property) && property.TryGetInt64(out long number) ? number : 0;
    private static bool Bool(JsonElement value, string name) => value.ValueKind == JsonValueKind.Object && value.TryGetProperty(name, out JsonElement property) && property.ValueKind == JsonValueKind.True;
    private static DateTimeOffset ReadTime(JsonElement value, string name, DateTimeOffset fallback) => value.TryGetProperty(name, out JsonElement property) && property.TryGetDateTimeOffset(out DateTimeOffset time) ? time : fallback;
    private static bool HasCompletion(JsonElement match) => match.TryGetProperty("completed_at", out JsonElement value) && value.ValueKind == JsonValueKind.String && !string.IsNullOrWhiteSpace(value.GetString()) && !value.GetString()!.StartsWith("0001-");
    private static bool TryTeam(JsonElement match, string teamId, out JsonElement found) { found = default; if (!match.TryGetProperty("teams", out JsonElement teams)) return false; foreach (JsonElement team in teams.EnumerateArray()) if (Text(team, "id") == teamId) { found = team; return true; } return false; }
    private static string FindPlayerTeam(JsonElement match, string playerId) { if (!match.TryGetProperty("teams", out JsonElement teams)) return ""; foreach (JsonElement team in teams.EnumerateArray()) if (team.TryGetProperty("player_ids", out JsonElement players)) foreach (JsonElement player in players.EnumerateArray()) if (player.GetString() == playerId) return Text(team, "id"); return ""; }
    private static string FormatElapsed(long milliseconds) => milliseconds <= 0 ? "—" : TimeSpan.FromMilliseconds(milliseconds).ToString(@"hh\:mm\:ss\.fff");
    private static string StatusName(string status) => status switch { "victory" => "通关", "dead" => "阵亡", "abandoned" => "成绩冻结", "running" => "进行中", _ => "等待" };
    private static string VerificationName(string status) => status switch { "verified" => "已认证", "held" => "复核中", "rejected" => "未认证", _ => "认证中" };
}
