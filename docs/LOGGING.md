# 诊断日志手册（app.log）— 给未来的排查者

> 适用版本：v2.0.6。用途：如果“睡眠唤醒后任务栏卡深 / 翻深闪烁 / 主题不切换 / 外部改了主题却被写回 /
> 更新装不上 / 配置坏了”类问题**再次出现**，用户告诉你现象后，先读本文，再看
> `%APPDATA%\AutoDarkMode\app.log`，应能在 10 分钟内定位到具体是哪一环坏了。

**日志目录与程序位置无关**：无论便携版、用户级安装版还是早期的机器级安装，日志始终在
`%APPDATA%\AutoDarkMode`。当前安装版是**用户级**，默认 exe 位于
`%LOCALAPPDATA%\Programs\Auto Dark Mode\autodark.exe`（在设置窗口“关于 → 打开日志目录”可直接打开日志文件夹）。
**不要再按 `Program Files` 去找当前安装版**——那只可能是 v1.3.0 及更早的机器级旧版，或完全不存在的印象。

## 0. 一句话背景（必读）

2026-09 修复过一轮睡眠唤醒类 bug，共发现**两个根因**（历史详见 [`POSTMORTEM.md`](POSTMORTEM.md) 与 DESIGN §3.2）：

1. **根因 #1（历史，已修）**：唤醒探测用有偏的 `GetTickCount64` 对比墙钟 → 探测从未触发 → 唤醒后立即写主题，
   Shell 未就绪错过唯一一次真实跳变广播 → 任务栏永久卡深。
2. **根因 #2（2026-09 实锤，已修）**：Go ticker 在睡眠期间错过的 deadline 会在唤醒瞬间**背靠背连发**——第一个 tick
   正确走“检测到唤醒 → 延迟 8 秒”，但第二个 tick 墙钟差仅 0.5 秒、被合法判为“没睡过” → **抢跑写入**（唤醒 +0.5s）→
   8 秒延迟被架空、跳变投递撞上还没起来的任务栏（`poke: delivered to 0`）、45 秒安全网因“无跳变”**没武装**。
   修复 = 唤醒应用待决期间所有 `tick` 让行（`tick: deferred`）。
3. **兜底**：45 秒安全网带**像素门禁**（采样任务栏真实颜色，已正确则跳过翻转=零闪动），翻转后有 +2s/+5s 投递阶梯，
   愈合窗口结束还有“最终定向戳”封恢复悬崖。
4. **视觉看门狗（1.3.0，2.0.6 强化）**：真实切换后 +45s/+2m 无注册表补戳、+1m/+3m/+8m/+15m 像素采样——**仅高置信
   失配才翻转**（不确定只补戳，绝不误闪）；封住“3 分钟愈合窗口关闭后外壳复发失步、无人能救”的残余洞。v2.0.6 修正
   了失配判据（旧判据永远不可能判为失配，翻转分支是死代码）；会话中遇到新的真实切换会**重新计时**，让新切换享有完整
   15 分钟覆盖。
5. **v2.0.6 新增**：主题决策/注册表写入分别串行化（`themeOpMu` / `themeWriteMu` + 翻转代号 `gen`），杜绝旧配置快照
   回写与翻转/全键 apply 交错；**自动模式下检测到应用之外改了主题 → 暂停自动切换到下一计划边界**（`auto_pause.json`）；
   配置原子写/校验/损坏备份 + 不动点；极昼/极夜与 DST 处理；更新包 SHA-256+大小+来源白名单与失败可观测。
   这些都有日志事件，见 §3。

> 历史取证版 `autodark-diag-orig.exe` 已删除；任何正式的 `wails build` 产物都自带本日志，无需专门构建。

## 1. 日志文件

