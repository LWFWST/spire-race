using Godot;
using MegaCrit.Sts2.Core.Nodes.GodotExtensions;
using MegaCrit.Sts2.Core.Nodes.Screens.MainMenu;
using MegaCrit.Sts2.Core.Nodes.Screens.PauseMenu;

namespace SpireRace.UI;

public static class OriginalUi
{
    private const string ModeCardScene = "res://scenes/screens/main_menu/submenu_button_short.tscn";
    private const string ActionButtonScene = "res://scenes/pause_menu/pause_menu_button.tscn";

    public static NShortSubmenuButton ModeCard(string title, string subtitle, Action action)
    {
        PackedScene scene = GD.Load<PackedScene>(ModeCardScene) ?? throw new InvalidOperationException("原版模式卡片资源不可用");
        NShortSubmenuButton card = scene.Instantiate<NShortSubmenuButton>();
        card.CustomMinimumSize = new Vector2(344, 458);
        card.GetNode<Label>("%Title").Text = title;
        card.GetNode<RichTextLabel>("%Description").Text = subtitle;
        card.GetNode<TextureRect>("Icon").Visible = false;
        card.Connect(NClickableControl.SignalName.Released, Callable.From<NClickableControl>(_ => action()));
        return card;
    }

    public static NPauseMenuButton Button(string text, Action action, Vector2? size = null)
    {
        PackedScene scene = GD.Load<PackedScene>(ActionButtonScene) ?? throw new InvalidOperationException("原版按钮资源不可用");
        NPauseMenuButton button = scene.Instantiate<NPauseMenuButton>();
        button.CustomMinimumSize = size ?? new Vector2(210, 52);
        SetButtonText(button, text);
        button.Connect(NClickableControl.SignalName.Released, Callable.From<NClickableControl>(_ => action()));
        return button;
    }

    public static void SetButtonText(Control button, string text) => button.GetNode<Label>("Label").Text = text;

    public static NMegaLineEdit LineEdit(string placeholder, string text = "", float width = 220)
    {
        NMegaLineEdit input = new() { PlaceholderText = placeholder, Text = text, CustomMinimumSize = new Vector2(width, 48) };
        input.AddThemeFontSizeOverride("font_size", 22);
        return input;
    }
}
