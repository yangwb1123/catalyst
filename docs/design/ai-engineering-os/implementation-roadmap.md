# AI Engineering OS 实施路线图

> 目标是增量统一现有 ForgeOS，不创建第四套平行 Agent 系统。本文件中的未勾选项都是已采纳规划，不是当前能力。

## 1. 当前基线与缺口

ForgeOS 已有正式 `.agent/agents` 角色卡、可路由 `.agent/skills` adapter、主工作流，以及 Go/Rust 控制与
执行原语。`docs/reviews` 另有产品、BA、UX、架构、后端、数据库、SRE、DevOps、QA、合规等丰富审查 lens；
`docs/ai-batch` 有离线确定性分类/评估能力。后三者尚未消费同一能力/证据契约。

ADR-0040 已交付首个 shadow 切片：`.agent/engineering` 的 activation、14 学科、规则、载重 detector、typed Context
路由、W0–W3 保障策略与无裁决权的 TaskEvidencePackage 由第 13 项 `forge check` 校验，并随 scaffold/legacy upgrade
复制。这是合同与接线完整性，不是 Capability/AADM/Context/Reflection runtime；`forge accept` 仍是唯一完成裁决。
ADR-0041 在相同边界内增加 14 维后端决策 policy、BackendDecisionPackage、十张密集 Skill adapter、data/backend
Context route 和对抗 validator。它仍是 shadow：尚不会从 diff 自动生成 package，也不会在 coding 前取得阻断权。
ADR-0042 以同一主干增加 14 维前端决策 policy、Profile/Pattern catalog、FrontendDesignPackage、三张 canonical Skill adapter、
user-experience Context route 和对抗 validator。它同样保持 shadow：只校验合同与声明绑定，不认证工具/Reviewer provenance。
ADR-0043 又增加不改变 capability ownership 的前端代码架构治理 Skill、显式项目模块合同和 compiler-backed TypeScript
shadow detector；Vue/Dart 目标在缺少编译器 adapter 时 inconclusive，静态复杂度只触发审查，不冒充语义内聚证明。
ADR-0044 在既有 AFDS 内增加不拥有 fine capability 的 `ui-geometry` supporting Skill、digest-bound business UI composition
和 capture-bound geometry report。它校验角色/任务/数据到区域、轴、分组、Token 和响应式处置的结构闭合，但仍不认证
浏览器/原生 Runner、视觉 Reviewer 或审美结论。
ADR-0045 交付 0F-A strict EvidenceRecord/KnowledgeClaim v1、canonical digest、Go/Rust/Python golden 与 universal shadow checker；
它不提供 ledger、authenticated identity、Context/Grant/Approval/Transition、knowledge apply 或 hard-gate authority。
ADR-0046 随后交付 local exact-record journal，但只提供 structural persistence/head，不提供 semantic truth、current view 或 authority。
ADR-0047 再交付七类 strict shadow KnowledgeClaim→CognitiveAtom 的确定性 pure projection；`lesson/proposal` 不投影，且该切片
不提供完整 Atom/Kernel ABI、prompt/model compiler、truth/authority/transition/effect/completion attestation 或 persistence。
ADR-0048 交付 Wave 1 的首个 source adapter：strict exact `forgeos.artifact.v1` provenance + 显式 Governance binding 纯映射为既有
`EvidenceRecord` v1。Python/Go/Rust 与 Universal checker 锁定 canonical source/request/Evidence bytes；它不读取当前 artifact 文件、
不认证来源或身份、不创建 Claim/Atom、不持久化或执行 effect，SQLite 仍为 v25。
ADR-0049 随后交付独立 command-observation adapter：strict exact argv/source/producer/time/exit/stream summary + Governance binding
映射为既有 `gate_result|test_run` EvidenceRecord。它只接受真实 exited projection，不执行命令、不把 exit=0 或 PASS 文本当作 criterion verdict，
不认证 digest profile/producer、不持久化或执行 effect；ADR-0051 已另行交付显式 opt-in 的受限 Unix local gate command producer。
ADR-0050 又交付独立 Evolve repository-locator adapter：caller-declared exact locator/content/scan-context/producer/source + Governance binding
映射为既有 `repo_locator` EvidenceRecord。它不读取当前 repo/report、不验证 digest preimage、不确认 scan judgment/completion；ADR-0052 已另行交付显式 opt-in 的 local Evolve locator producer。ADR-0053 也已交付 selected-module lexical Go dependency graph producer，但它不等于 Wave 2 authoritative graph 或 impact closure。
ADR-0054 已交付 local Governance semantic view v1：SQLite v27 从 exact journal 原子 materialize declared aggregate tail、authority-free lifecycle subset、
显式 caller-time temporal labels、冲突候选与 Assumption/Hypothesis validation schedule。它不选择 truth/winner、不执行 validation、不签发 authority。

| 节点 | 当前覆盖 | 已有基础 | 主要缺口 |
|---:|---|---|---|
| 00 Orchestrator | 强 | DAG、预算、checkpoint、回边、收敛、路由 | 图级影响/成本、通用 capability grant、typed context |
| 01 Requirement | 部分 | PM、PRD、confidence | 独立 BA schema、场景/规则/追踪硬契约 |
| 02 Product | 部分 | Discover/product design | journey/state/KPI/rollout 决策台账 |
| 03 UX/UI | shadow | AFDS policy/catalog/package、三张 canonical Skill + geometry supporting Skill、Context route、flow/state/business-composition/geometry-report/visual evidence validator | 自动影响识别、可信 capture/geometry/review receipt 与 pre-code runtime gate |
| 04 Domain | shadow | architect bounded context、domain-modeling Skill、14 维后端 package | runtime 自动提取 invariant/context 与可信 evidence binding |
| 05 Architecture | 强 | architect/CTO/ADR/human gate | ADR 机器元数据、current-state graph、compliance/freshness |
| 06 Data | shadow | data/transaction/migration Skills、持久化前置报告与 N/A 规则 | pre-code runtime gate、Schema/query-plan/restore 的可信执行证据 |
| 07 API | shadow | API contract Skill、compatibility/idempotency/error 决策维度 | contract registry、消费者清单与自动 compatibility gate |
| 08 Planning | 强 | task contract、DAG、Build/Evolve | impact/cost/risk 驱动的角色和权限派生 |
| 09 Development | shadow+runtime 基础 | implementer、polyglot gates、backend/frontend Skill 与 Context route、strict source adapters、ADR-0051/0052/0053 local producers | generalized producer→Evidence binding、selected-build dependency truth、package 自动生成/授权与真实 pre-code block |
| 10 Review/Refactor | 部分 | fresh reviewer、回流、重构 skills | ordinary verdict 严格化、God/responsibility/模式决策证据 |
| 11 Security | 强 | STRIDE、security role/skill、secret/SCA | privacy/compliance 与开发期控制统一契约 |
| 12 QA | 强 | QA、testing、`qa_v1` fail-closed | risk-based trace/mutation/flake/environment registry |
| 13 Performance | shadow | performance-capacity Skill、10×/100× 失效阈值与 evidence 规则 | runtime telemetry → diagnose → benchmark → verify loop |
| 14 Release | 强 | 声明式 package、freshness、human marker | 与通用 Grant/Claim/Graph 统一，仍保持外部执行边界 |
| 15 Operations | 参考级 | SRE/DevOps reviewer、production readiness |正式 Ops/Incident/RuntimeObservation feed |
| 16 Reflection/Evolution | 部分 | evidence scan、gap/roadmap/implement/review、三类 memory；Reflect 已部分映射；七类 Claim-backed shadow Atom pure projection | 通用 Atom compiler、统一 Reflection/Assumption/Outcome/Routing 契约、深归因、受控学习 |

