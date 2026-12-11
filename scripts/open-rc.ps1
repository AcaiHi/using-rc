<#
.SYNOPSIS
  Opens a new Windows Terminal tab in -Dir and starts an interactive Claude Code
  session with Remote Control on (claude --remote-control '<Name>'), then verifies
  the new process is hosted by WindowsTerminal.exe (not by a Claude background shell).

.EXAMPLE
  pwsh -NoProfile -File open-rc.ps1 -Dir <dir> -Name <name> -Resume <session-id>
  pwsh -NoProfile -File open-rc.ps1 -Dir "C:\work\my-app\.claude\worktrees\rc-api" -Name "my-app api"

.NOTES
  Requires pwsh 7 and wt.exe. Exit codes:
    0 ok, 2 bad argument, 3 wt.exe missing, 4 low memory (rerun with -Force),
    5 process did not appear / not hosted by Windows Terminal.
#>
param(
    [Parameter(Mandatory)][string]$Dir,
    [Parameter(Mandatory)][string]$Name,
    [string]$Title,
    # Session id (GUID, the transcript file name) to resume instead of starting fresh.
    [string]$Resume,
    [ValidateSet('acceptEdits', 'auto', 'bypassPermissions', 'default', 'dontAsk', 'plan')][string]$PermissionMode,
    # Seconds to wait for the claude process to appear after the tab opens.
    [int]$WaitSec = 20,
    [switch]$Force
)
$ErrorActionPreference = 'Stop'
[Console]::OutputEncoding = [Text.UTF8Encoding]::new()

# Each interactive session costs roughly 300 MB; refuse below this free-memory floor.
$MinFreeMB = 2048

function Fail([int]$code, [string]$msg) { [Console]::Error.WriteLine("open-rc: $msg"); exit $code }

if (-not (Test-Path -LiteralPath $Dir -PathType Container)) { Fail 2 "directory not found: $Dir" }
$Dir = (Resolve-Path -LiteralPath $Dir).Path
# ';' is wt.exe's command separator, "'" breaks inner pwsh quoting, and '"' breaks Win32 arg matching.
if ($Name -match "[;'\""]") { Fail 2 "name must not contain ';', single quote, or double quote: $Name" }
if ($Title -match '[;"]') { Fail 2 "title must not contain ';' or double quote" }
# A trailing backslash would escape the closing quote in the wt argument; refuse drive roots.
$Dir = $Dir.TrimEnd([char]92)
if ($Dir -match '^[A-Za-z]:$') { Fail 2 "drive root is not supported as -Dir: $Dir" }
if ($Resume -and $Resume -notmatch '^[0-9a-fA-F]{8}-([0-9a-fA-F]{4}-){3}[0-9a-fA-F]{12}$') { Fail 2 "-Resume must be a session id (GUID): $Resume" }
if (-not $Title) { $Title = 'RC-' + (Split-Path -Leaf $Dir) }

$wt = Get-Command wt.exe -ErrorAction SilentlyContinue
if (-not $wt) { Fail 3 "wt.exe not found; install Windows Terminal or open a pwsh window manually" }

$os = Get-CimInstance Win32_OperatingSystem
$freeMB = [int]($os.FreePhysicalMemory / 1024)
if ($freeMB -lt $MinFreeMB -and -not $Force) { Fail 4 "only $freeMB MB free (< $MinFreeMB MB); close something or pass -Force" }

function Get-RcProcs {
    Get-CimInstance Win32_Process -Filter "Name='claude.exe'" |
        Where-Object { $_.CommandLine -match '--remote-control' -and $_.CommandLine -notmatch '--bg-pty-host' }
}
$before = @(Get-RcProcs | ForEach-Object ProcessId)

# wt.exe hands the caller's environment to the new tab. When this script runs inside a
# Claude Code session, its CLAUDE* variables (bridge session id, child-session flag,
# messaging socket, ...) would make the new claude act as a child of the caller and take
# the caller's title. A background Claude session also sets NO_COLOR=1, which turns the
# new session monochrome. Drop these (and the terminal-identity variables, which WT sets
# again for the new tab) unless they are set persistently for User/Machine.
$dropPattern = '^(CLAUDE.*|NO_COLOR|FORCE_COLOR|TERM|COLORTERM|WT_SESSION|WT_PROFILE_ID)$'
Get-ChildItem env: | Where-Object { $_.Name -match $dropPattern } | ForEach-Object {
    $persist = [Environment]::GetEnvironmentVariable($_.Name, 'User') ?? [Environment]::GetEnvironmentVariable($_.Name, 'Machine')
    if ($null -eq $persist) { Remove-Item -LiteralPath "env:$($_.Name)" }
}

# -n sets the session display name, which Claude Code also writes as the tab title.
$inner = "claude -n '$Name' --remote-control '$Name'"
if ($Resume) { $inner = "claude --resume $Resume -n '$Name' --remote-control '$Name'" }
if ($PermissionMode) { $inner += " --permission-mode $PermissionMode" }
# "exit 0" after claude: Windows Terminal's default closeOnExit=graceful only closes a tab
# whose shell exits with 0, so a stopped claude (exit -1) would otherwise leave a dead tab.
# "\;" passes a literal ';' through wt, which treats a bare ';' as its own command separator.
$wtArgs = @('-w', '0', 'new-tab', '-d', "`"$Dir`"", '--title', "`"$Title`"", 'pwsh', '-NoLogo', '-Command', $inner, '\;', 'exit', '0')
Start-Process -FilePath $wt.Source -ArgumentList $wtArgs

function Extract-RcName([string]$cmdLine) {
    if ($cmdLine -match "--remote-control\s+(?:`"([^`"]*)`"|'([^']*)'|([^-\s]\S*))") {
        return @($Matches[1], $Matches[2], $Matches[3] | Where-Object { $_ })[0]
    }
    return ''
}

$proc = $null
$deadline = (Get-Date).AddSeconds($WaitSec)
while (-not $proc -and (Get-Date) -lt $deadline) {
    Start-Sleep -Milliseconds 500
    $proc = Get-RcProcs | Where-Object {
        $before -notcontains $_.ProcessId -and ((Extract-RcName $_.CommandLine) -ieq $Name)
    } | Select-Object -First 1
}
if (-not $proc) { Fail 5 "no new claude --remote-control process for '$Name' within $WaitSec s; look at the tab for a trust prompt or an error" }

# Walk ancestors and require WindowsTerminal.exe somewhere in the chain.
$chain = @(); $cur = $proc
for ($i = 0; $i -lt 6 -and $cur; $i++) {
    $chain += "$($cur.Name)($($cur.ProcessId))"
    if ($cur.Name -eq 'WindowsTerminal.exe') { break }
    $cur = Get-CimInstance Win32_Process -Filter "ProcessId=$($cur.ParentProcessId)" -ErrorAction SilentlyContinue
}
$hosted = $chain[-1] -like 'WindowsTerminal.exe*'
[pscustomobject]@{ Pid = $proc.ProcessId; Name = $Name; Dir = $Dir; Chain = ($chain -join ' <- '); HostedByTerminal = $hosted; FreeMB = $freeMB } | Format-List
if (-not $hosted) { Fail 5 "process $($proc.ProcessId) is not under WindowsTerminal.exe; stop it with Stop-Process -Id $($proc.ProcessId)" }
exit 0
