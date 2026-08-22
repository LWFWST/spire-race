param(
    [string]$GameDir = 'C:\Program Files (x86)\Steam\steamapps\common\Slay the Spire 2',
    [string]$ApiUrl = 'http://127.0.0.1:8080',
    [string[]]$Names = @('测试玩家一', '测试玩家二', '测试玩家三', '测试玩家四'),
    [ValidateRange(0, 10)][int]$DelaySeconds = 2,
    [switch]$AllowExisting
)

$ErrorActionPreference = 'Stop'
$executable = Join-Path $GameDir 'SlayTheSpire2.exe'
$modDll = Join-Path $GameDir 'mods\spire_race\spire_race.dll'
if (-not (Test-Path -LiteralPath $executable)) { throw "Game executable not found: $executable" }
if (-not (Test-Path -LiteralPath $modDll)) { throw "Spire Race Mod is not installed: $modDll" }
if ($Names.Count -ne 4) { throw 'Names must contain exactly four account names.' }
if (($Names | Select-Object -Unique).Count -ne 4) { throw 'The four account names must be unique.' }
foreach ($name in $Names) {
    $length = $name.Trim().Length
    if ($length -lt 2 -or $length -gt 24) { throw "Account name must contain 2-24 characters: $name" }
}
if (-not $AllowExisting -and (Get-Process -Name 'SlayTheSpire2' -ErrorAction SilentlyContinue)) {
    throw 'Slay the Spire 2 is already running. Close existing instances, or pass -AllowExisting intentionally.'
}

try {
    $health = Invoke-RestMethod -Method Get -Uri ($ApiUrl.TrimEnd('/') + '/healthz') -TimeoutSec 5
    if ($health.status -ne 'ok' -or $health.service -ne 'spire-race') { throw 'Unexpected health response.' }
}
catch {
    throw "Spire Race backend is unavailable at $ApiUrl. Start scripts\dev.ps1 first. $($_.Exception.Message)"
}

$slots = @('A', 'B', 'C', 'D')
$started = @()
for ($index = 0; $index -lt 4; $index++) {
    $slot = $slots[$index]
    $name = $Names[$index].Trim()
    $start = [System.Diagnostics.ProcessStartInfo]::new()
    $start.FileName = $executable
    $start.WorkingDirectory = $GameDir
    $start.UseShellExecute = $false
    $start.EnvironmentVariables['SPIRE_RACE_LOCAL_SLOT'] = $slot
    $start.EnvironmentVariables['SPIRE_RACE_TEST_ACCOUNT_NAME'] = $name
    $start.EnvironmentVariables['SPIRE_RACE_API_URL'] = $ApiUrl.TrimEnd('/')
    $start.Arguments = "--spire-race-slot=$slot"
    $process = [System.Diagnostics.Process]::Start($start)
    $started += [pscustomobject]@{ Slot = $slot; Name = $name; PID = $process.Id }
    if ($DelaySeconds -gt 0 -and $index -lt 3) { Start-Sleep -Seconds $DelaySeconds }
}

$started | Format-Table -AutoSize
Write-Host ''
Write-Host 'Four isolated Mod accounts are starting. Open Spire Race in each window.'
Write-Host 'To add friends: search another full test name in the right sidebar, click +, click Add, then accept in the target window.'