| 文件（`%APPDATA%\AutoDarkMode\` 下） | 内容 | 格式 |
|---|---|---|
| `app.log` | **诊断日志**（本文主角；当前写入文件） | `[YYYY-MM-DD HH:MM:SS.mmm] 内容`，毫秒精度 |
| `app.log.1` / `app.log.2` | 轮转的历史代（当前文件达 1MB 时轮转；共保留 3 个文件：active + 2 代，最老的丢弃） | 同上 |
| `startup.log` | 启动/退出/单实例/配置载入失败的简短记录 | `YYYY-MM-DD HH:MM:SS 内容`，秒精度 |
| `auto_pause.json` | 外部手动改主题的暂停状态（非日志；`since`/`until`/`plan`，时间为 RFC3339Nano 串；`until` 为零值时间 `0001-01-01T00:00:00Z` 表示暂停到显式恢复） | JSON |
| `config.json.bak` | 仅在配置解析/校验失败时出现：损坏配置的逐字节备份（原文件保留） | 原始内容副本 |

更新器在 `%TEMP%` 中的文件：`autodark-update.log`（助手日志：`[%date% %time%] helper start`、
`installer exit <rc>`、失败另写 `installer failed rc=<rc>`）、`autodark-update.result`（安装器退出码，应用下次启动读取后
删除）、`AutoDarkModeUpdate-<random>\autodark-update.cmd`（纯 ASCII 助手）与下载的安装包。它们不是 app.log 的一部分，
排查更新问题时单独看（§5.4）。

代码入口：`diaglog.go` 的 `diagLog()`；快照函数 `themeSnapshot()` 输出 `apps=<dark|light> system=<dark|light>`
（**写日志当时**的注册表真实值，0=dark 1=light；`system` 是 `SystemUsesLightTheme`）。`app.log` 每次打开追加写入；
单行记录 `lat`/`lon` 保留 **2 位小数**（v2.0.6 起；旧版 5 位）——除了排障所需的粗粒度位置，不记录更精确的坐标，
也**不记录公网 IP**。

## 2. 健康唤醒的基准时间线（背下这个，异常才显眼）

以下摘自 2026-09-23 09:12 的真实隔夜唤醒（深色睡 4.5 小时 → 浅色唤醒，solar 模式；当时构建的事件字段与当前基本一致，
个别措辞/新增行可能不同）：

```
09:12:13.443  tick: RESUME detected (wallGap=4h30m28s runtimeGap=19s) -> arm wake apply, NO registry write now [apps=dark system=dark]
09:12:14.005  wake apply: armed, fires in 8s [apps=dark ...]
09:12:14.358  power: resume event code=0x7 -> scheduleWakeHeal      ← 电源事件通道（可能有 0x7/0x8/0x9/0x12 多条）
09:12:15.846  tick: deferred, wake apply pending [apps=dark ...]     ← 关键！第二个 tick 必须是 deferred
09:12:15.862  wake apply: already armed (coalesced)                  ← 多路信号合并
09:12:22.134  wake apply: 8s elapsed -> running applyWakeTheme       ← T+8s
09:12:22.135  wake apply: target=light before=true [...]
09:12:22.505  wake apply: applied dark=false REAL transition -> schedule stuck heal (+45s) [apps=light system=light]
09:12:22.508  stuck heal: armed, fires in 45s (target dark=false)
09:13:07.579  stuck heal: pixel gate PASSED (median=238 ... -> already correct, SKIP flip (poke only)) -> reinforce without flip   ← T+53s 零闪动
09:15:44.782  tick: healing window ENDED -> final targeted poke [apps=light system=light]   ← T+3min 悬崖封口
```

期间每 30 秒应有 `tick: healing window, registry matches -> re-broadcast` + `poke: delivered to 1 taskbar window(s)`；
每次真实写入都有 `registry: ALL keys dark=X -> apps=... system=...`；广播都有
`broadcast: WM_SETTINGCHANGE ImmersiveColorSet -> HWND_BROADCAST`。

## 3. 事件目录（按前缀 grep 即可）

### 3.1 调度、唤醒与状态（app.go / tray.go）

| 前缀行 | 含义 |
|---|---|
| `startup: version=... mode=... enabled=... manual=... darkStart=... lightStart=...` | 进程启动与**版本归属** + 配置快照（对照当前应然行为；版本规则见 [VERSIONING.md](VERSIONING.md)） |
| `config saved: mode=... enabled=... manual=... darkStart=... lightStart=...` | 用户设置落盘成功（SaveConfig）。不含位置字段；位置解析有独立的 `location:` 行 |
| `user: enabled ->` / `user: manualTheme -> ... (forceHeal=...) [...]` | 用户改了开关/强制主题（含改后注册表快照） |
| `ui: target already active dark=... -> re-broadcast only` | 设置界面点了当前已生效的主题：只重新投递，不做翻转（避免任务栏白闪） |
| `ui: automatic selected but no target to enforce -> re-broadcast only` | 设置界面选“跟随计划”但当前没有可执行目标（自动切换关闭或计划算不出）：只补投递，不翻转 |
| `ui: applyTheme FAILED: ...` | 设置界面/手动主题写主题失败（错误进入 LastError 与错误条） |
| `tick: RESUME detected (wallGap=... runtimeGap=...)` | 无偏计数器探测到睡眠（墙钟减运行时长 >30s 即判定） |
| `tick: deferred, wake apply pending` | **让行门禁生效**（根因 #2 的修复点；唤醒后 10 秒内必须出现） |
| `tick: location pending -> nothing applied yet` | 自动定位仍在后台探测（不是错误；LastError 为空）；本次 tick 不写主题，稍后重试 |
| `tick: mismatch -> applyTheme dark=X` | 常规路径：注册表≠目标 → 写入（若紧跟在 RESUME 后 1 秒内出现 = **根因 #2 复发**） |
| `tick: applyTheme FAILED: ...` | 写主题失败（权限/注册表错误）；后续会继续重试 |
| `tick: healing window, registry matches -> re-broadcast` | 唤醒/切换后 3 分钟内的周期补发（每 30s 一条） |
| `tick: healing window ENDED -> final targeted poke` | 愈合窗口关闭边沿的“最终一戳”（恢复悬崖封口） |
| `tick: skip, flip heal in flight` | 翻转进行中，调度器让位（正常） |
| `tick: desiredTheme error, nothing applied` | **计划算不出目标**（solar 定位失败等）→ 不切换主题；错误写入 LastError |
| `power: resume event code=0x..` | 托盘窗口收到 PBT_APMRESUME*（0x6/0x7/0x8/0x9/0x12） |
| `power: away-mode LEAVE/ENTER` | 现代待机唤醒方向/入睡方向（ENTER 不做任何事=设计如此） |
| `power: wake burst coalesced` / `power: wake heal path armed ...` | 5 秒内重复唤醒信号被合并；唤醒路径已武装（正常） |
| `healing window: armed for 3m0s (per-tick re-broadcast)` | 打开了 3 分钟的逐 tick 补发窗口 |
| `wait: only Xs of the requested window ran -> re-waiting ...` | **防睡眠穿透生效**：等待期间机器睡过/微睡，剩余时间重等（常见于现代待机微睡，正常） |

### 3.2 外部手动改主题 → 自动暂停（v2.0.6，`auto-pause:`）

规则：仅在自动模式（`manualTheme=auto` 且 `enabled=true`）下，比较“Apps 当前值”与“应用上次写入的期望值 / 当前应到目标”；
**只有二者都不同**才判外部更改（System 侧单独漂移不算，走愈合）。自身写入会更新期望值；flip 只改 System 侧且 tick 在翻转
期间让行；启动首次 tick 尚未建立期望值时不做判定。暂停到下一计划边界（固定时间下一次 dark/light 开始，或下一次
日出/日落）；找不到下一跳（极昼/极夜）则暂停到显式恢复。状态持久化到 `auto_pause.json`，`plan` 指纹不匹配则忽略。

| 行 | 含义 |
|---|---|
| `auto-pause: external Apps theme change detected (expectedDark=... observedDark=... targetDark=...)` | 判定发生（每次检测都会写；随后进入暂停） |
| `auto-pause: ENTER (external theme change; paused until 2026-12-16 07:00)` | 进入暂停并记下边界；`no next boundary -> paused until explicit resume` 为无边界变体 |
| `tick: external theme change -> automatic switching paused until the next planned boundary` | tick 决策里刚检测到外部更改并进入暂停 |
| `tick: auto paused after external theme change -> no write` | 暂停期间每个 tick 的正常让行日志（每 30 秒一条属预期） |
| `auto-pause: boundary reached (YYYY-MM-DD HH:MM) -> resuming the schedule` | 到计划边界：清除暂停、恢复自动写入 |
| `auto-pause: cleared -> automatic theme writes resume` | 暂停被清除（边界或显式用户操作：更换主题覆盖/选回跟随计划、重新启用自动切换、修改 Enabled/ManualTheme/Mode/固定时间/位置/City/Lat/Lon 的保存、强制应用、成功的手动定位探测） |
| `auto-pause: restored persisted pause (until ... / until explicit resume)` | 重启后恢复了未过期的暂停 |
| `auto-pause: persisted pause ignored (schedule plan changed since it was recorded)` / `persisted pause already expired -> removed` | 旧暂停不再适用，文件被移除（不算错误） |
| `auto-pause: could not persist state to ... (pause is still in force for this run)` | 写 `auto_pause.json` 失败：本次运行内暂停仍有效，只是重启后不保留 |
| `auto-pause: could not encode/persist state ...`、`could not read/remove ...`、`ignoring unreadable state file ...` | 状态文件编解码/持久化/读取/删除异常；本次运行内暂停仍有效（若已进入），不会阻止启动或恢复计划 |
| `wake apply: external theme change pause active -> skip` / `wake apply: external theme change -> paused, no write` | 唤醒延迟应用遇到暂停：不写主题 |
| `stuck heal: CANCELLED (external theme change pause active)` | 安全网取消（用户接管） |
| `watchdog[+1m sample]: abort (external theme change pause active)` | 看门狗因暂停中止会话（不再自动翻转） |

> **常见误报**：暂停期间每 30 秒的 `tick: auto paused ... -> no write` 是**预期让行**，不是卡死。到边界后应看到
> `auto-pause: boundary reached ...`，随后若是主题变化的边界会有 `tick: mismatch -> applyTheme ...` 或
> `registry: ALL keys ...`。若边界到了仍一直 `no write`，查是否改过计划（原暂停被清）或 `nextTransition` 为空。

### 3.3 8 秒延迟应用（`wake apply:`）

| 行 | 含义 |
|---|---|
| `armed, fires in 8s [...]` | 武装（首个唤醒信号，带注册表快照） |
| `already armed (coalesced)` | 合并重复信号（正常） |
| `8s elapsed -> running applyWakeTheme` | **T+8s 到点执行**。防睡眠穿透：8 秒按实际运行时间计——若机器中途微睡，此行会晚于 T+8 墙钟出现 |
| `target=X before=Y [...]` | 计算出的目标与应用前状态 |
| `applied dark=X REAL transition -> schedule stuck heal (+45s)` | **真实跳变** → 武装 45 秒安全网 + 看门狗 |
| `applied dark=X no transition` | 注册表本已一致 → **不武装安全网**。若前面刚发生过 `tick: mismatch`（抢跑），这就是根因 #2 的连带证据 |
| `skip (target=..., flipActive=...)` / `auto disabled -> skip` / `external theme change pause active -> skip` / `external theme change -> paused, no write` / `location still pending -> skip` / `desiredTheme error -> skip` | 合法的跳过原因；`applyTheme FAILED` 则为写入失败。`paused, no write` 表示延迟应用正好遇到外部更改暂停（本应随后看到 `auto-pause: ENTER`） |

### 3.4 45 秒安全网（`stuck heal:`）

| 行 | 含义 |
|---|---|
| `armed, fires in 45s (target dark=X)` | 武装（仅真实跳变后） |
| `CANCELLED (another flip in flight / registry moved / user forced / auto switching disabled / external theme change pause active / schedule moved on since the wake)` | 合法取消，括号内是具体原因 |
| `pixel gate PASSED (median=... -> already correct, SKIP flip (poke only)) -> reinforce without flip` | **门禁判定任务栏已正确 → 跳过翻转（零闪动）**，只补投递 |
| `pixel gate (median=...)` | 读数模糊(中位数 111~169)或确实卡住 → 执行翻转 |
| `gates passed -> flipHealTheme dark=...` | 执行翻转（最终防线；其后必有 `flip:` 系列行） |

### 3.5 翻转与投递（theme.go / taskbarpix.go，含 v2.0.6 并发代号）

| 行 | 含义 |
|---|---|
| `flip: START dark=X (system-side round trip, dwell 3s, gen=N)` | 翻转开始（只翻系统侧键，应用不闪）；`gen` 是启动时记录的代号 |
| `flip: superseded before step1 (captured gen=..., now=...) -> nothing written` | 在写反色之前，已有更新的全键 apply 取代本次翻转：不写任何东西（正常竞争） |
| `flip: step1 delivered, dwelling 3s with system=X` → `flip: target written, final delivery` → `flip: DONE` | 三步完成；间隔应为 ~3s |
| `flip: superseded by a newer apply during dwell -> skipping step2` | 3 秒驻留期间被 `applyTheme` 抢占：不写回旧目标（否则可能把新主题写回去） |
| `flip: Apps theme changed externally during dwell (targetDark=... appsDark=...) -> skipping step2` | 3 秒驻留期间用户从外部把 Apps 改成了与目标相反的值：跳过写回（System 留在用户选择的一侧，注册表一致）；下一 tick 会检测到外部更改并进入暂停 |
| `flip: superseded during dwell but registry inconsistent ... -> restoring full target dark=X` | 被抢占但 Apps/System 不一致：补写全键，保证不会停在“System=反色、Apps=目标”的半态 |
| `flip: request dark=X coalesced (a flip is already running, queued)` | 进行中的翻转只保留一个排队请求（同一时刻不会两个翻转） |
| `flip: step1 (opposite) write FAILED, skipping dwell` / `flip: step2 (target) write FAILED` / `flip: consistency repair FAILED` | 写注册表失败（权限/占用）；看后续 tick 是否恢复 |
| `flip: ladder re-delivery +2s/5s [...]` | 翻回后的投递阶梯（保“翻回”必达） |
| `registry: ALL keys dark=X -> apps=.. system=..` | 全键写入 + **写后快照**（快照应等于 dark=X） |
| `registry: SYSTEM-ONLY dark=X -> ...` | 仅系统侧写入（翻转第一步/手动愈合） |
| `registry: ... write FAILED` / `registry: ALL-keys write FAILED` / `registry: SYSTEM-ONLY write FAILED` | **写注册表失败**（权限/占用——写入侧故障的直接证据） |
| `broadcast: WM_SETTINGCHANGE ImmersiveColorSet -> HWND_BROADCAST` | 一次全局广播 |
| `poke: delivered to N taskbar window(s)` | 定向戳任务栏（**N=0 表示任务栏窗口此刻不存在**——唤醒早期属正常，长期为 0 = explorer 异常） |
| `tail: re-broadcast tail started (gaps 2/5/10/20/40s)` / `... already running -> queued one follow-up` | 愈合长尾启动/重复触发被合并（每次真实切换/唤醒一次，最多再排队一次） |
| `heal-apply: registry already matches -> flip heal` | 托盘“强制深/浅”在注册表已匹配时走翻转式愈合 |
| `applyTheme: begin dark=... [...]` | 全键 apply 决策开始（紧随其后的应是 registry 写入或无需写） |
| `pixel sampler: unavailable, missing procedures: ...` | 像素采样 API 缺失 → 门禁降级为盲翻（只打一次）；看门狗则相反：采样不可用只补戳不翻转 |

### 3.6 视觉看门狗（watchdog.go）

| 行 | 含义 |
|---|---|
| `watchdog: armed (tick real transition / wake real transition): pokes at +45s/+2m, samples at +1m/+3m/+8m/+15m` | 自动真实切换后武装 |
| `watchdog: already armed (cause=..., gen=N) -> extend coverage: restart in 45s` | 会话进行中又发生真实切换：重新计时，让新切换享有完整 15 分钟覆盖 |
| `watchdog: new real transition during session -> restarting 15m coverage (gen=N)` | 旧的等待被代号唤醒并按新会话重启（正常） |
| `watchdog[+45s poke]: reinforce poke` | 仅补广播/定向戳，不碰注册表 |
| `watchdog[+1m sample]: not confidently wrong -> reinforce: median=... lumas=[...] targetDark=... confident=... mismatch=false` | 正确或读数模糊：只补戳（绝不误闪） |
| `watchdog[+1m sample]: CONFIDENT VISUAL MISMATCH -> heal: ...` | 目标深色却高置信浅读数（或反之）：执行翻转愈合 |
| `watchdog[Nm sample]: sample skipped (flip in flight)` / `registry mismatch, deferred to tick [...]` | 该采样点跳过/让 tick 先处理（不视为失配） |
| `watchdog[+Nm sample]: abort (user override "dark") / abort (auto switching disabled) / abort (external theme change pause active) / abort (desiredTheme unavailable: ...)` | 用户接管/自动关闭/暂停/算不出目标 → 会话中止，不再自动翻转 |
| `watchdog: session aborted at ...` / `session aborted before completion` / `session complete (all sample points passed)` | 会话结束状态 |

### 3.7 定位、配置与界面（app.go / config.go / backdrop.go）

| 前缀行 | 含义 |
|---|---|
| `location: loaded disk cache source=... at=... lat=.. lon=..` | 启动秒读 `location_cache.json`（坐标 2 位小数） |
| `location: background resolve start (reason)` | 后台自动解析开始（冷启动 / 缓存过期 / 失败重试） |
| `location: background resolve done source=... lat=.. lon=..` / `background resolve failed (kept good cache=...): ... [kept lat=.. lon=..]` | 解析成功/失败；失败保留旧坐标，失败后 10 分钟重试 |
| `location: coordinate jump X deg CONFIRMED by second fix -> adopting (prev=.. new=..)` / `REJECTED (prev=.. new=..) -> keeping old coords, confirm probe in ...` | 单次跳变 >2° 拒收，10 分钟后二次确认；连续一致才采纳（旅行场景） |
| `location: manual detect source=... lat=.. lon=.. err="..."` | 用户点“立即探测”的结果（`err` 非空表示失败） |
| `location: background resolve discarded (stale epoch)` / `location: explicit detect result discarded (stale epoch)` | 后台/手动探测返回时，用户已改了位置设置或又点了一次探测：旧结果被丢弃（正常竞争，不写状态/缓存） |
| `config: load failed (...) -> running on safe defaults; original kept at ...\config.json, backup ...\config.json.bak` | 配置解析/校验失败：原文件保留、另存 `.bak`、本次以默认值运行且不回写；`startup.log` 同步有一条 `config load failed (running on defaults): ...` |
| `config saved: ...` | SaveConfig 校验并落盘成功（写入是原子替换：同目录临时文件 + Sync + Rename） |
| `ui: backdrop=acrylic|none transparency=... remote=... highContrast=... batterySaver=...` | Acrylic 探测结果与四个环境因子（**只在启动时探测一次**）；含义：任一因子使材质不可用就报 `none`，前端走不透明渐变 |
| `ui: backdrop probe timed out ... -> gradient fallback` | 找不到主窗口，超时后降级 |
| `ui: opened log folder ...` / `ui: cannot create log folder ...`（about.go） | 用户点了“打开日志目录”；或日志目录无法创建（随后不会打开资源管理器） |

> 配置保存失败不会写 `config saved:`（`SaveConfig` 返回错误；界面会回滚并显示错误条）。`config.json.bak` 损坏时
> 的备份只在 `loadConfig` 发现解析/校验失败时写；写入失败是尽力而为，不影响启动。

### 3.8 托盘、电源事件、自启与启动日志

- **app.log**：`tray: TaskbarCreated received -> re-adding the tray icon`（Explorer 重启后重加托盘图标）；
  `tray: CreateWindowExW failed; no tray icon will be shown`；`tray: could not load any tray icon; giving up on the tray`；
  `autostart: skipped for development binary <path>`（dev 构建不写 Run 键，正常）。
- **startup.log**（`%APPDATA%\AutoDarkMode\startup.log`）：`booting, exe=<path>`、`startup ok, exe=<path>`、`exited`；
  单实例：`single-instance mutex already held; signalling the running instance`、
  `second instance: asked the running instance to show its window` / `second instance: running instance did not answer`；
  配置损坏：`config load failed (running on defaults): <err>`。这些是排查开机自启/双开的入口。

### 3.9 更新器（update.go 与 `%TEMP%` 文件）

| 行 | 含义 |
|---|---|
| `update: check current=... latest=... state=...` | 一次 Release 检查的结果（state 可能为 uptodate/available/error；`error` 时看上一行） |
| `update: check failed: ...` | 检查失败（网络/API/超时 15s/资产不符合要求等）；错误文本同时进入 UI 更新行 |
| `update: refusing release vX: asset <name> digest invalid: ...` | 目标资产缺少合法 `sha256` 摘要（或非 sha256/格式错）→ **fail-closed**，不提供下载 |
| `update: new version available, notifying UI` | 发现可用新版本（仅自动检查路径记录）；`autodark_dev` 构建下随后可能自动下载/安装 |
| `update: downloaded <asset> -> <path> (sha256 ..., N bytes)` | 流式下载完成且大小/SHA-256 均通过；`<path>` 位于 `%TEMP%\AutoDarkModeUpdate-<random>\autodark-<arch>-installer.exe` |
| `update: download failed: ...` | 整次 `DownloadUpdate` 失败（全部 URL/尝试都失败或摘要/大小校验失败）；UI 进入 error |
| `update: download attempt 1/2 failed via https://...: ...` | 某 URL 某次尝试失败（URL 会去掉 query/fragment 再记录）；每个 URL 最多 2 次、间隔 0.8s，随后尝试 API 资产回退端点 |
| `update: kept downloaded installer ready (state=ready)` | 后台检查失败时保留已下载好的安装包（不丢弃 ready 状态） |
| `update: installing <path> (sha256 ..., N bytes)` | 安装前二次 size+SHA-256 复验通过，助手已启动，约 500ms 后应用退出；错误路径见 `update: install failed: ...` |
| `update: previous installer failed with exit code N` | 启动约 10 秒后读到 `%TEMP%\autodark-update.result` 中非 0 的安装器退出码，UI 显示“上次更新安装未成功（安装器退出码 N）…”并跳过这一轮自动检查 |
| `update: install failed: ...`（及写助手/启动助手/下载文件被换/大小或摘要不符的错误） | `state=error`、emit；已下载文件或下载目录按路径清理（见 DESIGN §3.6） |

