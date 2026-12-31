# Installs a package for everybody, starts the program and removes it again.
# Needs an administrator. Usage: msi.ps1 C:\path\to\GeekTerm.msi
param([Parameter(Mandatory)][string]$Msi)
$ErrorActionPreference = 'Stop'
$log = Join-Path ([IO.Path]::GetTempPath()) 'geekterm-msi.log'
function Invoke-Msi($what, $package) {
  $p = Start-Process msiexec -ArgumentList $what, "`"$package`"", '/qn', '/norestart', '/l*v', "`"$log`"" -Wait -PassThru
  if ($p.ExitCode) { Get-Content $log -Tail 80; throw "msiexec $what ended with code $($p.ExitCode)" }
}
$exe = Join-Path $env:ProgramFiles 'GeekTerm\GeekTerm.exe'
$menu = Join-Path $env:ProgramData 'Microsoft\Windows\Start Menu\Programs\GeekTerm.lnk'
Invoke-Msi '/i' $Msi
if (-not (Test-Path $menu)) { throw 'no shortcut in the Start menu' }
& (Join-Path $PSScriptRoot 'smoke.ps1') $exe
Invoke-Msi '/x' $Msi
if ((Test-Path $exe) -or (Test-Path $menu)) { throw 'something was left behind' }
Write-Output 'The package was installed and removed.'
