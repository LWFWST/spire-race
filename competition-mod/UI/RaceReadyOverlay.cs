using Godot;
using MegaCrit.Sts2.Core.Nodes;
using SpireRace.Models;

namespace SpireRace.UI;

public sealed class RaceReadyOverlay
{
    private static RaceReadyOverlay? _current;
    private CanvasLayer _layer = null!;
    private Godot.Timer _clock = null!;
    private Label _status = null!;
    private Label _countdown = null!;

    public static void Show()
    {
        if (_current != null && GodotObject.IsInstanceValid(_current._layer))
        {
            _current.UpdateState();
            return;
        }
        if (NGame.Instance == null) return;
        _current = new RaceReadyOverlay();
        _current.Initialize();
    }

    public static void Refresh()
    {
        if (_current == null || !GodotObject.IsInstanceValid(_current._layer)) return;
        _current.UpdateState();
    }

    public static void CloseCurrent()
    {
        if (_current == null) return;
        _current.Dispose();
        _current = null;
    }

    private void Initialize()
    {
        _layer = new CanvasLayer { Name = "SpireRaceReady", Layer = 200, ProcessMode = Node.ProcessModeEnum.Always };
        NGame.Instance!.AddChild(_layer);

        Control surface = new() { MouseFilter = Control.MouseFilterEnum.Stop };
        surface.SetAnchorsAndOffsetsPreset(Control.LayoutPreset.FullRect);
        _layer.AddChild(surface);
        ColorRect background = new() { Color = new Color(0.008f, 0.006f, 0.012f, 0.985f), MouseFilter = Control.MouseFilterEnum.Stop };
        background.SetAnchorsAndOffsetsPreset(Control.LayoutPreset.FullRect);
        surface.AddChild(background);

        PanelContainer panel = new() { CustomMinimumSize = new Vector2(760, 430) };
        panel.AddThemeStyleboxOverride("panel", ThemeFactory.Panel(new Color(0.055f, 0.045f, 0.065f, 0.98f), 14, 2));
        panel.SetAnchorsPreset(Control.LayoutPreset.Center);
        panel.Position = new Vector2(-380, -215);
        surface.AddChild(panel);

        VBoxContainer box = new() { Alignment = BoxContainer.AlignmentMode.Center };
        box.AddThemeConstantOverride("separation", 16);
        panel.AddChild(box);
        Label eyebrow = ThemeFactory.Label("尖塔竞速 · 认证比赛", 18, ThemeFactory.Ember);
        eyebrow.HorizontalAlignment = HorizontalAlignment.Center;
        box.AddChild(eyebrow);
        Label title = ThemeFactory.Label("竞技规则已锁定", 38, ThemeFactory.Gold);
        title.HorizontalAlignment = HorizontalAlignment.Center;
        box.AddChild(title);

        MatchAssignmentDto? match = RaceCoordinator.Assignment;
        Label rules = ThemeFactory.Label(match == null ? "正在接收比赛规则" :
            $"{HeroName(match.HeroId)}  ·  进阶 {match.Rules.Ascension}\n种子 {match.Rules.Seed}", 22);
        rules.HorizontalAlignment = HorizontalAlignment.Center;
        box.AddChild(rules);

        _status = ThemeFactory.Label("正在建立官方游戏房间…", 19, new Color("bbb4c5"));
        _status.HorizontalAlignment = HorizontalAlignment.Center;
        box.AddChild(_status);
        _countdown = ThemeFactory.Label("等待所有玩家就绪", 34, ThemeFactory.Cream);
        _countdown.HorizontalAlignment = HorizontalAlignment.Center;
        box.AddChild(_countdown);
        Label hint = ThemeFactory.Label("英雄、进阶和种子已由服务器锁定，无需进行任何选择", 16, new Color("91899b"));
        hint.HorizontalAlignment = HorizontalAlignment.Center;
        box.AddChild(hint);

        _clock = new Godot.Timer { WaitTime = 0.016, Autostart = true };
        _clock.Timeout += UpdateState;
        _layer.AddChild(_clock);
        UpdateState();
    }

    private void UpdateState()
    {
        MatchAssignmentDto? match = RaceCoordinator.Assignment;
        if (match == null) { CloseCurrent(); return; }
        if (!RaceCoordinator.StartScheduled)
        {
            _status.Text = "正在建立官方游戏房间并等待双方连接";
            _countdown.Text = "等待所有玩家就绪";
            return;
        }
        TimeSpan remaining = match.StartAt - RaceCoordinator.Api.ServerNow;
        if (remaining > TimeSpan.Zero)
        {
            _status.Text = "双方已就绪 · 服务器统一开赛";
            _countdown.Text = Math.Max(0, remaining.TotalSeconds).ToString("0.000");
        }
        else
        {
            _status.Text = "开赛时间已到";
            _countdown.Text = "正在直接进入游戏…";
        }
    }

    private void Dispose()
    {
        if (GodotObject.IsInstanceValid(_clock)) _clock.Timeout -= UpdateState;
        if (GodotObject.IsInstanceValid(_layer)) _layer.QueueFree();
    }

    private static string HeroName(string id) => id switch
    {
        "silent" => "静默猎手",
        "necrobinder" => "亡灵契约师",
        "regent" => "储君",
        "defect" => "故障机器人",
        _ => "铁甲战士"
    };
}