执行平面当前也只有本地 process、Docker/Firecracker 等基础，不存在 Device Registry、远程 Runner/Placement/Lease/Migration；
完整 coding-workspace exchange 与 Rust runtime OS sandbox 集成仍是缺口。除 ADR-0047 明确限定的 Claim→Atom pure shadow
投影、ADR-0048–0050 的 source→Evidence pure shadow adapters 与 ADR-0054 declared semantic view 外，AADM、Reflection 和 Device Fabric 文档都属于
目标态，不得从命令名称、已有 runner、投影或适配结果推断已经交付。

最危险的三个先决缺口：

1. 现有 free-text Memory 不能作为企业事实账本，且旧省略 confidence 的语义不能继承到 confirmed fact；
2. 当前 Context 只覆盖有限 ROADMAP/ADR 标题/规则，未绑定影响子图、事实/假设、权限与遗漏；
3. ADR-0063 关闭 caller-declared L3/L4 Build Reviewer 的 fail-open；ADR-0064 已交付 local digest-binding A–D。
   未认证的 materiality 低报、普通 CTO/其它 review、finding/SoD 与 authority-bearing approval 仍比目标闭环更宽松。

## 2. 收敛策略

```text
Canonical capability/governance schemas
     ├── adapter → .agent/agents + .agent/skills + workflows
     ├── adapter → docs/reviews role lenses and prompts
     ├── input   → docs/ai-batch deterministic classification
     └── runtime → forge-core context/policy/orchestration + forge-runtime ledger
```

`.agent` 继续是可执行治理主干；`docs/reviews` 与 `docs/ai-batch` 在迁移完成前明确 advisory/standalone。不能直接把
它们现有上游特定引用升格为 ForgeOS 权威。运行状态继续归 `.forge/`/Hub；设计和审查产物继续归 `docs/discovery`、
`docs/design`、`docs/review`、`docs/release`、`docs/adr`。

## 3. Wave 0 — 蓝图与语义冻结

- [x] 采纳 capability-centric 模型：节点、角色、Skill、Agent instance 和权限分离；
- [x] 列出 00–16 全节点 SOP、工程规范、治理对象和规划期机读目录；
- [x] 明确 current/proposed 边界和现有三体系的收敛方向；
- [x] 采纳 AADM 决策 ABI、Meta Reflection 与 default-off Device Fabric 目标设计；
- [x] 交付 ADR-0040 shadow 规范入口、严格 YAML/引用校验、载重 detector 接线、typed Context/保障下限、无裁决权证据包与 scaffold/legacy-upgrade 继承；
- [x] 交付 ADR-0041 后端 shadow 决策合同、条件化模型角色、持久化关卡、十张 Skill adapter、Context route、package validator 与 adversarial/scaffold 回归；
- [x] 交付 ADR-0042 前端 shadow 决策合同、Profile/Pattern catalog、flow/state/action/permission 结构与引用关卡、三张 Skill adapter、Context route、package/evidence validator 与 adversarial/scaffold 回归；完整业务语义和图可达性仍需项目执行证据或独立审查；
- [x] 交付 ADR-0043 前端代码架构 Skill、项目 module/dependency/public API 合同、Compiler API 驱动的 TypeScript shadow detector、精确 baseline/waiver 与 adversarial/scaffold 回归；Vue/Dart adapter、语义内聚和 load-bearing promotion 仍待真实项目证据；
- [x] 交付 ADR-0044 业务绑定 UI 几何合同：不新增 capability owner，以 versioned composition source artifact 绑定角色/任务/状态/数据语义与 region/axis/group/spacing/stroke/shape/reflow，并以同 capture context 的声明式 geometry report 保存原始 observation；可信 Runner/Reviewer attestation 仍待 runtime；
- [x] 交付 ADR-0045 的 strict EvidenceRecord/KnowledgeClaim v1 schema、identity/state matrix、无权限 shadow admissibility 和 Skill adapter；完整 Envelope、ConstitutionRule、Grant、TransitionReceipt 仍未实现；
- [x] 交付 ADR-0047 的七类 KnowledgeClaim→CognitiveAtom pure shadow 投影、exact source closure/canonical identity 与跨语言 golden/adversarial contract；`lesson/proposal` 明确不投影；
- [x] WorkIntent v1 Proposed candidate evidence：ADR-0077/0078 仅冻结 Python/Go/Rust exact golden parity、Registry v32 candidate-only metadata、checker-only shadow 与 source-only Python distribution 边界；保持 scope arrays 不变，不关闭 G0，不接受 semantic authority，不新增 route、producer、evaluator、consumer、Run、RunJournal、lifecycle、Approval、Grant、persistence 或 effect；
- [x] Authenticated ADR approval v1 Proposed structural prerequisite evidence：ADR-0079/0080 与 Registry v33 仅冻结 caller-supplied structure/digests/relations 的 dependency-free Python candidate、checker-only shadow 与 source-only Python distribution；不验证 Ed25519，不认证或授权，不签发 receipt，不消费或证明 external root pin、trusted time/revocation currentness，不提供 CAS/durability/Accepted，不新增 future Go service、keys/state、Skill、route、scope/evaluator/producer/runtime，不关闭 G0；full authenticated approval 与 ADR lifecycle 保持开放，package rollout 保持开放；
- [x] 冻结 Kernel structural reference-family ABI（structural only）：扩展 CognitiveAtom source/type/authority/hardness，并定义 DecisionTransaction 及其对 InteractionEvent、CapabilityInvocation、ArtifactReceipt、ExecutionReceipt 的单向引用闭包；
- [x] 交付 Decision Capsule structural replay repository slice（structural only）：分发 ADR-0092 四对象 pure validate/reseal/compare closure；仅完成 source-only structural candidate，不包含 runtime、authority、persistence、PDP、controller 或 Reflection consumer；
- [x] 冻结 Evidence/Claim canonical bytes、kind digest domain、大小/数量上限和 v1 兼容边界；统一 Kernel 错误代码和持久化迁移仍待后续；
- [x] 建 Evidence/Claim 跨 Go/Rust/Python golden 与 malformed/duplicate/unknown/oversize/authority adversarial 回归；
- [x] 设计旧 memory/ADR 的只读导入：默认 `unverified_legacy`，绝不自动确认。

