# using-rc（`rcctl`）：把 Claude Code Remote Control 穩穩開在 Windows Terminal 頁籤裡

[![CI](https://github.com/AcaiHi/using-rc/actions/workflows/ci.yml/badge.svg)](https://github.com/AcaiHi/using-rc/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/AcaiHi/using-rc)](https://github.com/AcaiHi/using-rc/releases)
[![Go](https://img.shields.io/badge/Go-1.24-00ADD8?logo=go&logoColor=white)](src/go.mod)
[![License: MIT](https://img.shields.io/badge/License-MIT-green.svg)](LICENSE)

**繁體中文** | [English](README.en.md)

在 Windows 上叫 AI 幫你開幾個 Claude Code Remote Control（讓你出門用手機或 `claude.ai/code` 接手寫程式），聽起來很簡單，實戰踩起來卻全是坑：開在背景 shell 裡會被低記憶體回收機制一秒全殺；自己拼 `wt new-tab` 會把呼叫者的 `CLAUDE*` 和 `NO_COLOR=1` 帶進新頁籤，結果標題全亂掉、介面變黑白；關的時候強殺 `pwsh` 又會在終端機留下一排死頁籤；重開忘記接 `--resume` 還得重講一遍前情提要。

這個專案是一個**零執行期依賴的純 Go Win32 CLI（`rcctl`）**加上 **Agent Skill**：讓 AI 幫你在本機 Windows Terminal 乾淨地開新頁籤、自動淨化環境變數、自動找回該資料夾最新一筆舊對話接續、毫秒級走訪 Win32 進程樹確認真的掛在 `WindowsTerminal.exe` 底下，以及只停 `claude` 讓頁籤自己優雅收掉。

**目錄**：[它能幫你做什麼](#它能幫你做什麼) · [它怎麼運作](#它怎麼運作) · [從 PowerShell 到純 Go 的真實演化](#從-powershell-到純-go-的真實演化) · [效能實測（Go Benchmarks）](#效能實測go-benchmarks) · [CLI 指令速查](#cli-指令速查) · [常見問題](#常見問題) · [檔案結構](#檔案結構) · [安裝](#安裝) · [版本演進](CHANGELOG.md)

---

## 它能幫你做什麼

| 你想做的事 | 直接這樣跟 Agent 說 |
|---|---|
| 幫某個專案或 worktree 開 RC | 「幫我在 `worktrees/rc-api` 開一個 RC，名字叫 `my-app api`，用 `--rc` 開」 |
| 盤點現在跑了幾個 RC、有沒有快被殺掉的 | 「幫我列出本機所有正在跑的 RC 跟剩餘記憶體」 |
| 排查剛剛開的 RC 為什麼突然離線 | 「剛剛開的 RC 怎麼離線了？幫我查一下原因」 |
| 離線後重開並接回原本進度 | 「幫我把剛剛斷掉的那個 RC 重開，記得接回原本的對話」 |
| 優雅關掉指定 RC 且不留空頁籤 | 「把 `my-app api` 那個 RC 關掉」 |
| 先檢查這台環境能不能開新頁籤 | 「跑一下 `rcctl doctor` 看看 Windows Terminal 跟桌面狀態」 |

> **邊界說明**：本工具專注管理本機 Windows Terminal 上的互動式 Claude Code CLI Remote Control。不負責非互動式呼叫其他 Agent CLI、遠端 SSH 主機維運，亦不涵蓋 Antigravity（`agy --remote-control`）的手機或 WebRTC 網路斷線排查。

---

## 它怎麼運作

![using-rc (rcctl) 執行與防護流程](docs/diagrams/architecture-zh.png)

> 本架構流程圖由原生 Go 繪圖工具 `actflow` 依宣告式 YAML 編譯產生（[查看純向量 SVG](docs/diagrams/architecture-zh.svg) ｜ [YAML 流程定義](docs/diagrams/architecture-zh.yaml)）。

核心分三階段運作，把以前容易踩雷的步驟全部固化進單一 Go 執行檔：

1. **前置驗證與 Win32 預檢（毫秒級 Fail-Fast）**：
   - 嚴格攔截會破壞 `wt.exe` 或引號傳遞的字元（`;`、`'`、`"`、磁碟根目錄）與非法 GUID。
   - 直接以 Win32 `GlobalMemoryStatusEx` 檢查可用實體記憶體（低於 2048 MB 拒絕啟動，避免壓垮系統）。
   - 直接以 `GetProcessWindowStation` / `GetThreadDesktop` / `EnumWindows` 檢查是否處於隔離非互動桌面（例如沙盒桌面 `exebox-*` 或 Session 0）。若無法跨桌面連通 `wt.exe -w 0`，**立刻回傳 exit 8 並印出可直接貼進桌面終端的單行命令**，不再像舊版靜默空等 20 秒。
   - 若指定 `--auto-resume`，自動掃描 `~/.claude/projects/<encoded-dir>/*.jsonl`，過濾空檔與純系統檔，精準取出最新含使用者訊息（`"type":"user"`）的對話 GUID。
2. **環境淨化與終端掛載**：
   - 查閱 Windows 登錄檔（`HKCU\Environment`、`HKLM\...\Environment`），只保留永久設定的環境變數，清掉暫態 `CLAUDE*`、`NO_COLOR`、`FORCE_COLOR`、`TERM`、`COLORTERM`、`WT_SESSION`、`WT_PROFILE_ID`，避免新頁籤被汙染成子 session 或單色介面。
   - 以 `claude -n '<Name>' --remote-control '<Name>' ; exit 0` 開啟 Windows Terminal 新頁籤，確保頁籤標題同步顯示名稱，且關閉時 shell 以 0 結束自動收掉頁籤。
3. **遠端 PEB 驗證與安全關閉**：
   - 捨棄慢速 WMI/CIM（`Get-CimInstance Win32_Process`），改用原生 `CreateToolhelp32Snapshot` + `NtQueryInformationProcess` + `ReadProcessMemory` 讀取遠端 PEB `CommandLine`，同時正確匹配**無引號**（`--remote-control api-refactor`）與**有引號**（`--remote-control "my-app api"`）名稱。
   - 向上走訪最多 8 層祖先鏈（容忍 `OpenConsole.exe` / `conhost.exe` 中介層）確認掛載在 `WindowsTerminal.exe` 底下；`close` 更透過 12 層自我祖先集合確保永遠不會誤殺自己所在的 session。

---

## 從 PowerShell 到純 Go 的真實演化

這個專案不是憑空設計的，每一項改動都來自真實現場踩過的坑：

| 現場事件 | 當時的痛點與根因 | 落地解法（版本） |
|---|---|---|
| **同一秒 7 個 RC 全變 `killed`** | 在背景 shell 開 `claude remote-control`，記憶體吃緊時被低記憶體回收機制一次清光 | 改掛載至獨立 `WindowsTerminal.exe` 新頁籤，遠離背景 shell 回收（`v0.1.0`） |
| **新頁籤標題全錯、畫面變黑白、關完留滿屏空頁籤** | `wt.exe` 繼承母 session 的 `CLAUDE*` 與 `NO_COLOR=1`；強殺 `pwsh` 退出碼非 0 觸發 `closeOnExit=graceful` | 啟動前依登錄檔過濾暫態環境變數；改用 `; exit 0` 並只停 `claude.exe`（`v0.1.0`） |
| **無空白名稱連續 3 次假失敗（exit 5）** | PowerShell 傳無空白參數給外部程式時不加雙引號，舊版 `open-rc.ps1` L85 寫死比對含雙引號字串 | 統一正則解析雙引號／單引號／無引號三種 Win32 命令列格式（`v0.2.0` / `v1.0.0`） |
| **`pwsh -File ~/.claude/...` 直接報錯** | `pwsh.exe -File` 不會展開 `~`，文件指令貼進 PowerShell 必爆 | 修正路徑展開規範並於 `v1.0.0` 全面改為獨立編譯的 `rcctl.exe`（`v0.2.0` / `v1.0.0`） |
| **隔離桌面空等 20 秒才報 exit 5** | 沙盒桌面呼叫 `wt -w 0` 跨桌面無回應，耗掉十幾步排查 | 純 Go Win32 `CheckInteractiveDesktop` 毫秒級回傳 exit 8 與可貼上手動指令（`v1.0.0`） |
| **重開老是忘記加 `--resume`** | 每次都要人工轉義資料夾名並翻 `.jsonl` 找 GUID | 內建 `--auto-resume` 掃描最新含使用者對話之 GUID（`v1.0.0`） |

完整架構取捨（為何徹底淘汰 PowerShell 與 WMI 改用純 Go）請見 [CHANGELOG.md](CHANGELOG.md)，量化評測紀錄見 [evals/eval-record.json](evals/eval-record.json)。

---

## 效能實測（Go Benchmarks）

以下為 `go test -run=^$ -bench=. -benchmem ./internal/rc` 於 `windows/amd64`（Intel Core i7-14700F、Go 1.24）實測結果，整體單元測試語句覆蓋率 **86.3%**（`src` 94.3% / `internal/rc` 84.1%），`go test -race` 於 Ubuntu 與 Windows 雙平台全綠：

| Benchmark 項目 | 每次耗時 | 記憶體配置 | 配置次數 | 說明 |
|---|---:|---:|---:|---|
| `BenchmarkParseRCName` | **257.9 ns/op** | 128 B/op | 2 allocs/op | 同時解析含／無引號 Win32 命令列 |
| `BenchmarkFindRCSessions_1000Procs` | **37.0 us/op** | 201 KB/op | 21 allocs/op | 掃描 1,000 個進程並完成 4 類宿主分類 |
| `BenchmarkFilterCloseTargets_1000Procs` | **33.3 us/op** | 201 KB/op | 13 allocs/op | 1,000 進程中篩選 WT 目標並排除自身樹 |
| `BenchmarkFilterInheritedEnv` | **4.3 us/op** | 903 B/op | 1 alloc/op | 淨化 54 組繼承環境變數 |
| `BenchmarkFindLatestUserSessionGUID` | **428.8 us/op** | 358 KB/op | 127 allocs/op | 掃描 20 份 `.jsonl` 鎖定最新使用者 GUID |

---

## CLI 指令速查

```powershell
# 1. 環境體檢（可加 --json）
rcctl doctor

# 2. 盤點本機所有 Claude RC（可加 --json）
rcctl list

# 3. 開啟新 Windows Terminal RC 頁籤
rcctl open --dir "C:\work\my-app" --name "my-app api" --auto-resume
rcctl open --dir "C:\work\my-app" --name "api-refactor" --permission-mode auto --wait 25
rcctl open --dir "C:\work\my-app" --name "hotfix" --resume 12345678-1234-5678-9abc-1234567890ab

# 4. 預覽與關閉 Windows Terminal 內的 RC
rcctl close --name "my-app api" --dry-run
rcctl close --name "my-app api"
rcctl close --name "my-app" --partial --all
rcctl close --id 34012

# 5. 查看版本
rcctl --version
```

---

## 常見問題

**Q：為什麼在獨立桌面（例如部分沙盒化的 Agent 終端）會收到 exit 8？**
因為 Windows 安全邊界禁止隔離桌面行程跨桌面控制你前景的 `WindowsTerminal.exe`。`rcctl` 不會試圖繞過系統邊界，而是會在幾毫秒內直接印出一行乾淨的 `Set-Location ...; claude -n '...' --remote-control '...'`，貼進你的 Windows Terminal 即可啟動。

**Q：Linux 或 macOS 可以跑嗎？**
`rcctl` 支援 4 平台交叉編譯，核心解析與單元測試 100% 跨平台；但即時視窗／進程控制（`open`/`list`/`close`）綁定 Windows Terminal 與 Win32 API，在非 Windows 系統執行會優雅回報 exit 3 與清楚訊息，不會崩潰。

**Q：為什麼同一個資料夾不能開兩個 `claude remote-control`？**
伺服器模式的 `claude remote-control` 限制同資料夾單一實例（重複會報 exit 69）。若要對同一個 repo 同時開多個模組的 RC，建議搭配 `git worktree add` 讓每個 RC 擁有各自獨立的工作樹。

---

## 檔案結構

```text
using-rc/
├── SKILL.md                          # Agent Skill 主定義與工作流
├── README.md                         # 繁體中文說明文件
├── README.en.md                      # 英文說明文件
├── CHANGELOG.md                      # 版本演進與架構取捨紀錄
├── LICENSE                           # MIT 授權條款
├── docs/diagrams/
│   ├── architecture-zh.{yaml,svg,png}# 中文純向量 UML 架構圖（actflow v1.1.0）
│   └── architecture-en.{yaml,svg,png}# 英文純向量 UML 架構圖（actflow v1.1.0）
├── reference/
│   └── wt-internals.md               # Windows Terminal 陷阱與 Win32 PEB 實作細節
├── evals/
│   ├── evals.json                    # 行為與正負觸發評測題庫
│   └── eval-record.json              # 實測對照紀錄（Baseline vs. Candidate）
├── src/
│   ├── go.mod / go.sum               # Go 1.24 模組定義（僅依賴 golang.org/x/sys）
│   ├── main.go / main_test.go        # CLI 進入點與整合測試
│   └── internal/rc/                  # 核心解析、進程樹、環境淨化、transcript 與 Win32 後端
└── .github/workflows/
    ├── ci.yml                        # Ubuntu + Windows race 測試與 4 平台編譯驗證
    └── release.yml                   # Tag 觸發自動編譯 4 平台執行檔與 SHA256 checksums
```

---

## 安裝

### 方式一：從 GitHub Releases 下載預編譯執行檔並放入 `PATH`

前往 [Releases 頁面](https://github.com/AcaiHi/using-rc/releases) 下載 `rcctl-<tag>-windows-amd64.exe`（附 `checksums.txt` 驗證），重新命名為 `rcctl.exe` 並放至任一已加入 `PATH` 的目錄（例如 `%USERPROFILE%\bin` 或 `~/.local/bin`）即可直接以 `rcctl` 呼叫。

### 方式二：從原始碼自行編譯並安裝到 `PATH`（需 Go 1.24+）

```powershell
git clone https://github.com/AcaiHi/using-rc.git
cd using-rc/src
# 直接安裝至 GOPATH/bin（確認 $(go env GOPATH)\bin 已加入 PATH）
go build -ldflags "-s -w -X main.version=v1.0.1" -o "$(go env GOPATH)\bin\rcctl.exe" .
rcctl doctor
```

### 作為 Agent Skill 安裝

將本專案目錄放入你的 Agent 技能目錄，確認 `rcctl` 可於 `PATH` 直接執行，對話時直接用自然語言請 Agent 開啟、盤點或關閉 RC 即可。

---

## 授權

本專案採用 [MIT License](LICENSE) 授權。
