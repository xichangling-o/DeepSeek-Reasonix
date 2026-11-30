---
owner: @esengine
backup: @SivanCola
status: active
reviewed: 2026-11-29
---

# Reasonix Studio 性能修复 —— 剩余工作交接书

> 生成时间：2026-11-29
> 仓库：`D:\ItSoft\github_project\DeepSeek-Reasonix`（分支 `studio`）
> 用途：交给其他软件/代理继续实施。**工作区中已有未提交的半成品改动，见第 2 节，不要重做，先验证。**

---

## 1. 背景

Reasonix Studio = Electron 外壳 + Go 内核（`reasonix-studio-host.exe`）+ React SPA（`desktop/frontend-next`）。
用户报告的问题按优先级：

1. 打开历史会话 CPU 高、加载慢（1-5s）
2. 任务结束 CPU 不释放
3. 空闲时 CPU 不降到 1% 以下
4. 滚轮浏览历史会话 CPU 飙高
5. 鼠标定位输入框时 CPU 瞬间飙升

已完成并交付（不用再动）的项见第 6 节。

---

## 2. 工作区当前状态（关键！）

以下改动**已写入工作区但未跑全量验证、未提交、未打包**。接手方任务的第一步是：跑测试 → 修复失败 → 构建安装包。

| 改动 | 文件 | 状态 |
|---|---|---|
| A1 themes 服务端签名缓存 | `internal/frontend/serve/themes.go`、新增 `internal/frontend/serve/read_state_signature.go` | 代码已写；`go test ./internal/frontend/serve/ -run "Theme\|Appearance"` 已通过；**未跑全量 serve 套件** |
| A2 appearance 服务端签名缓存 | `internal/frontend/serve/appearance.go` | 同上 |
| C1 冷缓存通知去重（同路径 1 分钟窗口） | `internal/session/control/projection_bind.go`（`maybeColdResumePrune`）、`internal/session/control/controller.go`（字段 `coldAnnouncedFor/coldAnnouncedAt`） | 代码已写；**无测试，未跑包测试** |

### 注意事项
- 仓库纪律（`REASONIX.md`）：**测试先行**、`go run ./tools/repolint -changed` 必须 clean、注释英文且 ≤3 行、800 行文件上限、sensitive 路径清单（本清单不涉及）。
- A1 缓存的已知缺口（注释中已声明）：已安装插件包**内部** manifest 的就地编辑检测不到；主题包 manifest 编辑、安装/删除/启用状态变更都能检测。
- 临时文件待删除：`internal/session/control/zzz_mcp_timing_tmp_test.go`、`internal/ext/theme/zzz_theme_timing_tmp_test.go`。

---

## 3. 未完成任务清单（按优先级）

### P0-1：为 A1/A2 写行为测试 + 全量验证

**要求**：
- themes 测试：在 `theme.Dir()`（`config.MemoryUserDir()/themes`，测试环境指向 temp）写入 pack A → GET 列表含 A → 新增 pack B → 再 GET 含 B（钉住签名失效正确性）。
- appearance 测试：写入配置值 → GET → 保存不同值（走 handler）→ 再 GET 反映新值。
- 跑：`go test ./internal/frontend/serve/ ./internal/session/control/`（serve 全套约 12-15 分钟，**输出必须完整落盘，禁止 `| tail` 截断**）。

**验收**：全绿；repolint clean。

---

### P0-2：C1 的测试

在 `internal/session/control/adopt_notice_test.go` 模式基础上（已有 `coldNoticeController`、`coldNotices` 助手）：

```
TestTwoResumesAnnounceColdOnce：c.Resume(loaded,path) 两次 → coldNotices == 1
TestResumeOfAnotherSessionAnnounces：resume 另一 path → 再 announce（== 2）
```

跑：`go test ./internal/session/control/ -run "Cold|Resume|Adopt" -count=1`，再全包。

---

### P0-3：构建新安装包（等 P0-1/P0-2 全绿后）

```bash
# 1. 前端（仓库根）
cd desktop/frontend-next
node node_modules/typescript/bin/tsc -b          # 必须零错误
node node_modules/vitest/vitest.mjs run          # 958 文件全绿；完整落盘
node node_modules/vite/bin/vite.js build

# 2. 内核宿主（注入版本号，防自更新覆盖）
cd ../electron
REASONIX_VERSION=2.61.0 pnpm build:host

# 3. 打包（产物在仓库根 dist/）
pnpm exec electron-builder --win nsis zip -c.extraMetadata.version=2.61.0
```

**验收**：
- `dist/ReasonixStudio-windows-amd64-installer.exe` 时间戳是新的；
- `powershell "(Get-Item '…\dist\win-unpacked\Reasonix Studio.exe').VersionInfo.ProductVersion"` == `2.61.0.0`；
- `cmp dist/win-unpacked/resources/bin/reasonix-studio-host.exe desktop/electron/bin/reasonix-studio-host.exe` 一致。