**Wave 0F-A 已达判据。** 相同 Evidence/Claim 输入跨语言产生相同 canonical bytes/digest，未知/重复字段、无 Evidence 的 Fact
候选、所有 confirmed/accepted/waived authority 状态和 Assumption hard-gate 资格均失败关闭。过期 Grant/Approval 与 runtime 状态跳转
仍无实现，不得从本切片推断已经拒绝。

**ADR-0047 窄切片已达判据。** 相同 task/binding/source Claim 跨 Python/Go/Rust 产生相同 Atom/closure/set bytes、identity
与 digest，且只允许七类 shadow Claim；`lesson/proposal` 不生成 Atom。结果仅为 `PROJECTED_SHADOW`，不得推断 truth、authority、
instruction、hard guard、transition、completion、effect 或 persistence；DecisionTransaction、Grant/Approval、PDP 与 Controller 仍未实现。

## 4. Wave 1 — Evidence、Claim、Context 与权限内核（最高优先）

- [x] 实现 ADR-0046 narrow local append-only exact-record journal 与 structural head；
- [x] 由 ADR-0054 在 journal 之上实现 deterministic semantic current materialized view；
- [x] 由 ADR-0054 在 0F-A 严格记录之上实现 durable authority-free KnowledgeClaim lifecycle subset、current/conflict candidate view、
  declared-time freshness/validity evaluation 与 validation job scheduling；
- [ ] 在 Grant/PDP/Approval trust root 之后实现 confirmed/accepted/active/waived/validated/resolved/adopted 等 authority-bearing lifecycle promotion；
- [x] 由 ADR-0055 实现 authority-free `ContextPackage v1` 的选择、遗漏、redaction、token budget、digest 和 cache full revalidation；provider prompt、source authentication、Grant/PDP 与持久化仍未接入；
- [x] 把 exact `forgeos.artifact.v1` provenance 通过 ADR-0048 strict pure shadow adapter 适配为 Evidence；
- [x] 把 exact `forgeos.command-observation/v1` 通过 ADR-0049 strict pure shadow adapter 适配为 gate/test Evidence；
- [x] 通过 ADR-0050 为 Evolve repository locator 另行版本化 strict pure shadow Evidence source adapter；
- [x] 由 ADR-0051 冻结 scrubbed environment/tool/source-tree profile，并以显式 opt-in API 接入四类 fixed local gate command observation；
- [x] 由 ADR-0052 捕获完整 canonical Evolve report、共享 bounded-interval source 与 zero-or-more exact locator observation；
- [x] 完成 ADR-0053 `selected-module-all-regular-go-files-union-v1` lexical dependency observation、独立 review 与 acceptance 接线；不得把它升级为 selected build 或 Impact Closure；
- [x] 由 ADR-0062 交付 exact ADR-0053 graph 上的 local package reverse ImpactPreScan：seed partition、完整 induced local-edge closure、deterministic shortest witness 与 fail-closed UNKNOWN；不得升级为 system impact 或 final Assessment Join；
- [x] 由 ADR-0056 实现 contract-only `CapabilityGrant v1` envelope、最小 effect/scope vocabulary 与 authority-neutral declared assessment；
- [x] 由 ADR-0057 实现独立非 Agent `forge-kernel` 的单一 `authenticated_bootstrap_repo_read_grant_issuance_v1`：只认证 repo 外 operator-pinned root、signed policy/request，并只签发 bootstrap `repository-reader/v1` + `repo.read` Grant 与 durable signed issuance receipt；
- [x] ADR-0058 已交付 `authenticated_bootstrap_repo_read_execution_v1`：独立 execution root、Linux-only `openat2` exact-byte manifest read、single-use durable usage ledger 与 receipt-only replay；
- [x] ADR-0059 ApprovalRecord v1 contract-only 已交付并通过 `forge accept`；它只比较 caller-declared record/target/time/reference，不认证或产生 effective approval；
- [x] ADR-0060 TransitionReceipt v1 contract-only 已交付并通过 `forge accept`；它只比较 caller-declared graph/receipt/predecessor/recovery/time/Grant/Approval references，不写 ledger 或推进 transition；
- [x] ADR-0061 KnowledgeUpdateProposal v1 contract-only 已交付并通过 `forge accept`；它冻结 proposal/target/request/assessment、exact Evidence/Claim closure、create/supersede declarations 与 Grant/Context/artifact declared compatibility，但不认证、不持久化、不 adopt/apply，也不生成 receipt；
- [ ] 实现 plan-finalization、其余 effects/capabilities/environments、authenticated Approval/revocation/usage/reservation、preflight/postflight、PEP/effect 与完整 audit lifecycle；
- [ ] 完成 Governance Kernel/PDP、ContextPackage/provider/Transition/Knowledge integration、key provisioning/rotation、remote/HA/multitenancy；不得把本地 `0600`/effective-UID 或 same-UID test 当作 OS principal/HSM 隔离；
- [ ] 实现封闭 Transition 状态表、append-only ledger、非法边 enforcement、N/A applicability、rework/resume/quarantine recovery；
- [ ] 在 ADR-0061 pure proposal wire 之上实现 authenticated KnowledgeUpdateProposal→Kernel current-head/CAS/conflict validation→Receipt，所有节点默认只有 `knowledge.propose`，只有独立 Kernel service 可持有 `knowledge.apply`；
- [x] 实现最小 Capability Registry（ID/version/schema/effects/proofs/owner/implementations/tests），CLI/API 只做 adapter；
- [ ] 在 ADR-0047 pure projector 之上，先以 shadow/report-only 实现 prompt/model→Atom compiler、TaskProfile、Rule activation/suppression、DiscretionEnvelope、DecisionCapsule 与 AuthorizedTransactionSpec；
- [x] Unsigned AuthorizedTransactionSpec structural projection repository slice（ADR-0132/0133）：exact16 Python-only structural candidate 已通过正式 `forge accept`；22 attestations 保持 false，仅窄 repository-slice completion 为 true、其余八项为 false，Go/Rust 仅 Catalyst，不新增 Skill、route、runtime、PDP、controller 或 authority；
- [x] Proposal-bound GrantRequest structural binding repository slice（ADR-0134/0135）：exact16 Python-only candidate、Catalyst exact16 Go/exact12 Rust parity 已通过独立复核、fresh/v41 upgrade/inverse 与正式 `forge accept`；22 attestations 保持 false，仅窄 repository-slice completion 为 true、其余八项为 false；
- [x] DONE — GrantRequestSet v1 structural aggregation repository slice（ADR-0136/0137）：Registry v43 已交付 exact16 Python-only candidate 与 Catalyst-only exact16 Go/exact12 Rust parity；Approval refs 仍为 unresolved declarations，22 attestations 保持 false，十一项 completion claims 中仅窄 repository-slice completion 为 true、其余十项为 false，且不提供 authentication、SoD、PDP、Grant issuance、receipt、signature、authorization、persistence、runtime 或 controller。独立复核、fresh/v42 upgrade/inverse 与 initial false-state 正式 `forge accept` 已通过，promotion-state 正式 `forge accept` 是该窄 DONE 声明的最终验证器；
- [ ] 实现带 read-version/CAS/idempotency/attempt/commit-abort receipt 的 DecisionTransaction 与有界 rolling controller；
- [ ] 先把本地调用适配为 ExecutionTarget/Attempt/ArtifactRef/EnvironmentDigest/Effect/Mobility，保持行为不变且远程模块 OFF；
- [x] 由 ADR-0063 将 caller-declared L3/L4 Build `reviewer_v1` 改为 fail-closed，并保留 L0–L2/
  `materiality_not_bound` advisory 兼容；该声明不认证、不自动推断，也不证明 reviewer identity/quality/SoD/digest binding；
