<#
.SYNOPSIS
  Lists running Claude Code Remote Control processes on this machine and who hosts
  each one. Read-only.

.NOTES
  Host column:
    terminal  - under WindowsTerminal.exe; safe from the low-memory reaper.
    bg-shell  - under another Claude session's shell; will be killed by the
                low-memory reaper when that session is idle.
    bg-job    - a Claude background job started with --remote-control itself.
    other     - anything else (plain console window, IDE, ...).
#>
$ErrorActionPreference = 'Stop'
[Console]::OutputEncoding = [Text.UTF8Encoding]::new()
$all = @{}
Get-CimInstance Win32_Process | ForEach-Object { $all[[int]$_.ProcessId] = $_ }

$rows = foreach ($p in $all.Values) {
    if ($p.Name -ne 'claude.exe' -or $p.CommandLine -notmatch '--remote-control|\sremote-control\s') { continue }
    if ($p.CommandLine -match '--bg-pty-host') { continue }
    $hostKind = 'other'; $cur = $all[[int]$p.ParentProcessId]
    for ($i = 0; $i -lt 8 -and $cur; $i++) {
        if ($cur.Name -eq 'WindowsTerminal.exe') { $hostKind = 'terminal'; break }
        if ($cur.Name -eq 'claude.exe' -and $cur.CommandLine -match '--bg-pty-host') { $hostKind = 'bg-job'; break }
        if ($cur.Name -eq 'claude.exe') { $hostKind = 'bg-shell'; break }
        $cur = $all[[int]$cur.ParentProcessId]
    }
    $name = if ($p.CommandLine -match "--remote-control\s+(?:`"([^`"]*)`"|'([^']*)'|([^-\s]\S*))") { @($Matches[1], $Matches[2], $Matches[3] | Where-Object { $_ })[0] }
            elseif ($p.CommandLine -match "(?:--name|\s-n)\s+(?:`"([^`"]*)`"|(\S+))") { @($Matches[1], $Matches[2] | Where-Object { $_ })[0] }
            else { '' }
    [pscustomobject]@{
        Pid     = $p.ProcessId
        Host    = $hostKind
        MB      = [int]($p.WorkingSetSize / 1MB)
        Started = $p.CreationDate.ToString('MM-dd HH:mm')
        Name    = $name
    }
}
$rows | Sort-Object Started | Format-Table -AutoSize | Out-String -Width 200
$os = Get-CimInstance Win32_OperatingSystem
"FreeMB={0} / TotalMB={1}" -f [int]($os.FreePhysicalMemory / 1024), [int]($os.TotalVisibleMemorySize / 1024)
