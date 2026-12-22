# Installs, upgrades and uninstalls Toskar with its Windows installer, on a
# computer that can be thrown away, such as a CI runner (#1361).
#
#   test-installer.ps1 <toskar-…-setup.exe>
param([Parameter(Mandatory)][string]$Setup)
$ErrorActionPreference = 'Stop'
$Prefix = "$env:LOCALAPPDATA\Programs\Toskar"
$Data = "$env:LOCALAPPDATA\Toskar"
$Key = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall\Toskar'
if ((Test-Path $Prefix) -or (Test-Path $Data)) { throw "Toskar is already on this computer; this test would remove it." }

function Check([string]$What, [bool]$Ok) {
    if (-not $Ok) { throw "FAILED: $What" }
    Write-Host "ok: $What"
}
function Healthy {
    try { Invoke-RestMethod 'http://127.0.0.1:7331/api/v1/health' -TimeoutSec 3 | Out-Null; $true } catch { $false }
}
function Ours { @(Get-Process toskar -ErrorAction SilentlyContinue | Where-Object { $_.Path -like "$Prefix\*" }) }
function OnPath { ([Environment]::GetEnvironmentVariable('Path', 'User') -split ';') -contains $Prefix }
function Run([string]$Exe, [string[]]$With) {
    $p = Start-Process $Exe -ArgumentList $With -PassThru -Wait
    $p.ExitCode
}
# The uninstaller copies itself elsewhere and returns at once.
function Uninstall([string[]]$With) {
    Run "$Prefix\uninstall.exe" (@('/S') + $With) | Out-Null
    for ($i = 0; $i -lt 60 -and (Test-Path $Key); $i++) { Start-Sleep 1 }
    Start-Sleep 2
}
$pathBefore = [Environment]::GetEnvironmentVariable('Path', 'User')

Check 'the installer exits with 0' ((Run $Setup '/S') -eq 0)
Check 'Toskar answers' (Healthy)
Check 'one toskar.exe runs' ((Ours).Count -eq 1)
Check 'it has no window' ((Ours)[0].MainWindowHandle -eq 0)
Check 'its page loads' ((Invoke-WebRequest 'http://127.0.0.1:7331/' -UseBasicParsing).Content -match '<html')
Check 'toskarctl runs' ([bool](& "$Prefix\toskarctl.exe" version))
Check "it's on PATH" (OnPath)
Check 'it starts at sign-in' ([bool](Get-ScheduledTask Toskar -ErrorAction SilentlyContinue))
Check 'it has a Start menu entry' (Test-Path "$env:APPDATA\Microsoft\Windows\Start Menu\Programs\Toskar.lnk")
Check "it's in Installed apps" ((Get-ItemProperty $Key).DisplayName -eq 'Toskar')

$first = (Ours)[0].Id
Set-Content "$Prefix\web\left-behind.js" 'old'
Check 'installing again exits with 0' ((Run $Setup '/S') -eq 0)
Check 'the new copy answers' ((Healthy) -and (Ours).Count -eq 1 -and (Ours)[0].Id -ne $first)
Check "the old version's files are gone" (-not (Test-Path "$Prefix\web\left-behind.js"))
Check "it's on PATH once" (@(([Environment]::GetEnvironmentVariable('Path', 'User') -split ';') -eq $Prefix).Count -eq 1)

Uninstall @()
Check 'uninstalling stops it' (-not (Healthy) -and (Ours).Count -eq 0)
Check 'its files are gone' (-not (Test-Path $Prefix))
Check 'the sign-in task is gone' (-not (Get-ScheduledTask Toskar -ErrorAction SilentlyContinue))
$pathAfter = [Environment]::GetEnvironmentVariable('Path', 'User')
Check "PATH is as it was ('$pathBefore', now '$pathAfter')" ($pathAfter -eq $pathBefore)
Check 'your data stays' (Test-Path $Data)

Check 'installing over kept data works' ((Run $Setup '/S') -eq 0 -and (Healthy))
Uninstall @('/DELETEDATA')
Check '/DELETEDATA removes the data' (-not (Test-Path $Data))
