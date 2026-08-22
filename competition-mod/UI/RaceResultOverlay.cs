using System.Text.Json;
using Godot;
using MegaCrit.Sts2.Core.Nodes;

namespace SpireRace.UI;

public sealed class RaceResultOverlay
{
    private static RaceResultOverlay? _current;
    private CanvasLayer _layer = null!;

    public static void Show(JsonElement payload, string playerTeamId)
    {
        if (NGame.Instance == null) return;
        JsonElement match = Unwrap(payload);
        if (match.ValueKind != JsonValueKind.Object) return;
        CloseCurrent();
        _current = new RaceResultOverlay();
        _current.Build(match.Clone(), playerTeamId);
    }

    public static void CloseCurrent()
    {
        if (_current == null) return;
        if (GodotObject.IsInstanceValid(_current._layer)) _current._layer.QueueFree();
        _current = null;
    }

    private void Build(JsonElement match, string playerTeamId)
    {
        _layer = new CanvasLayer { Name = "SpireRaceResult", Layer = 220, ProcessMode = Node.ProcessModeEnum.Always };
        NGame.Instance!.AddChild(_layer);

        Control surface = new() { MouseFilter = Control.MouseFilterEnum.Stop };
        surface.SetAnchorsAndOffsetsPreset(Control.LayoutPreset.FullRect);
        _layer.AddChild(surface);
        ColorRect shade = new() { Color = new Color(0.008f, 0.006f, 0.012f, 0.9f), MouseFilter = Control.MouseFilterEnum.Stop };
        shade.SetAnchorsAndOffsetsPreset(Control.LayoutPreset.FullRect);
        surface.AddChild(shade);

        bool completed = HasCompletion(match);
        string winner = String(match, "winner_team_id");
        bool draw = Bool(match, "draw");
        string title = !completed ? "比赛进行中" : draw ? "平局" : winner == playerTeamId ? "胜利" : "失败";
        Color titleColor = !completed ? ThemeFactory.Gold : draw ? new Color("c8c5d0") : winner == playerTeamId ? new Color("7ed69a") : new Color("df6f78");

        PanelContainer frame = new() { CustomMinimumSize = completed ? new Vector2(1060, 650) : new Vector2(720, 600) };
        frame.AddThemeStyleboxOverride("panel", ThemeFactory.Panel(new Color(0.045f, 0.04f, 0.06f, 0.99f), 14, 2));
        frame.SetAnchorsPreset(Control.LayoutPreset.Center);
        frame.Position = completed ? new Vector2(-530, -325) : new Vector2(-360, -300);
        surface.AddChild(frame);

        VBoxContainer root = new();
        root.AddThemeConstantOverride("separation", 18);
        frame.AddChild(root);
        Label heading = ThemeFactory.Label(title, 54, titleColor);
        heading.HorizontalAlignment = HorizontalAlignment.Center;
        root.AddChild(heading);
        Label mode = ThemeFactory.Label(MatchLine(match), 19, new Color("bcb4c6"));
        mode.HorizontalAlignment = HorizontalAlignment.Center;
        root.AddChild(mode);
        HSeparator separator = new();
        root.AddChild(separator);

        HBoxContainer teams = new() { SizeFlagsVertical = Control.SizeFlags.ExpandFill };
        teams.AddThemeConstantOverride("separation", 22);
        root.AddChild(teams);
        if (TryFindTeam(match, playerTeamId, out JsonElement mine))
            teams.AddChild(TeamPanel(mine, "我方", true));
        if (completed && TryFindOpponent(match, playerTeamId, out JsonElement opponent))
            teams.AddChild(TeamPanel(opponent, "对方", false));

        Label verification = ThemeFactory.Label(VerificationLine(match, completed, winner, draw, playerTeamId), 18, new Color("bcb4c6"));
        verification.HorizontalAlignment = HorizontalAlignment.Center;
        root.AddChild(verification);
        Control close = OriginalUi.Button("确定", CloseCurrent, new Vector2(230, 50));
        close.SizeFlagsHorizontal = Control.SizeFlags.ShrinkCenter;
        root.AddChild(close);
    }

