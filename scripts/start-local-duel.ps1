param(
    [string]$GameDir = 'C:\Program Files (x86)\Steam\steamapps\common\Slay the Spire 2'
)

$ErrorActionPreference = 'Stop'
$executable = Join-Path $GameDir 'SlayTheSpire2.exe'
if (-not (Test-Path -LiteralPath $executable)) { throw "Game executable not found: $executable" }

foreach ($slot in @('A', 'B')) {
    $start = [System.Diagnostics.ProcessStartInfo]::new()
    $start.FileName = $executable
    $start.WorkingDirectory = $GameDir
    $start.UseShellExecute = $false
    $start.EnvironmentVariables['SPIRE_RACE_LOCAL_SLOT'] = $slot
    $start.Arguments = "--spire-race-slot=$slot"
    $process = [System.Diagnostics.Process]::Start($start)
    Write-Host "Started local competitor $slot (PID $($process.Id))"
    Start-Sleep -Seconds 2
}
