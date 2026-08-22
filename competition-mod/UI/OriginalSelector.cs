using Godot;

namespace SpireRace.UI;

public sealed class OriginalSelector : HBoxContainer
{
    private readonly string[] _values;
    private readonly Label _value;
    private int _index;

    public event Action<int>? Changed;
    public int Index
    {
        get => _index;
        set
        {
            _index = Math.Clamp(value, 0, _values.Length - 1);
            _value.Text = _values[_index];
            Changed?.Invoke(_index);
        }
    }
    public string Current => _values[_index];

    public OriginalSelector(IEnumerable<string> values, int initial = 0, float valueWidth = 150)
    {
        _values = values.ToArray();
        if (_values.Length == 0) throw new ArgumentException("selector needs at least one value", nameof(values));
        Alignment = AlignmentMode.Center;
        AddThemeConstantOverride("separation", 4);
        AddChild(OriginalUi.Button("‹", () => Move(-1), new Vector2(58, 44)));
        _value = ThemeFactory.Label("", 20, ThemeFactory.Cream);
        _value.CustomMinimumSize = new Vector2(valueWidth, 44);
        _value.HorizontalAlignment = HorizontalAlignment.Center;
        _value.VerticalAlignment = VerticalAlignment.Center;
        AddChild(_value);
        AddChild(OriginalUi.Button("›", () => Move(1), new Vector2(58, 44)));
        Index = initial;
    }

    private void Move(int direction) => Index = (_index + direction + _values.Length) % _values.Length;
}
