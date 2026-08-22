using Godot;
using MegaCrit.Sts2.Core.Nodes.Screens.MainMenu;
using SpireRace.Infrastructure;
using SpireRace.Models;

namespace SpireRace.UI;

public static class RaceMenuButton
{
    public static void Attach(NMainMenu menu)
    {
        if (menu.HasNode("SpireRaceButton")) return;
        RaceSettings settings = RaceCoordinator.Api.Settings;
        LongPressDrag? drag = null;
        Control button = OriginalUi.Button("尖塔竞速", () =>
        {
            if (drag != null && !drag.AllowActivation()) return;
            GD.Print("[尖塔竞速] 主菜单按钮已点击");
            RaceCoordinator.Open();
        }, new Vector2(210, 52));
        button.Name = "SpireRaceButton";
        button.FocusMode = Control.FocusModeEnum.All;
        button.Position = new Vector2(settings.MenuButtonX, settings.MenuButtonY);
        button.Size = new Vector2(210, 52);
        button.ZIndex = 20;
        drag = new LongPressDrag(button, position =>
        {
            settings.MenuButtonX = position.X;
            settings.MenuButtonY = position.Y;
            SettingsStore.Save(settings);
        });
        menu.AddChild(button);
        GD.Print("[尖塔竞速] 主菜单按钮已挂载");
    }
}
