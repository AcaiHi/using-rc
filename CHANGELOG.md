# Changelog

本檔案記錄 `using-rc` 從早期 3 支 PowerShell + WMI 腳本，一路依真實現場取證演進為零依賴純 Go Win32 CLI（`rcctl`）的完整歷程與關鍵架構取捨。

---

## [1.0.1] - 2026-12-14

### Changed
- **接入共用衛生閘門（`AcaiHi/skill-ci`）**：於 `.github/workflows/ci.yml` 新增 `hygiene` job 執行 `AcaiHi/skill-ci/.github/workflows/skill-hygiene.yml@v1`（#9）。
- **跨平台可攜 `PATH` 命令契約**：改寫 `SKILL.md`、`README.md` 與 `README.en.md`，移除硬編碼技能目錄與 PowerShell `& $EXE` 探測樣板，改以直接呼叫 `rcctl` 為標準並補齊安裝至 `PATH` 指南；移除對未開源私有技能名稱之引用，改以能力語意表述邊界。
- **測試與原始碼衛生清理**：將單元測試中的本機絕對路徑改為 `t.TempDir()` 或中性佔位路徑，並僅於讀取 Claude Code session 目錄的引擎適配行標註 `skill-lint:allow:no-hardcoded-engine-dir`。

---

## [1.0.0] - 2026-12-11

### 架構重構：PowerShell 腳本 → 純 Go Win32 CLI（`rcctl`）（#3, #4）

#### 重構動機與架構取捨
- **為什麼完全淘汰 PowerShell + WMI**：
  1. **啟動與查詢延遲**：舊版 3 支 `.ps1` 腳本每次呼叫都需啟動 `pwsh.exe` 並透過 `Get-CimInstance Win32_Process` 向 WMI 請求全機進程，單次盤點動輒耗時 0.8–2 秒。改用純 Go 搭配 Win32 `CreateToolhelp32Snapshot` + `NtQueryInformationProcess` + `ReadProcessMemory` 讀取遠端 PEB 命令列後，1,000 個進程掃描降至 **37 us/op**，零外部直譯器與 WMI 開銷。
  2. **跨 Shell 路徑與引號炸彈**：PowerShell `-File` 不會展開 `~`（曾在 2026-11-24 實爆），且傳遞外部參數時依是否含空白動態決定是否加雙引號，導致舊腳本在無空白名稱上連續 3 次假失敗回傳 exit 5。改為單一編譯執行檔 `rcctl.exe` 後徹底消滅直譯器引號轉義差異。
  3. **可測試性與跨平台 CI**：透過 `Backend` 介面把核心解析、進程樹走訪、環境變數過濾與 transcript 掃描完全解耦，於 `platform_windows.go` 實作原生 Win32 後端、於 `platform_other.go` 提供非 Windows 優雅降級，使 Ubuntu + Windows 雙平台皆能執行 `go test -race` 與 4 平台 Cross-Compile。
- **刻意保留的外部依賴邊界**：
  - `rcctl open` 啟動新頁籤內層仍使用 `wt.exe` 呼叫 `pwsh -NoLogo -Command "claude ... ; exit 0"`，確保與使用者既有的 Windows Terminal 設定檔與 `closeOnExit=graceful` 優雅關頁籤行為 100% 一致。
  - 隔離桌面（exit 8）堅持**不繞過 Windows Desktop 安全邊界**，僅做毫秒級偵測並輸出可貼入前景終端的安全命令。

### 新增功能
- 單一純 Go CLI `rcctl`，涵蓋 `open`、`list`、`close`、`doctor`、`version` 五大子命令，全面支援 `--json` 輸出與 `-ldflags` 版本資訊注入（#3, #4）。
- **互動式桌面預檢（Exit 8 Fail-Fast）**：啟動 `wt.exe` 前以 `GetProcessWindowStation` / `GetThreadDesktop` / `EnumWindows` 檢查是否位於 `WinSta0\Default`，避免於隔離沙盒桌面空等 20 秒。
- **Windows Store AppExecutionAlias 探測**：當 `PATH` 省略 `%LOCALAPPDATA%\Microsoft\WindowsApps` 時自動 fallback 定位 `wt.exe`。
- **原生 `--auto-resume`**：自動掃描 `~/.claude/projects/<encoded-dir>/*.jsonl`，排除空檔與純系統檔，找回最新含 `"type":"user"` 的對話 GUID。

### 測試與效能基準（#5, #6）
- 新增 `parse_test.go`、`tree_test.go`、`env_test.go`、`transcript_test.go`、`ops_test.go`、`platform_windows_test.go`、`platform_other_test.go`、`main_test.go` 與 `bench_test.go`。
- 總語句覆蓋率達 **86.3%**（`src` 94.3%、`internal/rc` 84.1%），`go test -race` 於 Ubuntu 與 Windows CI 全綠通過。

### 文件、視覺圖表與評測資產（#7, #8）
- 將 Windows Terminal 底層陷阱與 Win32 PEB 細節抽離至 `reference/wt-internals.md`，精煉 `SKILL.md` 並明確排除 Antigravity（`agy --remote-control`）斷線排查。
- 以 `actflow v1.1.0 --theme clean --strict-uml`（0 errors, 0 warnings）繪製中英文雙版 2x 純向量流程圖 `docs/diagrams/architecture-{zh,en}.{yaml,svg,png}`。
- 完成對稱雙語 `README.md` 與 `README.en.md`、徹底去敏之 `evals/evals.json` 與 `evals/eval-record.json`。

---

## [0.2.0] - 2026-12-11

### 修復（#1, #2）
- 修復 `scripts/open-rc.ps1` 第 85 行寫死比對含雙引號 `--remote-control "$Name"` 導致無空白 RC 名稱 100% 假失敗回傳 exit 5 的缺陷，改以正則同時支援雙引號、單引號與無引號格式，並禁止 `-Name` 包含雙引號。
- 修復 `SKILL.md` 以 `pwsh -NoProfile -File ~/.claude/...` 呼叫時 PowerShell 不展開 `~` 導致立即報錯的問題，改用 `"$HOME/.claude/..."`。
- 修復 `scripts/close-rc.ps1` 寫死兩層父進程（`claude <- pwsh <- WindowsTerminal`）的脆弱假設，改為向上走訪 8 層祖先鏈以相容 `OpenConsole.exe` / `conhost.exe` 中介層。

---

## [0.1.0] - 2026-11-18

### 初始版本
- 建立去敏後的 Windows Terminal Remote Control 管理技能與 3 支 PowerShell 腳本（`open-rc.ps1`、`list-rc.ps1`、`close-rc.ps1`），解決以下現場痛點：
  - 避免背景 shell 內的 `claude remote-control` 被低記憶體回收機制殺成 `killed`。
  - 清除繼承的暫態 `CLAUDE*`、`NO_COLOR`、`FORCE_COLOR`、`TERM`、`COLORTERM`、`WT_*` 環境變數，防止子 session 誤認與單色輸出。
  - 以 `claude -n '<Name>' --remote-control '<Name>' ; exit 0` 同步頁籤標題並在 `close-rc.ps1` 只停 `claude.exe` 讓頁籤自動關閉。
  - 支援 `-Resume <GUID>` 接續舊對話與 2048 MB 記憶體保護門檻。
- 建立 MIT 授權、`.gitignore` 與基礎 CI/Release 工作流。
