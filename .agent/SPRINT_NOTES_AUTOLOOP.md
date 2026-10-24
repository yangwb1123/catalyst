# Sprint notes — self-use gate repair + parallel auto-loop

## P0 — 自用阻断修复（验收基础设施，2026-10-21）

目标：让 `forge accept` 在**新建项目**和本仓都给出可信信号（自用第一步）。

已修（4 项，全部零依赖、无 load-bearing 语义放宽）：
- **Campaign 隔离**：`ai-campaign/worktrees`（324 GB、2026-08-08 已 halt 的 per-direction 仓库副本）移出仓库到
  `~/catalyst-campaign-worktrees`，`ai-campaign/worktrees/` 进 `.gitignore`。gate 违规 369→9、arch package
  492→12、function-length 15703→383，数字回到真实值。
- **coverage 锁自愈**：锁逻辑抽到 `harness/acceptance/coverage-lock.mjs`，owner 身份改为
  `(pid, pid namespace, process start time)`；接受验收 worker 在 `unshare --pid` 里的 namespaced pid；
  非空 `.forge-coverage-backup-*` 仍**失败关闭**（人工恢复），无备份的死 owner 自动回收。
  新增 `harness/test_coverage_lock.mjs`（4 测试）；既有 20 个 coverage-artifact 测试保持通过。
- **生成项目 test_pass 假失败**：`discoverRepositoryPythonSuites` 把**不存在**的 `skills/`/`scripts/`
  视为空集（存在但不可读仍失败关闭）。此前每个 `forge init` 出的项目都因
  `repository Python discovery unreadable: scripts (ENOENT)` 被判 REJECTED。
- **Python lane 收敛**：worker 数从固定 8 改为 `min(16, availableParallelism())`；每个 suite 加 300s
  超时（超时即命名 FAIL，不再无限挂起）。新建项目实测 110 文件 / 1565 + 182 测试全绿，174s。

- **coverage/lint 作用域（生成项目）**：`projectOwnedPaths` 只在 `repository_flavor: scaffolded_project`
  下生效——`harness/`、`skills/`、`scripts/`、`examples/` 是复制来的工具，不算产品代码。
  生成项目因此不再用 `pytest --cov` 重跑整套 harness（实测 8–10 分钟），而是只跑项目自有测试
  （`FORGE_COVERAGE_SCOPE`，runner 侧严格校验相对路径/存在性/不越界）；没有自有源码时诚实 N/A。
  catalyst_source 与普通目录行为逐位不变。**实测新建项目 `forge accept`：>10 分钟不返回且 REJECTED
  → 157 秒 ACCEPTED（5 PASS · 1 N/A 依赖 CVE · 4 N/A 无工具，均诚实）。**

**completion_boundary:** 以上只恢复"自检可信"，不声明整仓验收通过。仍开放：
9 个 >500 行文件（全在 `forge-core/internal/appserver`、`runtimebridge`、`scripts`）、
12 package / 2 fan-in / 1 naming / 383 function-length 架构债（`test_gate.mjs` 的
"real repo must PASS" 因此仍红，属既有债）。诚实提醒：手工跑 Python 测试若不加 `-B` 会留下
`__pycache__`，使 `harness/check.py` 的 exact-package closure 漂移（已实测），请用 `python3 -B`。

- **9 个超大文件拆分（gate 转绿）**：按"同一 package 内按职责拆文件"机械拆分，测试名/断言/请求顺序不变；
  期间发现并恢复了一个被同名新文件覆盖的既有 34 行测试文件（`conversations_multiclient_browser_test.go`）。
  结果：`node harness/gate.mjs` **PASS（5180 files, <=500）**，`test_gate.mjs` 的 "real repo must PASS" 由红转绿
  （23/23）；`go build ./...`、`go vet ./...`、`appserver`/`runtimebridge` 全包测试通过；
  `scripts/forge_console_browser_e2e.py` 707 → 489（断言抽到 `forge_console_browser_e2e_assertions.py`）。
  拆分后架构基线不变：package 12 / fan-in 2 / naming 1 / **function-length 383**。

**仍然阻断整仓 `forge accept` 的只有架构长尾（非本次引入）：**
- function-length 383 条，散落 **273 个文件**（单文件最多 5 条，其中 281 条在 `forge-core`、97 条在 `forge-runtime`、
  274 条位于测试文件）——这是长尾重构，不是几个热点；
- package export 预算 12 条（`appserver` 58 exports / `devicecredential` 49 / `deviceapproval` 35 …）；
- fan-in 2 条（`runtimebridge/model` 51、`forge-runtime/crates/domain` 65）；
- naming 1 条（`forge-runtime/.../remote_tui_tests/helpers/`）。

