# Auto Dark Mode（自动深色模式）

一个轻量级 Windows 应用：按固定时间或按你所在位置的真实日出/日落，自动在**深色 / 浅色模式**之间切换系统主题。任务栏、开始菜单、资源管理器与大多数应用会随之切换。基于 **Go + Wails v2** 与纯 **JS/CSS** 前端；唯一运行时依赖是 Windows 10/11 自带的 WebView2 运行时。

## 快速上手

1. 运行 `autodark.exe`（便携版）或 `autodark-amd64-installer.exe`（用户级安装，**无管理员弹窗**，默认装到 `%LOCALAPPDATA%\Programs\Auto Dark Mode`）。
2. 保持顶部 **自动切换** 开启。**位置** 选自动（先 Windows 定位，再 IP）、手动坐标或城市；**计划** 选日出/日落或固定时间。改动自动保存。
3. 需要临时覆盖：**通用 → 主题覆盖**（会一直保持到你选回*跟随计划*），或用托盘菜单的强制深色/浅色/自动。关窗口只是收起到托盘，真正退出用托盘“退出”。
4. 开启“自动检查更新”时，启动后会检查一次、此后每 6 小时一次；“关于”卡片里也有手动的 **检查更新** 按钮。

English quick start and full details: [`README.md`](README.md)。

## 功能特性

- **系统级切换** — 改写 `HKCU\Software\Microsoft\Windows\CurrentVersion\Themes\Personalize` 下的 `AppsUseLightTheme` / `SystemUsesLightTheme` 并通知 Shell，任务栏、开始菜单、资源管理器与大多数应用即时跟随。
- **两种计划** — *日出 / 日落*（按坐标计算每日时间，正确处理夏令时与极昼/极夜）或 *固定时间*（深色从某刻持续到另一刻）。
- **位置解析** — 自动（Windows 定位，失败回退 IP）、手动经纬度，或内置可搜索城市表。自动定位有节流与缓存；单次大幅跳变会被拒收，需第二次一致读数才采纳。
- **尊重外部手动更改** — 自动切换开启时，如果本应用之外的操作（如 Windows 设置、其他工具）改了系统主题，应用会**暂停自动切换直到下一个计划边界**并显示该状态，而不是立刻把你的选择写回去；到边界后自动恢复（显式修改设置/恢复也会解除暂停）。
- **系统托盘** — 打开设置 / 已启用 / 强制深色 / 强制浅色 / 自动 / 退出。再次运行 exe 会把已收起或最小化的设置窗口唤到前台。
- **开机自启**（可选）、**关闭时最小化到托盘**（默认开启）以及从托盘和更新器真正退出的路径。
- **中英双语** — 默认跟随系统语言，可手动覆盖；覆盖设置界面、托盘菜单与状态消息。
- **液态玻璃界面** — Windows 11 上的无边框 Acrylic 窗口，克制的半透明卡片、随当前时刻推进的日/月弧线，并实时显示“自动 / 手动覆盖 / 已暂停”。没有 Acrylic 时（Windows 10、透明效果关闭、远程会话、高对比模式、节电模式）自动降级为不透明渐变。
- **带校验的自动更新** — 查询 GitHub 最新 Release，只从 HTTPS GitHub 主机下载与当前架构精确匹配的安装包，校验大小与 SHA-256 摘要，随后静默地用户级安装并重启。详见下文“自动更新”。
- **可打开的诊断日志** — 轮转的 app.log 记录唤醒、主题写入、广播、翻转、像素门禁决策与更新步骤；“关于”卡片有“打开日志目录”。

## 安装

两种发布形式：

- **便携版**：`autodark.exe`，复制到任意位置即可运行。不安装任何东西、不建开始菜单/卸载项；首次运行会在 `%APPDATA%\AutoDarkMode` 创建配置与日志。
- **安装版（NSIS）**：`autodark-amd64-installer.exe`，**用户级安装、不弹管理员（UAC）授权**。默认装到 `%LOCALAPPDATA%\Programs\Auto Dark Mode`，创建开始菜单与桌面快捷方式，缺失时检查/安装 WebView2 运行时，并提供卸载程序。启动时可选择安装界面语言（English / 简体中文；卸载程序沿用上次选择）。检测到应用正在运行时会先征询是否结束它。

