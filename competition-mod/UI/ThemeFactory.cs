using Godot;

namespace SpireRace.UI;

public static class ThemeFactory
{
    public static readonly Color Ember = new("d9793a");
    public static readonly Color Gold = new("e7bd73");
    public static readonly Color Cream = new("f3e5c8");
    public static readonly Color Ink = new("17151a");
    public static readonly Color Stone = new("292832");

    public static StyleBoxFlat Panel(Color? color = null, int radius = 12, int border = 1)
    {
        StyleBoxFlat box = new()
        {
            BgColor = color ?? new Color(0.075f, 0.07f, 0.09f, 0.96f),
            BorderColor = new Color(Gold, 0.45f),
            BorderWidthLeft = border, BorderWidthTop = border, BorderWidthRight = border, BorderWidthBottom = border,
            CornerRadiusTopLeft = radius, CornerRadiusTopRight = radius, CornerRadiusBottomLeft = radius, CornerRadiusBottomRight = radius,
            ContentMarginLeft = 18, ContentMarginRight = 18, ContentMarginTop = 14, ContentMarginBottom = 14
        };
        return box;
    }

    public static Label Label(string text, int size = 19, Color? color = null)
    {
        Label label = new() { Text = text };
        label.AddThemeFontSizeOverride("font_size", size);
        label.AddThemeColorOverride("font_color", color ?? Cream);
        return label;
    }
}