## P1 — 并行实现（ai-batch-runner：1 调度 + 2 实现者，2026-10-22）

用 `~/ai-batch-runner` 的 meta DAG 跑了一次真实的并行架构债清偿，验证"调度模型 + 双实现者"编排：

| 角色 | 模型 / thinking | 作用域 | 结果 |
|---|---|---|---|
| scheduler（delegation-only，无工具） | `openai-codex/gpt-6.1-sol` / max | 只产出 2 节点 DAG | 10.3s，2 roles |
| implementer A | `openai-codex/gpt-6.1-sol` / max | `forge-runtime/crates/interfaces/src/{remote_tui_tests,remote_command_tests}/**`（21 文件） | 34 → **0** findings，2201s |
| implementer B | `opencode-go/deepseek-v4.1-flash` / max | `forge-core/internal/appserver/` 10 个 `_test.go` | 34 → **0** findings，1343s |

编排配置：`/tmp/forge-parallel/{pipeline.yaml,roles/*.md,out/*.md}`，`workers: 2`、`meta_task_dag: true`、
`meta_timeout: 5400`、`--thinking max`（全局覆盖，planner+workers 一致）、`--no-git-commit`。

独立复验（不是转述 agent 自述）：
- 作用域计数实测 **0 / 0**；仓库 function-length **383 → 315**（−68）；
- `node harness/gate.mjs` **PASS**；`check.py` PASS；`arch` 其余项不变（12 / 2 / 1）；
- Go：`gofmt -l` 空、`go vet` 通过、`go test ./internal/appserver/` 通过；
- Rust：`cargo fmt --check` 通过、`remote_tui` 157 + `remote_command` 559 用例通过；
  `cargo clippy -p forge-runtime-cli --all-targets -D warnings` 在**改动文件内 0 条**（整 crate 仍有既存 lint 债）。
- 越界检查：两个 worker 只改了各自被分配的 21 / 10 个文件（按 mtime 核对）；期间我补了 5 处 clippy 风格项
  （数字分隔符 / `TuiState` 结构体初始化 / `RunObservedAuthority::default()`），行为未变。

**completion_boundary:** 这只证明"双实现者并发能安全拆不重叠模块"，不代表整体架构债清偿完成。
剩余 315 条 function-length（约 250 文件）+ 12 package exports + 2 fan-in + 1 naming 仍是整仓 `forge accept`
的 `architecture` 红灯；按同一 pipeline 扩大作用域即可继续，但每轮仍需人工复验与真实测试。

## 2026-10-23 — 结构性债务第一刀（package 12 → 8）

- `forge-core/internal/{deviceapproval,runnertransport,devicefabricgate,executionattempt}` 的导出面降到 30：
  只把**包外零引用**的标识符降为私有（含包内测试在内的调用点全部更新），
  `go build ./...` 与 `go test ./internal/... ./cmd/...` 通过。
- 仍超预算且**不能靠改名解决**的 8 项需要拆包：`deviceplacement 245`、`deviceinventory 136`、
  `executionlease 78`（32 个可降私有，但仍 46）、`appserver 59`（17）、`devicecredential 49`（12）、
  `deviceheartbeat 48`（13）、`deviceidentity 36`（0）、`crates/interfaces/src 145 files`。
- 下一步是 ADR 级包边界拆分；`fan-in` 的 `runtimebridge/model 52` 与 `crates/domain 65` 同期拆子包。

## 2026-10-23 — 包边界拆分第二轮（package 8 → 5）

成功（已提交）：
- `executionlease 78 → 30` + 新建 `executionleaseregistry 28`（`2344481`）；
- `devicecredential 49 → 23` + 新建 `devicecredentialerror 26`（`4cd93d0`）；
- `deviceheartbeat 48 → 20` + 新建 `devicehearterror 28`（`25ccd01`）。

模式：把"无状态的稳定词表"（错误码/类型 + Error 方法）整块移到独立包，父包保留值模型；
只镜像纯谓词/冻结边界，不扩大公开 API；消费方按符号清单脚本重指，`go build`/全量测试兜底。

尝试后回滚：`deviceidentity` 拆 `proof` 子包（proof 文件还依赖 `DeviceBinding`/`Challenge`/
`validDigest` 等父包符号，级联扩大，收益小）；`crates/interfaces/src` 扁平目录搬迁
（Rust 模块解析 + `include_str!` 多行 + 声明行漂移，机械脚本不可靠）。

剩余：`package` 5 项（appserver 59 · deviceidentity 36 · deviceinventory 136 · deviceplacement 245 ·
interfaces 145 files）+ `fan-in` 2 项。需按值域/子域拆包，属 ADR 级设计。