**从旧版升级。** v2.0.0–v2.0.5 的安装器没有把安装目录写进卸载键；v2.0.6 会从 `DisplayIcon` 恢复旧目录并继续沿用，安装后写入 `InstallLocation` 供以后使用。**v1.3.0 及更早版本是机器级安装（Program Files）**，v2.0.0+ 是用户级安装且不会移除那份旧副本；若两者并存，请先在 *设置 → 应用* 卸载旧条目。卸载会删除程序文件、快捷方式与开机自启项，但保留 `%APPDATA%\AutoDarkMode` 下的配置与日志（如需清除请手动删除该目录）。

## 自动更新

“自动检查更新”可在通用设置里关闭；关闭后，“关于”卡片里的 **检查更新** 仍可手动使用。开启时启动约 10 秒后检查一次，此后每 6 小时一次；自动检查失败保持静默。

- 应用查询 GitHub 最新 Release，只接受名为 `autodark-<架构>-installer.exe` 的资产（Windows x64 为 `autodark-amd64-installer.exe`），且只从 HTTPS 的 GitHub 主机下载（`github.com`、`api.github.com`、`objects.githubusercontent.com`、`release-assets.githubusercontent.com`）；每一次重定向都按同一白名单检查。
- 安装前，下载文件必须同时匹配 GitHub Release API 给出的**大小**与 **SHA-256 摘要**：下载过程中校验一次，真正启动安装器前再完整复验一次。资产没有可用 `sha256` 摘要的版本会被**拒绝自动更新**（界面会提示改从发布页手动下载）。
- 二进制**没有 Authenticode 代码签名**。应用内更新的信任链是 GitHub 的 HTTPS 传输 + GitHub Release API 返回的摘要；完整信任模型见 [`docs/PRIVACY.md`](docs/PRIVACY.md)。
- 安装器由更新助手脚本启动后以静默参数（`/S`）在默认用户级模式运行，随后应用退出（绕过“关闭到托盘”）。助手把安装器退出码写入 `%TEMP%\autodark-update.result`，日志在 `%TEMP%\autodark-update.log`；下次启动时应用读取该结果并提示安装失败。更新下载器不使用 Windows 系统代理/PAC 设置（仅遵循 Go HTTP 客户端的标准 `HTTP(S)_PROXY` 环境变量）。
- **便携版执行自动更新后会变成用户级安装版**：更新器运行 NSIS 安装包，新版本落在 `%LOCALAPPDATA%\Programs\Auto Dark Mode`，并优先通过开始菜单快捷方式（否则默认路径的 exe）启动；原便携版文件不会被删除。
- 发布流水线的已知限制（v2.0.6 未改）：推送到 `main` 后由 CI 创建/更新与 `version.go` 版本对应的 Release；同版本重跑会用 `--clobber` 覆盖资产，自动生成的 Release 说明仍写“per-machine install”（实际安装器是用户级）。详见 [`docs/DESIGN.md`](docs/DESIGN.md) §8。

## 隐私

- **无遥测、无账号、无云同步。** 配置与日志留在 `%APPDATA%\AutoDarkMode`；诊断日志包含解析出的经纬度（供排障）、可执行文件路径与 Windows 主题状态。你可以打开、检查、删除它；把位置来源改为手动/城市可避免定位网络请求。详情见 [`docs/PRIVACY.md`](docs/PRIVACY.md)。
- **网络访问**：Windows 定位 API（经由 Windows，首次使用可能弹权限）、`http://ip-api.com`（IP 定位回退，明文 HTTP，会发送你的公网 IP；失败时尝试 `https://ipinfo.io`）、以及 GitHub（`api.github.com` / `github.com` 与资产 CDN）用于检查与下载更新。应用不发起其他网络连接。手动坐标/城市无需网络。
- 日出日落使用 NOAA 太阳算法；已用纽约的已知值校验（见 `solar_test.go`）。

## 配置与日志