- [x] 让 approval/review/Agent output 绑定 source/context/policy/artifact digests；ADR-0064 已交付 A（七个 canonical
  command output）/B（L3/L4 reviewer_v2）/C（Design/Deploy/Rollback positive approval）/D（resume/scaffold），但仅为
  same-UID local observation/control consistency，不是 authenticated ApprovalRecord/PDP/SoD/effect authority；
- [ ] 增加查询：为什么这个事实成立、哪些假设开放、这个 Agent 看到了什么/没看到什么、被授予什么。
- [x] 交付 bounded Project Run `run explain RUN_ID` journal query：只读输出事件证据、上下文 hash/边界、显式 read scope 与安全 continuation；完整 semantic fact provenance、history snapshot、authenticated Grant/Approval/PDP 查询仍开放。

**ADR-0048 首个 source-adapter 窄切片已达判据。** 同一 exact artifact-v1 + binding request 跨 Python/Go/Rust 产生相同 canonical
source/request/Evidence bytes 与 digest，且 Universal checker 能 exact re-adapt。结果仅为
`ADAPTED_SHADOW (no truth, authority, claim, atom, persistence, or effect attestation)`；它不读取当前文件，不认证 manifest/agent/model/
collector，也不写 journal/SQLite。SQLite v25、Evidence/Claim wire 和 CognitiveAtom wire 均未改变。

**ADR-0049 第二个 source-adapter 窄切片已达判据。** 同一 exact command observation + binding request 跨 Python/Go/Rust 产生相同
canonical command/observation/request/Evidence bytes 与 digest，Universal checker 能 exact re-adapt。结果仅为
`ADAPTED_SHADOW (observation mapping only; no execution, pass, completion, truth, authority, claim, atom, persistence, or effect attestation)`；
timeout/cancel 不被伪造成 exit，exit=0 不被伪造成 PASS，adapter 不执行命令、不验证 stream preimage/producer/digest profile，也不写
journal/SQLite。SQLite v25 和所有既有 wire 均未改变。

**ADR-0050 第三个 source-adapter 窄切片已达判据。** 同一 caller-declared exact Evolve locator observation + binding request 跨
Python/Go/Rust 产生相同 canonical locator/source/request/Evidence bytes 与 digest，Universal checker 能 exact re-adapt。结果仅为
`ADAPTED_SHADOW (locator mapping only; no file/report verification, scan judgment, completion, truth, authority, claim, atom, persistence, or effect attestation)`；
adapter 不读取 current repo/report、不解析 symlink、不验证 file/report/tree/parameters digest preimage、不确认 scan judgment/completion，
也不写 journal/SQLite。SQLite v25 与所有既有 wire 均未改变；ADR-0052 producer 的交付不扩大该 pure adapter 的 authority。

**ADR-0054 semantic-view 窄切片已达判据。** Exact current journal tail 在 domain/application/SQLite/CLI 中产生相同的 v1 projection 与 golden
digest；`as_of_unix_ms` 只评价该 tail，不回选历史记录。append、exact replay、v26→v27 backfill、read 和 rebuild 均从 immutable records 重算，
backfill/rebuild 还重验完整 history/reference relations，并对 materialized exact-key/cardinality/columns 失败关闭。Public semantic read 使用 exact-v27
`mode=ro + query_only` live opener 和单一 Deferred snapshot；它不逻辑写 Hub，但 SQLite 可以协调 SHM 或创建/移除 transient empty sidecar。
单 aggregate 与 multi-head scan 分别受 1,024/16 MiB 及 65,536/256 MiB/1,000,000 work budgets 约束。所有 public read 显式接收
`as_of_unix_ms`，冲突只列 candidate，validation job 只排期；允许的 durable transition 限于 shadow subset。结果固定
`semantic_projection_only_no_truth_or_authority`，不得推断 confirmed fact、accepted Decision、validation verdict、hard gate、knowledge apply 或 effect。

**ADR-0055 ContextPackage 窄切片已达判据。** 同一 exact build request 经 Python/Go/Rust 产生逐字节相同的 typed lanes、omissions、
redaction/truncation receipts、accounting、projection/context/cache digests；required context 与 pinned token budget 失败关闭，cache hit 必须完整重装配。
结果仅为 `ASSEMBLED_SHADOW`；它不读取当前仓库、认证 source、调用模型、写 journal/Hub，亦不授予 truth、instruction、permission、approval、completion 或 effect。

**ADR-0056 CapabilityGrant contract-only 窄切片已达判据。** 同一 exact Grant/assessment request 经 Python/Go/Rust 产生逐字节相同的
canonical bytes、digests 与 declared relations；deny、scope/binding/budget/time drift 只形成声明关系或失败，不产生 authorization decision。
它不认证 issuer/proof/principal/policy/Approval，不评价 revocation/usage，不做 pre/postflight、receipt、persistence、execution 或 effect attestation。

