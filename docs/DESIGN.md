# Auto Dark Mode —— 设计、功能与使用文档

> 版本：2.0.6 ｜ 平台：Windows 10/11（x64）｜ 技术栈：Go + Wails v2.15 + Vite / 原生 JS·CSS
> 配套文档：[README](../README.md)（快速上手）、[VERSIONING](VERSIONING.md)（版本规则与历史）、
> [LOGGING](LOGGING.md)（诊断日志与排障）、[PRIVACY](PRIVACY.md)（数据、网络与更新信任模型）、
> [POSTMORTEM](POSTMORTEM.md)（睡眠唤醒任务栏卡深的历史复盘）。

---

## 1. 项目概述

**Auto Dark Mode** 是一个轻量级 Windows 桌面工具，根据时间自动把系统在**深色 / 浅色模式**之间切换：

- 支持**固定时间**计划，或按经纬度计算的**日出/日落**计划（含夏令时、极昼/极夜）；
- 通过改写 Windows 主题注册表并通知 Shell 重绘，让**任务栏、开始菜单、资源管理器与大多数应用**同步切换；
- 提供系统托盘、单实例唤起、设置界面（中英双语、自动保存）、开机自启、关闭收起到托盘；
- 内置**经完整性校验的应用内自动更新**（GitHub Release，SHA-256 + 大小 + 来源白名单）。

**运行时依赖**：WebView2 运行时（Win10/11 通常自带）。**硬件依赖**：无——定位为尽力而为，可回退 IP、手动坐标或内置城市。
**不需要管理员权限**：安装与更新均为用户级；应用只写 `HKCU`。

---

## 2. 技术架构

```
┌────────────────────────── 桌面端（单一可执行文件，前端资源嵌入） ──────────────────────────┐
│  Frontend（Vite 构建 → 静态资源嵌入；Vanilla JS + CSS，无运行时 Node）                       │
│  ├─ index.html：首帧前按 prefers-color-scheme 设定 data-theme，避免闪烁                      │
│  ├─ src/main.js：模板、i18n、状态渲染、自动保存、无障碍、更新器 UI、窗口控制                  │
│  ├─ src/style.css：Liquid Glass 皮肤 + token + forced-colors + reduced-motion                 │
│  └─ 通过 Wails 绑定调用后端；接收 "state" / "locating" / "update:changed" 事件               │
│                                                                                             │
│  Backend（Go / Wails v2）                                                                    │
│  ├─ main.go          入口、Wails 窗口选项、forceExit/appReady、单实例第二层锁、退出请求        │
│  ├─ app.go           状态快照 / 配置绑定 / 30s 调度循环 / 唤醒与暂停 / 定位生命周期            │
│  ├─ scheduler.go     计划判定（fixed/solar）、下一跳边界、下一目标                             │
│  ├─ solar.go         NOAA 日出日落（UTC 绝对时刻 + 本地时区）                                 │
│  ├─ theme.go         注册表写入 + 广播 + 翻转愈合 + 定向投递 + 写锁/代号                       │
│  ├─ watchdog.go      视觉看门狗（真实切换后补戳 + 任务栏像素采样，仅自信失配才翻转）           │
│  ├─ taskbarpix.go    任务栏像素采样（BitBlt 9×3 网格 → 亮度中位数）                          │
│  ├─ location.go      定位链（Windows Location / ip-api / ipinfo / 手动 / 城市表）             │
│  ├─ tray.go          原生 Win32 托盘、菜单、电源事件、TaskbarCreated 恢复、图标守卫            │
│  ├─ backdrop.go      DWM Acrylic 探测与降级条件、唯一窗口类 + PID 校验                        │
│  ├─ update.go        自动更新：Release 解析、白名单下载、摘要/大小校验、助手、安装与结果读取    │
│  ├─ update_dev.go / update_nodev.go  仅 autodark_dev 构建启用的测试钩子 / 发布构建空实现       │
│  ├─ config.go        配置结构、默认值、校验、原子写、损坏备份                                  │
│  ├─ diaglog.go       诊断日志（app.log，毫秒时间戳、达 1MB 轮转并保留 3 个文件）                               │
│  ├─ autostart.go     开机自启（HKCU Run）+ startup.log + 开发构建守卫                          │
│  ├─ instance.go      单实例互斥 + 通知已运行实例显示窗口                                      │
│  ├─ about.go         仓库/发布页/日志目录的浏览器与资源管理器打开                             │
│  ├─ i18n.go          后端词典（托盘、错误提示）                                               │
│  └─ devmode_dev.go / devmode_release.go   dev build tag：开发构建标记（用于自启守卫）           │
│                                                                                             │
│  Frontend bindings：frontend/wailsjs/**（由 Wails 生成；若生成步骤漏更新则按邻近格式手补）      │
│  系统集成点：HKCU Themes\Personalize、WM_SETTINGCHANGE / WM_THEMECHANGED、电源通知、          │
│              Windows Location、DWM backdrop、HKCU Run、GitHub Releases（HTTPS）             │
└─────────────────────────────────────────────────────────────────────────────────────────────┘
```

**核心权衡**：不依赖常驻服务或计划任务；主题判定与切换全部内聚在应用进程内；单个便携 exe，或可选的
用户级 NSIS 安装包（带静默自更新）。**发布形态**：`build/bin/autodark.exe`（便携）与
`build/bin/autodark-amd64-installer.exe`（安装器）。

---

## 3. 功能与机制

### 3.1 计划、自动切换与用户意图

**模式**（`config.mode`）：

- `solar`（默认）：按所选位置用 NOAA 算法计算每天日出/日落，`日出→浅色`、`日落→深色`。
  计算在 UTC 绝对时刻上完成后再换回本地时区，因此夏令时切换日（23/25 小时日）的显示时间正确。
  当日没有日出/日落时（极昼/极夜）：`solar.go` 以太阳时角余弦判别，极昼 → 浅色并输出 `state.polar="day"`，
  极夜 → 深色并输出 `state.polar="night"`，此时 `sunrise`/`sunset` 为空，前端显示“极昼 / 极夜、全天浅/深色”；
- `fixed`：用户设置“深色从…”“浅色从…”，支持跨午夜（如 19:00–07:00）；固定时间必须是 `HH:MM`，
  且两个开始时刻不能相等。`nextTransition` 用 `time.Date(..., loc)` 按本地墙钟构造，夏令时日正确。

**调度**：常驻 30 秒 tick。tick 在锁内读取最新配置/状态（v2.0.6），按当前意图决定是否写主题；
`state.nextTransition` 与 `state.nextTarget` **只在 `enabled && manualTheme == "auto" && !autoPaused` 时给出**：
`nextTarget` 是下一计划边界的实际目标（深色边界→`dark`，浅色边界→`light`），不是由当前主题取反得到。
`state.polar` 为太阳模式且当日无日出日落时的 `day`/`night`。

**几种“现在由谁决定主题”的意图**（由高到低）：

1. **外部手动更改暂停**（`autoPaused`）：自动切换开启且为 `auto` 主题时，若检测到本应用之外改了系统主题，
   应用不抢写，暂停自动切换直到**下一个计划边界**；到边界后自动恢复并应用。无下一跳（如极昼/极夜）时
   `pauseUntil` 为空，表示暂停到用户显式恢复。暂停状态持久化在 `%APPDATA%\AutoDarkMode\auto_pause.json`
   （`since`、`until`、`plan` 三字段；`plan` 是暂停时的计划指纹，重启后计划已变则忽略该暂停；到期自动删除）。
   显式清除暂停：更换手动主题（含选回“跟随计划/自动”）、重新开启自动切换、修改 Enabled/ManualTheme/
   Mode/固定时间/位置/City/Lat/Lon 的保存、强制应用（托盘强制深/浅/自动）以及成功的手动“立即探测”。
   只改语言、托盘不相关设置或开机自启不清暂停。**判定**：每次自身成功写主题后记住期望的 Apps 值；tick 在
   自动且启用时读注册表 Apps 当前值，若“当前 ≠ 上次期望值 且 当前 ≠ 当前应到目标”才判外部更改
   （只看 Apps；System 单独漂移不算外部意图，走愈合链路自愈）。自身写入会更新期望值；翻转只改 System 侧且
   tick 在翻转进行时让行，不会误判；翻转的 3 秒驻留期间若发现 Apps 被外部改成了与目标相反的值，则跳过 step2
   （此时 System 已停在用户选择的 `!dark` 一侧，注册表一致，尊重用户选择），下一 tick 再进入暂停。启动后的
   首次 tick 尚未建立期望值，不做外部判定。
2. **手动主题覆盖**（`config.manualTheme`：`dark` / `light` / `auto`）：这是**持久**覆盖——用户选“深色/浅色”
   后，即使自动切换开启、重启应用或到了计划边界，也一直保持，直到选回“跟随计划 / Follow schedule”
   （或从托盘点“自动”）。它不因自动切换关闭而失效：关闭自动切换只是停止按计划写主题，已选的手动覆盖仍会被保持。
3. **自动切换开关**（`config.enabled`）：关闭后 tick 不再按计划应用主题；托盘“已启用”与 Hero 开关控制它。
   它不是“退出”按钮——退出请用托盘“退出”或关闭“关闭时最小化到托盘”后点窗口 X。

