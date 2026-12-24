# ForgeOS

**The operating system for AI-native software engineering.**

ForgeOS 现在包含一个第一方、local-first 的 Dev Agent：给它一个项目和任务，它可以调用模型、
发现/搜索/读取文件，并在显式 `--dev` 后修改工作区、执行本地验证命令，再把完整 Run 写入 SQLite 日志。
Claude Code / Codex / Gemini CLI / OpenCode / OpenHands 仍可作为外部宿主接入，但不再是产品运行
的前提。真实云/K8s 变更仍由带外 CI/operator 执行，不由 ForgeOS agent 直接完成。

```bash
cd forge-runtime
OPENAI_API_KEY=... cargo run -p forge-runtime-cli -- \
  -C /path/to/project agent --dev "检查项目并修复当前失败的测试"
```

在 Unix 终端运行 `forge-runtime tui` 打开当前项目的[本地工作台](forge-runtime/README.md#local-terminal-workspace)。
按 `n` 创建会话，`i` 提问。`1` 到 `6` 分别切换会话、运行历史、改动审阅、任务中心、补丁审批和命令审批。
需要编辑时，用 `forge-runtime -C /path/to/project tui --dev` 启动并按 `e`。按 `?` 查看快捷键。

在另一个终端打开同一项目，按 `2` 选择运行记录，再按 `f` 跟随进度。按 Esc 返回，观察端退出不会取消任务。
本地应用可以通过 [Runtime 只读接口](docs/design/local-runtime-observation-v1.md) 查询未绑定账号的项目会话和任务。
以下命令使用同一份 Hub 数据。保存每页返回的 `data.next_cursor`，重连时加 `--cursor TOKEN` 即可续看。

```bash
forge-runtime -C /path/to/project runtime sessions
forge-runtime -C /path/to/project runtime runs SESSION_ID
forge-runtime -C /path/to/project runtime events SESSION_ID RUN_ID --follow
```

按 `4` 打开当前项目的[任务中心](docs/design/local-task-center-v1.md)，跨会话查看任务。
按 `h` 和 `l` 翻页，按 `f` 跟随进度。对于标为 Control 的任务，完成后可按 Enter 读答案，执行中可按 `c` 再按 `y` 请求取消。
也可以直接在终端提交离线任务。以下示例需要一个已有会话和项目中的 `README.md`。

```bash
printf '%s' '读取项目说明' | forge-runtime -C /path/to/project runtime submit SESSION_ID --key read-1 --read README.md -
forge-runtime -C /path/to/project runtime tasks
forge-runtime -C /path/to/project runtime result SESSION_ID RUN_ID
```

本地客户端还可以启动 [Runtime 控制服务](docs/design/local-runtime-control-v1.md)。
在 Unix 上使用 `forge-runtime -C /path/to/project runtime serve --control` 创建会话、提交任务、断开后取回结果或请求取消。
默认只读指定文件，加 `--model MODEL` 后允许调用只读 Agent，可能产生模型费用。普通 `runtime serve` 保持只读。

要让另一个本地客户端审批补丁，在 `tui --dev` 的第 3 页打开待审差异，按 `p` 再按 `y` 固定送审版本。
打开同一项目和状态目录，按 `5` 进入[审批中心](docs/design/local-patch-approvals-v1.md)，按 Enter 核对补丁。
按 `a` 批准并立即应用，或按 `x` 拒绝，均需 `y` 确认。可用 `forge-runtime -C /path/to/project approvals list` 查看待办。

需要[逐条确认本地命令](docs/design/local-command-approvals-v1.md)时，在 Unix 上从命令行启动受控任务。状态目录放在项目外。

```bash
# 终端一
forge-runtime -C /path/to/project agent --dev --approve-commands "检查并修复失败的测试"
# 终端二
forge-runtime -C /path/to/project tui --dev
```

在终端二按 `6`，按 `g` 刷新，Enter 核对程序、每个参数、工作目录和超时。按 `a` 批准或 `x` 拒绝，再按 `y` 确认。
每次调用默认等待 5 分钟。文件编辑仍会直接执行。加 `--review` 可让 Agent 在 Git 副本工作，审批端仍选原项目。
获准的程序拥有当前用户的权限，可能访问其他目录和网络。

在 Git 项目中想先看补丁再采纳，也可用 `agent --dev --review "修复当前失败的测试"`。
Agent 在独立副本工作。回到原项目运行 `changes show <检查点ID> --patch` 查看差异，
再用补丁摘要确认采纳、撤销或放弃。详见[改动审阅与检查点](forge-runtime/README.md#review-a-change-before-applying-it)。

不带 `--dev` 时 Agent 只有工作区读取能力。v1 的 `--dev` 仅支持 Unix，并在其他平台创建
Agent 状态前失败关闭；它是受信 same-user 开发模式，不是 OS sandbox。在重要仓库使用前应先提交或备份当前改动。详见
[`forge-runtime/README.md`](forge-runtime/README.md) 与
[`First-party Dev Agent v1`](docs/design/first-party-dev-agent-v1.md)。

- 设计与决策的唯一事实源:[`.agent/`](.agent/)
- 工程红线(本仓库自身也遵守):[`.agent/AGENTS.md`](.agent/AGENTS.md)
- 完整验收真相源:`node harness/acceptance.mjs`。正式验收在 Linux 上采用
  descriptor-relative no-follow 遍历与覆盖整个探测窗口的独立文件事件日志；
  要求初始 user namespace 与受信本地文件系统，无法提供这些保证时会
  fail closed，不以路径级快照回退宣称正式通过
- 快速编辑信号:`node harness/gate.mjs`
- Go 编排/链状态/审批控制面:[`forge-core/`](forge-core/)
- Go R0 App Server：`forge-server --state-dir /absolute/private/dedicated-leaf`；首次启动创建 identity-bound
  专用目录，并在 instance lock 后、listener/readiness 前初始化 descriptor-bound private SQLite `control.db`
  v1。基础进程提供 literal-loopback `GET|HEAD /api/v1/health`；显式配置 Runtime bridge 和 Snaplink
  后可提供经过认证的共享会话、Prompt、变更流与 Run 查询。远程提交 Prompt 只存储输入，
  自动执行与多设备 Runner 派发仍有独立阶段门。只允许 `GOOS=linux`（排除 Android）启动，其他目标在 state access
  前失败关闭。Go 内部 Workspace Catalog v1 已开始提供 event-backed Space/Project/declared Snapshot-reference
  create/get/list，但不读取 Project path、没有认证或公开 route。私有存储与 catalog 契约见
  [`control-store-v1.md`](docs/design/forge-workspace/control-store-v1.md) 与
  [`workspace-catalog-v1.md`](docs/design/forge-workspace/workspace-catalog-v1.md)
- Go 内部 Delivery Domain 与 pure pre-effect Reconciler 已提供 bounded Objective/Change/WorkGraph 校验和一个确定性
  passive WorkItem candidate；Policy/Approval/Budget 仍是 declared-only，`ReadyWorkItem` 不授权状态迁移或执行。
  当前仍无产品 route、Runtime/Harness bridge 或 completion join；边界见
  [`delivery-domain-v1.md`](docs/design/forge-workspace/delivery-domain-v1.md) 与
  [`reconciler-v1.md`](docs/design/forge-workspace/reconciler-v1.md)
- Proposed Platform Core Envelope/Receipt v1 已冻结 typed ID、Scope/Actor/Record reference、`ArtifactRef`、
  `CommandEnvelope`、`EventEnvelope`、Execution/Verification Receipt、WorkItem/Attempt/Action 状态边及
  broad rejection code 的 Go/Rust/Python 严格合同；Go `controlstore` 现只消费 canonical Command/Event bytes
  并持久化 journal/version/idempotency/outbox/inbox，Receipt/state binding 仍不生成或持久化回执、不执行检查、
  不推进领域状态，也未接入 Runtime transport 或 UI。可分别用
  `python3 -I -B harness/platform_core_contract/check.py --golden .` 和 `--receipt-golden .` 独立复验
  共享 golden；协议见 [`docs/contracts/platform-core-envelope-v1.md`](docs/contracts/platform-core-envelope-v1.md)
  与 [`docs/contracts/platform-core-receipt-v1.md`](docs/contracts/platform-core-receipt-v1.md)
- Rust 第一方 Dev Agent、本地会话 Hub 与 durable Project Run（离线测试、显式模型运行）:
  [`forge-runtime/`](forge-runtime/)
- Rust Runtime Attempt Request Domain v1 已通过 R0-C5 实现 FR-03a pure construction boundary：只把 caller-supplied Scope/ref、executor、
  Artifact/typed declaration refs、effect、budget、timeout 与 idempotency 验证并防御性复制为初始
  `requested` immutable value；尚无 lifecycle、journal、wire/protocol、authenticated authority、dispatch 或 effect。
  边界见 [`runtime-attempt-domain-v1.md`](docs/design/forge-workspace/runtime-attempt-domain-v1.md)
- 已采纳的企业级 AI Engineering OS 目标规划（00–16 节点、AADM/Meta Reflection、140→38 Capability/Skill
  ownership、default-off Device Fabric）:
  [`docs/design/ai-engineering-os/`](docs/design/ai-engineering-os/)（`planning_only`，不代表 runtime 已实现）
- 生产交付边界:[`docs/release/README.md`](docs/release/README.md)（只生成/验证交付包；
  不访问云/K8s 凭证，不执行远程部署）

主链为 Discover → Design → Review → Build → Deploy → Evolve；Rollback 是独立恢复入口。

`forge-runtime` CLI 不带路径进入 Global Space，带裸路径或 `-C PATH`
进入 Project Space；若项目目录名与 `group`、`prompt`、`run`、`session`
等命令重名，请使用 `./run` 或显式 `-C` 消除歧义。
`group context GROUP_ID` 可在本地原子预览 Group discussion 与成员 Project
的有界 Prompt dossier；默认只显示来源、摘要和容量，显式
`--include-content` 才显示正文，且从不读取项目文件。
`group run prepare GROUP_ID` 会把同一份有界 dossier 原子冻结为可跨进程
幂等重放的本地 prepared snapshot；`show/list` 可检查它，但不会启动模型、
provider、工具或 workspace，也不代表已经完成分析或讨论。
`group execution start GROUP_RUN_ID` 再把一个已验证 snapshot 绑定到独立、
可恢复的本地 execution receipt。这个首切片只验证冻结输入并持久化证据：
不调用模型/provider，不读取 workspace，不开放工具或网络，也不产出分析、
讨论或任务结论。
中断的 Project Run 可由调用者显式执行
`forge-runtime -C PATH run resume RUN_ID` 继续已验证的 durable prefix；已提交的
工具 effect 不会自动重放，未决外部 effect 会拒绝恢复。
仅对 `RunOutcome::Completed` 的已完成终态 Run，同一命令会在 Project 绑定后幂等补齐
assistant Conversation 写回，并在 credential/provider/tool/history 初始化前完成，不读取
workspace 内容；`RunOutcome::Failed`、`RunOutcome::Cancelled` 与
`RunOutcome::LimitExceeded` 终态仍拒绝 resume。
只读的 `forge-runtime --json run explain RUN_ID` 可从同一 durable journal 查询事件证据、
可见上下文边界、显式读能力和安全 continuation；它不会把未快照的历史、外部 effect
或认证 Grant/Approval 推断成事实。
终态 Project Run 可通过
`forge-runtime --idempotency-key KEY -C PATH run restart SOURCE_RUN_ID`
准备成一个新的独立 Run：沿用已持久化的 Prompt 与执行配置，只写入一个确定性 seed，
不复制旧答案或 journal，不触发 provider/tool/workspace/network；随后仍需显式
`run resume NEW_RUN_ID` 才会执行。source 指纹与 key 共同绑定幂等身份，晚到重试会返回
目标 Run 的真实当前状态。
如需保留可查询的来源关系，可对终态 Project Run 执行
`forge-runtime --idempotency-key KEY -C PATH run branch PARENT_RUN_ID`：Hub 会原子创建
child Run、immutable direct-parent lineage 和单个 fresh `run_started`。child 沿用
Project、Conversation、user Prompt 与 exact execution configuration，不复制 parent
journal suffix、result、answer 或 tool events，仍由显式 `run resume CHILD_RUN_ID` 开始执行。
`forge-runtime --json run lineage CHILD_RUN_ID` 以 content-free 只读视图返回
`root_input` 的 direct parent 与 source seq 1；context/workspace snapshot 均未绑定。
Graph 协议当前使用 SQLite v24。legacy 首节点 authorization 路径使用 main Run v3；scheduled
多节点链则刻意保持 main Run v1/seq-1，并把逐节点状态保存在独立 sidecar。Go Core 负责冻结
canonical plan、serial schedule、per-node contract/request/authorization/pricing 与 terminal
receipt；Rust Hub 对同一份 exact bytes 做 fresh-state 复验并持久化 per-node lifecycle。非初始
节点携带的直接前驱 evidence 只接受 exact durable `completed`/result 型 receipt；空直接前驱的
显式目标可携带零 receipt。显式 `--predecessor-content` 会把有界正文纳入 successor Prompt，
并在 admission 时持久化复验；后续 off-machine dispatch 仍需独立的
`--confirm-predecessor-content` 授权。wave-ready/admit、逐节点单次 provider dispatch 与本地 hard-crash
adjudication 已具备，所有 effectful dispatch 仍须 fresh consent、固定 Core binary、Project lane
单赢家和 bounded terminal result。

这套 Graph 协议尚未提供顶层“自动跑完整张图”的循环、任意 event-prefix branching、
automatic recovery 或远程 exactly-once；
Graph 的进度仍由 operator/外层编排逐节点驱动。Prompt、前驱正文、result 与 receipt 会以
本地 SQLite plaintext 保存，默认 CLI 视图隐藏正文；consent 只授权当前 exact request，
不扩大到 workspace/tool、其他节点或自动 retry。`operator_asserted` pricing 也不代表实时
厂商报价、账单保证或 vendor attestation。

`group analysis prepare GROUP_RUN_ID` 可在本地冻结一份精确、零工具的
OpenAI Responses 请求；只有后续 `group analysis send ANALYSIS_ID
--confirm-off-machine` 才读取环境凭证并释放一次外发。SQLite claim 一旦提交，
任何超时、崩溃或落库失败都保持 `dispatch_unknown` 且禁止自动重发；结果正文
默认隐藏，仅 `show/send --include-result` 显式显示已验证的单模型结果。

> 目录名暂为 `catalyst`,产品名 **ForgeOS**(是否改名见 `.agent/DECISIONS.md`)。
