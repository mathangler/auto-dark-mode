# 数据、隐私与安全（Auto Dark Mode）

> 适用版本：v2.0.6。本文说明 Auto Dark Mode 在本机保存什么、联网做什么、更新包如何被信任。
> 相关文档：[`DESIGN.md`](DESIGN.md)（架构与机制）、[`LOGGING.md`](LOGGING.md)（日志事件）、
> [`VERSIONING.md`](VERSIONING.md)（版本历史）。

## 一句话总结

- **没有遥测、没有账号、没有云同步、没有崩溃上报、没有广告。** 设置窗口只加载随程序嵌入的本地资源，
  不嵌入网页分析、不加载远程字体/CDN，也不使用浏览器 Cookie。
- 应用唯一的联网场景是：**定位回退**（IP 归属地）与 **检查/下载 GitHub 更新**；此外只有你点击
  “GitHub 仓库 / 发布页”时，用系统默认浏览器打开对应网页。
- 位置、主题状态与更新日志都保存在本机 `%APPDATA%\AutoDarkMode` 及 `%TEMP%`；**诊断日志包含解析出的
  经纬度**，便于排障。你可以随时打开该目录查看或删除日志（设置窗口“关于”卡片 →“打开日志目录”）。

## 本机文件与注册表

### `%APPDATA%\AutoDarkMode`

| 文件 | 用途 | 内容要点 |
|---|---|---|
| `config.json` | 用户设置 | 模式（solar/fixed）、固定时间、位置来源、手动经纬度、城市、启用开关、手动主题覆盖、语言、开机自启、关闭时收起托盘、自动检查更新。内容即 `DESIGN.md` §6 的字段；不含账号或标识符。 |
| `location_cache.json` | 自动定位的磁盘缓存 | 解析出的经纬度、来源与缓存时间戳，用于启动时秒读，避免每次冷启动都等待定位。手动/城市模式下不使用该缓存。 |
| `app.log`、`app.log.1`、`app.log.2` | 轮转诊断日志（达 1 MB 时轮转；保留当前文件与 `.1`、`.2` 共 3 个文件） | 事件行见下；**包含经纬度、可执行文件路径、Windows 主题注册表值的暗/亮快照、模式/开关/手动主题、错误文本与更新器步骤**。 |
| `startup.log` | 启动/退出/单实例拦截的简短记录 | 启动时间、exe 路径、单实例与退出信息（秒级时间戳；另一套小日志）。 |
| `auto_pause.json` | 外部手动改主题后的自动切换暂停状态（仅暂停时存在） | `since`/`until`/`plan`：RFC3339Nano 时间串与计划指纹（计划设置拼接的字符串，不含公网 IP）；`until` 为零值时间 `0001-01-01T00:00:00Z` 表示暂停到显式恢复；到期或清除后删除。 |
| `config.json.bak` | 仅在 `config.json` 解析/校验失败时生成的逐字节备份（原文件保留） | 损坏配置的副本（可能含原设置中的手动经纬度等）；不会自动删除，修复/重置后可在退出应用时手动删除。 |

配置与日志都是普通 UTF-8 文本；配置的原子写临时文件与损坏备份也在同一目录（备份文件名见 DESIGN §6）。
**卸载程序不会删除 `%APPDATA%\AutoDarkMode`**（配置、缓存、日志会保留），需要清除时请先退出应用再手动删除
整个文件夹。

### 诊断日志里有哪些位置信息

- `location:` 事件记录定位来源（`gps`/`ip`/`manual`/`city`）与解析结果的**经纬度数值**，以及错误文本；
  定位缓存加载、坐标跳变被拒收/确认等事件同样带坐标。
- 主题链路事件记录 `apps=`/`system=` 的暗/亮快照（不是像素或截图）、广播/定向投递计数与像素门禁的
  亮度中位数；`ui:` 记录 Acrylic 降级的环境布尔值（透明开关、远程会话、高对比、节电）与 backdrop 类型。
- 更新事件记录版本号、资产名、摘要、大小与安装步骤（`update:`）；临时下载路径含当前用户名所在的
  `%TEMP%` 路径。这些内容不会写到 GitHub 或任何第三方；只有你主动把日志发给别人时才会离开本机。
- 上述精度（小数位数）以当前代码为准：v2.0.6 起 `app.log` 的坐标日志只保留 **2 位小数**（约 1km，旧版为 5 位）；
  足以判断“定位大体是否正确、是否出现在错误时区/大陆”，但不精确到住址。分享日志前仍请先检查并遮盖经纬度、
  用户名路径等个人信息。

### 开机自启与安装相关注册表

- `HKCU\Software\Microsoft\Windows\CurrentVersion\Run\AutoDarkMode`：开机自启命令（带引号的当前 exe 路径）；
  关闭自启或卸载时删除。开发构建不会写这个值。
- 主题切换写入 `HKCU\Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`（`AppsUseLightTheme`、
  `SystemUsesLightTheme`、`SystemUseLightTheme`）——这是应用的核心功能；卸载时不会还原系统主题，主题保持卸载前的状态。