**定位相关状态**：`state.location.source` 为 `gps`/`ip`/`manual`/`city`（后端内部另分自动）。`lastError` 只表示
“当前仍有效”的错误（定位进行中不算错误；成功或错误来源被清除后不再显示）。Hero 的倒计时/状态文本按此优先级
渲染：已暂停 → 自动已关闭 → 手动覆盖 → 下一跳（按 `nextTransition` 与 `nextTarget`）→ 极昼/极夜 → “暂无计划”。
用户在定位卡片选“手动/城市”但草稿还无效时，界面显示内联提示且**不保存**这个半配置来源；任何其他设置的自动保存
也只会带上一个已生效的来源（v2.0.6 修复了旧版“切到城市未选 → 再改别的设置就写入空城市”的漏洞）。

**位置获取**（详见 §3.3）：默认 `auto`：Windows Location API → IP 归属地；失败时界面提示改用城市/手动坐标。
内置城市表约 190 个主要城市（中英文名，可搜索过滤），离线可用。手动经纬度支持合法 0（0,0 也是合法坐标——
经度 0、纬度 0 的日出日落虽不常见但会被如实计算），输入校验范围为纬度 [-90, 90]、经度 [-180, 180]。

### 3.2 主题应用、并发与可靠性

#### 3.2.1 写入与通知

切换时写入 `HKCU\Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`：

```
AppsUseLightTheme    0=深色 1=浅色
SystemUsesLightTheme 0=深色 1=浅色
SystemUseLightTheme  保持一致（部分 Windows 构建会读取此变体键）
```

随后调用 uxtheme 的 `RefreshImmersiveColorPolicyState()` → 广播 `WM_SETTINGCHANGE`（参数 `ImmersiveColorSet`），
并对任务栏窗口（主任务栏 + 副显示器任务栏，EnumWindows 枚举）定向投递 `WM_SETTINGCHANGE` + `WM_THEMECHANGED`
与排队式 `PostMessage`。**关键经验**：

- 仅写注册表不足以让任务栏/开始菜单重绘，必须广播；`SendMessageTimeout(HWND_BROADCAST)` 可能阻塞数秒，
  所有广播都在后台 goroutine 执行，不占 UI/托盘线程。
- `SendMessageTimeout` 带 `SMTO_ABORTIFHUNG` 时对挂起窗口会静默丢消息；所以对任务栏窗口额外补排队式
  `PostMessage`，挂起窗口恢复泵消息后仍能收到。
- **Shell 只对“注册表值真实变化”的广播重绘**：值不变时重复广播被忽略。这就是“翻转式愈合”存在的原因。
- 每次真实主题切换都会启动 **2/5/10/20/40 秒的广播长尾**（按实际运行时间计，睡眠不消耗剩余时间），并开启
  随后的 **3 分钟愈合窗口**：窗口内每个 30 秒 tick 即使注册表已匹配也补发全局广播 + 定向戳；窗口结束边沿
  再补一次“最终定向戳”，封住“窗口一关、值又一致而 Shell 未重绘”的恢复悬崖。
- 唤醒愈合是多路去重：托盘窗口处理 `WM_POWERBROADCAST` 的全部唤醒代码，以及现代待机 `GUID_SYSTEM_AWAYMODE`
  电源设置通知的**唤醒方向**（入睡方向不触发——否则延迟定时器会在睡眠中“到期”、唤醒瞬间触发，架空延迟）；
  调度循环用 `QueryUnbiasedInterruptTime`（无偏中断时间，不含睡眠）与墙钟的差值独立探测（>30 秒判定睡过）。
  曾误用有偏的 `GetTickCount64`（含睡眠时间），导致探测从未触发——见 POSTMORTEM。

#### 3.2.2 唤醒后的延迟应用与安全网

- 任一通道检出唤醒 → **头 8 秒不写注册表**（`wakeApplyDelay`，按实际运行时间计，中途入睡则唤醒后补足剩余），
  待决期间**所有调度 tick 让行**（日志 `tick: deferred`）。原因：Go ticker 睡眠期间错过的 deadline 会在唤醒瞬间
  背靠背连发，第二个 tick 的墙钟差极小、会被合法判为“未睡眠”而走普通路径，在唤醒 +0.5 秒抢跑写入，
  偷走真实跳变、架空延迟并解除安全网（2026-09 由诊断日志实锤）。
- Shell 就绪后一次性应用目标主题：跨睡眠的主题变化是唤醒后唯一一次真实跳变，广播落在能听到的 Shell 上。
  若这次应用是真实跳变，45 秒后武装一次**像素门禁的任务栏侧安全网**（`stuckHealDelay`）：先经 BitBlt 采样
  任务栏真实像素（9×3 网格亮度中位数；`GetPixel` 在新 Windows 构建已不再导出，所有采样 API 先 `Find()` 探测，
  失败即降级）；读数高置信已是目标色则**跳过翻转（零闪动）**、只补投递；读数模糊或确实卡住才翻转。
- **翻转式愈合（flip heal）**：只改**系统侧**（`SystemUsesLightTheme` / `SystemUseLightTheme`），不动
  `AppsUseLightTheme`——失步的是任务栏侧，因此**所有应用不闪屏**。步骤：写反系统侧 → `RefreshImmersiveColorPolicyState`
  → 同步广播 + 定向投递 → **等 `flipHealPause`（3 秒，按实际运行时间计）** → 写回目标全键 → 再次刷新+广播 →
  定向补发；翻回后 +2s/+5s 再投递阶梯，愈合窗口结束补最终定向戳。等待期间释放写锁，但翻转代号/`flipActive`
  会使并发的全键 apply 优先并在写锁内取代这次翻转（见 3.2.3）；step2 在锁内发现代号已变就跳过（若此时
  Apps/System 不一致则补写全键，绝不留下“System=反色、Apps=目标、flip 已退出”的半态）；若驻留期间 Apps 被
  外部改成了与目标相反的值，也跳过写回（System 正好停在用户选择的一侧，尊重外部更改）。
- **唤醒场景的自动翻转仅在“唤醒后延迟应用发生了真实跳变”时触发一次**（约唤醒后 45 秒，并经像素门禁）；
  执行前先采样任务栏真实像素——高置信已是目标色跳过翻转，模糊或采样不可用一律退回翻转（未知状态永不当作
  “无需处理”）。若期间用户覆盖了主题或调度已变则取消。
- **视觉看门狗（1.3.0）**：真实切换（调度或唤醒应用）后另启一个会话——+45s / +2m 无注册表补戳，
  +1m / +3m / +8m / +15m 采样任务栏像素；**仅高置信失配才翻转愈合**（目标深色且高置信浅读数，或目标浅色且
  高置信暗读数；v2.0.6 修正了判据方向），正确或读数模糊只补戳、绝不误闪；用户接管/自动关闭/定位失败即中止。
  它封住“3 分钟愈合窗口关闭后外壳再次失步、无人能救”的残余洞（2026-09-24 实测复发一次即此类）。
- **手动愈合**：托盘“强制深色 / 强制浅色 / 自动”在注册表已匹配目标时也执行翻转式愈合（仍只翻系统侧）；
  设置界面的“主题覆盖”点击**不**触发翻转（避免点当前已选主题时任务栏白闪 3 秒），只重新投递。
- 像素门禁阈值：亮度中位数 <128 视为深色；高置信 ≤110 / ≥170；111–169 为模糊。任务栏采样为 9×3 网格
  BitBlt（遮挡/多屏的采样限制见 §10）。

#### 3.2.3 并发与锁（v2.0.6）

**问题**：旧版多条路径可以拿旧配置快照并发写注册表——例如用户刚在界面改了主题，tick 仍用旧目标写回；
翻转 step2 也可能在并发的全键 apply 之后把 System 侧写回反色。v2.0.6 把主题决策与写入串行化：

- **`themeOpMu`（决策锁）**：`tick` / `applyWakeTheme` / `runStuckHeal` / `watchdogSample` /
  `setManualTheme` / `applyManualTheme` / `forceApplyTheme`，以及 `SaveConfig` / `SetEnabled` / 手动探测收尾
  （`finishDetect`）等显式操作在“读配置-决定目标-落写”整段持锁，锁内重读最新
  `cfg`，不再使用外部旧快照；内部 `a.mu` 只作短临界区保护数据结构。
- **`themeWriteMu`（写锁）**：守护所有对主题注册表的写入、主题代号（generation）与“上次期望值”。`applyTheme`
  在写锁内递增代号、写三个键、更新期望值；`flipHealTheme` step1 在写锁内校验代号后写反色，dwell 期间释放
  写锁、step2 在写锁内再次比较代号，不符则跳过（必要时补写全键以保证一致）。锁顺序固定为
  `themeOpMu → a.mu / flipMu / themeWriteMu`，flip 的 3 秒等待不长时间持锁，允许 apply 抢占。
- 所有无锁读 `a.cfg` 的路径已改为持锁/快照读取（scheduler.go、location.go 等）。
- 外部手动主题检测依赖写锁内的“上次期望值”，自身写入与翻转中间态不会被误判。

上述机制仍由 `app.log` 全程记录（唤醒、写锁/翻转、像素门禁、看门狗决策）；事件目录与 Playbook 见
[LOGGING.md](LOGGING.md)。

### 3.3 位置获取（自动定位）

优先级链 `auto`：**Windows Location API**（通过 PowerShell 无窗口调用 `Geolocator::RequestAccessAsync()` 申请权限，
再 `GetGeopositionAsync()` 取坐标；首次会触发系统授权）→ **IP 推算** `http://ip-api.com`（失败后 `https://ipinfo.io`）
→ 全部失败提示“无法获取当前位置，请手动设置。”并可改用**手动经纬度**或**城市选择器**（约 190 个城市，中英文名，
可搜索过滤，无需网络）。

