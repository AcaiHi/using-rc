---
name: using-rc
description: 在使用者的 Windows Terminal 開新頁籤、cd 到指定資料夾，並以 Remote Control 啟動互動式 Claude Code（claude -n '<名稱>' --remote-control '<名稱>'），讓使用者從 claude.ai/code 或手機接手；也負責列出本機 RC、判斷 RC 為什麼離線、重開與關閉。當使用者說「關掉 RC」「close rc」「開一個 RC」「幫我開 rc」「用 --rc 開」「每個模組開一個 RC」「RC 離線了」「RC 怎麼斷了」「remote control」「remote-control」「在終端機開新頁籤跑 claude」時使用。不負責呼叫其他 agent CLI 做非互動任務（用 calling-agents），也不負責遠端主機（用 using-server）。
---

# 用 Windows Terminal 開 Remote Control

## Quick start

```powershell
pwsh -NoProfile -File "$HOME/.claude/skills/using-rc/scripts/open-rc.ps1" -Dir "<資料夾>" -Name "<RC 名稱>"
```

成功時會印出 PID 和程序鏈，例如 `claude.exe <- pwsh.exe <- WindowsTerminal.exe`，exit code 為 0。

## 規則

- **一律用 `open-rc.ps1` 開，不要在自己的背景 shell 裡跑 `claude remote-control`**（不論是 Bash 或 PowerShell 的 `run_in_background`）。放在背景 shell 底下的 RC，會在系統記憶體不足、而本 session 又閒置時，被 Claude Code 一起回收，task 狀態會變成 `killed`，通知裡寫的是 "stopped because the system is running low on memory"。收到這個通知時，依規定不能自行重開，必須先回報使用者。
- 不要自己拼 `wt new-tab` 指令。script 已經處理了四個坑：
  1. **環境變數會被繼承**：wt.exe 會把呼叫者的環境變數帶進新頁籤。在 Claude session 裡直接開，`CLAUDE_CODE_BRIDGE_SESSION_ID`、`CLAUDE_CODE_CHILD_SESSION` 等變數會讓新的 claude 以為自己是子 session，頁籤標題會變成呼叫者的名稱。背景 session 還帶著 `NO_COLOR=1`，會讓新的 claude 整個變成單色。script 會先清掉非永久設定的 `CLAUDE*`、`NO_COLOR`、`FORCE_COLOR`、`TERM`、`COLORTERM`、`WT_*`。
  2. **`;` 是 wt 的指令分隔符號**，名稱裡不能有 `;`，也不能有單引號。script 遇到會直接拒絕。
  3. **不能強制停掉 pwsh**：Windows Terminal 預設 closeOnExit=graceful，只有 shell 以 0 結束時才會關頁籤，否則會留下「處理結束，代碼為 4294967295」的空頁籤。script 開的頁籤跑的是 `claude ... ; exit 0`，關的時候只停 claude。wt 沒有關頁籤的指令，所以已經留下的空頁籤只能請使用者手動關。
  4. **要加 `-n '<名稱>'`**，頁籤標題才會是 RC 名稱。只用 `--remote-control '<名稱>'` 的話，claude.ai 上的名稱是對的，但頁籤標題不會跟著改。
- 使用者說「--rc」，指的就是 `claude --remote-control [name]`，也就是互動式 session 加上 RC，CLI 沒有 `--rc` 這個縮寫。另一個 `claude remote-control` 是伺服器模式，**同一個資料夾只能有一個**，第二個會以 exit code 69 失敗，訊息是 "This folder is already served by a terminal `claude remote-control`"。要同時開好幾個 RC，就每個開在各自的 worktree。
- **重開離線的 RC 時，預設用 `-Resume <session-id>` 接回原本的對話，不要開新的**。找法：到 `~/.claude/projects/<資料夾轉成的名稱>/` 裡，找出含 `"type":"user"` 的 `.jsonl`，挑最近的那個，檔名就是 session ID。沒有任何對話過的才開新的。要替換掉一個新開的 RC 之前，先確認它的 transcript 沒有使用者訊息，有的話就是使用者正在用，不要動。
- 每個 RC 約占 300 MB。可用記憶體低於 2 GB 時，script 會拒絕執行（exit 4）。要強行開必須先問過使用者，再加 `-Force`。
- 重開同名 RC 時，舊的那筆會以 offline 狀態留在 claude.ai 和 `ListAgents` 工具的清單上，跟新的同名但 ID 不同，要告訴使用者連新的那個。`ListAgents` 會把用 `open-rc.ps1` 開的 RC 列為 `interactive · idle`，這是正常的。要確認 RC 真的有掛上，可以看該 session 的 transcript（`~/.claude/projects/<資料夾轉成的名稱>/*.jsonl`），裡面要有 `remote-control is active`。
- claude.ai 上 offline 的舊項目，CLI 沒有指令可以刪除，只能在 claude.ai/code 網頁上封存。

