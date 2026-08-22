param([string]$GameDir = 'C:\Program Files (x86)\Steam\steamapps\common\Slay the Spire 2')
$ErrorActionPreference = 'Stop'
$projectRoot = Split-Path -Parent $PSScriptRoot
dotnet build (Join-Path $projectRoot 'competition-mod\SpireRaceMod.csproj') -c Release -p:STS2GameDir="$GameDir"