- **自动解析绝不在主循环上同步执行**（2026-09-23 教训）：GPS+IP 最坏需数十秒，而解析会持应用互斥锁/占用
  Wails 主循环，曾导致安装后首次打开黑窗卡死约 30 秒、点击无响应。现行方案：结果持久化在
  `location_cache.json`，启动秒读磁盘缓存；解析（冷启动 / 失败重试 / 缓存过期刷新）全部在后台 goroutine 完成；
  刷新失败保留旧坐标、只顺延重试；启动首 tick 异步执行。
- **节流与坐标防护**：成功缓存 **6 小时**后才后台刷新（失败仍 10 分钟重试）。单次坐标跳变 **>2°（约 200km）
  拒收**并保留旧坐标、10 分钟后再探；连续两次一致才采纳（旅行场景）。防的是实测出现过的坏 fix（Windows Location
  曾回传西偏约 10° 的坐标并存活 2 小时 26 分，把日落边界挪了 50 分钟）。
- 手动“立即探测”成功后会重新解析并清除暂停（属于显式用户操作）。自动定位解析日志记录来源与坐标（v2.0.6 精度
  降为 2 位小数，约 1km；详见 PRIVACY）。
- 位置来源为手动/城市时不会发起定位网络请求；自动解析的网络端点与发送内容见 PRIVACY。

### 3.4 系统托盘、窗口与生命周期

- **原生 Win32 托盘**（`Shell_NotifyIcon`；自绘而非第三方库，配合 `runtime.LockOSThread()` 固定线程）：
  **右键/左键均可弹出菜单**——已启用（勾选开关）、打开设置、强制深色 / 强制浅色 / 自动、退出。
  图标随主题变化（深色显示月亮、浅色显示太阳；主动推送 + 定时兜底）；图标创建/修改失败会在托盘窗口上以 2 秒
  定时器重试直到成功，Explorer 重启收到 `TaskbarCreated` 后重新 `NIM_ADD`；图标资源与状态由互斥保护。
- **启动就绪门**：托盘在 `wails.Run` 之前启动；`OnStartup` 完成（ctx 已存、配置已载、stopCh 已建）后置
  `appReady` 并确保托盘图标。`appReady` 之前托盘菜单点击被忽略、`WM_POWERBROADCAST` 被忽略，避免用零值配置
  排唤醒或调用尚未就绪的 runtime。
- **单实例**：早期命名互斥 `Local\AutoDarkModeZcode2.Mutex`（重试防登录时旧进程尚未退净）。第二实例把焦点权
  让渡给第一实例，向其隐藏托盘窗口投递 `WM_APP+1` 激活消息；第一实例收到后显示/恢复并前置窗口（`appReady`
  之前退回 Win32 `ShowWindow`/`SetForegroundWindow` 并短暂重试，等待主窗口出现）。Wails 内置 `SingleInstanceLock`
  作为第二层兜底。窗口隐藏到托盘时再次运行 exe 也会把窗口唤到前台。
- **关闭收起到托盘**（默认开启）：OnBeforeClose 在未设置 `forceExit` 且 `closeToTray` 为真时取消关闭并隐藏窗口；
  **程序自身发起的真正退出统一走 `App.requestQuit()`**（置原子 `forceExit` 后 `runtime.Quit`）——托盘“退出”与更新器
  都走它。关闭 `closeToTray` 时点窗口 X 则由 Wails 正常关闭（OnBeforeClose 返回 false）。进程结束后单实例互斥自然释放。
- **开机自启**：写 `HKCU\Software\Microsoft\Windows\CurrentVersion\Run\AutoDarkMode`，命令为带引号的当前 exe 路径
  （默认安装目录含空格，必须引用）；每次启动/保存时重写为当前路径，关闭时清理。`dev` 构建（`wails dev` 的
  `<name>-dev.exe`）与 `wails.exe` 不写该键，避免开发二进制污染自启项；关闭自启时若 Run 键本身不存在也视为成功。
  `startup.log` 记录启动/被拦/退出等简短事件，便于排查开机自启。
- **安装包内的进程关闭**：安装/卸载前用 `tasklist` 检测运行中的 `autodark.exe` 并 `taskkill /F /IM`（**不带 `/T`**：
  更新助手由应用派生，`/T` 会连同安装器自己的进程树一起杀掉）；交互式安装会先询问，静默安装（`/S`）直接结束；
  最多重试 20 次（约 500ms 一次），仍无法结束则带退出码 66 中止并提示，而不是无限等待（§8）。
- **二次启动/窗口**：Wails 选项 `Width 980 × Height 700`、最小 820×560、无边框、`WindowClassName =
  "AutoDarkModeWailsWindow"`（backdrop 查找窗口时要求类名与 PID 双匹配，避免改到别的 Wails 应用）；主窗口非置顶。
- **更新器退出**：安装器辅助脚本启动约 500ms 后调用 `requestQuit()` 绕过关闭到托盘；安装完成后由安装器在静默成功时
  启动新版本，助手脚本在安装器退出后通过开始菜单快捷方式（否则默认安装目录的 exe）兜底启动（见 §3.6）。

### 3.5 设置界面与保存模型

单窗口、无边框、单页滚动：**Hero 状态区**（当前主题徽标、自动切换开关、下一跳/暂停/手动覆盖状态、日出日落/固定
时间/定位来源/坐标 chips、日/月弧线或固定时间时间轴）→ **全局错误条**（可关闭，`role="alert"`）→ 双列 **Schedule /
Location** 卡片 → **General** 卡片 → **About** 卡片 → 页脚版本。完整字段见 §4/§5。

**自动保存**：没有“保存”按钮。Schedule / Location / General 里的选择在下一次防抖（约 300ms）后经 `SaveConfig` 落盘
并立即应用；卡片右上角的 “Auto-saved / 自动保存” 在保存进行中变成 “Saving… / 正在保存…”。所有 setter 都 `await`
后端返回、期间禁用控件并把失败如实显示（回滚到后端状态），不再“立刻 toast 已保存”。
- **自动生效**（不需要额外确认）：模式分段、固定时间、位置来源、手动经纬度、城市选择、主题覆盖分段、语言、
  开机自启、关闭到托盘、自动检查更新。
- **草稿校验**：位置来源切到“城市/手动”但还没选城市/填有效坐标时，显示内联错误且**不落盘**该来源；已生效的来源保持不变。
  纬度/经度输入有限数字且范围合法（0 是合法值），固定时间必须是有效 `HH:MM` 且二者不等。
- **立即执行**：顶部“自动切换”开关、主题覆盖分段、语言（重新渲染全部文案）、托盘菜单项、更新按钮、定位“立即探测”。
- **定位“立即探测”**只在自动定位面板出现；进行中按钮禁用、标签变为“定位中…”，注记区依次显示系统授权/获取位置/
  IP 回退阶段；错误显示在顶部错误条或来源对应处。
- **语言**：原生 `<select>`（Follow system / English / 中文）；默认跟随系统 UI 语言（Go `GetUserDefaultUILanguage`），
  可覆盖。界面文案、托盘菜单、状态提示、错误条、`aria-label/title` 与图表 aria 标签均随语言切换；后端更新器的
  少量错误文本仍未国际化（见 §4.10 设计债）。
- **跟随系统主题**：窗口自身按 `prefers-color-scheme` 实时切换亮/暗（本应用切系统主题后随之变化）；首帧的
  `data-theme` 由 index.html 内联脚本同步设定，不闪错色。
- **更新器 UI**：About 卡片的更新行（状态文本 + 按钮）与进度条；按钮文案/状态由前端本地化，进度条有
  `role="progressbar"` 与 `aria-valuenow`；状态文本 `aria-live="polite"`（详见 §3.6/§4）。

### 3.6 自动更新

**检查**：`autoCheckUpdates` 在启动约 10 秒后检查一次，此后每 6 小时；仅当 `config.autoUpdateCheck` 为真时自动检查，
且失败保持静默。About 的“检查更新”按钮随时可手动检查（错误显示在更新行/错误条）。上次安装器的非 0 退出码记录在
`%TEMP%\autodark-update.result`，启动后读取并提示，同时跳过这一轮自动检查（用户可手动重试）。

**版本与资产选择**：查询 `https://api.github.com/repos/mathangler/auto-dark-mode/releases/latest`，比较 `tag_name`
与运行版本（预发布语义仍是简单的数字比较）。只接受 `autodark-<runtime.GOARCH>-installer.exe`（x64 →
`autodark-amd64-installer.exe`）这一精确名字的资产；**不再回退到任意 `.exe`**。新版本但缺少该资产 → `state=error`
并提示（含“发布 vX 缺少适用于当前架构（amd64）的安装包 autodark-amd64-installer.exe”等中文消息）。

**完整性（信任模型，2026-12-15 用户确认方案 A）**：

- 期望值取自 Release API 的资产 `digest`（`sha256:<64hex>`，也兼容裸 64 位 hex）与 `size`。缺少摘要、算法非
  sha256、格式错 → **拒绝提供下载（fail-closed）**，界面提示从 Release 页手动更新；不会退化为“无校验安装”。
- 下载时边读边计数并流式计算 SHA-256：超过/不足 `size` 或摘要不等即失败并删除；**启动安装器前再对磁盘整文件
  复验一次**大小与 SHA-256（防下载后被替换），FileName 也必须是固定的本地名。
