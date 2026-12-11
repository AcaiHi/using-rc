---
name: using-rc
description: 在使用者的 Windows Terminal 開新頁籤、cd 到指定資料夾，並以純 Go 工具 rcctl 啟動互動式 Claude Code Remote Control（claude -n '<名稱>' --remote-control '<名稱>'），讓使用者從 claude.ai/code 或手機接手；也負責盤點本機 RC、判斷 Claude Code RC 為什麼離線、自動接續舊對話（--auto-resume）與優雅關閉。當使用者說「關掉 RC」「close rc」「開一個 RC」「幫我開 rc」「用 --rc 開」「每個模組開一個 RC」「RC 離線了」「RC 怎麼斷了」「remote control」「remote-control」「在終端機開新頁籤跑 claude」時使用。不負責非互動式呼叫其他 agent CLI（用 calling-agents）、遠端主機操作（用 using-server），也不負責 Antigravity（agy --remote-control）的手機或 WebRTC 網路斷線排查。
---

# Using RC（`rcctl`）

以零依賴純 Go Win32 CLI `rcctl` 管理本機 Windows Terminal 內的互動式 Claude Code Remote Control session，避免背景 shell 遭低記憶體回收機制殺掉、避免繼承子 session 與 `NO_COLOR` 環境變數，並確保關閉時自動收掉頁籤。

## 執行檔位置（勿用相對路徑 `bin/rcctl.exe`）

代理人的工作目錄通常位於專案根目錄而非本技能目錄，請一律使用完整路徑呼叫（PowerShell `-File` 舊式波浪號寫法已廢除）：

- **PowerShell (Windows)**：
  ```powershell
  $EXE = "$HOME\.agents-hub\skills\using-rc\bin\rcctl.exe"
  # 若未安裝 .agents-hub，改用：
  # $EXE = "$HOME\.claude\skills\using-rc\bin\rcctl.exe"
  ```
- **Bash / Git Bash**：
  ```bash
  EXE="$HOME/.claude/skills/using-rc/bin/rcctl.exe"
  ```

若本機尚無編譯檔，於本技能 `src/` 目錄執行：`go build -ldflags "-s -w" -o ../bin/rcctl.exe .`。

## 快速上手

```powershell
# 1. 體檢環境（Windows Terminal、pwsh、claude、互動式桌面、可用記憶體）
& $EXE doctor

# 2. 盤點本機所有執行中的 Claude RC（唯讀，支援 --json）
& $EXE list

# 3. 開啟新頁籤並自動接回該資料夾最新既有對話（無舊對話則開新 session）
& $EXE open --dir "C:\work\my-app" --name "my-app api" --auto-resume

# 4. 預覽並關閉指定的 Windows Terminal RC（只停 claude，頁籤自動關閉）
& $EXE close --name "my-app api" --dry-run
& $EXE close --name "my-app api"
```

## 核心規則

- **一律用 `rcctl open` 開啟，禁止在背景 shell 跑 `claude remote-control`**（無論 Bash 或 PowerShell 的 `run_in_background`）。掛在背景 shell 底下的 RC 會在系統記憶體吃緊且母 session 閒置時，被低記憶體回收機制殺成 `killed`（通知含 `"stopped because the system is running low on memory"`）。收到此通知時不可自行重開，須先回報使用者。
- **勿手拼 `wt new-tab`**：`rcctl open` 已內建環境變數淨化、引號防呆、`-n` 頁籤標題同步、`; exit 0` 優雅關頁籤與遠端 PEB 命令列比對（同時支援無空白與含空白名稱）。細節見 [reference/wt-internals.md](reference/wt-internals.md)。
- **使用者說「--rc」即指 `claude --remote-control [name]`**：CLI 無 `--rc` 縮寫。另一個伺服器模式 `claude remote-control` 同一個資料夾只能有一個，重複會以 exit code 69 失敗；要同時開多個 RC，每個應開在各自獨立的 git worktree。
- **重開離線 RC 時預設加 `--auto-resume`**（或明確指定 `--resume <GUID>`）：`rcctl` 會掃描 `~/.claude/projects/<encoded-dir>/*.jsonl` 找最新含 `"type":"user"` 的對話 GUID 接回；若無任何使用者訊息則平順開新對話。切勿擅自替換已有使用者訊息的進行中對話。
- **記憶體門檻**：每個 RC 約佔 300 MB；可用記憶體低於 2048 MB 時 `rcctl open` 回傳 exit 4，需先徵得使用者同意後才加 `--force`。
- **隔離桌面（exit 8）**：若目前代理人跑在獨立非互動桌面（`rcctl open` 毫秒級回傳 exit 8），嚴禁嘗試繞過桌面隔離，直接將 `rcctl` 輸出的安全單行指令交給使用者貼在桌面 Windows Terminal 執行。
- **重開同名與封存提醒**：重開同名 RC 後，舊筆會以 offline 留在 claude.ai 與 `ListAgents`，須提醒使用者連線至新 ID。

