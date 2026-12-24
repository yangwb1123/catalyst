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

## 2026-11-17 — First-party Dev Agent v1 与 Runtime schema-result 收口

- ADR-0119 至 ADR-0130 的本地 Intent 诊断/分页、Run payload 边界、离线许可材料、显式模型验证、
  Responses function-arguments identity 与 Agent JSON Schema result 切片均通过定向对抗测试和独立复核；
  ADR 状态继续是 Proposed/null，不把实现证据冒充 authenticated approval。
- 实际旧版预览二进制在同一 Hub 中拒绝新的 `open_ai_agent_json_schema` kind；配置的 loopback provider
  请求计数保持 2→2，数据库前后字节一致，同时旧版可正常读取普通 `open_ai_agent` terminal Run。
- 本地明确授权的 `qwen3.5:4b` 合成任务完成 3 turns、`list_files` 1 次、`read_file` 2 次与 78 条连续
  durable events；原始 JSON answer 通过声明 schema。该观察不认证模型/发布者，不建立 factual correctness、
  OS sandbox、跨发行版兼容、签名发布或 stable-release readiness。
- 冻结实现树的正式验收为 `forge-accept: ACCEPTED`（9 PASS、0 FAIL、2 N/A）；Python/TypeScript/Go
  lint 与非 Python coverage 的 N/A 明确不计作 satisfied。随后发现并修复一个纯 import 排版漂移，晋级文档、
  预览包与最终 frozen-tree acceptance 按同一源码重新验证。

## 2026-11-18 — ADR-0039 Local ABI process/WorkspaceRead 窄切片

- `exec_command` 新写严格 process Evidence v2；`list_files`、`search_text`、`read_file` 与 allowlisted
  read-file 新写严格 WorkspaceRead Evidence v2。两类均绑定 session/run/call/tool、相邻 journal sequence、
  attempt、完整 local target descriptor/placement、environment、effect/mobility、空 artifact 集与 rendered-output
  SHA-256/byte count/truncation；错误与取消不写 evidence。
- Legacy process Evidence v1 exact wire/fixture 与无证据事件仍可读取；新 reader 对跨 branch、unknown/duplicate、
  identity/sequence/output drift fail closed。兼容性为单向：旧 binary 不认识 v2 并拒绝读取。
- WorkspaceRead 证据不保存 raw path、arguments、output、workspace content、environment value、credential 或 network/device/
  Runner 数据；错误与取消保持无 evidence，直接 tool API 行为不变。Workspace edit 和完整 Local ABI 继续开放。
- Domain、Infrastructure、Application 定向/全量验证与 strict fixtures 已覆盖；正式交付结论仍以同一冻结树的
  fresh-context review 和 `forge accept` 为准，本节不预先宣告当前验收 verdict。

### Local Evidence v2 发布验证收口

- 发行包 smoke 现在默认要求成功 read/process 的严格 v2 profile，绑定完整 local target、Run/call/相邻
  journal 序号与原始 UTF-8 output SHA-256；缺失、legacy、unknown field 与数值/布尔类型漂移均拒绝。
  WorkspaceEdit 仍只接受无 evidence，不扩大 ABI 交付声明。17 项纯 Python 回归覆盖这些正反例。
- Application 增加真实 read/process prefix 的六类篡改恢复测试，在 provider/workspace/tool/journal
  effects 前拒绝，且有无工具重放的合法恢复控制；SQLite 增加非法 append 不变与隔离一致副本损坏读拒绝。
  新增两个 application 和两个 infrastructure 测试、19 个 fabric 与 19 个 transcript 定向测试通过。
- README、PREVIEW 和备份文档明确：没有 SQLite migration 也可能产生旧 binary 不可读的新 v2 journal；
  升级前显式一致备份、保留匹配 binary，恢复旧快照不是把新数据降级。
- 离线预检已覆盖新读旧 v1/无 evidence、旧读新 pending journal 的零请求/零数据变化拒绝、显式新恢复
  不重放工具及一致备份恢复。一次与编译重叠导致 binary hash 变化的失败预检完整保留；后续用固定副本。
  外部诊断独立记录全部 HTTP method/path，分离新 reader 的基线观察并在 restore 后复验请求数。
- 同树独立审查与正式 `forge accept`、最终发行包兼容观察另行保留 source/artifact-bound 记录；本节不
  预先授予验收、稳定发布、签名、跨发行版兼容或完整 Local ABI/remote execution authority。

## 2026-11-18 — Runtime CLI execution-consent mutation slice

- Grant parser requires the exact preview Project/profile/digest, positive safe
  absolute expiry, explicit confirmation, and an explicit 1..128-byte key;
  revoke requires an exact grant ID and key.
- A pure preflight runs before API client construction, saved-token refresh, or
  credential rotation. Instance visibility/drift is rechecked before one POST.