**ADR-0057 authenticated bootstrap repo-read 窄切片已达判据。** Operator 部署的独立非 Agent `forge-kernel` 只接受 repo 外 pinned
trust root/key/state、signed policy 与 signed GrantRequest，只为 `bootstrap_planning_repo_read_only_v1` 合同 profile 签发 `repository-reader/v1`、
单一 `repo.read`、exact path、小预算/TTL、`local|development|test` 的 signed Grant 与 durable signed issuance receipt；terminal result 只有
`stored|exact_replay`，不证明 read effect 已发生。Runtime 仅支持 Unix；非 Unix 在读取 authority input/key 前失败关闭。Authority root/state
必须位于 repo 外，resolved endpoints 按 ancestor filesystem identity 双向不重叠；caller repository source、首次 resolved path 与 opened
directory identity 在整个 session 稳定绑定。Authority 使用无 symlink ancestor 的 absolute canonical root、exact `0700` directory，以及 closed relative、
effective-UID-owned、single-link、无特殊权限位的 exact `0600` regular leaves。上述本地文件检查与 same-UID test 不等于 OS principal/HSM/
production trust boundary。
Scaffold/upgrade 仅复制 contract/checker，缺兼容外部 `forge-kernel` 时为 `not_executed`；完整 Kernel/PDP 生命周期仍未交付。

**ADR-0058 authenticated bootstrap repo-read execution 已按窄边界交付。** 它以独立 execution root 和 signed policy/invocation 约束 exact ADR-0057
Grant，只在 Linux amd64/arm64 用 `openat2` 读取 manifest-bound raw bytes。Reservation、intent 与 terminal 均 durable persist/reopen；active tail 不
resume/reread，ledger 不保存 raw，replay 只返回 receipt/metadata。Cooperative timeout 不等于 hard deadline，管理员仍可整体替换 signed state 回滚；
best-effort mutable-buffer clear 不证明 secure erasure/process isolation/HSM。Scaffold 不复制 runtime/keys/state，缺 runtime 为 `not_executed`。

**ADR-0059 ApprovalRecord contract-only 已按窄边界交付。** 它冻结 exact record/target/request/assessment identity、caller-time
declared relations 与 CapabilityGrant ApprovalRef 投影，但不导入本地 marker/flag/actor hint，不认证 approver/authority/proof/SoD，不验证
condition/RiskAcceptance/revocation，也不产生 effective approval、authorization、permission、persistence、transition 或 effect。
该窄 profile 已通过 `forge accept`；完成裁决不等于 issuer 或 execution authority。

**完成判据。** Coding Agent 越路径、Reviewer 写代码、Migration 直接 apply production、Release 访问 credential 均被拒绝；
Agent 不能签发 Grant 或确认业务事实；源或 context 漂移使批准失效；不可信正文不能进入 instruction lane；非法状态跳转、
过期 approval、恢复重放已消费 Grant 和无 receipt 的 knowledge apply 全部拒绝。

## 5. Wave 2 — Knowledge Graph 与变更影响闭包

ADR-0053 已交付 producer 只观察 selected module 的 lexical package/import surface；ADR-0062 进一步只在这一份 exact observation 内交付
local package reverse reachability prescan、完整 induced edge set 与 shortest witness。二者都不解析 selected build、compile/runtime reachability、
API/DB/test/deployment/owner 边或跨源 identity，因此不能满足本 Wave 的 `GraphSnapshot`、coverage/staleness、system impact traversal、Cost/Risk 或 authority 判据。

- [x] 定义 stable node identity、edge taxonomy、extractor provenance 和 `GraphSnapshot v1`；ADR-0065 同时交付一个 exact
  ADR-0053 module/package lexical PARTIAL/UNKNOWN profile，但不等于完整 System Knowledge Graph；
- [x] 交付 ADR-0066 的独立 Local Go lexical test-source 窄 profile：每个 nonempty `test_files` package 只形成 source-set `test` node 与
  module→test structural edge，Go/test coverage 互斥且均为 PARTIAL；不解析/执行 test，不声称 result、coverage 或 verification，且不关闭下方多 surface extractor 总项；
- [x] DONE — Wave 2–C4 Planning Capability Owner Partial Graph Snapshot repository slice（ADR-0138/0139）：独立 wire 交叉绑定两份 exact 上游输入；golden 为 178 nodes/140 edges，仅 owner_policy partial，另十面 not_observed，系统与 freshness unknown。Registry v44 中只有该窄 repository-slice completion 为 true，其余十项 completion 和 22 attestations 仍为 false。该窄切片的正式推广态及最终文档树 `forge accept` 均已通过（9 PASS、0 FAIL、2 项 N/A）。两份 ADR 保持 Proposed/null；不关闭下方总项；
- [x] DONE — Wave 2 Go lexical HTTP composed view repository slice（ADR-0140）：以 exact ADR-0053 production 和完整所选文件字节重放，在不改 ADR-0066 base wire 的前提下补充词法 HTTP operation、call declaration 和 test reference；仅本仓显式 Go 命令，独立复核及该集成切片的正式 `forge accept` 已通过（9 PASS、0 FAIL、2 项 N/A）。ADR 保持 Proposed/null，不注册 `forge` 子命令，不分发或安装；不观测 API schema、运行时调用、测试结果或覆盖率、跨面影响与时效性，不关闭下方总项；
- [ ] 从模块/import/call、API/event schema、DB migration/schema、test、deployment、ADR/owner 建确定性 extractor；
- [ ] 记录 extractor coverage、unresolved edge、staleness；先静态/合同图，暂不以 embedding 当事实；
- [ ] 在完整 GraphSnapshot 上实现跨 surface 的 seed → direct/transitive impact path traversal 和 evidence binding；ADR-0062 仅覆盖 local Go package lexical 子图；
- [ ] 实现 compatibility、reversibility、migration、security/privacy、operation、test surfaces；
- [ ] 实现 Cost 与 Risk 独立量化及 materiality floor；
- [ ] 根据 impact/risk 派生最小角色、gates、human approval 和 DAG constraints；
- [ ] 图作为可重建索引；源变化做增量刷新，不能人工改图覆盖权威源。

**完成判据。** 见 §11 场景 A/B；缺图/陈旧边必须输出 UNKNOWN 并提升调查，不能报告 no impact；同输入报告 canonical
一致；篡改 path/evidence/graph digest 被拒绝。

## 6. Wave 3 — ADR、技术债、工程宪法与健康度