`%TEMP%\autodark-update.log` 内容：`[date time] helper start` → `[date time] installer exit <rc>`；非 0 时另有
`[date time] installer failed rc=<rc>`。`%TEMP%\autodark-update.result` 只含数字退出码（`0` 为成功）。
下载、校验与安装的完整流程与安全模型见 DESIGN §3.6 / PRIVACY。

## 4. 病态签名速查

| 疑似问题 | 日志特征（按时间序） |
|---|---|
| **根因 #2 复发**（让行门禁失效） | `tick: RESUME detected` 之后 **1 秒内**出现 `tick: mismatch` 且**没有** `tick: deferred`；随后 `poke: delivered to 0`、`wake apply: ... no transition`、**全程无** `stuck heal: armed` |
| **根因 #1 复发**（唤醒探测失效） | 唤醒后**完全没有** `tick: RESUME detected` / `power: resume` / `wake apply: armed` 任何一行，直接出现 `tick: mismatch` |
| **任务栏卡深（写入侧）** | `registry: ... write FAILED`，或注册表快照本身与目标不符且无 `registry: ALL keys` 写入行 |
| **任务栏卡深（视觉失步）** | 注册表快照已是目标色，但用户看是旧色：查 `poke: delivered to 0`（没送达）、`stuck heal: CANCELLED (...)`（安全网被取消，看具体原因）、`pixel gate` 行的 median 是否被误判、`flip: superseded ...`（翻转被更新的 apply 取代） |
| **闪深** | `stuck heal: pixel gate (median=...)`（非 PASSED）→ `flip: START`。若门禁 PASSED 仍闪 = 门禁误判（把 median 值与截图对照阈值 110/170）；或看门狗 `CONFIDENT VISUAL MISMATCH`（目标深/浅与读数方向应相反） |
| **完全不切主题** | 反复 `tick: desiredTheme error` + `location: ... err=非空`（定位失败）；`tick: location pending -> nothing applied yet` 长时间持续（后台探测卡住？）；或外部暂停一直未清（见下行） |
| **外部改主题后应用一直不切** | 预期行为：应看到 `auto-pause: ENTER (... paused until ...)`，暂停期间周期出现 `tick: auto paused after external theme change -> no write`。到边界**必须有** `auto-pause: boundary reached ...`；没有则检查 `auto_pause.json` 的 `until`、系统时间/时区，或 `plan` 指纹是否被改过。若计划本身已变/被清，重启后 `persisted pause ignored ...` 会记录。要立即恢复：用户点托盘“自动”、选回“跟随计划”、重开自动切换或改任一计划/位置设置，应见 `auto-pause: cleared -> automatic theme writes resume` |
| **外部改主题后被应用立刻写回** | `auto-pause:` 没有 `external ... detected`/`ENTER`；反而在用户改主题后 ~30s 内出现 `tick: mismatch -> applyTheme`。看是否 `enabled` 为 false、`manualTheme` 非 auto、或用户其实用本应用（设置界面/托盘）改的主题——这些不是“外部更改”，不暂停 |
| **配置损坏/设置丢失** | `config: load failed (...) -> running on safe defaults; original kept at ...`（原始文件仍在，另有 `config.json.bak`）。此时界面是默认值且**不会回写**旧文件，直到用户显式保存新设置；修复时手工改 `config.json` 后重启。`config saved:` 缺失但界面已变 → 保存失败（看错误条/是否磁盘只读） |
| **更新检查总是失败** | 先看 `update: refusing release ... digest invalid`（资产缺摘要，属 fail-closed 预期，需从 Release 页手动下载）或 `update: check failed: ...`（网络/代理/超时/缺少 `autodark-amd64-installer.exe` 资产）。`%TEMP%` 无 `autodark-update.*` 表明还没进入下载/安装阶段 |
| **更新下载/校验失败** | `update: download attempt ... failed via ...`（逐个 URL 尝试失败；检查是否被代理/防火墙拦截、`objects.githubusercontent.com` 是否可达）、`下载大小不符`/`sha256 校验失败` 相关错误会出现在 UI 更新行；下载目录/文件在失败路径上会被删除（`update: install failed...` 若发生在助手启动后，应看 `%TEMP%\autodark-update.log` 是否生成） |
| **更新安装后还是旧版 / 无提示** | 看 `update: previous installer failed with exit code N`（应用下次启动约 10 秒后）；再看 `%TEMP%\autodark-update.log` 的 `installer exit <rc>` 与 `installer failed rc=`、`%TEMP%\autodark-update.result` 是否残留。退出码 66 = 安装器无法结束正在运行的应用（超过 20 次重试），常见于以管理员身份运行的旧实例或安全软件拦截。若安装器成功但没重启：检查开始菜单快捷方式 `%APPDATA%\Microsoft\Windows\Start Menu\Programs\Auto Dark Mode.lnk` 或默认安装目录的 exe（助手按此顺序重启） |
| **看门狗“该翻没翻”** | v2.0.6 之前 `CONFIDENT VISUAL MISMATCH` 永远不出现（旧判据是死代码）；现在应看到该行。若只有 `not confidently wrong -> reinforce`，看 `confident=` 与 `median=`：读数在 111–169 模糊带、采样 API 不可用或目标判断不符都只补戳——这是保守设计，不是漏报 |
| **现代待机微睡误判** | 大量 `wait: ... re-waiting` 但 `runtimeGap < 30s` 未触发 RESUME——正常，阈值设计即防此 |

