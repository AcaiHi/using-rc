# Windows Terminal 與 Win32 實作細節（`wt-internals`）

本文件收納 `rcctl` 背後處理的 Windows Terminal 行為陷阱與 Win32 API 設計，供維護者或二次開發參考；日常執行 `rcctl` 時無須載入。

## 1. Windows Terminal（`wt.exe`）四大實務陷阱

1. **環境變數繼承污染**：
   - `wt.exe` 開新頁籤時會把呼叫者的環境變數整份帶入新頁籤。
   - 若從既有 Claude Code session 內直接呼叫 `wt`，會帶入 `CLAUDE_CODE_BRIDGE_SESSION_ID`、`CLAUDE_CODE_CHILD_SESSION` 等變數，使新啟動的 `claude` 誤認自己為子 session，進而搶用呼叫者的標題且不正常寫入獨立 transcript。
   - 背景執行中的 session 還會夾帶 `NO_COLOR=1`，導致新頁籤裡的互動介面整片變單色。
   - `rcctl open` 會先查詢 Windows 登錄檔（`HKCU\Environment` 與 `HKLM\SYSTEM\CurrentControlSet\Control\Session Manager\Environment`），僅保留永久設定的變數，其餘暫態 `CLAUDE*`、`NO_COLOR`、`FORCE_COLOR`、`TERM`、`COLORTERM`、`WT_SESSION`、`WT_PROFILE_ID` 一律剝除。
2. **指令分隔符號與引號轉義**：
   - `wt.exe` 將裸分號 `;` 視為子命令分隔符號；參數中若含 `;`、單引號 `'` 或雙引號 `"` 都會破壞傳遞，因此 `rcctl open` 直接以 exit 2 拒絕。
   - 透過 Go `SysProcAttr.CmdLine` 精準傳遞 `\; exit 0`，避免 `wt.exe` 吃掉分號。
3. **優雅關閉頁籤（`closeOnExit=graceful`）**：
   - Windows Terminal 預設僅在頁籤內的 shell 以退出碼 `0` 結束時才自動關閉頁籤；若直接強殺 `pwsh.exe`，會留下「處理結束，代碼為 4294967295」的空頁籤。
   - `rcctl open` 以 `claude ... ; exit 0` 啟動，`rcctl close` 僅終止 `claude.exe` 本身，讓外層 `pwsh` 順著執行 `exit 0` 自動收掉頁籤。
4. **頁籤標題與 `-n` 旗標**：
   - 僅傳 `--remote-control '<Name>'` 只會設定 claude.ai 上的遠端名稱；必須同時加上 `-n '<Name>'`，Windows Terminal 頁籤標題才會同步顯示 RC 名稱。

## 2. 純 Win32 進程樹與遠端 PEB 命令列讀取

舊版 PowerShell 腳本透過 `Get-CimInstance Win32_Process` 呼叫 WMI/CIM 查詢本機所有進程，單次查詢需耗時 0.8–2 秒且需要 PowerShell 7。`rcctl` 改為純 Go + Win32 原生 API：

- **進程枚舉**：`CreateToolhelp32Snapshot(TH32CS_SNAPPROCESS)` 一次取得完整 PID/PPID 拓樸。
- **遠端命令列讀取**：僅針對相關行程（`claude.exe`、`pwsh.exe`、`powershell.exe`、`WindowsTerminal.exe`、`wt.exe`）呼叫 `NtQueryInformationProcess(ProcessBasicInformation)` 取得遠端 `PEB`，並以 `ReadProcessMemory` 讀取 `RTL_USER_PROCESS_PARAMETERS.CommandLine`（64-bit 偏移量：`PEB+0x20` → `Params+0x70`），無須 WMI 或外部子行程。
- **無引號 vs. 有引號名稱解析**：Windows 啟動外部程式時，不含空白的參數（如 `api-refactor`）在 Win32 `CommandLine` 中不會加上雙引號（`--remote-control api-refactor`），含空白才加雙引號（`--remote-control "my-app api"`）。`rcctl` 統一以正則同時匹配雙引號、單引號與無引號三種格式。
- **祖先鏈走訪**：向上走訪最多 8 層父進程，容忍 `OpenConsole.exe` / `conhost.exe` 中介層，並透過 12 層自我祖先集合保證 `rcctl close` 永遠不會誤殺自身所處的 session 樹。

## 3. 非互動式隔離桌面預檢（Exit 8）

當代理程式運行於獨立 Windows Desktop（如沙盒桌面 `exebox-*`）或 Session 0 服務工作站時，`wt.exe -w 0 new-tab` 無法跨桌面連通使用者前景的 `WindowsTerminal.exe`。`rcctl open` 與 `rcctl doctor` 會先以 `GetProcessWindowStation`、`GetThreadDesktop`、`GetUserObjectInformationW` 與 `EnumWindows` 檢查是否位於 `WinSta0\Default` 且可接觸桌面視窗；若處於隔離桌面，毫秒級回傳 **exit 8** 並輸出可直接貼入使用者終端機的安全單行命令，不再靜默空等 20 秒。
