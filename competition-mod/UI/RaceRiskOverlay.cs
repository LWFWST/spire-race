using Godot;
using MegaCrit.Sts2.Core.Nodes;

namespace SpireRace.UI;

public sealed class RaceRiskOverlay
{
    private static CanvasLayer? _layer;

    public static void Show(string title, string message, Action proceed)
    {
        Close();
        if (NGame.Instance == null) return;
        _layer = new CanvasLayer { Name = "SpireRaceRisk", Layer = 220, ProcessMode = Node.ProcessModeEnum.Always };
        NGame.Instance.AddChild(_layer);
        Control surface = new() { MouseFilter = Control.MouseFilterEnum.Stop };
        surface.SetAnchorsAndOffsetsPreset(Control.LayoutPreset.FullRect);
        _layer.AddChild(surface);
        ColorRect backstop = new() { Color = new Color(0, 0, 0, 0.82f), MouseFilter = Control.MouseFilterEnum.Stop };
        backstop.SetAnchorsAndOffsetsPreset(Control.LayoutPreset.FullRect);
        surface.AddChild(backstop);
        PanelContainer panel = new() { CustomMinimumSize = new Vector2(680, 300) };
        panel.AddThemeStyleboxOverride("panel", ThemeFactory.Panel(new Color(0.08f, 0.04f, 0.045f, 0.99f), 12, 2));
        panel.SetAnchorsPreset(Control.LayoutPreset.Center);
        panel.Position = new Vector2(-340, -150);
        surface.AddChild(panel);
        VBoxContainer box = new() { Alignment = BoxContainer.AlignmentMode.Center };
        box.AddThemeConstantOverride("separation", 18);
        panel.AddChild(box);
        Label heading = ThemeFactory.Label(title, 31, new Color("ef8a66"));
        heading.HorizontalAlignment = HorizontalAlignment.Center;
        box.AddChild(heading);
        Label body = ThemeFactory.Label(message, 18);
        body.AutowrapMode = TextServer.AutowrapMode.WordSmart;
        body.HorizontalAlignment = HorizontalAlignment.Center;
        box.AddChild(body);
        HBoxContainer actions = new() { Alignment = BoxContainer.AlignmentMode.Center };
        actions.AddThemeConstantOverride("separation", 20);
        box.AddChild(actions);
        Control cancel = OriginalUi.Button("返回游戏", Close, new Vector2(220, 52));
        actions.AddChild(cancel);
        Control confirm = OriginalUi.Button("无视风险并放弃", () => { Close(); proceed(); }, new Vector2(260, 52));
        actions.AddChild(confirm);
    }

    private static void Close()
    {
        if (_layer != null && GodotObject.IsInstanceValid(_layer)) _layer.QueueFree();
        _layer = null;
    }
}