- 配置：`%APPDATA%\AutoDarkMode\config.json`（原子写入；无法读取的配置会被备份而不是静默覆盖——见 DESIGN §6）。
- 位置缓存：`%APPDATA%\AutoDarkMode\location_cache.json`。
- 日志：`%APPDATA%\AutoDarkMode\app.log`（达 1MB 时轮转；保留 `app.log` 与 `.1`、`.2` 共 3 个文件）与 `startup.log`；“关于”卡片的“打开日志目录”会打开该目录。完整事件目录、健康唤醒基准线与“症状→签名”排查手册见 [`docs/LOGGING.md`](docs/LOGGING.md)；睡眠唤醒后任务栏问题再现时请先读它。
- 托盘与自启：开机自启写入 `HKCU\Software\Microsoft\Windows\CurrentVersion\Run\AutoDarkMode`（默认安装路径含空格，因此写入时带引号）。安装器语言与卸载信息位于 `HKCU\Software\AutoDarkMode` 以及 `HKCU\Software\Microsoft\Windows\CurrentVersion\Uninstall`。

## 已知限制

- 定位依赖 Windows 位置权限与设备；失败会回退 IP，离线且无缓存位置/日出数据时，自动模式算不出计划——应用会提示改用手动或城市。
- IP 定位需要网络且只到城市级精度。城市表是内置静态数据（约 190 个主要城市，中英文名）。
- 太阳弧线与计划按所选位置的当地太阳日计算；太阳日跨越本机午夜的位置已处理，但显示时间仍是 Windows 本地时钟。
- Acrylic 透明需要 Windows 11 且透明效果开启，并在远程会话、高对比模式或节电模式下停用（**启动时采样一次**；运行中更改这些设置需重启应用才会重新判定）。降级说明见 DESIGN §4。
- 应用内更新不支持 Windows 系统代理/PAC，二进制没有 Authenticode 签名；没有发布 SHA-256 资产摘要的 Release 无法在应用内更新。更新行中来自后端的部分错误文本（摘要/资产校验、下载与安装器失败）目前仍为中文硬编码；界面标签与状态已双语（见 DESIGN §4.10）。

“睡眠唤醒后任务栏卡深”的历史根因复盘已移至 [`docs/POSTMORTEM.md`](docs/POSTMORTEM.md)。截至 v2.0.6 的修复项见 [`docs/VERSIONING.md`](docs/VERSIONING.md) §5。

## 文档

| 文档 | 内容 |
|---|---|
| [`docs/DESIGN.md`](docs/DESIGN.md) | 架构、主题状态机/可靠性、更新器、UI 设计系统、使用说明、配置字段、构建发布与已知限制 |
| [`docs/PRIVACY.md`](docs/PRIVACY.md) | 数据、网络端点、日志、更新信任模型 |
| [`docs/LOGGING.md`](docs/LOGGING.md) | 诊断日志事件与排查手册 |
| [`docs/VERSIONING.md`](docs/VERSIONING.md) | SemVer 规则、同步位置清单、版本历史 |
| [`docs/POSTMORTEM.md`](docs/POSTMORTEM.md) | 睡眠唤醒任务栏卡深的历史复盘 |
| [`README.md`](README.md) | 英文 README（与本文件逐节对应） |

## 构建与发布（开发者）

版本号遵循 SemVer。**每次产出新 exe 前必须先升位**：运行 `build\bump-version.ps1 -Patch|-Minor|-Major`（至少 `-Patch`）。脚本是事务式的，同步 `version.go`、`wails.json`、`frontend/package.json`、`frontend/package-lock.json`、`docs/DESIGN.md` 首部版本行，以及（软目标）`wails_tools.nsh` 与已废弃的 `build/windows/versioninfo.json`；它**不会**自动改历史表——请自行在 VERSIONING §5 追加一行。exe 版本资源由 Wails 经 `wails.json → build/windows/info.json`（模板）生成；**不要**在仓库根再放第二个 `.syso`。

```bash
wails build            # 便携版单 exe -> build/bin/autodark.exe
wails build -nsis      # NSIS 安装包 -> build/bin/autodark-amd64-installer.exe
build.bat              # 便携版 + 安装包
build.bat portable     # 仅便携版
build.bat installer    # 仅安装包
wails dev              # 开发热重载（dev 构建；更新测试钩子关闭）
go test ./... -count=1 # Go 测试
```

CI（`.github/workflows/build-and-release.yml`）运行 vet + 测试、构建两种产物、上传 artifact，并创建/更新与 `version.go` 版本对应的 GitHub Release。v2.0.6 未改动它；其已知限制与手工发布说明见 DESIGN §8。
