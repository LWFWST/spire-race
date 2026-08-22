using System.Text.Json;
using Godot;
using MegaCrit.Sts2.Core.Nodes;
using SpireRace.Infrastructure;
using SpireRace.Models;

namespace SpireRace.UI;

public sealed class RaceHud
{
    private static RaceHud? _instance;
    private CanvasLayer _layer = null!;
    private Godot.Timer _clock = null!;
    private Label _timer = null!;
    private Label _progress = null!;
    private Label _sl = null!;
    private Label _opponent = null!;
    private Label _notice = null!;
    private Label _clockQuality = null!;
    private TimeSpan? _frozenElapsed;
    private LongPressDrag? _drag;

    public static void EnsureVisible()
    {
        if (_instance != null && GodotObject.IsInstanceValid(_instance._layer)) return;
        _instance = new RaceHud();
        _instance.Initialize();
    }

    public static void ApplyServerSnapshot(JsonElement payload)
    {
        if (_instance == null || !GodotObject.IsInstanceValid(_instance._layer)) return;
        Callable.From(() => _instance?.ApplySnapshot(payload)).CallDeferred();
    }

    public static void RefreshState()
    {
        if (_instance == null || !GodotObject.IsInstanceValid(_instance._layer)) return;
        Callable.From(() => _instance?.UpdateClock()).CallDeferred();
    }

    public static void Hide()
    {
        _instance?.Dispose();
    }

    private void Initialize()
    {
        _layer = new CanvasLayer { Layer = 90, Name = "SpireRaceHud", ProcessMode = Node.ProcessModeEnum.Always };
        NGame.Instance!.AddChild(_layer);
        RaceSettings settings = RaceCoordinator.Api.Settings;
        PanelContainer panel = new() { Position = new Vector2(settings.HudX, settings.HudY), CustomMinimumSize = new Vector2(480, 245), MouseFilter = Control.MouseFilterEnum.Stop };
        panel.AddThemeStyleboxOverride("panel", ThemeFactory.Panel(new Color(0.04f, 0.035f, 0.05f, 0.93f), 10));
        _layer.AddChild(panel);
        VBoxContainer box = new(); box.AddThemeConstantOverride("separation", 5); panel.AddChild(box);
        Label title = ThemeFactory.Label("尖塔竞速 · 认证比赛", 20, ThemeFactory.Gold); box.AddChild(title);
        _timer = ThemeFactory.Label("00:00:00.000", 27, ThemeFactory.Cream); box.AddChild(_timer);
        _progress = ThemeFactory.Label("第 1 次尝试 · 第 0 层", 17); box.AddChild(_progress);
        _sl = ThemeFactory.Label("SL：战斗 0 · 非战斗 0", 16, new Color("d8b77d")); box.AddChild(_sl);
        _opponent = ThemeFactory.Label("对手：等待进度", 16, new Color("bbb4c5")); box.AddChild(_opponent);
        _clockQuality = ThemeFactory.Label("服务器校时：等待同步", 13, new Color("888193")); box.AddChild(_clockQuality);
        HBoxContainer actions = new();
        actions.AddChild(SmallButton("重开", () => _ = RaceCoordinator.RequestRetryAsync()));
        box.AddChild(actions);
        _notice = ThemeFactory.Label("", 14, new Color("9f97a9")); box.AddChild(_notice);
        MakeDragSurface(box);
        _drag = new LongPressDrag(panel, position =>
        {
            settings.HudX = position.X;
            settings.HudY = position.Y;
            SettingsStore.Save(settings);
        });
        _clock = new Godot.Timer { WaitTime = 0.016, Autostart = true };
        _clock.Timeout += UpdateClock;
        _layer.AddChild(_clock);
        RaceCoordinator.Notice += SetNotice;
        UpdateClock();
        GD.Print("[尖塔竞速] 比赛 HUD 已创建并显示");
    }

    private void UpdateClock()
    {
        if (RaceCoordinator.Assignment == null) { Dispose(); return; }
        TimeSpan elapsed = _frozenElapsed ?? RaceCoordinator.Api.ServerNow - RaceCoordinator.Assignment.StartAt;
        if (elapsed < TimeSpan.Zero) { _timer.Text = "开赛倒计时 " + Math.Ceiling(-elapsed.TotalSeconds); return; }
        _timer.Text = $"{(int)elapsed.TotalHours:00}:{elapsed.Minutes:00}:{elapsed.Seconds:00}.{elapsed.Milliseconds:000}";
        _progress.Text = $"第 {RaceCoordinator.Attempt} 次尝试 · 服务器认证中";
        _sl.Text = $"SL：战斗 {RaceCoordinator.CombatSlRemaining} · 非战斗 {RaceCoordinator.RoomSlRemaining}";
        _clockQuality.Text = $"服务器校时：±{RaceCoordinator.Api.ClockUncertaintyMilliseconds:0.0} ms · RTT {RaceCoordinator.Api.LastRoundTripMilliseconds:0.0} ms";
    }

    private void Dispose()
    {
        RaceCoordinator.Notice -= SetNotice;
        _drag?.Dispose();
        if (GodotObject.IsInstanceValid(_clock)) _clock.Timeout -= UpdateClock;
        if (GodotObject.IsInstanceValid(_layer)) _layer.QueueFree();
        if (_instance == this) _instance = null;
    }

    private void ApplySnapshot(JsonElement payload)
    {
        try
        {
            if (payload.TryGetProperty("match", out JsonElement nested)) payload = nested;
            if (payload.TryGetProperty("completed_at", out JsonElement completedElement) && completedElement.ValueKind == JsonValueKind.String &&
                completedElement.TryGetDateTimeOffset(out DateTimeOffset completedAt) &&
                payload.TryGetProperty("start_at", out JsonElement startElement) && startElement.TryGetDateTimeOffset(out DateTimeOffset startAt))
            {
                _frozenElapsed = completedAt - startAt;
                if (_frozenElapsed < TimeSpan.Zero) _frozenElapsed = TimeSpan.Zero;
                _clock.Stop();
                UpdateClock();
            }
            string myTeam = RaceCoordinator.Assignment?.TeamId ?? "";
            foreach (JsonElement team in payload.GetProperty("teams").EnumerateArray())
            {
                if (team.GetProperty("id").GetString() == myTeam) continue;
                JsonElement progress = team.GetProperty("progress");
                int current = progress.GetProperty("current_floor").GetInt32();
                int best = progress.GetProperty("best_floor").GetInt32();
                int attempt = progress.GetProperty("attempt").GetInt32();
                string status = StatusName(progress.GetProperty("status").GetString());
                _opponent.Text = $"对手：第 {attempt} 次 · 当前 {current} 层 · 最佳 {best} 层 · {status}";
            }
        }
        catch { }
    }

    private void SetNotice(string message) => Callable.From(() => _notice.Text = message).CallDeferred();
    private static Control SmallButton(string text, Action action) => OriginalUi.Button(text, action, new Vector2(100, 38));
    private static string StatusName(string? status) => status switch { "running" => "进行中", "victory" => "已通关", "dead" => "已死亡", "abandoned" => "成绩冻结", "ready" => "准备中", _ => status ?? "未知" };
    private static void MakeDragSurface(Control control)
    {
        control.MouseFilter = Control.MouseFilterEnum.Pass;
        foreach (Node child in control.GetChildren())
            if (child is Control childControl && child is not BaseButton) MakeDragSurface(childControl);
    }
}