## 工作流程

```text
- [ ] 1. 盤點：& $EXE list（必要時先跑 & $EXE doctor）
- [ ] 2. 確認每個 RC 的資料夾與名稱（多模組 -> 各自獨立 worktree；不存在時先詢問是否 git worktree add）
- [ ] 3. 逐一執行 & $EXE open --dir "<dir>" --name "<name>" --auto-resume（檢查 exit 0；若為 exit 8 則交付安全單行指令）
- [ ] 4. 驗證：再跑 & $EXE list，確認 Host 為 terminal 且 Name 相符
- [ ] 5. 回報：名稱、PID、資料夾、是否接續舊對話（Resume GUID）、目前可用記憶體；有 ListAgents 時附新 ID
```

## 狀態與 Exit Code 速查

### `rcctl list` Host 欄位

| Host | 意義 |
|---|---|
| `terminal` | 掛在 `WindowsTerminal.exe` 底下，低記憶體回收機制碰不到 |
| `bg-shell` | 掛在某個 Claude session 的背景 shell 底下，記憶體不足時會被回收 |
| `bg-job` | Claude 背景工作自身帶 `--remote-control` |
| `other` | 其他來源（獨立主控台視窗或 IDE） |

### Exit Codes

| Exit Code | 意義與處置 |
|---|---|
| `0` | 成功 |
| `2` | 參數錯誤（名稱含 `;` / `'` / `"`、磁碟根目錄、無效 GUID 或 permission-mode） |
| `3` | 找不到 `wt.exe` 或不支援的作業系統 |
| `4` | 可用記憶體低於 2048 MB（先詢問使用者，同意後加 `--force`） |
| `5` | 等待逾時未見新 RC 程序，或程序不在 `WindowsTerminal.exe` 底下（請使用者檢查新頁籤是否卡在資料夾信任提示或登入） |
| `6` | `close` 無任何符合的 Windows Terminal RC |
| `7` | `close` 命中多筆且未加 `--all`（改用精確 `--name`、`--id`，或經使用者明確同意後加 `--all`） |
| `8` | 處於隔離非互動桌面，無法跨桌面連通 `wt.exe -w 0`（直接交付標準錯誤輸出中的手動指令） |

## 排查 Claude Code RC 離線原因

1. 執行 `& $EXE list`，確認目標程序是否仍在執行。
2. 若程序已消失，於啟動該 RC 的母 session transcript 搜尋 `task-notification` 中的 `killed` 或 `failed` 原文（可搭配 `parsing-sessions`）：
   - `killed` 伴隨 `"running low on memory"`：遭低記憶體回收機制停掉。
   - `failed` 伴隨 exit code 69：同資料夾已有伺服器模式的 `claude remote-control`。
3. 若程序仍在但遠端顯示 offline：請使用者檢視該終端機頁籤畫面（多為網路或登入逾時）。
4. 回報原因並詢問是否重開；同意後照工作流程以 `--auto-resume` 重開。

## 關閉規則

- `rcctl close` 僅操作掛載於 `WindowsTerminal.exe` 底下的互動式 RC，且永遠排除自身所在的進程祖先樹。
- `--name` 預設不分大小寫精確比對；加 `--partial` 改為子字串比對；不確定影響範圍時先加 `--dry-run`。
- 未經使用者明確指示，僅能關閉本次對話自行開啟的 RC；關閉使用者原本既有的 RC 前必先徵得同意。

## 依賴與深入參考

- 執行期依賴：Windows 10/11、Windows Terminal（`wt.exe`）、PowerShell 7（`pwsh`）、已登入的 `claude` CLI。
- Windows Terminal 陷阱與 Win32 PEB 實作筆記：[reference/wt-internals.md](reference/wt-internals.md)
