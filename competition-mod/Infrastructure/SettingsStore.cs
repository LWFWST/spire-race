using System.Security.Cryptography;
using System.Runtime.InteropServices;
using System.Text.Json;
using Godot;
using SpireRace.Models;

namespace SpireRace.Infrastructure;

public static class SettingsStore
{
    private const string LegacyOfficialApiUrl = "http://127.0.0.1:8080";
    private static readonly JsonSerializerOptions Options = new() { WriteIndented = true };
    public static string LocalSlot { get; } = ResolveLocalSlot();
    public static string LocalSlotLabel => string.IsNullOrEmpty(LocalSlot) ? "默认" : LocalSlot;
    private static string SettingsPath => Path.Combine(OS.GetUserDataDir(), string.IsNullOrEmpty(LocalSlot) ? "spire_race.json" : $"spire_race_{LocalSlot}.json");

    public static RaceSettings Load()
    {
        try
        {
            RaceSettings settings = File.Exists(SettingsPath)
                ? JsonSerializer.Deserialize<RaceSettings>(File.ReadAllText(SettingsPath), Options) ?? new RaceSettings()
                : new RaceSettings();
            settings.AccessToken = UserDataProtection.Unprotect(settings.ProtectedAccessToken);
            settings.RefreshToken = UserDataProtection.Unprotect(settings.ProtectedRefreshToken);
            settings.DevicePrivateKey = UserDataProtection.Unprotect(settings.ProtectedDevicePrivateKey);
            if (settings.LayoutVersion < 2)
            {
                if (Math.Abs(settings.MenuButtonX - 48) < 0.1f && Math.Abs(settings.MenuButtonY - 835) < 0.1f) settings.MenuButtonY = 48;
                if (Math.Abs(settings.HudX - 24) < 0.1f && Math.Abs(settings.HudY - 24) < 0.1f) settings.HudY = 170;
                settings.LayoutVersion = 2;
                Save(settings);
            }
            string? environmentUrl = System.Environment.GetEnvironmentVariable("SPIRE_RACE_API_URL");
            if (!string.IsNullOrWhiteSpace(environmentUrl)) settings.ApiUrl = environmentUrl.TrimEnd('/');
            else if (string.Equals(settings.ApiUrl.TrimEnd('/'), LegacyOfficialApiUrl, StringComparison.OrdinalIgnoreCase))
            {
                settings.ApiUrl = RaceSettings.OfficialApiUrl;
                Save(settings);
            }
            EnsureDeviceKey(settings);
            return settings;
        }
        catch
        {
            RaceSettings settings = new();
            EnsureDeviceKey(settings);
            return settings;
        }
    }

    public static void Save(RaceSettings settings)
    {
        settings.ProtectedAccessToken = UserDataProtection.Protect(settings.AccessToken);
        settings.ProtectedRefreshToken = UserDataProtection.Protect(settings.RefreshToken);
        settings.ProtectedDevicePrivateKey = UserDataProtection.Protect(settings.DevicePrivateKey);
        Directory.CreateDirectory(Path.GetDirectoryName(SettingsPath)!);
        string temporary = SettingsPath + ".tmp";
        File.WriteAllText(temporary, JsonSerializer.Serialize(settings, Options));
        File.Move(temporary, SettingsPath, true);
    }

    public static ECDsa LoadDeviceKey(RaceSettings settings)
    {
        ECDsa key = ECDsa.Create();
        key.ImportPkcs8PrivateKey(Convert.FromBase64String(settings.DevicePrivateKey), out _);
        return key;
    }

    private static void EnsureDeviceKey(RaceSettings settings)
    {
        if (!string.IsNullOrWhiteSpace(settings.DevicePrivateKey)) return;
        using ECDsa key = ECDsa.Create(ECCurve.NamedCurves.nistP256);
        settings.DevicePrivateKey = Convert.ToBase64String(key.ExportPkcs8PrivateKey());
        Save(settings);
    }

    private static string ResolveLocalSlot()
    {
        string? requested = System.Environment.GetEnvironmentVariable("SPIRE_RACE_LOCAL_SLOT");
        foreach (string argument in System.Environment.GetCommandLineArgs())
            if (argument.StartsWith("--spire-race-slot=", StringComparison.OrdinalIgnoreCase)) requested = argument[(argument.IndexOf('=') + 1)..];
        if (string.IsNullOrWhiteSpace(requested)) return "";
        string sanitized = new(requested.Trim().Where(character => char.IsAsciiLetterOrDigit(character) || character is '-' or '_').Take(16).ToArray());
        return sanitized.ToUpperInvariant();
    }
}

internal static class UserDataProtection
{
    [StructLayout(LayoutKind.Sequential)] private struct DataBlob { public int Length; public IntPtr Data; }
    [DllImport("crypt32.dll", SetLastError = true, CharSet = CharSet.Unicode)] private static extern bool CryptProtectData(ref DataBlob input, string description, IntPtr entropy, IntPtr reserved, IntPtr prompt, int flags, out DataBlob output);
    [DllImport("crypt32.dll", SetLastError = true)] private static extern bool CryptUnprotectData(ref DataBlob input, IntPtr description, IntPtr entropy, IntPtr reserved, IntPtr prompt, int flags, out DataBlob output);
    [DllImport("kernel32.dll")] private static extern IntPtr LocalFree(IntPtr memory);
    private const int UiForbidden = 1;

    public static string Protect(string value) => string.IsNullOrEmpty(value) ? "" : Convert.ToBase64String(Transform(System.Text.Encoding.UTF8.GetBytes(value), true));
    public static string Unprotect(string value)
    {
        if (string.IsNullOrWhiteSpace(value)) return "";
        try { return System.Text.Encoding.UTF8.GetString(Transform(Convert.FromBase64String(value), false)); }
        catch { return ""; }
    }

    private static byte[] Transform(byte[] inputBytes, bool protect)
    {
        IntPtr inputPointer = Marshal.AllocHGlobal(inputBytes.Length);
        try
        {
            Marshal.Copy(inputBytes, 0, inputPointer, inputBytes.Length);
            DataBlob input = new() { Length = inputBytes.Length, Data = inputPointer };
            DataBlob output;
            bool success = protect ? CryptProtectData(ref input, "SpireRace", IntPtr.Zero, IntPtr.Zero, IntPtr.Zero, UiForbidden, out output) : CryptUnprotectData(ref input, IntPtr.Zero, IntPtr.Zero, IntPtr.Zero, IntPtr.Zero, UiForbidden, out output);
            if (!success) throw new InvalidOperationException("Windows DPAPI failed", new System.ComponentModel.Win32Exception(Marshal.GetLastWin32Error()));
            try { byte[] result = new byte[output.Length]; Marshal.Copy(output.Data, result, 0, output.Length); return result; }
            finally { _ = LocalFree(output.Data); }
        }
        finally { Marshal.FreeHGlobal(inputPointer); }
    }
}
