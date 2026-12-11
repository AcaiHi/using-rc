package rc

import (
	"fmt"
	"sort"
	"strings"
)

const maxAncestorDepth = 8

// IndexProcesses indexes a slice of ProcessInfo by PID.
func IndexProcesses(procs []ProcessInfo) map[uint32]ProcessInfo {
	m := make(map[uint32]ProcessInfo, len(procs))
	for _, p := range procs {
		m[p.PID] = p
	}
	return m
}

// ClassifyHost walks up to 8 ancestor processes to determine who hosts the given process.
func ClassifyHost(p ProcessInfo, byPID map[uint32]ProcessInfo) HostKind {
	cur, ok := byPID[p.PPID]
	visited := map[uint32]bool{p.PID: true}
	for i := 0; i < maxAncestorDepth && ok; i++ {
		if visited[cur.PID] {
			break
		}
		visited[cur.PID] = true
		if strings.EqualFold(cur.Name, "WindowsTerminal.exe") {
			return HostTerminal
		}
		if IsClaudeExe(cur.Name) && reBgPtyHost.MatchString(cur.CommandLine) {
			return HostBgJob
		}
		if IsClaudeExe(cur.Name) {
			return HostBgShell
		}
		cur, ok = byPID[cur.PPID]
	}
	return HostOther
}

// AncestorChain builds the printable ancestor chain starting at p up to WindowsTerminal.exe (or maxDepth).
// Returns the chain slice and whether WindowsTerminal.exe was found.
func AncestorChain(p ProcessInfo, byPID map[uint32]ProcessInfo, maxDepth int) ([]string, bool) {
	if maxDepth <= 0 {
		maxDepth = maxAncestorDepth
	}
	var chain []string
	visited := make(map[uint32]bool, maxDepth)
	cur := p
	ok := true
	for i := 0; i < maxDepth && ok; i++ {
		if visited[cur.PID] {
			break
		}
		visited[cur.PID] = true
		chain = append(chain, fmt.Sprintf("%s(%d)", cur.Name, cur.PID))
		if strings.EqualFold(cur.Name, "WindowsTerminal.exe") {
			return chain, true
		}
		cur, ok = byPID[cur.PPID]
	}
	return chain, false
}

// BuildSelfAncestors returns the set of PIDs from selfPID up to 12 ancestors so close never kills its own tree.
func BuildSelfAncestors(selfPID uint32, byPID map[uint32]ProcessInfo) map[uint32]bool {
	self := make(map[uint32]bool, 12)
	cur, ok := byPID[selfPID]
	if !ok {
		self[selfPID] = true
		return self
	}
	for i := 0; i < 12 && ok; i++ {
		if self[cur.PID] {
			break
		}
		self[cur.PID] = true
		cur, ok = byPID[cur.PPID]
	}
	return self
}

// FindRCSessions scans a process snapshot and returns all running Claude Remote Control sessions
// sorted by creation time ascending (fallback PID ascending).
func FindRCSessions(procs []ProcessInfo) []RCSession {
	byPID := IndexProcesses(procs)
	var sessions []RCSession
	for _, p := range procs {
		if !IsClaudeExe(p.Name) || !IsRCCommand(p.CommandLine) {
			continue
		}
		started := ""
		if p.HasCreationTm {
			started = p.CreationTime.Local().Format("01-02 15:04")
		}
		chain, _ := AncestorChain(p, byPID, maxAncestorDepth)
		sessions = append(sessions, RCSession{
			PID:         p.PID,
			Host:        ClassifyHost(p, byPID),
			MB:          p.WorkingSetMB,
			Started:     started,
			Name:        ParseRCName(p.CommandLine),
			CommandLine: p.CommandLine,
			Chain:       chain,
		})
	}
	sort.Slice(sessions, func(i, j int) bool {
		if sessions[i].Started != sessions[j].Started {
			return sessions[i].Started < sessions[j].Started
		}
		return sessions[i].PID < sessions[j].PID
	})
	return sessions
}

// FilterCloseTargets selects Windows Terminal hosted interactive RC sessions matching opts,
// strictly excluding any process in the caller's own ancestor tree.
func FilterCloseTargets(procs []ProcessInfo, selfPID uint32, opts CloseOptions) []CloseTarget {
	byPID := IndexProcesses(procs)
	selfSet := BuildSelfAncestors(selfPID, byPID)

	var targets []CloseTarget
	for _, p := range procs {
		if !IsClaudeExe(p.Name) || !IsInteractiveRCCommand(p.CommandLine) {
			continue
		}
		if selfSet[p.PID] {
			continue
		}
		// Walk ancestors up to maxAncestorDepth to confirm WindowsTerminal.exe hosting
		// (tolerating intermediate conhost/OpenConsole hops) and locate enclosing pwsh if present.
		hostedByWT := false
		var shellProc *ProcessInfo
		visited := map[uint32]bool{p.PID: true}
		cur, ok := byPID[p.PPID]
		for i := 0; i < maxAncestorDepth && ok; i++ {
			if visited[cur.PID] {
				break
			}
			visited[cur.PID] = true
			if shellProc == nil && (strings.EqualFold(cur.Name, "pwsh.exe") || strings.EqualFold(cur.Name, "powershell.exe")) {
				cp := cur
				shellProc = &cp
			}
			if strings.EqualFold(cur.Name, "WindowsTerminal.exe") {
				hostedByWT = true
				break
			}
			cur, ok = byPID[cur.PPID]
		}
		if !hostedByWT {
			continue
		}
		if opts.HasID && p.PID != opts.ID {
			continue
		}
		rcName := ParseRCName(p.CommandLine)
		if opts.Name != "" {
			var hit bool
			if opts.Partial {
				hit = strings.Contains(strings.ToLower(rcName), strings.ToLower(opts.Name))
			} else {
				hit = strings.EqualFold(rcName, opts.Name)
			}
			if !hit {
				continue
			}
		}
		legacy := shellProc != nil && strings.Contains(strings.ToLower(shellProc.CommandLine), "-noexit")
		var shellPID uint32
		if shellProc != nil {
			shellPID = shellProc.PID
		}
		targets = append(targets, CloseTarget{
			PID:         p.PID,
			ShellPID:    shellPID,
			Name:        rcName,
			Legacy:      legacy,
			CommandLine: p.CommandLine,
		})
	}
	sort.Slice(targets, func(i, j int) bool { return targets[i].PID < targets[j].PID })
	return targets
}
