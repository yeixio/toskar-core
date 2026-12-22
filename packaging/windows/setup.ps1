# What the Windows installer (toskar.nsi) does besides copying files (#1361).
#
#   prepare    stop this install's Toskar, so its files can be replaced
#   install    add it to PATH, start it now and at each sign-in
#   uninstall  undo both; the files are the uninstaller's to remove
#
# It leaves an install in the same state as scripts/install.ps1, so either
# one can upgrade the other's. Nothing here needs admin rights.
#
# Exit codes: 0 done; 1 failed; 3 another copy of Toskar, such as Toskar Pro,
# is using this computer's port; 4 installed, but it didn't start in a minute.
param(
    [Parameter(Mandatory, Position = 0)][ValidateSet('prepare', 'install', 'uninstall')][string]$Action,
    [Parameter(Mandatory, Position = 1)][string]$Prefix
)
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
$Task = 'Toskar'
$OldTask = 'Yggdrasil'
$Api = 'http://127.0.0.1:7331'

function Test-Healthy {
    try {
        Invoke-RestMethod -Uri "$Api/api/v1/health" -TimeoutSec 2 | Out-Null
        return $true
    } catch {
        return $false
    }
}

# Only programs running from this install: Toskar Pro has its own.
function Get-Ours {
    $root = $Prefix.TrimEnd('\') + '\'
    @(Get-Process -ErrorAction SilentlyContinue | Where-Object {
            $_.Path -and $_.Path.StartsWith($root, [StringComparison]::OrdinalIgnoreCase) })
}

function Stop-Ours {
    foreach ($t in $Task, $OldTask) { Stop-ScheduledTask -TaskName $t -ErrorAction SilentlyContinue }
    Get-Ours | Stop-Process -Force -ErrorAction SilentlyContinue
    # Windows holds a stopped program's files for a moment.
    for ($i = 0; $i -lt 50 -and (Get-Ours).Count -gt 0; $i++) { Start-Sleep -Milliseconds 200 }
}

# The PATH with this install on it, or off it, and everything else as it was,
# such as the empty entry a PATH ending in ; has.
function Get-PathWith([string]$Path) {
    $parts = $Path -split ';'
    if ($parts -contains $Prefix) { return $Path }
    $end = $parts.Count
    while ($end -gt 0 -and -not $parts[$end - 1]) { $end-- }
    (@($parts | Select-Object -First $end) + $Prefix + @($parts | Select-Object -Skip $end)) -join ';'
}
function Get-PathWithout([string]$Path) {
    @($Path -split ';' | Where-Object { $_ -ne $Prefix }) -join ';'
}

function Set-UserPath([scriptblock]$Change) {
    # Read and written unexpanded, so entries such as %USERPROFILE%\bin stay.
    $key = [Microsoft.Win32.Registry]::CurrentUser.OpenSubKey('Environment', $true)
    try {
        $old = [string]$key.GetValue('Path', '', 'DoNotExpandEnvironmentNames')
        $new = & $Change $old
        if ($new -eq $old) { return }
        $key.SetValue('Path', $new, 'ExpandString')
    } finally {
        $key.Close()
    }
    # Setting and clearing a variable tells open programs the environment changed.
    [Environment]::SetEnvironmentVariable('TOSKAR_SETUP', '1', 'User')
    [Environment]::SetEnvironmentVariable('TOSKAR_SETUP', $null, 'User')
}

try {
    switch ($Action) {
        'prepare' {
            Stop-Ours
            if (Test-Healthy) { exit 3 }
        }
        'install' {
            Set-UserPath ${function:Get-PathWith}
            # conhost --headless runs it without a console window.
            $do = New-ScheduledTaskAction -Execute "$env:SystemRoot\System32\conhost.exe" `
                -Argument "--headless `"$(Join-Path $Prefix 'toskar.exe')`"" -WorkingDirectory $Prefix
            $when = New-ScheduledTaskTrigger -AtLogOn -User "$env:USERDOMAIN\$env:USERNAME"
            $how = New-ScheduledTaskSettingsSet -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries `
                -ExecutionTimeLimit ([TimeSpan]::Zero) -RestartCount 3 -RestartInterval (New-TimeSpan -Minutes 1)
            Unregister-ScheduledTask -TaskName $OldTask -Confirm:$false -ErrorAction SilentlyContinue
            Register-ScheduledTask -TaskName $Task -Action $do -Trigger $when -Settings $how `
                -Description 'Toskar Core' -Force | Out-Null
            Start-ScheduledTask -TaskName $Task
            $deadline = (Get-Date).AddMinutes(1)
            while (-not (Test-Healthy)) {
                if ((Get-Date) -gt $deadline) { exit 4 }
                Start-Sleep -Milliseconds 500
            }
        }
        'uninstall' {
            Stop-Ours
            foreach ($t in $Task, $OldTask) {
                Unregister-ScheduledTask -TaskName $t -Confirm:$false -ErrorAction SilentlyContinue
            }
            Set-UserPath ${function:Get-PathWithout}
            # The folder from before the rename, when it's only a link here (#237).
            $old = Get-Item (Join-Path (Split-Path $Prefix) 'Yggdrasil') -ErrorAction SilentlyContinue
            if ($old -and ($old.Attributes -band [IO.FileAttributes]::ReparsePoint)) { $old.Delete() }
        }
    }
} catch {
    Write-Output "$_"
    exit 1
}
exit 0
