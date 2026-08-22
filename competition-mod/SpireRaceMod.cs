using Godot;
using HarmonyLib;
using MegaCrit.Sts2.Core.Modding;
using MegaCrit.Sts2.Core.Runs;
using SpireRace.Infrastructure;

namespace SpireRace;

[ModInitializer(nameof(Initialize))]
public static class SpireRaceMod
{
    public const string HarmonyId = "stsrace.spire_race";

    private static void Initialize()
    {
        Harmony harmony = new(HarmonyId);
        harmony.PatchAll(typeof(SpireRaceMod).Assembly);
        RaceCoordinator.Initialize();
        GD.Print("[尖塔竞速] Mod 0.1.0 已加载");
    }
}
