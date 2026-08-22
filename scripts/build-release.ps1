param(
    [string]$GameDir = 'C:\Program Files (x86)\Steam\steamapps\common\Slay the Spire 2',
    [string]$CoverPath = ''
)

$ErrorActionPreference = 'Stop'
$projectRoot = Split-Path -Parent $PSScriptRoot
$releaseRoot = Join-Path $projectRoot 'release'
$packageRoot = Join-Path $releaseRoot 'spire-race-0.1.0'
$workshopRoot = Join-Path $releaseRoot 'steam-workshop'

& (Join-Path $PSScriptRoot 'build-mod.ps1') -GameDir $GameDir
if ($LASTEXITCODE -ne 0) { throw 'Mod build failed.' }

if (Test-Path -LiteralPath $packageRoot) { Remove-Item -LiteralPath $packageRoot -Recurse -Force }
if (Test-Path -LiteralPath (Join-Path $workshopRoot 'content')) { Remove-Item -LiteralPath (Join-Path $workshopRoot 'content') -Recurse -Force }
New-Item -ItemType Directory -Force -Path $packageRoot, (Join-Path $workshopRoot 'content') | Out-Null

Copy-Item -LiteralPath (Join-Path $projectRoot 'competition-mod\dist\spire_race.dll') -Destination (Join-Path $packageRoot 'spire_race.dll')
Copy-Item -LiteralPath (Join-Path $projectRoot 'competition-mod\dist\mod.json') -Destination (Join-Path $packageRoot 'mod.json')
Copy-Item -LiteralPath (Join-Path $packageRoot 'spire_race.dll') -Destination (Join-Path $workshopRoot 'content\spire_race.dll')
Copy-Item -LiteralPath (Join-Path $packageRoot 'mod.json') -Destination (Join-Path $workshopRoot 'content\mod.json')
Copy-Item -LiteralPath (Join-Path $projectRoot 'deploy\workshop\workshop.json') -Destination (Join-Path $workshopRoot 'workshop.json') -Force

if ($CoverPath) {
    $cover = Get-Item -LiteralPath $CoverPath
    if ($cover.Length -ge 1MB) { throw 'Steam Workshop cover must be smaller than 1 MB.' }
    Copy-Item -LiteralPath $cover.FullName -Destination (Join-Path $workshopRoot 'image.png') -Force
}

$archive = Join-Path $releaseRoot 'spire-race-0.1.0.zip'
if (Test-Path -LiteralPath $archive) { Remove-Item -LiteralPath $archive -Force }
Compress-Archive -Path (Join-Path $packageRoot '*') -DestinationPath $archive -CompressionLevel Optimal

$hashes = Get-FileHash -Algorithm SHA256 (Join-Path $packageRoot 'spire_race.dll'), (Join-Path $packageRoot 'mod.json'), $archive
$hashes | Format-Table Hash, Path -AutoSize
Write-Host "Release: $archive"
Write-Host "Workshop: $workshopRoot"
