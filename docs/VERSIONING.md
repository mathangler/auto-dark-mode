# 版本迭代规则（VERSIONING）

> 本文是版本号的**唯一规则来源**。执行工具：`build\bump-version.ps1`。
> 出现疑问时先读这里；每次升位须先向用户报告“建议版本 + 理由”并获确认。

## 1. 方案

**SemVer** `MAJOR.MINOR.PATCH`，显示格式 `vX.Y.Z`（页脚 / 关于行）/ `X.Y.Z`（exe 属性、NSIS、日志）。

## 2. 升位规则（构建导向）

| 位 | 触发 | 例 |
|---|---|---|
| **MAJOR** | 破坏性：配置格式不兼容、移除/重命名既有功能、UI 结构性重做 | — |
| **MINOR** | 新增功能或行为机制（向后兼容） | 像素门禁、设置页页脚版本号 |
| **PATCH** | 修复 / 内部加固 / 可观测性 / 构建链调整；**每个新 exe 构建前的保底 +1** | 并发写修复、更新校验、无障碍修复 |
| **不升位** | 纯文档 / 注释 / 聊天产出（无新 exe 产物） | LOGGING.md、本文自身 |

**铁律：每次产出新 exe 之前必须执行脚本（至少 `-Patch`）。**

## 3. 协作流程（我判断 → 你确认 → 执行）

1. 我判断本次改动性质，报告：**"建议升到 vX.Y.Z，理由：…"**；
2. 用户确认（或改判）；
3. 运行 `build\bump-version.ps1 -Patch|-Minor|-Major`。脚本是**事务式**的：先读 `version.go` 的 `const Version`
   计算新版本，把每个目标文件的新内容在内存中全部算好并确认 pattern 命中，再统一写盘；写盘失败时尽力回滚已写文件并
   以非零退出，避免“version.go 已变、其它文件还是旧版本”的半升级状态（否则修复后重跑会多跳一个版本号）。写后逐个
   读取验证。exe 属性与 NSIS 版本随 `wails.json` 构建时自动流转，无需额外步骤；
4. 在本文 §5 历史表**人工追加一行**（日期 / 版本 / 一行要点）。**脚本不会自动改历史表**，也没有自动 commit 的步骤；
5. 构建（`wails build` 或 `wails build -nsis`）并验证（页脚 / About / exe 属性 / NSIS DisplayVersion / 日志 startup 行）。

## 4. 同步位置清单（脚本管辖）

| 文件 | 位置 | 供给谁 |
|---|---|---|
| `version.go` | `const Version`（**真源**） | Go 后端、页脚与 About（`GetVersion` 绑定）、`app.log` startup 行 |
| `wails.json` | `info.productVersion` | exe 文件属性（经 `build/windows/info.json` 模板，Wails 构建期生成 syso）、**NSIS `DisplayVersion`**（`wails build -nsis` 注入） |
| `frontend/package.json` | `version` | 前端包一致性（不对外显示） |
| `frontend/package-lock.json` | 顶层 `version` 与 `packages[""].version` | npm lock 一致性（不对外显示） |
| `docs/DESIGN.md` | 首部“版本：” | 文档标称 |
| `build/windows/installer/wails_tools.nsh` | `INFO_PRODUCTVERSION` | **软目标**：该文件由 wails 生成，通常 `wails build` 会按 wails.json 重新生成；手工同步仅为仓库一致。缺失/pattern 不命中只告警 |
| `build/windows/versioninfo.json` | `FixedFileInfo` 的 Major/Minor/Patch/Build、`FileVersion`、`ProductVersion` | **已废弃**：当前构建**不读取**它（软目标，只同步数值以免陈旧元数据误导工具）。不再有 `make-syso.ps1` / 仓库根 `rsrc_versioninfo.syso` 同步链路 |

> exe 文件属性的链路是 `wails.json info.productVersion` → 构建时渲染 `build/windows/info.json` 模板 →
> Wails/winres 编入构建期生成的单个 syso。**bump 只需管上表 7 个文件**；
> `info.json` 内是模板，无需同步。注意 `info.json` 的 `info` 键必须是 4 位短 LCID `"0409"`（坑见 DESIGN §8）。
> **不要**在仓库根放第二个 syso（`too many .rsrc sections`）；`build/windows/rsrc_versioninfo.syso`、
> `build/make-syso.ps1` 不存在，也不应重新引入。

**版本呈现面**：设置窗口页脚 `vX.Y.Z` 与 About 的 Version 行（`GetVersion` 绑定）· 右键 exe→属性→详细信息 ·
Windows“应用和功能”（用户级卸载键 `DisplayVersion`）· `app.log` 的 `startup: version=...` 行。

