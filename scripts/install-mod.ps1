param([string]$GameDir = 'C:\Program Files (x86)\Steam\steamapps\common\Slay the Spire 2')
$ErrorActionPreference = 'Stop'
$projectRoot = Split-Path -Parent $PSScriptRoot
$source = Join-Path $projectRoot 'competition-mod\dist'
$target = Join-Path $GameDir 'mods\spire_race'
if (-not (Test-Path -LiteralPath (Join-Path $source 'spire_race.dll'))) { throw 'Build the Mod before installing it.' }
if (-not (Test-Path -LiteralPath $target)) { New-Item -ItemType Directory -Path $target | Out-Null }
Copy-Item -LiteralPath (Join-Path $source 'spire_race.dll') -Destination (Join-Path $target 'spire_race.dll') -Force
Copy-Item -LiteralPath (Join-Path $source 'mod.json') -Destination (Join-Path $target 'mod.json') -Force
$legacyAssetTarget = Join-Path $target 'assets\ui'
foreach ($legacyName in @('mode_match.png', 'mode_ranked.png', 'mode_room.png')) {
    $legacyFile = Join-Path $legacyAssetTarget $legacyName
    if (Test-Path -LiteralPath $legacyFile) { Remove-Item -LiteralPath $legacyFile -Force }
}
Write-Host "Installed to $target"
