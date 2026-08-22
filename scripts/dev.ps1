$ErrorActionPreference = 'Stop'
$projectRoot = Split-Path -Parent $PSScriptRoot
$go = Join-Path $projectRoot '.tools\go\bin\go.exe'
if (-not (Test-Path -LiteralPath $go)) { throw 'Portable Go is missing at .tools\go\bin\go.exe' }
Push-Location (Join-Path $projectRoot 'backend')
try { & $go run .\cmd\server } finally { Pop-Location }