    private static PanelContainer TeamPanel(JsonElement team, string label, bool mine)
    {
        PanelContainer panel = new() { SizeFlagsHorizontal = Control.SizeFlags.ExpandFill, CustomMinimumSize = new Vector2(440, 330) };
        panel.AddThemeStyleboxOverride("panel", ThemeFactory.Panel(mine ? new Color("24212d") : new Color("1c1b24"), 10));
        VBoxContainer box = new();
        box.AddThemeConstantOverride("separation", 12);
        panel.AddChild(box);
        Label teamName = ThemeFactory.Label(label, 28, mine ? ThemeFactory.Gold : ThemeFactory.Cream);
        teamName.HorizontalAlignment = HorizontalAlignment.Center;
        box.AddChild(teamName);
        JsonElement progress = team.TryGetProperty("progress", out JsonElement value) ? value : default;
        box.AddChild(Stat("状态", StatusName(String(progress, "status"))));
        box.AddChild(Stat("最高层", Int(progress, "best_floor").ToString()));
        box.AddChild(Stat("尝试", Math.Max(1, Int(progress, "attempt")).ToString()));
        long victory = Long(progress, "victory_elapsed_ms");
        long best = Long(progress, "best_floor_elapsed_ms");
        box.AddChild(Stat(victory > 0 ? "通关时间" : "到达时间", FormatElapsed(victory > 0 ? victory : best)));
        int combat = Int(progress, "combat_sl_remaining");
        int room = Int(progress, "room_sl_remaining");
        box.AddChild(Stat("SL", $"{combat} / {room}"));
        return panel;
    }

    private static HBoxContainer Stat(string name, string value)
    {
        HBoxContainer row = new();
        Label left = ThemeFactory.Label(name, 19, new Color("aaa3b2"));
        left.SizeFlagsHorizontal = Control.SizeFlags.ExpandFill;
        row.AddChild(left);
        row.AddChild(ThemeFactory.Label(value, 21, ThemeFactory.Cream));
        return row;
    }

    private static string VerificationLine(JsonElement match, bool completed, string winner, bool draw, string teamId)
    {
        if (!completed) return "结果将在比赛结束后写入战绩";
        string verification = String(match, "verification") switch
        {
            "verified" => "已认证",
            "held" => "复核中",
            "rejected" => "认证未通过",
            _ => "认证中"
        };
        int delta = Int(match, "rating_delta");
        if (delta == 0 || String(match, "mode") != "ranked" || draw) return verification;
        int signed = winner == teamId ? Math.Abs(delta) : -Math.Abs(delta);
        return $"{verification}    {(signed > 0 ? "+" : "")}{signed}";
    }

    private static string MatchLine(JsonElement match)
    {
        string mode = String(match, "mode") == "ranked" ? "排位" : String(match, "mode") == "private" ? "房间" : "匹配";
        int size = Int(match, "team_size");
        int ascension = match.TryGetProperty("rules", out JsonElement rules) ? Int(rules, "ascension") : 0;
        return $"{mode}  ·  {size}v{size}  ·  进阶 {ascension}";
    }

    private static bool TryFindTeam(JsonElement match, string id, out JsonElement result)
    {
        result = default;
        if (!match.TryGetProperty("teams", out JsonElement teams) || teams.ValueKind != JsonValueKind.Array) return false;
        foreach (JsonElement team in teams.EnumerateArray())
            if (String(team, "id") == id) { result = team; return true; }
        return false;
    }

    private static bool TryFindOpponent(JsonElement match, string id, out JsonElement result)
    {
        result = default;
        if (!match.TryGetProperty("teams", out JsonElement teams) || teams.ValueKind != JsonValueKind.Array) return false;
        foreach (JsonElement team in teams.EnumerateArray())
            if (String(team, "id") != id) { result = team; return true; }
        return false;
    }

    private static JsonElement Unwrap(JsonElement payload) => payload.ValueKind == JsonValueKind.Object && payload.TryGetProperty("match", out JsonElement match) ? match : payload;
    private static bool HasCompletion(JsonElement match) => match.TryGetProperty("completed_at", out JsonElement value) && value.ValueKind == JsonValueKind.String && !string.IsNullOrWhiteSpace(value.GetString()) && !value.GetString()!.StartsWith("0001-");
    private static string String(JsonElement value, string name) => value.ValueKind == JsonValueKind.Object && value.TryGetProperty(name, out JsonElement property) ? property.GetString() ?? "" : "";
    private static bool Bool(JsonElement value, string name) => value.ValueKind == JsonValueKind.Object && value.TryGetProperty(name, out JsonElement property) && property.ValueKind == JsonValueKind.True;
    private static int Int(JsonElement value, string name) => value.ValueKind == JsonValueKind.Object && value.TryGetProperty(name, out JsonElement property) && property.TryGetInt32(out int number) ? number : 0;
    private static long Long(JsonElement value, string name) => value.ValueKind == JsonValueKind.Object && value.TryGetProperty(name, out JsonElement property) && property.TryGetInt64(out long number) ? number : 0;
    private static string FormatElapsed(long milliseconds) => milliseconds <= 0 ? "—" : TimeSpan.FromMilliseconds(milliseconds).ToString(@"hh\:mm\:ss\.fff");
    private static string StatusName(string status) => status switch { "victory" => "通关", "dead" => "阵亡", "abandoned" => "成绩冻结", "running" => "进行中", _ => "等待" };
}
