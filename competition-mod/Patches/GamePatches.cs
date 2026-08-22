using HarmonyLib;
using MegaCrit.Sts2.Core.Multiplayer.Game;
using MegaCrit.Sts2.Core.Multiplayer.Game.Lobby;
using MegaCrit.Sts2.Core.Nodes.Screens.CharacterSelect;
using MegaCrit.Sts2.Core.Nodes.Screens.MainMenu;
using MegaCrit.Sts2.Core.Nodes.Screens.PauseMenu;
using MegaCrit.Sts2.Core.Runs;
using MegaCrit.Sts2.Core.Saves;

namespace SpireRace.Patches;

[HarmonyPatch(typeof(NMainMenu), nameof(NMainMenu._Ready))]
public static class MainMenuReadyPatch
{
    public static void Postfix(NMainMenu __instance)
    {
        RaceCoordinator.CaptureMainMenu(__instance);
        UI.RaceMenuButton.Attach(__instance);
    }
}

[HarmonyPatch(typeof(NCharacterSelectScreen), nameof(NCharacterSelectScreen.InitializeSingleplayer))]
public static class SingleplayerLobbyPatch
{
    public static void Postfix(NCharacterSelectScreen __instance)
    {
        StartRunLobby? lobby = AccessTools.Field(typeof(NCharacterSelectScreen), "_lobby").GetValue(__instance) as StartRunLobby;
        if (lobby != null) RaceCoordinator.CaptureCompetitionLobby(__instance, lobby.NetService, true);
    }
}

[HarmonyPatch(typeof(NCharacterSelectScreen), nameof(NCharacterSelectScreen.InitializeMultiplayerAsHost))]
public static class MultiplayerHostLobbyPatch
{
    public static void Postfix(NCharacterSelectScreen __instance, INetGameService gameService) => RaceCoordinator.CaptureCompetitionLobby(__instance, gameService, false);
}

[HarmonyPatch(typeof(NCharacterSelectScreen), nameof(NCharacterSelectScreen.InitializeMultiplayerAsClient))]
public static class MultiplayerClientLobbyPatch
{
    public static void Postfix(NCharacterSelectScreen __instance, INetGameService gameService) => RaceCoordinator.CaptureCompetitionLobby(__instance, gameService, false);
}

[HarmonyPatch(typeof(NMultiplayerLoadGameScreen), nameof(NMultiplayerLoadGameScreen.InitializeAsHost))]
public static class MultiplayerLoadHostPatch
{
    public static void Postfix(INetGameService gameService) => RaceCoordinator.CaptureLoadLobby(gameService);
}

[HarmonyPatch(typeof(StartRunLobby), nameof(StartRunLobby.IsAboutToBeginGame))]
public static class UnifiedStartPatch
{
    public static void Postfix(ref bool __result)
    {
        if (__result && !RaceCoordinator.MayBeginRun()) __result = false;
    }
}

[HarmonyPatch(typeof(RunManager), nameof(RunManager.OnEnded))]
public static class RunEndedPatch
{
    public static void Prefix(bool isVictory) => RaceCoordinator.OnRunEnded(isVictory);
}

[HarmonyPatch(typeof(NPauseMenu), "CloseToMenu")]
public static class OfficialSaveAndQuitPatch
{
    public static bool Prefix(ref Task __result, out bool __state)
    {
        __state = RaceCoordinator.BeforeOfficialSaveAndQuit();
        if (__state) return true;
        __result = Task.CompletedTask;
        return false;
    }

    public static void Postfix(bool __state, ref Task __result)
    {
        if (__state) __result = RaceCoordinator.AfterOfficialSaveAndQuitAsync(__result);
    }
}

[HarmonyPatch(typeof(RunManager), nameof(RunManager.Abandon))]
public static class OfficialInRunAbandonPatch
{
    public static void Prefix() => RaceCoordinator.OnOfficialAbandon();
}

[HarmonyPatch(typeof(NMainMenu), nameof(NMainMenu.AbandonRun))]
public static class OfficialSavedSingleplayerAbandonPatch
{
    public static void Prefix() => RaceCoordinator.OnOfficialAbandon();
}

[HarmonyPatch(typeof(NMultiplayerSubmenu), "TryAbandonMultiplayerRun")]
public static class OfficialSavedMultiplayerAbandonPatch
{
    public static void Prefix(out bool __state) => __state = SaveManager.Instance.HasMultiplayerRunSave;

    public static void Postfix(bool __state, ref Task __result) =>
        __result = RaceCoordinator.ObserveOfficialMultiplayerAbandonAsync(__result, __state);
}