## 5. 排查 Playbook（拿到现象后按序执行）

1. **让用户跑只读命令拿现场注册表**（点托盘修复**之前**！）：
   ```powershell
   Get-ItemProperty 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Themes\Personalize' | Select-Object AppsUseLightTheme,SystemUseLightTheme,SystemUsesLightTheme
   ```
   （0=dark 1=light。apps 跟应用、system 跟任务栏。）
2. 打开 `app.log`，**找到用户报告的唤醒/操作时刻**（搜 `RESUME detected` 或报告时间），对照 §2 基准时间线逐行核对：
   armed → deferred → T+8 elapsed → REAL transition → stuck heal armed → pixel gate → healing window ENDED。
   如果是“外部改了主题却没被写回/被写回”：搜 `auto-pause:` 和 `tick: external theme change`。
3. 哪一行缺失/变味 → 用 §4 签名表定位故障环 → 到 §3 查该行的确切含义。
4. 还不够 → 全文 grep `FAILED|CANCELLED|error|unavailable|superseded` 收集异常行；同时看 `startup.log` 里的
   `booting, exe=` / `startup ok` / 单实例提示，确认用户运行的确实是**当前**安装版（exe 路径），而不是旧 Program Files
   遗留或便携版。
5. **更新问题**：另看 `update:` 行与 `%TEMP%\autodark-update.log` / `.result`，按 §4 更新条目排查；先确认
   “设置 → 应用”里的安装位置是 `%LOCALAPPDATA%\Programs\Auto Dark Mode`（用户级）而非旧机器级目录。