- **来源白名单**：只允许 `https` + 默认端口 + 无 userinfo 的 `github.com`、`api.github.com`、
  `objects.githubusercontent.com`、`release-assets.githubusercontent.com`；初始 URL 与每一次重定向都经同一
  policy 校验（`CheckRedirect`，最多 5 跳）。API 返回的 `browser_download_url` 不可用时回退到
  `https://api.github.com/repos/.../releases/assets/<id>` 端点（仅当 API 本身是官方端点时）。下载超时：单次尝试
  4 分钟、每个 URL 2 次尝试（间隔 800ms）、整次 10 分钟；检查超时 15 秒；不支持取消进行中的下载；
  Windows 系统代理/PAC 不支持（只遵循
  `HTTP(S)_PROXY` 环境变量），属已知限制。
- **没有 Authenticode 签名**。信任根是 GitHub HTTPS + Release API 摘要；完整说明见 [PRIVACY.md](PRIVACY.md)。

**下载与安装**：

- 下载到 `%TEMP%\AutoDarkModeUpdate-<随机>`（每次新建唯一目录），文件名固定 ASCII
  `autodark-<GOARCH>-installer.exe`（不采用远端文件名）；清理旧文件时只对被确认位于 `%TEMP%` 下且前缀为
  `AutoDarkModeUpdate-` 的目录做递归删除，其余仅删单个文件。
- 安装时在同目录写入纯 ASCII 的 `autodark-update.cmd` 助手；脚本只用 `%~dp0` 与环境变量（`%TEMP%`、`%APPDATA%`、
  `%LOCALAPPDATA%`），不内嵌绝对路径，因此中文用户名/中文 `%TEMP%` 也由 cmd 自己按 Unicode 环境展开；**不弹**
  控制台窗口，日志/结果写入 `%TEMP%\autodark-update.log` / `%TEMP%\autodark-update.result`。
- 以 `cmd.exe /C start "" /MIN <helper>` + `DETACHED_PROCESS` 启动助手，避开“子进程随应用退出而死”；
  500ms 后应用调用 `requestQuit()` 真正退出（绕过关闭到托盘）。助手等待约 2 秒后用 `/S` 静默运行安装器，
  记录 `ERRORLEVEL` 到日志/结果，再优先通过开始菜单快捷方式（否则默认安装目录的 exe）重新启动应用；成功后删除
  安装包与自身。NSIS 静默成功时 `.onInstSuccess` 也会显式启动新应用（交互模式的“完成页运行”复选框在 `/S` 下不触发）。
- 安装器是**用户级**（无 UAC）、默认写入 `%LOCALAPPDATA%\Programs\Auto Dark Mode`。它通过 `InstallDirRegKey`
  复用上次的 `InstallLocation`；v2.0.0–v2.0.5 的安装器未写该值，v2.0.6 的 `.onInit` 在该键为空且 `$INSTDIR`
  仍为默认值时从旧卸载键的 `DisplayIcon` 恢复父目录（若其中有 `autodark.exe`）。显式 `/D=` 优先。安装器成功
  后写回 `InstallLocation`。**便携版执行更新会变成用户级安装版**（更新总是运行 NSIS 安装包）；旧便携 exe 不会被删除。
- **失败行为**：校验失败 / 文件不匹配 / 写助手或启动助手失败 → `state=error`、删除下载文件并 emit；安装器非 0 退出
  仍会尝试重启旧版，新进程启动约 10 秒后读取结果标记并显示“上次更新安装未成功（安装器退出码 N）。可查看
  `%TEMP%\autodark-update.log` 后重试。”；安装器无法结束正在运行的应用时约 20 次重试后以退出码 66 中止（静默
  更新不会无限挂起）。界面状态值：`idle|checking|uptodate|available|downloading|ready|installing|error`；按钮文案
  随状态变化（“下载并安装”→“安装并重启”；注意第一次点击实际只开始下载，需第二次点击才安装，见 §4.10），前端对
  `downloading/ready/installing` 做本地化。后端错误串目前是中文
  硬编码（英文界面会看到中文错误，见 §4.10）。
- **开发/测试钩子**：仅 `-tags autodark_dev` 构建包含（`update_dev.go`；发布构建是 `update_nodev.go` 空实现）。
  环境变量：`AUTODARK_UPDATE_API` 覆盖 API 端点（设置后资产 URL 可指向任意 host + http，仅用于本地假 API），
  `AUTODARK_UPDATE_AUTODL=1` 自动下载，`AUTODARK_UPDATE_AUTOINSTALL=1`（配合 AUTODL）就绪后自动安装。测试可用
  `go test -tags autodark_dev ./...`、`go build -tags autodark_dev`。这些钩子不进入发布构建、界面上也没有标识。
  （另有 `dev` build tag 只用于 `wails dev` 的可执行文件标记与自启守卫，与更新器钩子无关。）

### 3.7 数据与隐私/安全（摘要）

**无遥测、无账号、无云同步**。本机 `%APPDATA%\AutoDarkMode` 下有 `config.json`、`location_cache.json`、
`app.log`（+ 轮转）、`startup.log`、暂停状态 `auto_pause.json`（仅暂停时存在）；更新临时文件与助手日志在 `%TEMP%`。
`app.log` 包含解析出的经纬度（v2.0.6 为 2 位小数，约 1km）、exe 路径、主题快照与更新步骤；可在“关于 → 打开日志目录”
查看或删除。联网仅用于自动定位（Windows 定位 / `http://ip-api.com` 明文回退 / `https://ipinfo.io` 再回退）与
检查/下载 GitHub 更新；手动/城市位置不需要网络。完整的端点、发送内容、日志字段、清理方法、更新信任模型见
[PRIVACY.md](PRIVACY.md)。安全反馈经 GitHub Issues，仓库没有专门的安全邮箱。

---

## 4. UI 设计系统（Liquid Glass，v2.0.x）

### 4.1 方向与原则

2.0.0 起采用 “Liquid Glass”：Windows 11 Acrylic 桌面材质在窗口后透出，卡片保持近透明、以细亮描边和克制的内外阴影
区分层级，文字与控件密度保持工具软件的克制。**2.0.4 明确删除跟随指针的高光/光斑**（用户否决方向，不可回退），改为
统一的 hover 反馈（描边、外圈光晕、轻微上浮/按下回落 + `cursor: pointer`；标题栏按钮保持系统式 `cursor: default`）。
**可读性优先于透明效果**：没有 Acrylic 时必须有可用的不透明降级；高对比、远程会话、节电时不用 Acrylic。

### 4.2 表面层级与降级

- **场景层**（`.scene`）：真实 Acrylic 下只铺极淡的纯色 tint（`--scene-flat`），让壁纸成为唯一变量；不透明降级
  （`html[data-backdrop="none"]`）才使用渐变场景 + 模糊光斑 `.orb`/`.ambient`。
- **窗口**（`.window`）：无边框、圆角 16px、1px 亮边框；Wails 保留 `WS_THICKFRAME` 边缩放、Win11 圆角/阴影；
  标题栏 HTML 区域通过 `--wails-draggable: drag` 交给 Wails 走 `WM_NCLBUTTONDOWN/HTCAPTION`，保留拖拽到边缘的
  Aero Snap 与双击最大化。
- **卡片**（`.glass`）：圆角 18px、近透明渐变填充、1px 亮描边、内高光 + 外阴影；`backdrop-filter: blur(26px)
  saturate(200%)` 仅作内容层感，真正的毛玻璃由 DWM Acrylic 提供。
- **Acrylic 判定**（`backdrop.go`，只在启动时探测一次）：`EnableTransparency=1` 且非远程会话、非高对比模式、
  非节电模式，DWM 调用成功才报 `backdrop="acrylic"`；任一不满足 → `backdrop="none"`，前端切换为不透明渐变。
  运行中再切省电/高对比/透明不会重新探测（需重启，见 §10）。
- **主窗口唯一类名 + PID 校验**：backdrop 仅改本进程窗口；窗口不置顶。

### 4.3 颜色 token（亮 / 暗）

定义在 `frontend/src/style.css` 的 `:root` 与 `html[data-theme="dark"]`；v2.0.6 提高了次级文字与提示的对比度，
并把语义色拆成“文字 / 填充”两种用途：