- 安装程序（仅安装版）在 `HKCU\Software\AutoDarkMode` 保存安装器语言选择；在
  `HKCU\Software\Microsoft\Windows\CurrentVersion\Uninstall` 的用户级卸载键保存安装目录、快捷方式/卸载信息等。
  安装是**用户级**的，默认目录 `%LOCALAPPDATA%\Programs\Auto Dark Mode`，**不会请求管理员权限**，不写入
  `Program Files`、`HKLM` 或系统级服务/计划任务。

### `%TEMP%` 中的更新临时文件

- 下载目录：`%TEMP%\AutoDarkModeUpdate-<随机>`（每次下载新建，位于当前用户 TEMP 下）；安装包固定命名为
  `autodark-<架构>-installer.exe`（x64 为 `autodark-amd64-installer.exe`），同目录有纯 ASCII 的
  `autodark-update.cmd` 助手脚本。
- `%TEMP%\autodark-update.log`：更新助手日志（开始、安装器退出码、失败记录）。`%TEMP%\autodark-update.result`：
  安装器退出码标记，供下次启动时由应用读取；安装成功后，安装包会被删除、退出码标记被读取后删除，助手脚本总是
  自删，空的 `AutoDarkModeUpdate-*` 目录可能留下。安装失败时安装包与日志会留在 `%TEMP%`，可在退出应用后手动
  删除 `AutoDarkModeUpdate-*` 目录和这两个文件。

## 网络访问

应用不发起除以下之外的网络连接；各自只在对应功能被使用时发生：

| 目的 | 端点 | 何时发生 | 发送/接收什么 |
|---|---|---|---|
| Windows 定位（自动位置的首选） | Windows Location API（通过 PowerShell 调用，无窗口） | 位置为“自动”、启动或手动“立即探测”、成功缓存超过 6 小时的后台刷新、失败后每 10 分钟重试 | 由 Windows 定位服务返回经纬度；应用本身不直接连接网络。Windows 可能按系统“位置隐私”设置使用其定位提供方，首次会弹系统授权；可在 Windows 设置里关闭。 |
| IP 归属地回退（主） | `http://ip-api.com/json/?fields=status,lat,lon,city` | GPS/Windows 定位失败或不可用时 | **明文 HTTP**；请求只带公网 IP 与上述字段参数，无账号/密钥。返回纬度、经度与城市名。 |
| IP 归属地回退（备） | `https://ipinfo.io/json` | ip-api.com 失败时 | HTTPS；返回 IP 归属的经纬度/城市（`loc` 等 JSON 字段）。 |
| 更新检查 | `https://api.github.com/repos/mathangler/auto-dark-mode/releases/latest`（用户点击发布页时由浏览器打开 `github.com` 对应页面） | “自动检查更新”开启时启动约 10 秒后及每 6 小时；或用户点击“检查更新” | HTTPS GET；请求带 `User-Agent: AutoDarkMode/<版本>` 与 `Accept: application/vnd.github+json`。返回最新 Release 的版本号、说明与资产列表（含每个资产的 `size` 与 `digest`）。 |
| 更新下载 | `https://github.com/...` 下载地址、`https://api.github.com/.../releases/assets/<id>` 回退地址，及其重定向到的 `objects.githubusercontent.com` / `release-assets.githubusercontent.com` | 用户点击“下载并更新/下载并安装” | HTTPS GET；同样带 `User-Agent: AutoDarkMode/<版本>`。只接受上述四个主机（及各自 HTTPS 默认端口、无 userinfo）；每一次重定向都按同一规则检查，最多 5 跳。 |

- 位置来源选“手动”或“城市”时**不会**发起定位网络请求；关闭“自动检查更新”且不点手动检查时不会访问 GitHub
  （但已开始的下载属于用户发起的操作）。
- `ip-api.com` 使用是非商业的免费端点；本项目不能控制其日志或隐私政策。对隐私敏感的用户建议使用手动坐标/城市。
  回退方案的明文 HTTP 只影响“你的公网 IP 被该服务及其网络路径看到”，不发送设备标识或坐标以外的数据；应用不记录
  你的公网 IP 到自己的日志。
- Windows 系统代理/PAC 设置目前**不用于**更新下载（Go 的 HTTP 客户端只遵循标准 `HTTP(S)_PROXY` 环境变量）；
  定位请求同理。如果你的网络要求显式代理才能联网，自动更新会报网络错误，可改从 Release 页面用浏览器手动下载。

## 应用内更新的信任模型

1. **来源**：Release 元数据只能来自 `https://api.github.com` 的固定仓库端点；安装包下载地址与每一次重定向必须
   命中 `github.com`、`api.github.com`、`objects.githubusercontent.com`、`release-assets.githubusercontent.com`
   的 HTTPS URL（拒绝其他主机、非默认端口与带 userinfo 的 URL，最多 5 跳）。`autodark_dev` 开发构建可用环境变量
   放宽到本地测试服务器——**发布构建不含这些钩子**。