6. **配置问题**：确认 `%APPDATA%\AutoDarkMode\config.json` 是否还在、是否有 `config.json.bak`、`startup.log` 里有没有
   `config load failed`；不要直接删 `.bak`，先复制保存。
7. 复现取证技巧：临时把配置切成固定时间模式、把“深→浅”边界设在当前时间 +6 分钟，合盖睡 6 分钟再开（跨边界睡眠），
   5 分钟内可稳定复现原场景（测完改回 solar）。测试“外部更改暂停”时：自动模式下用 Windows 设置改主题，等待/观察
   `auto-pause: ENTER` 与 Hero 的暂停状态；想立刻恢复就点托盘“自动”或选回“跟随计划”。**测完请恢复用户原设置。**

## 6. 关键常量与代码位置

| 常量 | 值 | 位置 |
|---|---|---|
| 调度周期 | 30s | `app.go` runLoop / `tick` |
| 唤醒判定阈值（墙钟−运行时） | >30s | `app.go` `resumeDetected` |
| 唤醒延迟应用 | 8s（按实际运行时间） | `app.go` `wakeApplyDelay` |
| 愈合重播窗口 | 3min | `app.go` `wakeHealWindow` |
| 安全网延迟 | 45s | `app.go` `stuckHealDelay` |
| 翻转暗态驻留 | 3s（**勿改小**：两次反向写入过近会丢第二跳→复现卡死） | `theme.go` `flipHealPause` |
| 投递阶梯 | +2s / +5s | `theme.go` `runFlip` |
| 广播长尾 | 2/5/10/20/40s（防睡眠穿透） | `theme.go` `healShellAfterResume` |
| 像素采样 | 9×3 网格、亮度中位数；深色判定 <128；高置信 ≤110 / ≥170 | `taskbarpix.go` |
| 看门狗采样点 | +1m/+3m/+8m/+15m（补戳 +45s/+2m）；仅自信失配才翻转；新真实切换重排整会话 | `watchdog.go` `visualWatchPlan` / `armVisualWatchdog` |
| 主题锁顺序 | `themeOpMu → a.mu / flipMu / themeWriteMu`；dwell 不持写锁 | `theme.go` 顶部注释 |
| 外部暂停 | `auto_pause.json`（`since`/`until`/`plan`）；无下一跳时 `until` 为零值时间（`0001-01-01T00:00:00Z`）=显式恢复 | `app.go` `autoPauseFile` / `pauseGateLocked` |
| 定位失败重试 | 每 10min（后台） | `app.go` `locationRetry` |
| 定位成功刷新 | 每 6h（后台） | `app.go` `locationRefresh` |
| 坐标跳变拒收/确认 | >2° 拒收 / ≤0.5° 二次确认 | `app.go` `locationJumpLimit/Confirm` |
| 日志轮转 | 1MB × 3 个文件（active + `.1` + `.2`） | `diaglog.go` |
| 自动更新检查 | 启动 10s 后首次、每 6h；检查 15s 超时；单次下载尝试 4min、每 URL 2 次、整体 10min | `update.go` |
| 更新资产 | 精确 `autodark-<GOARCH>-installer.exe`；size + `sha256`（release API digest）；HTTPS 白名单 4 个主机；重定向 ≤5 跳 | `update.go` `expectedInstallerAssetName` / `trustedUpdateHosts` / `isAllowedUpdateURL` |
| 更新临时文件 | `%TEMP%\AutoDarkModeUpdate-<random>\autodark-update.cmd`；日志/结果 `%TEMP%\autodark-update.log` / `.result` | `update.go` |
| 安装目录 | 用户级默认 `%LOCALAPPDATA%\Programs\Auto Dark Mode`；`InstallLocation`/旧 `DisplayIcon` 迁移 | `build/windows/installer/project.nsi` |

