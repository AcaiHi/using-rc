<#
.SYNOPSIS
  Closes Remote Control sessions opened in Windows Terminal by stopping the claude
  process. Tabs opened by open-rc.ps1 run "claude ...; exit 0", so the shell then exits
  with 0 and Windows Terminal closes the tab. Never kill the pwsh shell: a non-zero exit
  leaves a dead "process exited" tab behind (closeOnExit=graceful).

.EXAMPLE
  pwsh -NoProfile -File close-rc.ps1 -Name "my-app api refactor"   # exact RC name
  pwsh -NoProfile -File close-rc.ps1 -Name "api" -Partial          # substring of the RC name
  pwsh -NoProfile -File close-rc.ps1 -Id 34012
  pwsh -NoProfile -File close-rc.ps1 -Name "my-app" -Partial -All -DryRun

.NOTES
  Only touches RCs hosted by WindowsTerminal.exe (open-rc.ps1 tabs). Never stops the
  process tree it is running in. Exit codes:
    0 ok, 2 bad argument, 6 nothing matched, 7 several matched without -All.
#>
param(
    [int]$Id,
    [string]$Name,
    [switch]$All,
    # Match -Name as a substring of the RC name instead of the exact name.
    [switch]$Partial,
    [switch]$DryRun
)
$ErrorActionPreference = 'Stop'
[Console]::OutputEncoding = [Text.UTF8Encoding]::new()

function Fail([int]$code, [string]$msg) { [Console]::Error.WriteLine("close-rc: $msg"); exit $code }
$hasId = $PSBoundParameters.ContainsKey('Id')
if (-not $hasId -and -not $Name) { Fail 2 'pass -Id <pid> or -Name <rc name>' }
if ($hasId -and $Name) { Fail 2 'pass -Id or -Name, not both' }

$procs = @{}
Get-CimInstance Win32_Process | ForEach-Object { $procs[[int]$_.ProcessId] = $_ }

# Ancestors of this script: never stop them (would kill the caller's own session).
$self = @{}; $cur = $procs[[int]$PID]
for ($i = 0; $i -lt 12 -and $cur; $i++) { $self[[int]$cur.ProcessId] = $true; $cur = $procs[[int]$cur.ParentProcessId] }

$targets = foreach ($p in $procs.Values) {
    if ($p.Name -ne 'claude.exe' -or $p.CommandLine -notmatch '--remote-control') { continue }
    if ($self.ContainsKey([int]$p.ProcessId)) { continue }
    # Walk up to 8 ancestor levels to verify WindowsTerminal.exe hosting (allowing OpenConsole/conhost hops).
    $hostedByWT = $false
    $shellProc = $null
    $anc = $procs[[int]$p.ParentProcessId]
    for ($i = 0; $i -lt 8 -and $anc; $i++) {
        if (-not $shellProc -and $anc.Name -ieq 'pwsh.exe') { $shellProc = $anc }
        if ($anc.Name -ieq 'WindowsTerminal.exe') { $hostedByWT = $true; break }
        $anc = $procs[[int]$anc.ParentProcessId]
    }
    if (-not $hostedByWT) { continue }
    if ($hasId -and $p.ProcessId -ne $Id) { continue }
    $rcName = if ($p.CommandLine -match "--remote-control\s+(?:`"([^`"]*)`"|'([^']*)'|([^-\s]\S*))") { @($Matches[1], $Matches[2], $Matches[3] | Where-Object { $_ })[0] } else { '' }
    if ($Name) {
        $hit = if ($Partial) { $rcName.IndexOf($Name, [StringComparison]::OrdinalIgnoreCase) -ge 0 } else { $rcName -ieq $Name }
        if (-not $hit) { continue }
    }
    # Tabs from older open-rc versions used "pwsh -NoExit"; their shell stays at a prompt.
    $legacy = ($null -ne $shellProc) -and ($shellProc.CommandLine -match '-NoExit')
    $shellPid = if ($shellProc) { $shellProc.ProcessId } else { 0 }
    [pscustomobject]@{ Pid = $p.ProcessId; ShellPid = $shellPid; Legacy = $legacy; Cmd = $p.CommandLine }
}
$targets = @($targets)

if ($targets.Count -eq 0) { Fail 6 'no Windows Terminal RC matched (run list-rc.ps1 to see what is running)' }
if ($targets.Count -gt 1 -and -not $All) {
    $targets | Format-Table Pid, Cmd -AutoSize | Out-String -Width 200 | Write-Host
    Fail 7 "$($targets.Count) RCs matched; use the exact -Name or -Id, or pass -All"
}

foreach ($t in $targets) {
    if ($DryRun) { "would stop claude $($t.Pid): $($t.Cmd)"; continue }
    Stop-Process -Id $t.Pid -Force -ErrorAction SilentlyContinue
    $note = if ($t.Legacy) { ' (legacy -NoExit tab: shell stays open at a prompt; close the tab by hand)' } else { '' }
    "stopped claude $($t.Pid): $($t.Cmd)$note"
}
exit 0