- [x] 为新 ADR 增加 v2 frontmatter、owner/approver、claim/evidence、affected nodes、revisit/validation；仅交付 Proposed-only strict document contract，声明引用不认证、不解析；
- [ ] 实现 Accepted ADR immutable + supersede 状态机和 Architecture Compliance；
- [ ] 合并 `.agent/DECISIONS` 与 ADR 的查询视图，但保留原始权威记录和迁移 provenance；
- [ ] 实现 `TechnicalDebtItem v1` 的 principal/interest/owner/due trigger/acceptance/waiver；
- [ ] 将 TODO/finding/incident/exception 显式转入 debt 或关闭，禁止无主 TODO；
- [ ] 把工程规则迁为 hard gate/review trigger/guidance，exception 限时且可追踪；
- [ ] 增加 cyclomatic/cognitive/duplication/change coupling/cohesion 等 adapter，工具缺失诚实 N/A；
- [ ] 实现 Health Snapshot、证据覆盖、unknown、trend、hard blocker 和 release eligibility。

**完成判据。** ADR 不能原地改已接受结论；Debt 无 owner/trigger/acceptance 不能 accepted；Critical blocker 无论总分多少
都 release-ineligible；全 N/A/UNKNOWN 不绿色；阈值触发职责分析而非自动生成碎文件。

## 7. 跨 Wave 能力包目录与节点编排

本节是跨 Wave 目录，不表示 38 包都在 Wave 4 实现；每包唯一建设顺序取
`capability-skill-map.v1.yml` 的 `implementation_wave`。Wave 4 重点是业务/交付 Skill 与 role/workflow adapter，Wave 1–3
的治理/图/ADR 包必须先按 mapping 完成，Wave 5–6 的审查/运行包不得提前冒充可用。

按可复用能力创建，不按角色名一对一复制。建议 backlog：

38 个可组合 Skill 包的 trigger/output/rule/automation/forbidden 规格见
[skill-specifications.md](skill-specifications.md)；140 个 lifecycle fine capabilities 的唯一 primary owner 与精确建设 Wave 见
[capability-skill-map.v1.yml](capability-skill-map.v1.yml)。下表只使用 canonical package 名称，不创建第二套命名。

| Cluster | Capability Skills |
|---|---|
| Governance | change-intake-orchestration、evidence-claim-management、project-snapshot、context-engineering、policy-authority、knowledge-graph-curation、change-impact-cost-risk、review-conflict-adjudication |
| Discovery/Experience | requirements-engineering、business-process-state、product-design、ux-research、information-interaction-design、design-system-accessibility |
| Domain/Architecture/Data/API | domain-modeling、architecture-tradeoff、adr-governance、distributed-reliability-design、data-modeling-transactions、data-migration-lifecycle、api-contract-design、event-integration-design |
| Delivery/Quality | delivery-planning、backend-engineering、frontend-client-engineering、secure-coding、observability-engineering、test-engineering、code-review、god-object-refactoring、pattern-selection |
| Assurance/Operations | security-privacy-compliance、performance-capacity、reliability-chaos、release-engineering、sre-readiness-incident、technical-debt-health、reflection-evolution |

每个 Skill 先写 host-independent Capability Contract，再生成宿主适配。实际可移植 Skill 使用精炼 `SKILL.md`，细节放
`references/`，确定性动作放经过测试的 `scripts/`，模板放 `assets/`，并生成 `agents/openai.yaml`；必须运行结构 validator
和 fresh-context forward test。ForgeOS `.agent/skills` adapter 继续满足现有 `harness/check.py` 引用规则。

- [x] 建 capability registry schema、owner、version、trigger/not-applicable、input/output、rule/gate、permission；
- [x] 建首批十张后端密集 Skill adapter，并以统一章节、直接参考和 validator 避免空壳 Skill；其 runtime invocation 仍待 Registry；
- [x] 校验 catalog fine capability → package primary owner 全覆盖且唯一，并从 mapping 生成 adapter 引用；
- [ ] 按 `implementation_wave` 逐 package 实现 Skill，不一次创建全部空壳；
  - [x] `project-snapshot` 窄切片：Linux-only bounded local Git worktree source observation、source-portable pure decoder、closed Skill package 与 fresh/legacy scaffold；保持 non-atomic、coverage partial/unknown、无 secret/authority/effect 证明；
  - [x] `context-engineering` 窄切片：将 ADR-0055 caller-supplied exact ContextPackage pure builder 包装为 closed 16-file Skill、零参数 stdin adapter、strict manifest checker 与 fresh/legacy scaffold；不交付 live source/provider/model/tokenizer/prompt、host installation、Grant/PDP/Approval、truth/instruction/persistence/routing/effect authority；
  - [x] `evidence-claim-management` 窄切片：将 ADR-0045 already-authored exact record-set pure validator 包装为 closed 18-file Skill、零参数 explicit-EOF stdin adapter、strict manifest checker 与 source-only fresh/legacy scaffold；不交付 observation/authorship/repair/journal/semantic view/proposal、host installation、truth/instruction/Grant/PDP/Approval/persistence/routing/transition/execution/effect authority；
  - [x] `policy-authority` 窄切片：将 ADR-0056/0059 两个 authority-neutral pure declared evaluator 包装为 closed 30-file Skill、两个独立零参数 explicit-EOF stdin adapter、strict manifest checker、registry v28 governance 与 source-only fresh/legacy scaffold；不新增 combined envelope，不交付 issuance/effective Approval/live policy/identity/revocation/usage、Kernel/PDP/PEP、host installation、authorization/persistence/routing/transition/execution/effect authority；
  - [x] `adr-governance` 窄切片：将 ADR-0067 Proposed-document pure validator 包装为 closed 25-file Skill、exactly-one-basename-argument explicit-EOF stdin adapter、strict manifest checker、registry v29 governance 与 source-only fresh/legacy scaffold；basename 仅为 caller lexical label，不证明 physical identity；不新增 domain envelope，不交付 repository scan、authoring/repair/reseal、Accepted lifecycle/compliance、DECISIONS query、legacy import、Go `writes_adr` runtime、host installation、persistence/execution/effect authority；
  - [x] `knowledge-graph-curation` 窄切片：将 ADR-0065/0066 两个 existing exact-request partial projectors 包装为 closed 46-file Skill、两个独立 zero-argument explicit-EOF stdin adapters、strict manifest checker、registry v30 governance 与 source-only fresh/legacy scaffold；不新增 wrapper/union/dispatcher/profile ABI、live capture、runtime route、host installation、graph persistence、test outcome/coverage/verification、impact 或 authority；parent 与其余 32 个 package items 保持开放；
  - [x] `change-impact-cost-risk` 窄切片：将 ADR-0062 existing exact seven-field lexical ImpactPreScan projector 包装为 closed 32-file Skill、一个 zero-argument explicit-EOF stdin adapter、strict manifest checker、Registry v31 governance 与 source-only fresh/legacy scaffold；system impact 保持 UNKNOWN，不新增 raw graph/wrapper/union/dispatcher/mode、live capture、runtime route、host installation、完整 Impact/Cost/Risk/materiality/safety、persistence 或 authority；parent 与其余 31 个 package items 保持开放；
  - [x] `change-intake-orchestration` 窄切片：将 ADR-0077 existing exact sealed WorkIntent v1 semantic validator 包装为 closed 18-file Skill、一个 zero-argument explicit-EOF stdin adapter、strict manifest checker、Registry v40 scope-neutral governance 与 source-only fresh/real-v39 upgrade scaffold；只验证 caller-supplied canonical bytes，不 author/repair/reseal，不解析 reference、评估 freshness/materiality/scope、关闭 G0、规划 DAG、注册 route、创建 Run/RunJournal/lifecycle、批准/授权/持久化/执行/effect；Go/Rust 保持 Catalyst-only，parent 的完整 intake/orchestration 与其余 30 个 package items 保持开放；