**环境陷阱**（已踩过）：
- node_modules 是 **pnpm 10** 装的（store `D:\.pnpm-store\v10`）。加新依赖必须 `npx -y pnpm@10 add <pkg>@<lockfile中精确版本>`；用 pnpm 11 会要求清空重装。
- `pnpm build` 可能被 pnpm 的 verify-deps 钩子超时卡住 → 直接 `node node_modules/vite/bin/vite.js build` 和 `node node_modules/typescript/bin/tsc -b`。
- electron-builder 首次可能因网络下载超时失败 → 重试即可（缓存后成功）。

---

### P1-1：treewake 去抖（修"鼠标定位输入框 CPU 尖峰"）

**问题**：窗口 focus/visibilitychange → `refreshPanes()` → `GET /runtimes`(服务端 0.5s) + `GET /tree`(0.94s) + 每窗格 peers 刷新。两个窗口切换焦点就触发一轮 ≈1.5-2s 服务端 CPU 尖峰。

**文件**：`desktop/frontend-next/src/ui/treewake.ts`（`WAKE_WINDOW_MS=1000`、`WAKE_SETTLE_MS=100`），调用方 `App.tsx` 的 `refreshPanes`（已 singleFlight）。

**实现方向**：给 `refreshPanes`/`reloadTree` 加最小刷新间隔（如 10s）：距上次成功 <10s 的唤醒直接复用上次结果；`session_tree_changed` 事件触发的刷新不受此限（那是真实变更）。测试：fake timers 下连续两次 focus 只发一轮请求。

---

### P1-2：pprof 独立未门控监听（D）

**问题**：
- `REASONIX_DEBUG_PPROF=1` 时 pprof 路由已挂（`internal/frontend/serve/debug_routes.go`）；
- 但主监听被 loopback 凭证门挡住（403 `loopback.unauthorized`，令牌只走管道不落盘），外部无法采剖面。

**实现方向**：
- 在 `cmd/reasonix-studio-host/main.go` 创建主监听处（`bind`/`serve` 函数，搜索 `serve.NewLoopbackGate`），当环境变量为 1 时**额外**监听 `127.0.0.1:0`；
- 只挂 `/debug/pprof/*` 的裸 handler（不经 gate），把 `http://127.0.0.1:<port>/debug/pprof/` 打到日志；
- 主门禁不动（sensitive 边界：`internal/frontend/serve` 不在 sensitive 清单，但改动需谨慎评审）。

---

### P1-3：composer 嵌套仓库 chip（C2）

**问题**：工作区根是"包含多个仓库的父目录"时（如 `ACCOUNT_SERVER_GIT/account-server/.git`），composer 分支 chip 显示"非 Git 仓库"（`desktop/frontend-next/src/ui/BranchChip.tsx`），而右侧面板能列出嵌套仓库。

**原因**：chip 消费 `GET /workspace/git`（不带 repo 参数 → `workspaceRepo(ctl)` 用工作区根，`internal/frontend/serve/changes.go:141-146`）；根目录无 `.git` → `repo:false`。

**实现方向**：
- `GET /git/repos` 已存在（`internal/frontend/serve/commit.go:15`，返回目录下发现的仓库清单）；
- 在 `Pane.tsx:389` 的 `port.workspaceGit()` 调用处：当结果 `repo:false` 时改查仓库清单，若存在嵌套仓库则以第一个（或用户选择）仓库的身份展示分支 chip；
- 需要 UI 交互测试（嵌套仓库工作区 → chip 显示分支而非"非 Git 仓库"）。

---

### P2-1：三条 `/tree/events` 流合流（B1）

**问题**：`App.tsx:233-238`、`ui/peerthreads.tsx:26`、`ui/RecentSessions.tsx:36` 各自 `watchTree` 打开独立 EventSource（`src/port/tree_events.ts`），三条常驻 SSE 占用浏览器 6 连接/源预算。

**实现方向**：`tree_events.ts` 内做模块级共享 EventSource + 订阅者集合（首个订阅开、最后一个退订关）。测试：三个订阅者 → 一条连接；退订后关闭。

---

### P2-2：转录内搜索防抖（B2）

**文件**：`desktop/frontend-next/src/ui/useHistoryPages.ts:20-24` — `useHistorySearch` 的 effect 依赖 `query` 无防抖，每击键链式 `GET /history/page`。加 250ms 防抖（参照同文件 `railsearch`/`ContentMatches` 的既有模式）。

---

### P2-3：子代理/后台任务页节奏（B3）

**文件**：
- `src/ui/AgentRunView.tsx:36-38` — `read(page.next)` 无间隔链式翻页 + live 时 1.5s 轮询无上限。
- `src/ui/JobRunView.tsx:40-46` — 2s 轮询；错误（非 `job.not_running`）时 4s 永续重试。

**实现方向**：翻页之间加小延迟（如 100ms）或改为虚拟滚动按需拉取；轮询在 tab 隐藏或 run 结束后停止；错误重试加上限（如 8 次）或改为可见性门控。

