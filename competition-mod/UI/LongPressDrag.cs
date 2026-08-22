using Godot;

namespace SpireRace.UI;

public sealed class LongPressDrag
{
    private const ulong HoldMilliseconds = 420;
    private readonly Control _control;
    private readonly Action<Vector2> _positionSaved;
    private bool _pressed;
    private bool _dragging;
    private bool _suppressActivation;
    private ulong _pressedAt;
    private ulong _lastDuration;
    private Vector2 _mouseAtPress;
    private Vector2 _positionAtPress;

    public LongPressDrag(Control control, Action<Vector2> positionSaved)
    {
        _control = control;
        _positionSaved = positionSaved;
        _control.GuiInput += OnGuiInput;
    }

    public bool AllowActivation()
    {
        ulong duration = _pressed ? Time.GetTicksMsec() - _pressedAt : _lastDuration;
        return !_dragging && !_suppressActivation && duration < HoldMilliseconds;
    }

    public void Dispose() => _control.GuiInput -= OnGuiInput;

    private void OnGuiInput(InputEvent input)
    {
        if (input is InputEventMouseButton button && button.ButtonIndex == MouseButton.Left)
        {
            if (button.Pressed)
            {
                _pressed = true;
                _dragging = false;
                _suppressActivation = false;
                _lastDuration = 0;
                _pressedAt = Time.GetTicksMsec();
                _mouseAtPress = _control.GetGlobalMousePosition();
                _positionAtPress = _control.Position;
            }
            else if (_pressed)
            {
                _lastDuration = Time.GetTicksMsec() - _pressedAt;
                _suppressActivation = _dragging || _lastDuration >= HoldMilliseconds;
                _pressed = false;
                if (_dragging)
                {
                    _positionSaved(_control.Position);
                    _control.AcceptEvent();
                }
                _dragging = false;
            }
            return;
        }

        if (input is not InputEventMouseMotion || !_pressed || Time.GetTicksMsec() - _pressedAt < HoldMilliseconds) return;
        _dragging = true;
        Vector2 target = _positionAtPress + _control.GetGlobalMousePosition() - _mouseAtPress;
        Vector2 viewport = _control.GetViewportRect().Size;
        Vector2 maximum = new(Math.Max(0, viewport.X - _control.Size.X), Math.Max(0, viewport.Y - _control.Size.Y));
        _control.Position = new Vector2(Math.Clamp(target.X, 0, maximum.X), Math.Clamp(target.Y, 0, maximum.Y));
        _control.AcceptEvent();
    }
}