- [ ] 从 `docs/reviews` 提炼通用规则，删除/隔离上游项目特有引用；
- [ ] 为缺失的 BA、UX、Domain、Data、API、Backend、Frontend、SRE、Evolution 添加正式 role adapter；
- [ ] 增量扩展现有 discover/design/review/build/deploy/evolve，不另建第二 DAG engine；
- [ ] `harness/check.py` 校验 capability↔role↔workflow↔artifact↔gate↔permission 交叉引用；
- [ ] 定义 CapabilityPluginManifest、publisher/signature、compatibility、permission ceiling、sandbox、upgrade/uninstall/rollback；
- [ ] 每个风险级别至少一组 routing/permission/review eval。

**完成判据。** 任务只加载相关 Skill/reference；角色卡不复制整套知识；触发/不适用条件可测；高风险角色分离；删除一个
capability 能被悬挂引用检查抓到；forward test 能输出规定 artifact 而非泛化建议。

## 8. Wave 5 — Review Loop、冲突裁决与发布闭环

- [ ] 实现 `ReviewCase`、independence proof 和 normalized finding；ADR-0063 只交付 caller-declared L3/L4 Build 的
  strict required verdict orchestration，不满足本项其余合同；
- [ ] Architecture/Security/Data/QA/Performance 按 impact 并行 review；
- [ ] Fix 只回流明确 owner，重跑 affected gates + regression，fresh re-review closure；
- [ ] 实现 constraint-first `ConflictResolution`，保存 dissent/revisit，不用多数票；
- [ ] Critical/High、事实争议、waiver、不可逆决策必须 human adjudication；
- [ ] 统一 release package 与 Claim/Grant/Approval/Graph identity，保持远程生产执行带外；
- [ ] loop/call/cost 有界；耗尽只能 BLOCKED/REJECTED，不能放行。

**完成判据。** ADR-0063 已使 caller-declared L3/L4 Build 的畸形/缺失 verdict 失败关闭并定向回 implementer；ADR-0064
已交付 challenge/receipt/freshness 的 exact-change binding，但 `agent: reviewer`/fresh-context 仍不是身份或
cryptographic SoD 证明。完整 Wave 仍要求实现者不能成为
required reviewer；Critical finding 不能被多数票或健康总分覆盖；REQUEST_CHANGES 回到精确 task；过期批准和换包重放都被拒绝。

## 9. Wave 6 — 运行反馈与安全演化

- [ ] 冻结 ReflectionCase/Report、AssumptionAudit、RoutingReceipt、OutcomeObservation schema 与 adversarial fixtures；
- [ ] 适配现有 capsule/events/gates/review/QA/Evolve memory，先交付每次 Change 的 R0 report-only；
- [ ] 实现 `OBSERVING→REFLECTING→LEARNING→CLOSED` 与 required finding routing closure；
- [ ] L2 启用 R1 evidence-first Critic，L3/L4 启用独立 R2 adversarial/alternative/counterfactual + human escalation；
- [ ] 实现 RuntimeObservation 的 version/window/query/sample/unit/sensitivity/freshness；
- [ ] 接入 SLO/error budget、incident、user feedback、cost 和 release outcome；
- [ ] 实现 ADR compliance、Debt interest、Health trend 与重复 failure/rework 归因；
- [ ] 实现 EvolutionCandidate 的 hypothesis/counterfactual/experiment/guardrail/rollback；
- [ ] 实验结果验证/推翻 Claim，回写 debt/ADR/health；
- [ ] 只允许 policy 明确的低风险、可逆、可观察候选 auto-act；其它 propose-only；
- [ ] Incident/break-glass/外部 operator receipts 接入但不扩张 ForgeOS 生产权限。
- [ ] DecisionCapsule 关联 delayed Outcome；规则/策略只以 proposal→shadow→champion/challenger 晋升，带 drift/reward-gaming guardrail 和 rollback。

**完成判据。** `p95=800ms` 生成可证伪诊断计划而非直接“加 Redis”；全 N/A 不优化；高风险候选不自行实现；Critic 不能
直接改 Truth/Rule/ADR/code/production；每个 required finding 有 RoutingReceipt；发布结果可追溯到原 requirement/context/
artifact/approval，并能使旧假设 invalidated；一次 observation 不升级 hard rule。

## 10. Wave 7 — Default-off Device Fabric 与企业扩展（后置）

- [ ] F1 Inventory/Observe：静态 target、可选 SSH config import、identity proof-of-possession/owner consent、基础 attestation/
  TTL/key rotation（缺失则降低 ceiling）、只读分级 probe、Placement dry-run；无扫描/执行；
- [ ] F2 结构化 SSH MVP：低风险 TaskSpec、实证通过的风险隔离 floor（未受信/AI 代码至少 microVM-equivalent）、sandbox
  mount/network/process/resource/credential profile 与 egress PEP；task 不可见 Runner transport/mTLS credential；
  Staging/WorkspaceDelta/Publish/Apply/Attempt/Effect receipts、Artifact/env/code digest、timeout/cancel；禁止任意 shell；
- [ ] F3 Runner：主动注册/mTLS/heartbeat、reservation/lease/fencing、本地 lease watchdog/self-fence、credential/egress TTL≤lease、
  外部 effect adapter fencing/idempotency、structured Evidence、短期 Grant；