---

### P3（设计级，暂不实施）：巨型会话亚秒级打开

打开会话仍是同步全量物化（100MB 日志实测 ~2.0-2.3s，其中 encoding/json 解码是固有成本）。正解是延迟物化：

- UI 先由 display read model（`internal/state/sessionstore/session_display_read_model.go` / `refreshSessionDisplayIndex`）渲染，控制器后台物化全量转录；
- **回合开始前门闩**（等全量完成才允许开跑）+ 保存路径同样门闩；
- 需要先写设计（门闩位置、错误身份、checkpoint 币值协议），并按 `internal/assembly/boot/effect_test.go` 模式补效果测试；
- **不要在未设计的情况下动**。

---

## 4. 已调查后关闭的项（不要重开）

| 项 | 结论 |
|---|---|
| `/rt/{id}/mcp` 单次 9.2s | 实测 `config.LoadForRootReadOnly` 仅 7-8ms；20 次请求全部发生在回合运行期间 → 是**控制器锁排队**，空闲态不触发，非 idle CPU 来源。 |
| bulk 取帧优化 | `session_replay_reader.advance` 已按块喂字节（318ms/99MB ≈ 3.2ns/字节），无收益，已明确不做。 |
| 压缩阈值下调 / autosave 增量 / peer-mail | 证据不足或未量化，用户侧已撤下。 |

---

## 5. 关键实测数据（决策依据）

| 指标 | 数值 | 来源 |
|---|---|---|
| `config.Load()` 单次 | **214ms**（7 个插件包合并） | 本机实测（temp 测试） |
| `theme.List()` 单次 | 18-26ms（12 个包） | 本机实测 |
| `/host/settings/themes` 处理时长 | 1.7s/次 × 482 次 ≈ 819s（90 分钟窗口） | 宿主日志聚合 |
| `/host/settings/appearance` | 1.6s/次 × 501 次 ≈ 808s | 同上 |
| `/tree` 单次 | 0.94s × 532 | 同上 |
| `/runtimes` 单次 | 0.5s × 523 | 同上 |
| 宿主 CPU 累计 vs 请求时长和 | 2526s vs 2790s（对上） | 同上 |
| 100MB 会话打开 | 全量 2.2-2.7s → 引导后 2.0-2.3s | 本机实测 |
| 空闲基线 | 修复前 ~10% → 修复后（用户确认）已下降 | 用户反馈 |

日志位置：`C:\Users\xichangling\AppData\Roaming\Reasonix Studio\io.reasonix.studio.*\logs\host.log`（含每请求 `method/path/status/duration` 行，可直接聚合）。

---

## 6. 已交付项（背景，不要重做）

1. **技能发现**：插件根 `requireFlatMarker`（`internal/ext/skill/skill.go` + 回归测试）
2. **内核打开路径**：index 引导解码（`session_replay_guided.go`、`LastReplaceOffset`）+ blob 128MB LRU（`session_image_blobs.go`）+ 4 个回归测试
3. **pprof 开关**：`debug_routes.go`（`REASONIX_DEBUG_PPROF=1`）
4. **前端轮询降频**：`/share` 可见性门控、peers 2s→10s、tray 5s→15s、`/status` 隐藏时暂停
5. **Markdown 渲染缓存**：`markdown_cache.ts`（hast 缓存+现场解析+字节预算 120 块/48KB 上限+异常回退）+ hljs schema 放行 + 3 个测试
6. **白屏回归修复**：字节预算 + try/catch 回退（用户已确认白屏消失）

全部包含在 **17:21 构建的安装包**：`dist\ReasonixStudio-windows-amd64-installer.exe`（141,914,994 字节，版本 2.61.0）。

---

## 7. 验收标准（整体）

1. 内核空闲 CPU（无任务、开窗）**< 1%**；鼠标定位输入框不再有秒级尖峰
2. 打开会话不再出现冷缓存通知 ×2
3. `go test ./internal/state/sessionstore/ ./internal/frontend/serve/ ./internal/session/control/ ./internal/assembly/boot/` 全绿（boot 中 `TestCompositionLinkedExtensionResources` 是沙箱建链接权限导致的**预存环境失败**，stash 基线已证明与本工作无关，可忽略）
4. 前端 958 文件 / 7189+ 测试全绿、`tsc -b` 零错误
5. `go run ./tools/repolint -changed` clean（不得用 `-allow-widen`）
6. 新安装包验收通过（版本 2.61.0、宿主二进制与源码构建一致）

---

## 8. 回退保障

- 2.59.0 完整备份：`D:\ItSoft\ALL_CONNECTION\AI_TOOLS\Reasonix\install\Reasonix Studio 2.59.0-backup`（内含 `回退说明.txt`）
- 本地构建注入版本 `2.61.0`（等于官方最新），防止自更新通道用未修复的官方包覆盖本地构建。
