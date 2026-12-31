# Starts the program with an empty data folder and checks that its window
# opens and that it closes again. Usage: smoke.ps1 path\to\GeekTerm.exe
param([Parameter(Mandatory)][string]$Exe)
$ErrorActionPreference = 'Stop'
$env:GEEKTERM_DATA_DIR = Join-Path ([IO.Path]::GetTempPath()) "geekterm-smoke-$PID"
$p = Start-Process -FilePath (Resolve-Path $Exe) -PassThru
try {
  $end = (Get-Date).AddSeconds(60)
  while (-not $p.HasExited -and $p.MainWindowHandle -eq 0 -and (Get-Date) -lt $end) { Start-Sleep -Milliseconds 500; $p.Refresh() }
  if ($p.HasExited) { throw "GeekTerm ended with code $($p.ExitCode)" }
  if ($p.MainWindowHandle -eq 0) { throw 'no window after 60 seconds' }
  if ($p.MainWindowTitle -ne 'GeekTerm') { throw "unexpected window: $($p.MainWindowTitle)" }
  Start-Sleep -Seconds 5
  $p.Refresh()
  if ($p.HasExited) { throw "GeekTerm ended with code $($p.ExitCode)" }
  if (-not (Test-Path (Join-Path $env:GEEKTERM_DATA_DIR 'geekterm.db'))) { throw 'no database was created' }
  if (-not (Test-Path (Join-Path $env:GEEKTERM_DATA_DIR 'WebView2'))) { throw 'the web view did not start' }
  Write-Output 'The window opened and the program is running.'
} finally {
  Get-Content (Join-Path $env:GEEKTERM_DATA_DIR 'geekterm.log') -ErrorAction SilentlyContinue
  if (-not $p.HasExited) { $p.Kill($true) }
}