## Workflow

```
- [ ] 1. 盤點：pwsh -NoProfile -File "$HOME/.claude/skills/using-rc/scripts/list-rc.ps1"
- [ ] 2. 確認每個 RC 的資料夾與名稱（多個 RC -> 各自一個 worktree；worktree 不存在時先問使用者要不要用 git worktree add 建立）
- [ ] 3. 逐一執行 open-rc.ps1（有舊對話就加 -Resume <session-id>），每個都要 exit 0
- [ ] 4. 驗證：再跑 list-rc.ps1，Host 欄應為 terminal，Name 欄是預期的名稱
- [ ] 5. 回報：名稱、PID、資料夾、目前可用記憶體；有 ListAgents 工具時，附上新項目方括號內的 ID
```

**1. 盤點**：`list-rc.ps1` 是唯讀的。Host 欄各值的意思：

| Host | 意思 |
|---|---|
| `terminal` | 掛在 Windows Terminal 底下，記憶體回收機制碰不到 |
| `bg-shell` | 掛在某個 Claude session 的背景 shell 底下，記憶體不足時會被回收 |
| `bg-job` | Claude 背景工作本身帶 `--remote-control` |
| `other` | 其他來源，例如獨立的主控台視窗或 IDE |

**3. 開啟**：其他參數有 `-Title`，預設是 `RC-<資料夾名>`，但 claude 啟動後會用 `-n` 的名稱覆蓋；`-PermissionMode`，例如 `auto`，只在使用者指定時才加。exit code 的意思：

| exit code | 意思 |
|---|---|
| 2 | 參數錯誤 |
| 3 | 找不到 wt.exe |
| 4 | 記憶體不足 |
| 5 | 等不到程序，或程序不在 Windows Terminal 底下 |

遇到 5 時，請使用者看一下那個頁籤，常見原因是資料夾信任提示卡住、或沒有登入。

## 查 RC 為什麼離線

1. 先跑 `list-rc.ps1`，看程序是不是還在。
2. 程序不在的話，到開它的那個 session 的 transcript 裡，找 `task-notification` 中 `<status>killed</status>` 或 `failed` 的原文。判讀方式：
   - `killed` 加上 "running low on memory"：被記憶體回收機制停掉。
   - `failed` 加上 exit code 69：同一個資料夾已經有伺服器模式的 RC。
3. 程序還在、卻顯示 offline：看那個頁籤的畫面，通常是網路或登入問題。
4. 回報原因，問使用者要不要重開。重開時照 Workflow 走，有舊對話的就加 `-Resume`。

## 關閉

```powershell
pwsh -NoProfile -File "$HOME/.claude/skills/using-rc/scripts/close-rc.ps1" -Name "<完整 RC 名稱>"   # 或 -Id <PID>；片段比對加 -Partial
```

- script 只停 claude；shell 接著以 0 結束，頁籤會自己關閉。舊版用 `-NoExit` 開的頁籤，停掉 claude 後會停在 pwsh 提示字元，要請使用者手動關。
- 它只處理 `claude <- pwsh <- WindowsTerminal` 這種結構的 RC，也就是用 `open-rc.ps1` 開的那種，而且絕對不會停掉自己所在的程序樹。
- `-Name` 預設是完整名稱比對，不分大小寫。加 `-Partial` 改成片段比對；比對到多筆時會列出清單，並以 exit 7 結束。這時改用 `-Id`，或在使用者明確說「全部關掉」之後加 `-All`。
- 不確定會關到哪些時，先加 `-DryRun` 看清單。
- 使用者叫你關之前，只能關這次對話自己開的 RC。要關使用者原本就有的 RC，先問過使用者。
- exit code：6 表示沒有比對到，7 表示比對到多筆。

關掉之後，那個 RC 在 ListAgents 和 claude.ai 上會變成 offline，這是正常的。

## 依賴

Windows、pwsh 7、Windows Terminal（wt.exe）、已登入的 `claude` CLI。
