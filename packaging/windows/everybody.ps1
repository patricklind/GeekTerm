# Updates a copy that is installed for everybody, with the installer that a
# release has for it. Needs an administrator, and Go.
#   everybody.ps1 setup|msi old-installer new-installer new-version
param([Parameter(Mandatory)][string]$Kind, [Parameter(Mandatory)][string]$Old, [Parameter(Mandatory)][string]$New, [Parameter(Mandatory)][string]$Version)
$ErrorActionPreference = 'Stop'
$at = Join-Path ([IO.Path]::GetTempPath()) "geekterm-everybody-$Kind"
New-Item -ItemType Directory $at | Out-Null
$env:GEEKTERM_DATA_DIR = Join-Path $at 'data'
$exe = Join-Path $env:ProgramFiles 'GeekTerm\GeekTerm.exe'
function Invoke-Installer($file, $arguments) {
  $p = Start-Process $file -ArgumentList $arguments -Wait -PassThru
  if ($p.ExitCode) { throw "$file ended with code $($p.ExitCode)" }
}
function Get-Listed { Get-ItemProperty 'HKLM:\Software\Microsoft\Windows\CurrentVersion\Uninstall\*' | Where-Object { $_.PSObject.Properties['DisplayName'] -and $_.DisplayName -like 'GeekTerm*' } }
function Get-Running { Get-Process GeekTerm -ErrorAction SilentlyContinue | Where-Object Path -eq $exe }
function Wait-Until($what, $seconds, $test) {
  for ($end = (Get-Date).AddSeconds($seconds); (Get-Date) -lt $end; Start-Sleep -Milliseconds 500) { if (& $test) { return } }
  throw "${what}: not within $seconds seconds"
}
if ($Kind -eq 'msi') { Invoke-Installer msiexec @('/i', "`"$Old`"", '/qn', '/norestart') }
else { Invoke-Installer $Old @('/VERYSILENT', '/SUPPRESSMSGBOXES', '/ALLUSERS') }

$env:GEEKTERM_INSTALLED = $exe
$env:GEEKTERM_KIND = $Kind
go test -count=1 -run TestKind -v ./internal/update
if ($LASTEXITCODE) { throw 'GeekTerm does not know how it was installed' }

$file = Join-Path $at "GeekTerm-new$([IO.Path]::GetExtension($New))"
$helper = Join-Path $at 'GeekTerm-update.exe'
function Invoke-Update($sum) {
  Copy-Item $New $file
  Copy-Item $exe $helper -Force
  $was = Start-Process $exe -PassThru
  Wait-Until -What 'the window' -Seconds 60 -Test { $was.Refresh(); $was.MainWindowHandle -ne 0 }
  $p = Start-Process $helper -ArgumentList '--install-update', $was.Id, $Kind, "`"$file`"", $sum, "`"$exe`"" -PassThru
  Start-Sleep -Seconds 3
  if ($p.HasExited) { throw 'the helper did not wait for GeekTerm' }
  $was.Kill()
  if (-not $p.WaitForExit(180000)) { throw 'the helper did not end' }
  Wait-Until -What 'GeekTerm to open again' -Seconds 60 -Test { Get-Running | Where-Object { $_.Id -ne $was.Id -and $_.MainWindowHandle -ne 0 } }
  Get-Running | Stop-Process -Force
  Wait-Until -What 'GeekTerm to end' -Seconds 20 -Test { -not (Get-Running) }
}
$before = (Get-Listed).DisplayVersion
Invoke-Update ('0' * 128)
if ((Get-Listed).DisplayVersion -ne $before) { throw 'a file with another sum was installed' }
Invoke-Update (Get-FileHash $New -Algorithm SHA512).Hash.ToLower()
$now = @(Get-Listed)
if ($now.Count -ne 1 -or $now[0].DisplayVersion -ne $Version) { throw "the list of programs says $($now.DisplayVersion), not $Version" }

if ($Kind -eq 'msi') { Invoke-Installer msiexec @('/x', "`"$New`"", '/qn', '/norestart') }
else { Invoke-Installer (Join-Path (Split-Path $exe) 'unins000.exe') @('/VERYSILENT', '/SUPPRESSMSGBOXES') }
Wait-Until -What 'GeekTerm to be removed' -Seconds 30 -Test { -not (Test-Path $exe) }
Write-Output "GeekTerm $before, installed with $Kind for everybody, was updated to $Version."