| 变量 | 亮色 | 暗色 | 用途 |
|---|---|---|---|
| `--text` | `#1b1c1f` | `#f2f3f7` | 主要文字 |
| `--text-2` | `#4c525c` | `rgba(233,236,244,.80)` | 字段标签、次要文字 |
| `--text-3` | `#565d68` | `rgba(233,236,244,.64)` | 提示、脚注、placeholder（仅用于非关键辅助信息） |
| `--accent` | `#0066cc` | `#78b7ff` | 焦点环、链接式强调、选中描边 |
| `--accent-text` | `#005fbf` | `#8cc2ff` | 信息提示正文 |
| `--accent-fill` / `--on-accent` | `#0066cc` / `#fff` | `#0b5cab` / `#fff` | 列表项激活背景 + 其上文字（满足对比） |
| `--danger-text` / `--danger-bg` | `#b42318` / `rgba(180,35,24,.08)` | `#ffb4ab` / `rgba(255,180,171,.10)` | 错误条/内联错误 |
| `--info-bg` | `rgba(0,102,204,.08)` | `rgba(120,183,255,.10)` | 定位进度信息条 |
| `--ok` | `#34C759` | `#30D158` | 开关“开”的轨道（形状状态辅助） |
| `--seg-bg` / `--seg-thumb` / `--seg-thumb-border` | `rgba(118,126,144,.15)` / `rgba(255,255,255,.96)` / `rgba(0,0,0,.12)` | `rgba(255,255,255,.10)` / `rgba(255,255,255,.20)` / `rgba(255,255,255,.24)` | 分段控件轨道/滑块/滑块描边 |
| `--hairline` / `--hover` | `rgba(0,0,0,.075)` / `rgba(118,126,144,.13)` | `rgba(255,255,255,.10)` / `rgba(255,255,255,.09)` | 分隔线 / 悬停底色 |
| `--field-bg` / `--field-bg-focus` | `rgba(255,255,255,.58)` / `rgba(255,255,255,.92)` | `rgba(255,255,255,.075)` / `rgba(255,255,255,.14)` | 输入框、下拉底色 |
| `--glass-stroke` / `--win-stroke` | `rgba(255,255,255,.62)` / `.82` | `rgba(255,255,255,.20)` / `.30` | 卡片/窗口描边 |
| `--scene-a/b/c`、`--scene-flat`、`--win-tint` | 近白蓝渐变 / 淡白 tint | 深蓝黑渐变 / 深色 tint | 仅不透明降级 / 窗口 tint |
| `--warn`、`--menu-bg`、`--glass-shadow` | 见源码 | 见源码 | 徽标点、下拉菜单底、阴影 |

**对比度约定**：正文与 11–12.5px 辅助文字目标 ≥4.5:1（`--text-3` 在亮色场景上由旧版约 2.9:1 提升到常用浅背景约
5.96:1、最坏的 `#cfd9ea` 场景约 4.67:1；暗色约 6.96:1；实际 Acrylic 壁纸仍会波动）；白字只压在 `--accent-fill`/深色底上
（`#0066cc` 上 5.57:1、暗色 `#0b5cab` 上 6.70:1；不再用亮 accent 作白字底）；错误/信息提示用专门文字色（旧版约
2.8–3.2:1 已替换）；分段选中项除滑块与 1px 描边外**同时加粗**（`font-weight:650`）并保留 `aria-checked`，不只靠
颜色；开关 checked 轨道增加内描边。**未做的**：完整字体/间距/阴影/动效 token 化仍在 backlog（§4.10），部分颜色
（太阳弧线、警告图标等装饰性插画）为固定色。

### 4.4 版式、圆角、阴影、图标

- 字体栈：`Inter`（随包内置 woff2，无远程请求）→ `Segoe UI Variable Text` / `Segoe UI` → 中文 `PingFang SC` /
  `Microsoft YaHei UI`；开启 `tnum` 表格数字与 `cv05`。字号目前为 10.5–13.5px 的多档 + 30px 倒计时大字（未全量 token 化）。
- 圆角 token：窗口 16、卡片 18、分段容器 9、控件/输入/按钮 7；下拉列表 10、标题栏按钮 7。
- 阴影：亮色卡片 `0 14px 32px rgba(28,44,80,.10) + 0 2px 4px …`，暗色 `0 16px 38px rgba(0,0,0,.42) + …`；
  内高光/内描边区分亮暗；菜单/浮层阴影更深。仍是按组件字面量，未全量 token 化。
- 图标：内联 SVG、24 网格、卡片图标线宽 1.6，标题栏 1.2，按钮内 2（**线宽尚未统一**）；警示条使用文本字形
  `⚠`（`aria-hidden`，由 `role="alert"` + 文本承担语义）。装饰性 SVG/emoji 加 `aria-hidden`。
- 间距：卡片内边距 17–19px、卡片间 16px、列间距 16px、页边距 18/20/14；仍为字面量。

### 4.5 状态（hover / focus / active / disabled / loading / error / empty）

- **hover**：按钮、分段未选项、开关、分段滑块、列表项、标题栏按钮、关闭按钮均有可见反馈；按钮上浮 1px + 描边 +
  光晕，按下回落并缩至 .97；`cursor: pointer` 仅用于可点控件。
- **focus-visible**：全局 2px `--accent` 外轮廓；输入框聚焦除描边外另加 2px 轮廓 + 3px 光晕（不再只靠 box-shadow），
  分段/开关/标题栏/错误条关闭按钮/原生 select 均有焦点环。`role="radio"` 分段支持方向键、Home/End 与 roving
  tabindex（v2.0.6）；Tab 只停留在一个分段项上。
- **disabled / busy**：`.btn:disabled`、`.tb-btn:disabled`、`.seg__btn:disabled`、`input:disabled`、原生 select 与开关
  输入均有 `cursor: wait; opacity` 样式；`hover` 规则排除 `:disabled`（不再对禁用按钮上浮/发光）；控件在异步保存
  或更新请求期间由 `aria-busy`/`disabled` 标记；更新按钮在有 `updateBusy` 时禁用并改名（前端计算，不依赖后端事件）。
- **loading**：定位按钮禁用 + “定位中…” + spinner 信息条；更新按钮 “正在下载 / 正在安装” + 进度条（`role=progressbar`、
  `aria-valuenow`、可访问名）；启动保存中的 “Saving…/正在保存…”。
- **error**：全局错误条 `.global-error` 位于 Hero 下方，`role="alert"`、`aria-atomic="true"`、带可关闭按钮（`Dismiss error`）；
  自动保存失败、setter reject、定位失败与后端 `lastError` 都汇总于此（不再只在定位面板内）；位置草稿错误为卡片内
  `.inline-error`（`role="status"`），更新失败显示在更新行 + 顶部错误条。错误条在语言切换时可重新翻译，用户关闭后
  同内容不再自动弹出。
- **empty**：城市无匹配显示“没有匹配的城市”；无日出/日落时弧线隐藏、显示极昼/极夜；无下一跳显示“暂无计划”；
  无更新显示“已是最新版本 vX”。
- **标题栏与 Windows 惯例**：自绘按钮 46×32（命中区较旧版 38×28 增大；按钮垂直居中于 46px 标题栏内、未贴满高度）、带本地化
  `title` tooltip 与 `aria-label`；关闭按钮悬停红底白字，颜色用系统惯例 `#E81123`；双击标题栏最大化、窗口可缩放、
  拖拽保留 Aero Snap。**自绘最大化按钮不会触发 Windows 11 的 Snap Layouts 飞行面板**（已知遗留，§4.10）。
- **原生控件优先**：语言下拉在 v2.0.6 改为原生 `<select>`（完整键盘/读屏支持）；城市输入保留 combobox 并支持
  Arrow/Enter/Escape。

### 4.6 亮/暗主题与高对比（forced-colors）

- 亮/暗由 `prefers-color-scheme` 驱动并实时切换；`data-theme` 首帧同步设置。`color-scheme: light dark`。
- **`@media (forced-colors: active)`**（v2.0.6 新增）：隐藏场景/光斑/分段滑块/玻璃伪元素，窗口与卡片改
  `Canvas`/`CanvasText`；按钮 `ButtonFace/ButtonText`；分段选中项 `Highlight/HighlightText`；开关轨道/滑块用系统色；
  输入 `Field/FieldText`；进度条 `Highlight`；焦点统一 3px `Highlight` 轮廓；禁用色 `GrayText`；同时移除
  `box-shadow`、`backdrop-filter`。Acrylic 在高对比下本来就被禁用（启动时探测），两层防护。
- 不提供单独的“高对比皮肤”，也不随 Windows 对比度主题改色板（仅 forced-colors 系统模式）。

### 4.7 动效与 reduced-motion

- 分段滑块 0.38s `cubic-bezier(.32,1.3,.5,1)`（轻微回弹）、开关 0.38s（回弹 1.35）、面板切换 fadeUp 0.36s、
  下拉展开 0.18s（`cubic-bezier(.32,.72,0,1)`）、按钮 hover 0.14–0.18s、进度条宽度 0.2s。整体“慢而轻”，无循环装饰动画
  （仅定位时 spinner 0.8s 线性旋转）。动效时长/缓动仍是逐组件字面量。
- `@media (prefers-reduced-motion: reduce)`：所有 transition/animation 时长压到 0.001ms 且动画只播放一次，
  `scroll-behavior:auto`；spinner 直接 `animation: none`（不再以 0.001ms 无限旋转）；悬停上浮是瞬时位移而非动画。
  城市列表的 `scrollIntoView` 为即时滚动。没有 parallax / 自动播放装饰，因此无需额外降级。

### 4.8 无障碍约定

- 所有字段标签用 `<label for>` 或 `aria-labelledby` 关联控件；开关有带 `for` 的文本标签与可访问名；分段
  `role="radiogroup"` + `aria-labelledby`，项为 `role="radio" aria-checked`，方向键/Home/End 操作 + roving tabindex；
  `role="img"` 的太阳弧线有随语言切换的 `aria-label`（“太阳路径图 / Sun path chart”）；装饰性 SVG/图标 `aria-hidden`。
- 动态文本：错误条 `role="alert"` + `aria-atomic`；进度信息 `aria-live="polite"`（并有可见 spinner）；toast `role="status"`；
  更新状态 `aria-live="polite"`，进度条 `role="progressbar"` + `aria-valuemin/max/now`；关闭按钮有 `aria-label` 与 `title`。