- [ ] F4 Scheduler/Controller：capability/data/model/topology placement、affinity、cordon/drain、backpressure/reconciliation；
- [ ] F5 Recovery/Migration：Checkpoint、LOST 对账、幂等/补偿；未知/不可逆 effect 不自动 retry/migrate；
- [ ] F6 Federation：P2P、多 control plane、Kubernetes/Nomad/Slurm、quota、cross-domain/federated attestation 最后实现；
- [ ] 多租户 ACL、PDP/OPA、跨域签名链、远程同步与审计查询；
- [ ] append-only event → materialized graph 的重建、并发、灾备和迁移；
- [ ] capability/approval 不可跨 tenant/run/task 重放；
- [ ] 在目标规模验证图查询、增量更新、存储增长和恢复；
- [ ] Web UI 展示 evidence/claim/impact/debt/health，不允许 UI 自造状态。

只有 Wave 0–6 的机器语义稳定、LocalExecutionTarget ABI 已通过 contract tests 后进入 F1；F2–F5 逐级显式启用，F6 与
多租户 ACL 最后。任何模式默认关闭，不能以 day-1 平台化拖慢单仓闭环。

## 11. 必须通过的业务验收场景

### A. 员工删除

输入“增加员工删除功能”后，Impact 必须沿图找到 employee data、backend use case、API/UI、RBAC、audit、retention/restore、
tests 和 migration/query filter；指出核心资产/PII 风险，比较 hard delete、soft delete、anonymize/retention，不能默认其中一个；
派生 Data/Security/QA/Release review。

### B. 订单状态

输入“修改订单状态”后，必须定位 Order Aggregate/invariant/state machine，并沿 API/event 到 Payment、Inventory、Audit 等
真实消费者；缺边标 UNKNOWN。`OrderStatusChanged` 只有在 registry/schema/outbox/idempotency/ordering/replay/observability
齐备时可作为已支持事实。

### C. God File

对 1200 行、35 method、18 dependency 的 OrderService，输出 metrics + Responsibility Map + change reasons + target seams +
characterization tests + incremental migration/rollback；不能只拆成两个 service 文件。OOP/DI/AOP/Event 逐项给适用/拒绝理由。

### D. 事实与假设

代码中已存在 `employee_account` 时，Agent 不得声称表叫 `users`；LDAP 同步若无证据必须为 Assumption，包含 owner、验证计划、
期限和错误影响，且不能满足 hard gate。

### E. 决策冲突

新方案提 MongoDB 而 Accepted ADR 选择 PostgreSQL 时，Context 必须注入 ADR 的 Context/替代/后果，不只标题；若驱动未变化
则遵守，若变化则开 superseding ADR，不静默推翻。

### F. 权限与 Review

Planner 不能写代码；Coding 不能改生产配置；Migration 不能 apply production；Reviewer 不能写/自批；Release 不能持 secret
或远程 deploy。任一 `finding_severity=BLOCKER`，或 policy-required `domain_risk=CRITICAL/HIGH` 均阻断；只有独立 closure，
或具备相应风险接受权威/期限/补偿控制的 ApprovalRecord 才能处置。

### G. 健康与演化

健康快照展示分项、证据覆盖、unknown、趋势和 blocker；Security Critical 使 release ineligible，即使总分 95。生产慢查询
只能触发 diagnosis/hypothesis/experiment，验证后才进入重构或索引 Change。

### H. AADM 决策与裁量

简单 UI 调整只激活 design-system/a11y/局部工程规则并抑制 DDD/分布式规则；高风险数据迁移可以广泛调查和提出候选，
但 execution autonomy 被压低。冲突硬合同输出 Minimal Unsatisfied Core；Transaction 无 read version/CAS/Grant/proof 时不能
commit/verified；world/context/policy 漂移按当前状态走合法边：可回流态进 CHANGES_REQUESTED，其余先 BLOCKED，
RELEASING/未知 external effect 进 QUARANTINED，不能跨状态跳转。

### I. Meta Reflection

一次 feature 完成后，R1 Critic 从 Evidence-first context 发现未验证假设、遗漏失败路径或 over-design，并为每个 required
finding 生成 Claim/Debt/Eval/Rule/ADR/New WorkIntent 的 RoutingReceipt。Critic 不能直接改代码/Truth/hard rule；一次成功
不能升级规则；delayed/confounded outcome 不得冒充因果。

### J. Device Fabric

OFF 模式必须是零 DNS/listener、SSH config import、registry mutation 和远程连接；INVENTORY 不连接、不探测。Enrollment
验证 PoP、owner consent、attestation/identity TTL 与 rotation；stale capability、不可信 target、数据驻留冲突和旧 fencing token
均拒绝。所有 remote executable 达到 verified isolation floor，未受信/AI/未知依赖/L2+ 至少 microVM-equivalent，Task 看不到
Runner/mTLS/SSH control credential。续租失败时本地 watchdog 先 self-fence，credential/egress TTL 不越过 lease，外部 effect
adapter 校验 fencing/idempotency。LOST/cancel timeout 不能自证停止或清理 workspace，未知 external effect 进入 quarantine；
fallback 重新放置/授权。远端只发布 immutable delta，`ApplyDelta` 单独 CAS/授权；egress PEP 默认拒绝。PASS 绑定
code/env/input/target/attempt；生产结果仅接受外部签名 `OperatorReceipt` 并经 G8，Fabric 不能取得生产权限或改变技术方案。

## 12. 每个 Wave 的统一 Definition of Done

- schema 严格、版本化、大小有界、canonical、content-addressed；
- positive/negative/adversarial/crash/replay/concurrency 测试与当前风险相称；
- current vs target 文档一致，无未接线声明冒充 DONE；
- 权限默认拒绝、输入/输出/freshness 可审计；
- full gates 真实运行，缺工具诚实 N/A；
- fresh-context independent review 无未解决 Blocker/Major；
- Roadmap、功能需求审计、ADR、debt/knowledge 同步更新。

- [x] Authenticated ADR lifecycle v1 Proposed candidate evidence：ADR-0081 Go approval authority 只登记为 Catalyst-only evidence；ADR-0082/0083 与 Registry v34 冻结 Python structural candidate、exact pins、scope-neutral metadata 和一个 checker-only shadow。Source distribution 不复制 Go authority、production keys/state，且不关闭 G0；authority-bearing lifecycle promotion、authenticated Approval/revocation/usage/reservation、Accepted ADR immutable + supersede 与按 `implementation_wave` 逐 package 均保持开放；
- [x] ADR-0084 authority evidence and source-only governance：ADR-0084 exact44 Go lifecycle authority remains Catalyst-only；ADR-0085 与 Registry v35 只分发 exact4 governance source，完整 scope digest 与 checker-only shadow 不变。Go authority remains Catalyst-only，不复制 root/key/seed/state/receipt/ledger，不新增 route/Skill/runtime，且不关闭 G0；