**不随 bump 同步**：README / README.zh-CN 不在版本表内（它们不写死当前版本，只链接 VERSIONING）；`docs/LOGGING.md`、
`docs/PRIVACY.md`、`docs/POSTMORTEM.md` 中的“适用版本”是人工维护的文字，不参与脚本。本规则文档自身不参与版本号变化。

**文件保留说明（2.0.6）**：`build/windows/versioninfo.json` 仍在仓库中且仍会被脚本软同步（当前构建链不读取它）。
如果未来删除它，脚本的软目标会告警并跳过，无需改流程；删除时应同时从本表与本说明中移除。

## 5. 版本历史

> 每行格式：`日期 | 版本 | 一行要点`（详细设计/行为说明看 DESIGN 对应章节与 git 记录，不在表内展开多句长文）。

| 日期 | 版本 | 要点 |
|---|---|---|
| 2026-09-15 | 1.0.0 | DESIGN.md 标称的初始版本（从未落到 exe 属性） |
| 2026-09-23 | 1.1.0 | 唤醒卡深双根因修复 + 常驻诊断日志 + 像素门禁 + 同类加固（已部署构建；当时 exe 属性仍显示 1.0.0，版本体系尚不存在） |
| 2026-09-23 | 1.2.0 | 首个版本化构建：设置页页脚版本号、`GetVersion` 绑定、`app.log` startup 行带版本、本规则文档与升位脚本 |
| 2026-09-23 | 1.2.1 | 修复启动黑窗/点击无响应：定位解析移出 Wails 主循环 + `location_cache.json` 磁盘缓存秒回 + 启动首 tick 异步 + 刷新失败保留旧坐标 |
| 2026-09-24 | 1.3.0 | 视觉看门狗（+45s/+2m 补戳、+1m/+3m/+8m/+15m 采样，**仅高置信失配才翻转**）封“愈合窗口后外壳复发”洞；定位：成功缓存 6h 节流（终结 10 分钟无限刷新）、坐标跳变 >2° 拒收需二次确认（防 1000km 级坏 fix）、解析日志带坐标；冷启动重复解析守卫（1.2.1 攒批） |
| 2026-11-11 | 2.0.0 | **UI 结构性重做**：iOS/macOS 26 液态玻璃风格（Acrylic 真透桌面、卡片近全透明仅靠描边区分、指针光斑、弹簧动效）、自定义标题栏 + 内联 SVG 图标 + Inter 字体、日光/月光弧线示意图、两列布局 + 关于区；**新增应用内自动更新**（GitHub Release 判定、下载进度、静默安装并重启，安装器改为用户级免提权）；修复跨本地午夜时“日出晚于日落”被误判为永久深色；移除全局置顶（点窗口外可切走） |
| 2026-11-11 | 2.0.1 | 修复切换语言后“更新”状态行不跟随翻译（该行由翻译片段动态拼接，不在 `data-i18n` 遍历范围内，改为语言切换时用缓存状态重绘） |
| 2026-11-11 | 2.0.2 | 更新包下载增加回退链路：`github.com` 直链不可达时改用 `api.github.com` 资产端点（部分网络只放行 API 域名）；两种地址都失败才报错 |
| 2026-11-11 | 2.0.3 | 修复静默安装不执行：更新助手原先与应用同进程树，应用退出时被连带结束；改为 `start` + `DETACHED_PROCESS` 独立进程，并用 `ping` 等待（无控制台时 `timeout` 会失败），助手写 `%TEMP%\autodark-update.log` 便于诊断 |
| 2026-12-02 | 2.0.4 | 交互细化：移除跟随鼠标的光斑高光；为按钮/分段/下拉/开关/列表项增加统一的悬停反馈（强调色描边 + 外圈光晕 + 上浮、按下回落、`cursor: pointer`），提升可点击性 |
| 2026-12-02 | 2.0.5 | 修复下午时段“已过去时间”进度线与太阳图标错位：太阳按椭圆参数角定位，进度线却按路径弧长比例绘制，二者在椭圆上不相等（p=0.25 超出 16px、p=0.70 短 15px）；改为按参数角对应的真实弧长（数值积分）绘制，线端始终与太阳重合，夜间月亮轨迹同步修正 |
| 2026-12-15 | 2.0.6 | 主题写锁/翻转代号与“外部手动改主题暂停至下一计划边界”；配置原子写、校验与损坏备份；极昼极夜与 DST、看门狗判据修正；更新 SHA-256+大小+来源白名单与失败可观测、旧安装目录迁移；UI 对比度/高对比/键盘/错误反馈与自动保存；单实例唤起、托盘恢复、Acrylic 降级边界；文档重写（设计系统、PRIVACY、POSTMORTEM、LOGGING） |