- 键盘：原生语言下拉；按钮均为 `<button type="button">`（避免表单隐式提交）；城市 combobox 支持 ArrowUp/Down、
  Enter、Escape；分段方向键；焦点环不依赖颜色以外的信息（外轮廓 + offset）。可见焦点在 forced-colors 下变
  `Highlight` 3px。
- 快捷键：应用**没有自定义全局快捷键**；取决于浏览器/WebView 的原生文本编辑键（Tab 在控件间移动、空格切换
  复选框、Esc 关闭城市列表）。托盘不注册全局热键。README/DESIGN 不宣称快捷键。
- 触控/命中区：按钮高 26–32px，复选框 44×26（轨道），标题栏按钮 46×32；低于 44px 的命中区仍属 backlog（桌面鼠标
  优先）。文字缩放跟随系统 DPI（WebView2 由 Windows 缩放）。

### 4.9 文案与双语的约定

- 中英文按同一键集合维护在 `main.js` 的 `I18N`（英文为兜底）；默认跟随系统，语言切换时所有静态 `data-i18n`、
  placeholder、`title`、`aria-label` 与动态状态（Hero/错误条/更新行/暂停/极昼极夜/城市列表）一起重绘。
- 语气：短、直述、动词开头；按钮用“检查更新 / 下载并安装 / 安装并重启 / 立即探测 / 打开设置”，状态用“正在… / 已…”
  （中文省略号用 `…`，英文用三点 `…` 同形字符 `…`）；不堆感叹号；错误说明可采取的动作（重试、看日志、改手动定位）。
- 主题相关术语：**主题覆盖 / Theme override** 是“持久覆盖”，**跟随计划 / Follow schedule** 是回到自动；**自动切换 /
  Auto switching** 是调度开关；**已手动更改 · 自动切换暂停至 / Changed manually · auto switching paused until** 是
  外部暂停。旧版“立即切换 / Switch now”“Automatic”已废弃（其暗示一次性与两个“自动”的混淆在 v2.0.6 修正）。
- 已知残留：后端更新器错误串、少部分系统错误（`SetLang` 的非法值校验等）仍是中文/Go 原文，英文界面会原样显示；
  完整 i18n 错误码重构属 backlog（§4.10）。README 的“powered by”类声明不夸大：只承诺已实现的行为。

### 4.10 设计债与 backlog（v2.0.6 未做，如实列出）

- 全量设计 token（字号/间距/阴影/动效/图标线宽统一）；`⚠` 字符图标与线宽混用清理。
- 原生标题栏 / Snap Layouts；标题栏按钮贴满 46px 高度与 WebView 命中细节。
- 前端自动化测试/Lint 体系；完整 i18n 错误码（后端更新器/校验错误本地化）。更新按钮在 `available` 状态显示
  “Download & install / 下载并安装”，但第一次点击只开始下载、需再点“Install & restart”才安装；`updateFailed`
  的默认文案“Check failed / 检查失败”也用于下载/安装失败（后端有具体 error 时优先显示）——文案与实际阶段尚未完全对齐。
- 任务栏像素采样在遮挡/多屏下的替代（PrintWindow 等）；跨进程 `PostMessage` lParam 机制改造。
- 系统代理/PAC；Authenticode 签名；ip-api 换 HTTPS（目前明文 HTTP + ipinfo HTTPS 回退）。
- CI 流程改造（不可变 Release、重复 tag 拒绝、token 最小权限、tag 指向 github.sha、Release notes 的 “per-machine” 文案）；
  见 §8。
- 高对比模式/节电/透明开关的运行中重探测（当前只在启动时判定一次 Acrylic 可用性）；Acrylic 不可用时的窗口外观仍
  使用不透明渐变而非系统浅/深纯色，视觉上仍属应用自绘。

---

## 5. 使用说明

### 5.1 安装与运行

- **便携版**：`autodark.exe`，复制到任意位置运行；首次运行会在 `%APPDATA%\AutoDarkMode` 创建配置与日志。
- **安装版**：运行 `autodark-amd64-installer.exe`（用户级、无管理员（UAC）提示），启动时选择 English / 简体中文
  （每次运行都弹，选择供卸载程序沿用）；欢迎 → 安装目录 → 安装中 → 完成。默认安装到
  `%LOCALAPPDATA%\Programs\Auto Dark Mode`，创建开始菜单与桌面快捷方式，检查/按需安装 WebView2 运行时，提供卸载
  程序；检测到运行中的实例会询问是否结束它再继续（静默 `/S` 直接结束）。完成页可选“运行”。
- **从旧版升级**：v2.0.0–v2.0.5 的用户级安装会被 v2.0.6 安装器从 `DisplayIcon` 找回旧目录并沿用，升级后写回
  `InstallLocation`；**v1.3.0 及更早的机器级安装（Program Files）不会被自动移除**，若与新版本并存，请先在
  *设置 → 应用* 卸载旧条目。卸载程序删除自己安装的文件（不递归删除任意目录）、快捷方式、开机自启项与卸载注册表项，
  保留 `%APPDATA%\AutoDarkMode`（配置/缓存/日志）；同时清理 Wails/WebView2 在 `%APPDATA%\autodark.exe`
  的数据目录（仅删该安装自有目录，不递归删除任意自定义安装目录）。
- **自动更新**见 §3.6/README；便携版更新后会变成用户级安装版。

### 5.2 快速上手指引

1. 启动后默认开启自动切换（日出/日落 + 自动定位）；首屏 Hero 显示当前主题徽标、倒计时与太阳能弧线。
2. 若自动定位不可用：**位置**选“城市”（搜索并点选）或“手动”（填纬度/经度），改动自动保存。
3. 想固定时段：**计划**选“固定时间”，设置“深色从 / 浅色从”，改动自动保存。
4. 需要临时保持某个主题：**通用 → 主题覆盖 → 深色 / 浅色**（会一直保持到你选回“跟随计划”）；或用托盘“强制深色/
   强制浅色”。托盘的“自动”= 清除手动覆盖并恢复按计划。
5. 关闭窗口默认收起到托盘；真要退出请用托盘“退出”，或在通用里关闭“关闭时最小化到托盘”后再点 X。
6. 再次运行 exe（即使窗口收在托盘或最小化）会把已有窗口唤到前台。手动改了 Windows 主题后，自动模式会显示
   “已手动更改 · 自动切换暂停至 …”，到下一计划边界自动恢复。

### 5.3 界面导览

| 区域 | 内容与交互 |
|---|---|
| 标题栏 | 应用图标 + 名称（可拖拽/双击最大化）；最小化、最大化/还原、关闭（带本地化 tooltip） |
| Hero | 当前主题徽标（浅色模式/深色模式）；“自动切换”开关；倒计时或状态行（下一跳倒计时 / 已暂停至 / 手动覆盖 / 已关闭 / 极昼极夜）；日出/日落（或深色从/浅色从）+ 来源 + 坐标 chips；太阳能弧线（显示太阳/月亮位置）或固定时间时间轴（24h 色带 + 当前时刻指针 + 00/08/16/24 时刻度） |
| 错误条 | 位于 Hero 下，可关闭；显示保存/定位/自启/更新等错误（`×` 关闭，读屏 `role=alert`） |
| Schedule | 模式分段（日出/日落 ⇄ 固定时间）；太阳能：日出→浅色、日落→深色、今日日照、当前时段；固定时间：深色从/浅色从（time 输入）、深色/浅色时长；右上“自动保存”状态 |
| Location | 来源分段（自动 / 手动 / 城市）；自动：来源、坐标、立即探测（进度信息条）；手动：纬度、经度；城市：搜索框、已选城市、匹配列表；右上显示当前生效来源；无效草稿显示内联错误且不保存 |
| General | 主题覆盖分段（跟随计划 / 深色 / 浅色，下方提示“会一直保持到你选回跟随计划”）；语言（原生下拉）；开机自启动；关闭时最小化到托盘；自动检查更新；右上“自动保存”状态 |
| About | 版本、更新行 + 检查更新/下载/安装按钮与进度条、GitHub 仓库/发布页/打开日志目录按钮、诊断日志路径（`%APPDATA%\AutoDarkMode\app.log`）；页脚显示 `vX.Y.Z` |

**托盘菜单**：

| 菜单项 | 作用 |
|---|---|
| 已启用 | 勾选/取消“自动切换”（与 Hero 开关同一 `enabled`） |
| 打开设置 | 显示并前置设置窗口 |
| 强制深色 / 强制浅色 | 立即切换；若注册表已匹配则执行翻转式愈合（只翻系统侧，应用不闪屏）；同时会清除外部暂停 |
| 自动 | 清除手动主题覆盖并回到自动计算（`manualTheme=auto`）并立即重算应用；也清除外部暂停 |
| 退出 | 真正退出（`requestQuit`），清理托盘图标；与关闭窗口到托盘不同 |

### 5.4 常见问题

- **切换后任务栏没变**：点一次托盘“强制浅色/深色”即可当场矫正（注册表已匹配时会自动执行翻转式愈合——系统侧
  深↔浅往返，应用不闪屏）。自动模式下每次切换自带长尾广播与 3 分钟周期重播；跨主题唤醒后另有 8 秒延迟应用与 45 秒
  像素门禁安全网。历史根因见 [POSTMORTEM](POSTMORTEM.md)。
- **手动改了 Windows 主题，应用不跟了**：这是预期行为——自动模式检测到外部更改会暂停到下一计划边界并显示状态；
  到边界自动恢复，或点托盘“自动”、更换主题覆盖/重新开启自动切换、修改计划/位置等显式操作立即清除暂停。