事件产生点：`app.go`（tick / auto-pause / wake apply / stuck heal / watchdog 武装 / 配置 / 定位）、
`theme.go`（registry / broadcast / tail / flip / poke / wait）、`watchdog.go`（watchdog:*）、
`tray.go`（power:* / tray:*）、`taskbarpix.go`（pixel sampler）、`update.go`（update:*）、`backdrop.go`（ui: backdrop）、
`diaglog.go`（写入与轮转）。

## 7. 隐私提醒与清理

- 日志含解析到的**经纬度（2 位小数，约 1km）**、可执行文件路径（含用户名）、主题状态、更新步骤与时间戳；**不含**
  公网 IP、截图或键盘输入。对外分享前请遮盖位置与用户名路径（详见 [`PRIVACY.md`](PRIVACY.md)）。
- 清理：先退出应用，再删除 `%APPDATA%\AutoDarkMode\app.log*`、`startup.log`、`location_cache.json`（可保留
  `config.json`）；日志下次启动重建。`auto_pause.json` / `config.json.bak` 只在对应情形存在，用户不需要它们时可删除
  （删 `auto_pause.json` 等于放弃暂停，重启后按计划走）。
- 卸载程序不会删除 `%APPDATA%\AutoDarkMode`；也不删除 `%TEMP%` 中可能残留的更新文件。更新安装失败后请一并检查
  `%TEMP%\AutoDarkModeUpdate-*` 与 `autodark-update.log` / `.result`。