- Mutation HTTP calls never auto-retry. Strict receipts reject unknown fields,
  request-binding drift, unsafe time, and grant fresh/replay status mismatch;
  replay output warns that the original receipt is not current authorization.
- The real local E2E covers one drifted 409 POST, grant/replay,
  revoke/replay, no ordinary Run, and default-constructor GET/POST/DELETE 404.
  Web/App/Mobile consent mutation flows remain open, as do all live
  device/Runner effects. Formal same-tree acceptance is separate evidence.

## 2026-11-18 — Runtime TUI execution-consent confirmation/retry

- TUI grant consumes only the selected Conversation's retained strict preview;
  it never performs an implicit preview. Grant/revoke store pending state before
  one write, never auto-retry, and explicit `retry` reuses the original
  path/key/body.
- `409` clears preview and pending, deterministic 4xx clears pending, and
  transport/5xx/invalid-success uncertainty retains recovery. Selected-instance
  grant refreshes the converged owner session/resource pair; hidden sessions
  remain zero-POST.
- Frozen `forge.pending-write-recovery/v1` remains limited to Prompt append and
  Conversation create. Pending Run-intent uses separate
  `forge.pending-run-intent-recovery/v1`; TUI consent uses separate
  `forge.remote-execution-consent-recovery/v1`. Neither recovery output contains
  a credential, Prompt, or request body.
- Real PTY coverage hides committed grant/revoke replies, proves no automatic
  retry, then verifies same-key replay, seven exact requests, ordinary 404, and
  no Run/device/lease/dispatch/Runner effect. Web/App/Mobile remains open;
  independent review and formal same-tree acceptance are separate evidence.

## 2026-11-18 — Strict Flutter execution-consent mutation API adapter

- Console now has closed typed preview/grant/revoke models. Grant requests are
  created only from a re-decoded preview plus a future JSON-safe expiry within
  its maximum TTL; they bind Conversation/Project/profile/digest and use a
  consent-specific 1..128-byte key. Revoke is keyed, exact-grant, and body-free.
- The common JSON transport exposes successful status to the adapter. Grant
  enforces `201 ⇔ fresh` and `200 ⇔ replay`, while grant and revoke receipts
  reject unknown fields, unsafe values, and request-binding drift. Mutations
  disable unauthorized replay and otherwise use the existing single-shot write
  path; only an explicit caller invocation can reuse the same request/key.
- Focused Flutter validation passes 19 tests with 1 opt-in skip; full Flutter
  validation passes 2,359 tests with 172 skips. Analyze, production build, and
  release-artifact checks pass. The real Snaplink JWT + Runtime API E2E passes
  in 37 seconds, hides committed grant/revoke responses behind 503, proves no
  automatic retry, then verifies explicit historical replay, five exact
  requests, an empty Run page, and ordinary-constructor consent 404. Two
  independent reviews report zero findings.
- This slice is API-only. Default-off Gate confirmation/retry/revoke UX remains
  open until §762–§763, as do real Web/App/Mobile platform deployment and every
  Run/device/lease/dispatch/Runner/Audit/ADR-0114/P4 effect. Formal
  `forge accept` is separate evidence and is not claimed here.

## 2026-11-18 — Default-off Console consent mutation Gate and real E2E

- The shared Sessions Gate now has an independent default-off mutation flag and
  origin. Controls require the verified owner, a selected visible Conversation,
  a retained current strict preview, and both injected grant/revoke submitters;
  the default and preview-only paths remain write-free.
- Grant shows an explicit confirmation with Project/profile/digest, maximum TTL,
  and absolute expiry, then freezes one typed request and key before transport.
  The selected client-instance projection is refreshed immediately before the
  first POST. No implicit preview, bearer-refresh replay, or automatic mutation
  retry occurs. Revoke is exact-grant and body-free.
- Transport/408/425/429/5xx/redirect/invalid-success uncertainty exposes only
  explicit same-request retry or discard. Profile drift 409 invalidates the
  preview; deterministic 4xx clears pending state; 401/403 clears the injected
  credential and private projection. Selection, owner, instance, authorization,
  configuration, and projection generations prevent late-result attachment.
- Focused consent tests cover single-flight, stale-preview, owner/auth changes,
  projection refresh, deterministic/uncertain status policy, and exact retry
  identity. Independent fresh-context review reports zero remaining findings.
  The full Console suite passes 2,384 tests with 173 environment skips.
- A real Snaplink JWT journey drives `ForgeSessionsGate` against the Rust Hub.
  Hidden committed grant and revoke responses produce 503 without an automatic
  retry; the visible controls then reuse the exact POST body/key and body-free
  DELETE/key and receive historical replay receipts. The exact boundary is one
  Conversation GET, one Prompt GET, one empty Run GET, one preview GET, two
  grant POSTs, and two revoke DELETEs; ordinary constructors retain exact 404.