- **自动定位失败**：按提示改用城市/手动坐标；GPS 首次会弹系统权限询问；离线时 IP 回退也会失败。
- **更新提示无法校验/缺少 sha256 摘要**：该 Release 的安装包没有可用摘要，应用拒绝自动安装；请到 GitHub Release
  页面手动下载，或等待维护者重新发布带摘要的资产。
- **更新安装失败**：查看 `%TEMP%\autodark-update.log` 的 `helper start` / `installer exit <rc>` 行；下次启动会显示
  “上次更新安装未成功（安装器退出码 N）”。可重试，或从 Release 页手动运行安装器。
- **开机不自启**：确认通用里“开机自启动”已开；查看 `%APPDATA%\AutoDarkMode\startup.log`（`booting…`/`exited`）；
  开发构建不会写自启项（预期）。
- **日志与排障**：`%APPDATA%\AutoDarkMode\app.log`（达 1MB 轮转，保留当前文件与 `.1`、`.2` 共 3 个文件）；事件目录、健康唤醒时间线与签名速查见 [LOGGING.md](LOGGING.md)。

---

## 6. 配置说明（config.json）

位置：`%APPDATA%\AutoDarkMode\config.json`（首次运行采用默认值；旧配置缺失的新字段取默认值）。v2.0.6 起：
**原子写**（同目录临时文件 + Sync + Rename）；写入前校验；**损坏/校验失败的配置不会被静默覆盖**——原文件保留、
另存 `config.json.bak`，启动只用默认值运行且不回写，并在日志记录（`config:` / `config backup:`）。`SaveConfig`
先校验再落盘，落盘成功后才发布内存；失败时内存保持旧值并返回错误；并发保存由串行化保护，不会丢更新。
合法值 0 会保留（`lat`/`lon` 不再因 `omitempty` 被省略，前端用 `typeof === 'number'` 判断是否有值）。

| 字段 | 类型 | 默认 | 校验/说明 |
|---|---|---|---|
| `enabled` | bool | `true` | 是否启用自动切换（关闭后仍保持已选的手动覆盖；见 §3.1） |
| `mode` | string | `solar` | `solar` 日出日落 / `fixed` 固定时间（未知值归为 `solar`） |
| `darkStart` / `lightStart` | string | `19:00` / `07:00` | 固定时间模式下深色/浅色开始时刻，必须 `HH:MM`；`fixed` 模式下二者不能相等 |
| `locationSource` | string | `auto` | `auto` / `manual` / `city`（未知值归为 `auto`） |
| `lat` / `lon` | float | `0` / `0` | 手动坐标；有限数且在 [-90,90] / [-180,180]；**0 是合法值**（不再表示“未设置”） |
| `city` | string | `""` | 城市规范键（英文名，对应内置城市表） |
| `autoStart` | bool | `false` | 开机自启（写 HKCU Run） |
| `manualTheme` | string | `auto` | `auto` / `dark` / `light` 持久手动覆盖 |
| `lang` | string | `""` | `""` 跟随系统 / `en` / `zh` |
| `closeToTray` | bool | `true` | 关闭窗口最小化到托盘 |
| `autoUpdateCheck` | bool | `true` | 启动后及每 6 小时自动检查 GitHub 更新（关闭不影响手动“检查更新”） |

其它文件（同目录，非配置）：`location_cache.json`（自动定位缓存）、`auto_pause.json`（外部手动更改暂停状态，
`since`/`until`/`plan`，时间为 RFC3339Nano 串；`until` 为零值时间 `0001-01-01T00:00:00Z` 表示暂停到显式恢复；到期或清除后删除）、`app.log*`、`startup.log`、`config.json.bak`（仅在配置损坏时出现）。

---

## 7. 目录结构

```
autodark/
├─ main.go / instance.go      入口、窗口选项、退出请求、单实例与唤起已有窗口
├─ app.go / scheduler.go / solar.go   状态、调度、计划边界与下一目标、NOAA 日出日落
├─ theme.go / watchdog.go / taskbarpix.go   主题写入与愈合、视觉看门狗、任务栏像素采样
├─ location.go                定位链 + 内置城市表
├─ tray.go / backdrop.go / autostart.go / about.go   托盘与电源事件、Acrylic 探测/降级、自启、链接
├─ update.go / update_dev.go / update_nodev.go   自动更新与 dev-only 测试钩子
├─ config.go / diaglog.go / i18n.go   配置校验与原子写、诊断日志、后端词典
├─ devmode_dev.go / devmode_release.go   `dev` build tag 的 devBuild 标记
├─ *_test.go                  Go 单元测试（solar/scheduler/config/theme/update/backdrop/…）
├─ frontend/
│  ├─ index.html              首帧主题设定；挂载 app 根
│  ├─ src/main.js             模板、i18n、状态渲染、自动保存、无障碍、更新 UI、窗口控制
│  ├─ src/style.css           Liquid Glass 设计 token/状态/forced-colors/reduced-motion
│  ├─ src/assets/fonts/       Inter woff2 + OFL.txt（随包，无远程字体）
│  ├─ dist/                   构建产物（嵌入 exe；由 npm run build 生成）
│  ├─ wailsjs/                Wails 生成的绑定与运行时（生成器可能漏更新，按邻近格式手补）
│  └─ package.json / package-lock.json / node_modules（仅构建时）
├─ build/
│  ├─ bump-version.ps1        事务式升位脚本（见 §8）
│  ├─ push-via-api.ps1        维护者辅助脚本（手工发布/推送用，不在 docs 主流程）
│  ├─ appicon.png / windows/icon.ico / tray/{sun,moon}.ico
│  ├─ windows/info.json       wails winres 的版本资源模板（`"0409"` 4 位 LCID）
│  ├─ windows/versioninfo.json  已废弃：当前构建不读取；仅被 bump 脚本软同步以免误导
│  ├─ windows/wails.exe.manifest / windows/wails_tools.nsh（由 wails 生成/可被重建）
│  ├─ windows/installer/project.nsi   NSIS 模板（用户级安装、迁移、静默/关闭流程）
│  └─ bin/                    构建产出（autodark.exe / autodark-amd64-installer.exe）
├─ docs/                      DESIGN / PRIVACY / LOGGING / VERSIONING / POSTMORTEM
├─ .github/workflows/build-and-release.yml   CI（见 §8，v2.0.6 未改）
├─ version.go                 const Version（真源）
├─ wails.json / go.mod / go.sum / build.bat / README*.md / .gitignore / .gitattributes
```

（历史遗留：`build/windows/versioninfo.json` 不再进入 exe 版本链路；`build/windows/rsrc_versioninfo.syso`、
`build/make-syso.ps1` 已不存在，也不应重新引入——Wails 自己由 `info.json` 生成单一 syso，见 §8。）

---

## 8. 构建与发布

发布形式（命令在 `autodark/` 目录下执行）：

```bash
# 便携版单 exe → build/bin/autodark.exe
wails build

# NSIS 引导安装包 → build/bin/autodark-amd64-installer.exe
wails build -nsis

# 或一键构建：全部 / 仅便携 / 仅安装包
build.bat
build.bat portable
build.bat installer

# 测试 / 开发
go test ./... -count=1
go test -tags autodark_dev ./...     # 含更新器 dev 测试
wails dev                            # 热重载；dev 构建不写自启、不含更新测试钩子行为
```

**版本迭代**：SemVer。每次产出新 exe 前运行 `build\bump-version.ps1 -Patch|-Minor|-Major`（至少 `-Patch`），
规则与历史见 [VERSIONING.md](VERSIONING.md)。v2.0.6 起脚本是**事务式**的：

- 先读 `version.go` 的 `const Version` 计算新版本；先校验/计算所有目标文件的新内容到内存，全部命中后统一写盘；
  写盘失败尽力回滚已写文件，避免半升级状态下重跑时多跳版本号；写后逐个验证。
- **硬目标**：`version.go`、`wails.json`（`info.productVersion`）、`frontend/package.json`、`frontend/package-lock.json`
  （顶层 `version` 与 `packages[""].version`）、`docs/DESIGN.md` 首部“版本：”。**软目标**：`wails_tools.nsh`（通常由
  wails build 按 wails.json 重新生成，手工同步只保持仓库一致）、`build/windows/versioninfo.json`（已废弃，仅同步数值）。
- **不自动改** `docs/VERSIONING.md` 的历史表——升位后人工追加一行（脚本结尾提示）。它也不会自动运行测试/build。
- 旧的“`build/windows/versioninfo.json` + 仓库根 `rsrc_versioninfo.syso` + `make-syso.ps1`”链路已废弃：exe 版本资源
  由 Wails 用 `icon + manifest + build/windows/info.json` 编成单个 `<项目名>-res.syso`；`info.json` 的 `info` 键必须是
  4 位短 LCID（`"0409"`），写 8 位 goversioninfo 风格会丢版本资源。**不要在仓库根再放第二个 syso**（会报
  `too many .rsrc sections`）。
- 其它实现备注：Wails 2.15 的 “Generating bindings” 有时报 Done 却不更新 `frontend/wailsjs/...`，新增绑定方法后若
  vite 报 “X is not exported”，按邻近函数同格式手补 wrapper 即可（运行时按方法名反射）。NSIS 需安装
  （`scoop install nsis`），`project.nsi` 必须为 UTF-8 **带 BOM**。安装包的语言选择/进程检测/迁移细节见 §3.4/§3.6
  与 NSIS 模板：`taskkill /F /IM`（无 `/T`）、重试上限 20 次、失败退出码 66（静默模式下由助手记录结果）。
