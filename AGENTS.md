# 项目级指令 —— D:\WT_Tactical_Map

## WT_Tactical_Map 本地构建与重启约定

`WT_Tactical_Map.exe` 通过根目录的 `app.manifest` + `resource_windows_amd64.syso` 嵌入了 UAC 管理员清单（`requireAdministrator`），每次标准 `go build` 会自动继承该清单。请勿删除 `app.manifest` 或 `resource_windows_amd64.syso`，且勿在根目录放置第二个 `.syso` 文件。

推荐直接使用一键脚本完成编译与提权重启（支持旧进程已是管理员权限时的单次 UAC 替换）：

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File D:\WT_Tactical_Map\scripts\rebuild_and_restart.ps1
```

若手动执行三步，请按以下流程：

1. **强制结束旧进程**：
   ```powershell
   taskkill /F /IM WT_Tactical_Map.exe
   ```
   （若进程不存在则忽略报错；若旧进程已是管理员权限导致拒绝访问，请改用上面的 `rebuild_and_restart.ps1`）
2. **覆盖编译新程序**：
   在 `D:\WT_Tactical_Map` 目录下执行（若改动了 `app.manifest` / `build\versioninfo.json` / `build\app.ico`，先在 `build\` 目录重跑 `goversioninfo -64 -o ..\resource_windows_amd64.syso versioninfo.json`）：
   ```powershell
   D:\go\bin\go.exe build -trimpath -buildvcs=false -o WT_Tactical_Map.exe .
   ```
3. **提权后台拉起新程序**：
   由于已嵌入 `requireAdministrator`，普通权限终端直接调用会触发 `elevation required`，必须通过 `-Verb RunAs` 触发 UAC 拉起：
   ```powershell
   Start-Process -FilePath 'D:\WT_Tactical_Map\WT_Tactical_Map.exe' -WorkingDirectory 'D:\WT_Tactical_Map' -Verb RunAs
   ```
   （`WT_Tactical_Map.exe` 属于用户本地测试常驻服务，拉起后保留运行，任务结束时**不要**关闭。）