- This closes the shared Flutter Gate slice, not browser/desktop/Android/iOS
  deployment. It adds no Run, device, lease, dispatch, Runner, provider, Audit,
  ADR-0114, or P4 authority. Formal same-tree acceptance is separate evidence.

## 2026-11-18 — Local WorkspaceEdit Evidence v2

- Invocation-aware Runtime `edit_file` now attaches strict Evidence v2 only
  after a confirmed create or unique replacement succeeds. The branch binds the
  existing Run/call and adjacent journal sequence, complete
  `forge.workspace_edit.local` target/placement, a typed no-child-process
  environment reason, `workspace_write / potentially_side_effecting`, empty
  artifacts, pinned mobility, and exact untruncated output bytes/SHA-256.
- Direct `execute()` remains output-only. Invalid input, ordinary errors, and
  cancellation produce no Evidence. `tool_effect_uncertain` still leaves only
  the durable pending `ToolStarted`; there is no `ToolFinished`, Evidence, or
  automatic edit replay.
- The Evidence itself contains no path, old/new text, file contents,
  credential, or before/after digest fields. The surrounding journal still
  stores raw `ToolStarted.arguments` and `ToolFinished.output`, so the complete
  journal is not content-free and the digest is not an authenticity proof.
- Exact Domain fixtures and drift matrices cover branch/source/tool/version,
  target/adapter/environment/effect/artifacts/mobility, identity/sequence, and
  output bytes/digest/truncation. Process-v2 explicitly rejects both read and
  edit no-child-process reasons.
- Application recovery rejects caller-mutated edit evidence before provider,
  workspace, or tool effects and commits a valid result without replaying the
  edit. SQLite covers round-trip privacy, invalid append rollback, and isolated
  digest/target/call corruption. Release smoke requires strict edit-v2 and the
  packaged validator participates in source fingerprint, checksum, and archive.
- New readers retain historical edits without Evidence; older binaries reject
  WorkspaceEdit-v2. This is only the current local create/unique-replace
  adapter, not CAS artifacts, deletion/move, remote/device/Runner execution, OS
  sandboxing, or the complete Local ABI. Formal acceptance is separate evidence.

## 2026-11-19 — Portable Change Intake WorkIntent v1 validation

- Added a closed exact18 `change-intake-orchestration` Skill package around the
  unchanged ADR-0077 Python semantic leaf, Schema and golden. Its validator has
  zero arguments, reads one exact sealed declaration through explicit EOF,
  enforces 262144 bytes plus one-byte overflow detection, and emits only the
  frozen structural marker plus LF on success.
- Package checks are descriptor-relative and closed over exact files, paths,
  modes, sizes, hashes, regular single-link identities and direct references.
  Isolated no-bytecode startup narrows import inputs but does not authenticate
  the interpreter, host or publisher and is not an OS sandbox.
- Registry v40 adds only scope-neutral delivery metadata, a manifest pin and a
  checker-only shadow. Its complete scope digest is unchanged; the caller-input
  validator is not a detector and the portable Skill is not an authenticated
  context route. Go/Rust WorkIntent parity remains Catalyst-only.
- Fresh generation and a real Registry-v39 upgrade path own exact22 new files,
  shared v40 owners, unowned-collision refusal and byte-idempotent replay. The
  inverse projection reproduces the frozen v39 policy before older projections.
- This slice validates only already-authored exact bytes. It supplies no
  authorship/repair, identity/reference resolution, freshness/materiality/scope,
  G0, planning/DAG, routing, Run/journal/lifecycle, Approval/Grant/permission,
  persistence, execution, truth, completion or effect. ADR-0131 remains
  Proposed/null; formal repository acceptance cannot advance its lifecycle.

## 2026-12-14 — Explicit pre-upgrade Hub backup

- The new Runtime can create a consistent snapshot with `backup create`
  before any migration-capable command. A two-word command also makes older
  preview parsers reject the request before opening a Project Hub.
- The source must be an existing private WAL Hub with a supported schema.
  Pause writers. Cold reads avoid sidecars. Live reads include committed WAL
  pages and reject malformed headers and partial frames. The backup API writes
  to private staging, then checks the standalone schema, integrity and foreign
  keys and publishes a fresh file without overwrite.
- The receipt gives a state-relative path, schema version, byte count and
  SHA-256. The file contains plaintext. Preserve the old compatible executable
  separately. The status count excludes staging directories and does not
  validate contents.
- Regression fixtures cover v24 preservation, committed versus pending WAL
  rows, rejected paths and broken references. Preview smoke restores the native
  snapshot to an isolated directory and compares sessions and a complete Run.
  This does not repair damaged WALs, validate every journal event, back up
  workspace files, restore in place or establish production disaster recovery.