2. **资产选择**：只接受与当前运行架构精确匹配的 `autodark-<GOARCH>-installer.exe`（x64 → `autodark-amd64-installer.exe`）。
   不会回退到“任意 .exe”；版本更新但缺少对应资产时界面报错，不下载。
3. **完整性**：必须使用 GitHub Release API 的 `assets[].digest`（`sha256:<64 位十六进制>`，也接受裸 64 位 hex）
   与 `size` 作为期望值——在下载流中边下边校验，真正启动安装器前再从磁盘整文件复验一次。**缺少可用摘要、算法不是
   sha256 或格式不对时拒绝提供下载（fail-closed）**，并提示用户从 Release 页面手动下载。下载器不会跨版本复用
   摘要，也不会用自己计算的摘要反过来信任文件。
4. **无 Authenticode 签名**：本项目没有代码签名证书，exe 与安装包都没有 Authenticode 签名。因此应用内更新的信任
   根是 **GitHub 的 HTTPS 传输 + GitHub Release API 返回的摘要**（由 GitHub 在存储资产时生成/提供）。如果你不信任
   这一模型，请关闭自动更新并从本仓库 Releases 页面手动下载、自行校验。
5. **安装**：安装器以静默参数 `/S` 在用户级模式运行（不弹 UAC），由 `%TEMP%` 中唯一目录内的纯 ASCII 助手脚本
   启动；脚本只含 `%~dp0`/环境变量（兼容中文用户名/中文 `%TEMP%` 路径），不内嵌绝对路径，并在安装器退出后把
   退出码写入 `%TEMP%\autodark-update.result`。安装器复用旧安装目录（从 `DisplayIcon` 迁移 v2.0.0–v2.0.5 的目录；
   v2.0.6 起写回 `InstallLocation`），并只删除自己安装的文件。安装器运行前应用会退出（绕过“关闭到托盘”）。
6. **失败**：校验失败/文件被替换/助手或安装器启动失败时，界面显示错误并删除已下载的更新文件；安装器非 0 退出时，
   下次启动约 10 秒后读取结果标记并显示“上次更新安装未成功（安装器退出码 N）…”，此时仍可手动重试或从发布页下载。
   自动检查失败保持静默、不会反复打扰。

**已知边界**：没有 Windows 系统代理/PAC 支持；没有 Authenticode；没有增量更新或回滚（安装失败时旧版本仍在，
但若安装器部分写入导致 exe 被替换失败，需要重新运行旧版/从 Release 重装）；GitHub Release 的资产若被同一账号
重新上传，摘要会随之变化——信任的是 GitHub API 当次返回的摘要，不提供跨时间/跨版本的持久签名。

## 遥测与第三方

- 本应用**不包含**任何遥测 SDK、统计、崩溃收集、广告、账号体系或自动上传日志的功能；没有安装标识符、设备指纹或
  使用时长上报。错误只写入本机 `app.log` / `startup.log`。
- 第三方服务只在你使用对应功能时收到上述请求：GitHub（更新）、ip-api.com / ipinfo.io（IP 定位，仅自动模式回退时）、
  Windows 定位（由操作系统处理）。各服务的日志与隐私政策由它们各自负责。
- 设置窗口“关于”里的“GitHub 仓库 / 发布页”按钮只调用系统默认浏览器打开固定 URL，不会在应用内嵌网页浏览。

## 你的控制与清理

| 目的 | 做法 |
|---|---|
| 不联网定位 | 位置选“手动”或“城市”（或退出应用）；自动模式下可关闭 Windows 定位权限，应用会回退 IP，此时仍会访问 ip-api/ipinfo。 |
| 不自动联网检查更新 | 关闭“自动检查更新”；需要时再点“检查更新”。 |
| 清除位置记录 | 退出应用后删除 `%APPDATA%\AutoDarkMode\app.log*`、`startup.log`、`location_cache.json`（日志下一次启动会重新创建；缓存会按需重算）。 |
| 重置全部设置 | 退出应用后删除 `%APPDATA%\AutoDarkMode\config.json`（损坏的配置会备份为 `.bak`，见 DESIGN §6）。 |
| 彻底卸载 | 设置 → 应用 → 卸载 Auto Dark Mode；然后手动删除 `%APPDATA%\AutoDarkMode`（卸载器保留它）与残留的 `%TEMP%\AutoDarkModeUpdate-*`。 |
| 检查日志内容 | “关于” →“打开日志目录”，用记事本查看；分享前遮盖经纬度与用户名路径。 |

## 安全与隐私问题反馈

本仓库没有专门的安全邮箱或漏洞赏金计划。发现隐私/安全问题时，请通过项目 GitHub 仓库的 Issues 联系维护者，
并避免在公开 issue 中粘贴未脱敏的日志（其中可能含精确坐标与本机用户名路径）。