- 版本呈现：设置窗口页脚 `vX.Y.Z`、About 行；exe 属性→详细信息；Windows“应用和功能”（卸载键 `DisplayVersion`）；
  `app.log` 的 `startup: version=...` 行。

**CI（`.github/workflows/build-and-release.yml`，v2.0.6 未改）**：push 到 `main` 或手动 `workflow_dispatch` → checkout
→ Go/Node → `go vet` + `go test -count=1` → 安装 Wails v2.15.0 与 NSIS → 从 `version.go` 读版本 → `wails build -nsis`
→ 上传 artifact → 创建或更新 `v<版本>` Release（`gh release upload --clobber` 覆盖已有资产；`gh release edit` 更新标题/
说明）。**已知限制**（token 无 workflow scope，本轮不改，如实报告）：同版本重跑会**覆盖**同名资产（摘要可能变化，版本号
不变）；没有显式创建指向某个 commit 的 tag/`--target`（`gh release create` 自动对默认分支 HEAD 打 tag）；没有不可变
Release/重复 tag 拒绝；workflow 级 `contents: write` + checkout 持久化凭据，权限不是最小化；actions/NSIS/WebView2
bootstrapper 未固定到校验和；自动生成的 Release 说明仍写 “per-machine install”，与实际用户级安装器不符。CI 之外
手工发布时请以最终 `version.go` 为准并核对 Release 资产摘要。
`build/push-via-api.ps1` 是维护者用 GitHub API 推送本地 HEAD 的辅助脚本：要求工作区干净；内容取自 HEAD 的 git blob
（不读工作区）；校验远端分支是本地 HEAD 的祖先/同一 tree，否则拒绝并提示 rebase；`force=false`、token 只在请求头中。
它不参与 CI，v2.0.6 只做了语法/脏工作区守卫验证，**未实际联网推送**。

**发布渠道与更新**：Release 资产放入便携 exe 与安装器后，已安装的 2.0.x（带自动更新）会发现新版本并通过 §3.6 校验；
发布资产缺 `digest` 或命名不符时应用会拒绝自动更新（可在 Release 说明里给出手动下载链接）。**不要**用不同内容覆盖
同一版本号——版本号是内容身份的一部分。

---

## 9. 关键设计决策备忘

1. **主题切换 = 注册表 + 广播**；广播必须异步；Shell 只对真实变化重绘，值一致时用翻转式愈合（只翻系统侧）。
2. **唤醒延迟 8s + tick 让行 + 无偏计数器**是跨睡眠场景的核心，不要退回“立即应用”或“有偏 tick 判断睡眠”。
3. **视觉看门狗/像素门禁**只在“高置信失配”时翻转，其余只补戳；未知状态不当作“无需处理”。
4. **并发（v2.0.6）**：决策与写入分层串行（决策锁 → 写锁），写锁内维护代号与期望值；新的主题写入路径必须同样
   遵守锁顺序与代号规则，不能用旧配置快照直接写注册表。
5. **外部手动改主题**：自动模式尊重用户的外部选择，暂停到下一计划边界（`auto_pause.json`），自身写入不得误判为
   外部更改；显式操作清除暂停；暂停期间不自动写主题。
6. **配置**：原子写、先校验后发布、损坏不静默覆盖（保留原文件 + `config.json.bak`）、0 为合法坐标；自动保存不再有
   显式保存按钮，但无效草稿绝不落盘。
7. **更新安全**：来源白名单 + 精确资产名 + 大小 + SHA-256（API digest，fail-closed），无摘要不安装；不做 Authenticode；
   用户级静默安装 + 结果标记，安装失败下次启动可见；测试钩子仅 `autodark_dev` 构建。
8. **Acrylic 只是增强**：启动时按透明/远程/高对比/节电判定，不可用就走不透明渐变；窗口类名 + PID 双校验避免误改
   其他 Wails 窗口。
9. **单实例与退出**：早期互斥 + 托盘窗口激活消息为主要唤起作用，Wails 内置锁第二层；真正退出统一走
   `requestQuit()`（绕过关闭到托盘），托盘、更新器共用。
10. **设置界面**：自动保存；Hero 状态由 `enabled` / `manualTheme` / `autoPaused` 三态优先级驱动，倒计时只在调度真正
    负责时显示；不使用旧版“显式保存 + 立即生效区”模型。2.0.4 起无指针光斑；2.0.6 强化对比度、强制色、
    键盘与错误反馈（细节见 §4）。
11. **GPS 用 PowerShell 隐藏窗口**；定位解析绝不在主循环同步执行；结果缓存 + 跳变防护。
12. **托盘自绘 Win32 + 独立线程**；图标随主题（深=月亮/浅=太阳）；Explorer 重启后重加图标。
13. **本地优先**：无遥测、无账号；联网仅定位回退与更新；隐私模型写入 PRIVACY，不夸大安全保证（无签名）。

---

## 10. 已知限制与注意事项

- **定位**：Windows 定位依赖系统位置权限与设备；首次授权由系统弹窗。IP 定位需要网络且只到城市级准确度；
  离线且无缓存定位/日出数据时自动模式算不出计划，会明确提示改手动或城市。
- **城市表**为内置静态数据（约 190 个主要城市，中英文规范键）；列表不保证覆盖所有地区。
- **手动坐标**：0,0 是合法坐标（不是“未设置”）；纬度超出 [-90,90] / 经度超出 [-180,180] 或非数字会被拒绝保存
  并显示错误。固定时间两个开始时刻相等会被拒绝。非法草稿不会落盘。
- **极昼/极夜**已处理：太阳模式当日没有日出日落时按极昼→浅色、极夜→深色处理，Hero 明确显示“极昼/极夜、全天浅/深色”，
  不再把两种情况都当作深色；此时没有下一跳边界（`nextTransition` 为空）。**夏令时**由 UTC 绝对时刻换算处理。
- **外部手动主题**：自动模式下检测到外部更改会暂停到下一个计划边界；若当地为极昼/极夜（没有下一跳）则暂停到用户显式
  恢复。暂停状态持久化（`auto_pause.json`），重启后仍生效，但若计划设置已变则忽略旧暂停；只改语言/自启不会清除暂停。
  系统侧（任务栏）单独漂移不视为用户意图，由愈合链路处理。应用关闭时（未运行）外部更改无法被检测，下次启动后首个
  真实 tick 才可能发现；启动首次 tick 不判定外部更改。
- **Acrylic 透明**需要 Windows 11 + 透明效果开启，且在远程会话、高对比模式、节电模式下停用；这些条件只在**启动时**
  采样一次，运行中改变需重启应用才会重新判定。Acrylic 不可用时 UI 仍为不透明渐变（不是系统纯色），可能在 Windows 10
  上保留 2.0 的蓝紫色调，这是预期的降级外观。DWM 探测成功不代表每个桌面/显卡环境都没有异常；如遇到渲染问题可关闭
  系统透明效果或使用高对比模式（会走不透明降级）。
- **更新**：不支持 Windows 系统代理/PAC；没有 Authenticode 签名；没有增量更新或回滚。安装器非 0 退出/无法关闭运行中
  的应用（20 次重试后退出码 66）/校验失败时，新版本不会生效（旧版仍在，可手动重试或从 Release 页下载）。
  安装器把更新包暂存于 `%TEMP%`，校验失败的安装包会被删除；失败时 `%TEMP%\AutoDarkModeUpdate-*` 与助手日志可能残留
  （见 PRIVACY）。**同版本 CI 重发会覆盖资产**（§8）：如果下载恰逢资产被替换，大小/摘要不匹配会报错而非安装不确定的
  内容，稍后重试即可。
- **发布说明**：GitHub Release 的自动生成说明（“per-machine install”）在 v2.0.6 尚未修正（workflow 未改，token 无
  workflow scope）；实际安装器是用户级，以 README/DESIGN 为准。
- **高对比/节电/远程**的 Acrylic 判定只在启动时执行；运行中切换这些系统设置，透明背景可能暂时与 UI 预期不一致，
  重启应用即可恢复。系统强制色下隐藏场景层、改走系统色（见 §4.6）。
- **触摸/小屏**：桌面布局最小窗口 820×560；按钮/标题栏命中区不是触摸优先（见 §4.10）。窄窗（≤880px）隐藏太阳弧线，
  固定时间轴仍在；**主区域图表的自适应有限**（v2.0.6 已修复旧版 solar 在窄窗显示空白固定时间轴的问题，方式为不再
  在 solar 下显示固定时间轴；不再是“两条时间轴”的预期状态）。
- **任务栏像素采样**：9×3 网格 BitBlt 读到的是任务栏区域当时可见像素；被其他窗口遮挡、全屏应用、多显示器不同缩放等
  情况可能使读数模糊——此时门禁/看门狗只补戳不翻转（保守）。采样 API 缺失时门禁降级为“未知→照常翻”（见 3.2）。
  任务栏自愈只翻系统侧（应用不闪屏），但可能有一次约 3 秒的任务栏往返。
- **没有全局快捷键**；托盘不注册热键；不提供命令行参数/脚本接口（`/S` 是 NSIS 安装器的参数，不是本应用的）。
- **平台**：仅 Windows 10/11 x64 构建与发布；`wails build` 在本机需要 Go、Node、Wails CLI、NSIS（打包安装器时）与
  WebView2 运行时。macOS/Linux 未支持。
