---
owner: @SivanCola
backup: @esengine
status: active
reviewed: 2026-12-18
---

# Fork 维护 Runbook（WS6-M）

上游 DeepSeek-Reasonix 自 2026-11-12 停止维护，终版 v2.61.0（`README.md:6`）。
本仓库为 fork 维护容器。本文件是 fork 分支、三层补丁、同步与发版的唯一权威 runbook，
实施口径以 `docs/design/AGENT_EVOLUTION_V2.md`（下称 v2）为准。

## 1. 分支与远端现状

| 项 | 现状 | 说明 |
| --- | --- | --- |
| 主分支 | `studio` | 所有本地改动的基线，对应 v2 所称 `fork/studio` |
| 上游远端 | `origin` → `esengine/DeepSeek-Reasonix` | 只做只读同步，不向其推送 |
| 镜像远端 | `xichangling-o` → `xichangling-o/DeepSeek-Reasonix` | fork 的读写镜像，发版与备份用 |

不新建 `fork/studio` 分支：`studio` 即为本 fork 的工作基线。上游保留为 `origin`，
只 `git fetch origin` 做只读同步。

## 2. 三层补丁

提交信息首行带层前缀，便于单独 revert 与按层 rebase：

| 层 | 前缀 | 含义 | 回退方式 |
| --- | --- | --- | --- |
| 本地补丁 | `local:` | 不可上游化（路径、密钥、内部集成） | 单独 revert |
| 可上游化补丁 | `upstream:` | 保持上游 commit 形态，便于 rebase | 单独 revert 或重放 |
| 私有特性 | `plugin:` | 走扩展点，不改进核心 | 关插件 |

判断一条改动属于哪一层，按 v2 7.3.3 的分层准入：

- **必须进主干（改判定语义）**：WS2 完成门（`completeOK` 条件 fail-closed）、
  WS4 预算（P90 写入 `goal_token_budget`）。这两条为 `upstream:` 层，压到最小 diff
  （单函数 + 结构体字段），判定逻辑留在独立包（`internal/verify`、`internal/estimate`）内，
  不 import 上游内部状态，便于回馈。
- **可插拔**：WS3 Repo Map（`internal/repomap`）作为可插拔索引器，默认开关关闭
  （`repomap.enabled=false`），关闭时 prompt 与改动前逐字节一致。
- **独立二进制/独立开关**：WS5 的 Runner 可独立成二进制；WS5 中继审批走独立开关
  `remote.approvals`（默认 false）。
- **展示层**：WS1 Team 工作台视图、WS5 `/m` 为 `local:` 或 `plugin:` 层。

## 3. 季度同步

- **无上游更新时**：每季度自查依赖与安全公告——`govulncheck ./...`、检查
  `go.mod`/`go.sum` 版本、核对已知 CVE；结果记入 `CHANGES_*.md`。
- **有上游更新时**：`git fetch origin` 后按层 rebase：先 `upstream:` 层，再 `local:` 层，
  最后 `plugin:` 层。冲突裁决优先级（v2 7.3.1）：

  **判定语义（WS2 完成门、WS4 预算） > 数据面（WS3 索引、WS4 校准） > 展示层（WS1 视图、WS5 `/m`）**。

  裁决结果记入当季 `CHANGES_*.md`，保留可执行的裁决记录。

## 4. 月度发版

主动降频（R6 原为周更列车，`ROADMAP.md:33`；停维后无上游可追，月度为有意降频，非照 R6 执行）：

1. 变更日志沿用 `CHANGES_*.md`，按月汇总本周期全部三层补丁。
2. 标签沿用 R1 的 `studio-v2.*`（`ROADMAP.md:28`）规则，例如 `studio-v2.62.0`。
3. 发布走 `.github/workflows/release-studio.yml`，标签签名身份与更新源参数化，
   构建步骤不变（`CGO_ENABLED=0`，见 `.goreleaser.yaml:13`）。
4. 回滚：用 tag 回退加检查点（`internal/state/checkpoint`），先回退标签再回退代码。

## 5. 准入检查（每次发版前）

- [ ] `go test ./internal/verify/... ./internal/session/control/... ./internal/state/teamboard/... ./internal/repomap/... ./internal/estimate/... ./internal/frontend/serve/...`
- [ ] `pnpm --dir desktop/frontend-next test`
- [ ] `go vet ./...`
- [ ] `go run ./tools/repolint -changed`
- [ ] 全部特性开关按预期档位（`verify.gate`、`repomap.enabled`、`estimate.enabled`、`remote.*`）
- [ ] 新增符号已在 v2 附录 A.2 或本文登记

## 6. 枚举不可混写

两套扩展枚举不是一回事，禁止混写：

- 原生 hook `Events`：14 项（`internal/ext/hook/hook.go:71-73`）
- 扩展点 `InterceptEvent`：17 项（`internal/ext/extension/protocol/enums.go:48-64`）
