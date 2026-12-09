# forge-core

The ForgeOS **v2 orchestration runtime** — a small, real state machine that
turns a declarative workflow into something that *runs itself*, stepping
through phases in order and **enforcing the real harness gates** at gate
phases.

Most packages use only the Go standard library. The R0 private SQLite boundary
pins `modernc.org/sqlite v1.57.0` and its transitive closure in `go.mod`/`go.sum`;
normal runtime operation performs no dependency or network fetch.

## What it is

```
cmd/forge/             CLI entry point
cmd/forge-server/      loopback-only R0 App Server bootstrap
internal/appserver/    single-instance lifecycle + versioned metadata-only health API
internal/controlstore/ private SQLite journal/version/idempotency/outbox/inbox
internal/workspace/    internal Space/Project/declared Snapshot-reference domain + application + store adapter
internal/delivery/domain/ bounded pure Objective/Change/WorkGraph/WorkItem validation
internal/reconcile/application/ passive deterministic pre-effect WorkItem selection
internal/platformcorecontract/ common product identity/envelope v1 candidate
internal/platformcorecontract/receipt/ execution + verification receipt v1 candidate
internal/platformcorecontract/state/ pure WorkItem/Attempt/Action edge vocabulary
internal/asset/        load a workflow from JSON (fault tolerant)
internal/gate/         shell out to the real harness gates (gate.mjs / check.py / acceptance.mjs)
internal/routing/      (agent, mode) -> model tier, with a hard Opus safety floor
internal/prompt/       assemble an agent-phase prompt: role card + project context (ADRs, constraints)
internal/converge/     evaluate the stop condition against live signals (ROADMAP completion, gate state)
internal/artifact/     append-only artifact provenance manifest + integrity verification
internal/runlock/      process lock + run identity for shared .forge state
internal/tasklist/     strict planner TASK_LIST machine contract
internal/trace/        versioned/redacted JSONL observability
internal/orchestrator/ the engine: walk phases, enforce gates, delegate agent phases
  orchestrator.go        one-pass engine: walk phases, run gates, delegate agent phases
  loop.go                LoopEngine: re-run to convergence, with max-iter + no-progress tripwire
  command_executor.go    CommandExecutor: run a real per-phase command (Claude prompt via stdin)
```

The engine's contract is deliberately small and honest:

- **Gate phases** (a phase whose `required_gates` is non-empty) run every named
  gate via the real out-of-band harness tools. **The first not-OK gate aborts
  the run with an error** — a red gate blocks the increment. This is the
  enforcement core.
- **Agent phases** are delegated to an `AgentExecutor` — `DryRunExecutor` by
  default (narrate routing, no LLM) or `CommandExecutor` to drive a real agent
  CLI (`--executor command --agent-cmd claude`).
- After all phases pass, the engine **evaluates** the workflow's **stop
  condition live** against real signals (ROADMAP completion, gate state) and
  reports a per-criterion MET/NOT-MET verdict — convergence is **computed, not
  merely declared**. `forge run` prints this verdict once; `forge evolve` re-runs
  the workflow and prints the **live verdict every iteration** until the
  condition converges (ForgeOS forbids round-count termination — `--max-iter` is
  only a safety bound, with a no-progress tripwire against doom loops).
- Stop criteria are **typed**: `all_of` items are objects
  (`{metric, operator, threshold|value}`, as authored in `build.yml`) dispatched
  by metric — `roadmap_completion` compares the live percentage against the
  threshold with the criterion's operator (`== >= <= > <`); `gates_status`
  requires `green` and a green gate state. An **unknown metric is NOT met**
  (honest — convergence is never faked). A workflow whose `stop_condition.type`
  is `external` (e.g. `evolve`) has no conjunction: it runs to the `--max-iter`
  safety bound, which is the **expected clean stop** (exit 0), never a failure.

## Build / test / run

```sh
# build everything
go -C forge-core build ./...

# run the unit tests (self-contained; depend on no sibling agent's output)
go -C forge-core test ./...

# format check (should print nothing)
gofmt -l forge-core
```

### Repository-only Go HTTP lexical view (candidate)

ADR-0140 is implemented as an opt-in command run from this source tree,
pending formal acceptance. It is not a registered `forge` subcommand or an
installed, scaffolded, or portable capability. From the root of this Git
checkout, trace the Go taskd example on a supported Unix host:

```sh
go -C forge-core run ./cmd/forge-go-lexical-http graph-trace \
  --repo "$PWD" --module examples/go-taskd --run lexical-demo --project go-taskd \
  --constructor-package example/taskd/internal/httpapi --constructor-name New \
  --method PATCH --pattern '/tasks/'
```

Use `graph` with the same repository, module, run, and project arguments
and no selector to emit the whole composed view. The command combines the
unchanged ADR-0066 base with lexical HTTP declarations and test references
from the exact ADR-0053 capture. It does not read an API schema, run the
observed code or its tests, resolve runtime calls, or determine freshness or
change impact. A missing lexical match is not proof of no dependency.

### Workflow and gate commands

Run a workflow or a single gate (repo root defaults to `$FORGE_REPO_ROOT`, else
the current directory; override with `--root`):

```sh
# drive a workflow end to end (default dry-run agents + real gates)
go -C forge-core run ./cmd/forge run build --mode balanced --root "$PWD"

# drive agent phases with a real agent CLI (role-card + context prompt -> Claude stdin)
go -C forge-core run ./cmd/forge run build --executor command --agent-cmd claude --root "$PWD"
# inspect the plumbing without firing an agent
go -C forge-core run ./cmd/forge run build --executor command --agent-cmd echo   --root "$PWD"

# autonomous Evolve loop (proposal-only modes require the same pinned bytes as release)
go -C forge-core run ./cmd/forge evolve evolve --mode explorer --max-iter 5 \
  --executor command --agent-cmd claude \
  --release-agent-path /absolute/operator-trusted/path/claude \
  --release-agent-sha256 <64-lowercase-hex> --root "$PWD"

# declarative deploy package (Linux only; path and content are operator-pinned)
go -C forge-core run ./cmd/forge run deploy --executor command --agent-cmd claude \
  --release-agent-path /absolute/operator-trusted/path/claude \
  --release-agent-sha256 <64-lowercase-hex> --root "$PWD"

# delegate straight to one harness gate; exit code follows the gate
go -C forge-core run ./cmd/forge gate   --root "$PWD"   # node harness/gate.mjs
go -C forge-core run ./cmd/forge check  --root "$PWD"   # python3 harness/check.py
go -C forge-core run ./cmd/forge accept --root "$PWD"   # node harness/acceptance.mjs
```

The local CLI also provides an offline, caller-declared device comparison:

```sh
go -C forge-core run ./cmd/forge device-placement dry-run --input placement-request.json
cat placement-request.json | go -C forge-core run ./cmd/forge device-placement dry-run --input -
```

It evaluates one bounded `forge.device-placement-dry-run/v1` request at its
fixed `evaluated_at_ms`, emits stable per-device `matches_requirements` results
and sorted exclusion reasons, and labels every owner/resource/security field
unverified. It never selects a target, authorizes execution, reserves resources,
dispatches, discovers devices, or contacts an API/Runner. The exact schema and
reason semantics are documented in
[`internal/deviceplacement/README.md`](internal/deviceplacement/README.md).
This does not enable live inventory or amend ADR-0039; ADR-0114 remains
Proposed-only.

## Local App Server foundation

The first R0 product slice is an intentionally narrow local process boundary:

```sh
install -d -m 700 /absolute/private
go -C forge-core run ./cmd/forge-server \
  --state-dir /absolute/private/forge-server-state

curl --fail http://127.0.0.1:7467/api/v1/health
```

`forge-server` requires a literal loopback listener and one explicit absolute
path for a dedicated state directory. The leaf must be absent on first use;
its existing direct parent must be effective-user-owned and not group/world
writable, and later starts require the leaf's exact private identity, lock and known control-store layout.
`GOOS=linux` (excluding Android) uses a non-blocking advisory lock; every other target rejects
startup before state access because v1 has no descriptor-bound validator for ACL models whose
grants are independent of mode bits.
After taking the descriptor-bound instance lock, the server initializes or
validates exact private SQLite `control.db` schema v1 through the retained state
directory descriptor. Canonical Platform Core commands/events can be committed
with optimistic Go-owned aggregate versions, per-component event sequence,
store-assigned global replay order, durable causal links, idempotency result and
outbox atomicity; external canonical events can be retained in contiguous explicit
source streams. Existing databases are read-only preflighted before any WAL-changing
connection is opened. The [private storage contract](../docs/design/forge-workspace/control-store-v1.md)
is not a client API.

The receipt completes only after local schema validation and before HTTP is
accepted; requests must use the exact listener authority, and connections and
in-flight requests are bounded. Without the optional session API configuration,
this process only serves health and its local control store. To enable the shared
Conversation API, configure the direct Runtime executable/state and Snaplink
issuer/audience plus the exact Coordinator tenant and subject. The resource server
rejects other accounts even when they present a valid token for the same tenant;
this Coordinator is intentionally single-account so a second principal cannot
attach Conversations to local Project or Group scopes. Remote Project/Group
scope is organizational metadata only, and does not grant Run authority. A
private-interface listener additionally requires TLS; browser access needs an
explicit exact Origin allowlist. Optional repeatable
`--execution-profile-binding` values accept exact JSON records with
`project_id`, `profile_id`, and lowercase 32-byte `profile_sha256`; the
server loads these as an immutable, fail-closed Project profile catalog. A
binding requires the authenticated Runtime/Hub API configuration, and profile
lookup derives the Project from an exact-owner Hub Conversation read. This
policy does not grant consent, and no HTTP route currently calls the catalog.
There is no public Run-intent route. Prompt writes persist text but do not
start Runs.

By default, Forge validates access tokens against Snaplink JWKS. To make an
already-issued token's server-side revocation visible on the next Forge API
request, configure opt-in remote introspection instead: set
`--snaplink-introspect-url` to the same-origin HTTPS `/token/introspect` URL,
`--snaplink-introspect-client-id` to a confidential resource-server client,
and `--snaplink-introspect-secret-file` to its canonical absolute secret file
(owner-only permissions). Provision a dedicated active confidential Snaplink
client for this backend use; keep its secret in the Forge server's secret
file and never in Flutter, CLI, or browser configuration. Snaplink's current
introspection gate authenticates an active client but does not scope that
client's introspection authority by audience, so treat the credential as a
privileged backend secret. Forge still verifies the issuer, audience, and
configured tenant/subject pins from the introspection result. Do not also set
`--snaplink-jwks-url`; the modes are mutually exclusive and introspection has
no local-JWKS fallback. Forge performs introspection for each authenticated
request, so an unavailable or inactive response fails closed. Cross-replica
revocation still depends on Snaplink being configured with its durable/shared
revocation store; local in-memory revocation alone cannot guarantee that
another Snaplink replica will report a token inactive. A request already
authorized before a revoke cannot be recalled.

```sh
--execution-profile-binding '{"project_id":"project-id","profile_id":"profile-v1","profile_sha256":"0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"}'
```
Owner-scoped Run observation is available through
`GET /api/v1/conversations/{conversationID}/runs` and
`GET /api/v1/conversations/{conversationID}/runs/{runID}/timeline`; it returns
bounded summaries and sanitized event sequence/type/timestamp metadata only.
These routes do not create or dispatch Runs and never return Run event bodies.
There is still no remote device inventory, live placement/scheduling, Runner dispatch, Objective/
Timeline/Outcome service, projection worker, or Web UI in this server package.

## Platform Core contract candidates

`internal/platformcorecontract` and its bounded `receipt` and `state`
subpackages are the Go binding for the Proposed
[Platform Core Envelope v1](../docs/contracts/platform-core-envelope-v1.md) and
[Platform Core Receipt v1](../docs/contracts/platform-core-receipt-v1.md).
It validates supplied typed IDs, references, scope, `ArtifactRef`, commands,
durable-shaped events, execution/verification receipt declarations, and pure
WorkItem/Attempt/Action edge membership. It also produces exact canonical bytes,
domain-separated conformance digests, and broad stable rejection classes. The
packages intentionally have no ID or receipt generator, authorization, reference
resolution, domain state mutation, check execution or completion policy. The
Go-only `internal/controlstore` is now the first durable consumer of canonical
Command/Event bytes, but it does not persist Receipt wires or expose an App Server
product route. Future application and transport slices can consume these boundaries
without changing the current metadata-only HTTP surface by implication.

The shared cross-language fixture can be checked independently from the
repository root:

```sh
python3 -I -B harness/platform_core_contract/check.py --golden .
python3 -I -B harness/platform_core_contract/check.py --receipt-golden .
```

## Isolated coding sessions

`forge session` implements the local ADR-0094 boundary: one coding session is
one `session/<id>` branch plus one external worktree. The Coding Agent may mark
its clean committed branch ready, but only a controller running from the clean
primary worktree invokes `integrate-next`:

```sh
forge session start --repo /workspace/project --id sess-example

# Run the Coding Agent in the `worktree` path printed by start, then commit.
forge session ready --worktree /workspace/.forge-worktrees/project/sess-example \
  --id sess-example

# Controller-only: FIFO select, rebase on current local main, full accept,
# recheck exact refs, fast-forward main, then remove worktree and branch.
forge session integrate-next --repo /workspace/project

forge session status --repo /workspace/project --id sess-example
```

The queue is local and serialized by the repository Forge lock. Validation or
rebase failure retains the worktree and records an explicit repairable state.
This command does not fetch, push, open a PR, authenticate controller identity,
or turn a worktree into an OS sandbox; the Harness must deny Coding Agents
access to the primary worktree and `integrate-next`.

## Group Agent Graph control artifacts

The Go binary is also the sole scheduler for persisted Group Agent Graphs. It
produces canonical, effect-free interchange artifacts for planning, immutable
multi-node scheduling policy, schedule-bound initial-node contracting,
operator pricing, legacy first-node contracting, passive release authorization,
and read-only whole-schedule progress reconciliation:

The commands below are a protocol map. Replace uppercase tokens with the
preceding artifact fields: read `SCHEDULE_SHA256` from `schedule.json` and
`PRICING_SNAPSHOT_SHA256` from `pricing.json` before building either contract.

```sh
forge graph-plan --graph-id GROUP_AGENT_GRAPH_ID \
  --manifest-sha256 GRAPH_MANIFEST_SHA256 --input graph.json > core-plan.json

forge graph-execution-schedule --control control.json > schedule.json

forge graph-scheduled-reconcile \
  --snapshot scheduled-progress.json > reconcile-decision.json

forge graph-node-pricing-snapshot --model PINNED_MODEL \
  --input-usd-micros-per-token-unit 2000000 \
  --output-usd-micros-per-token-unit 10000000 \
  --max-input-tokens 400000 > pricing.json

forge graph-scheduled-node-contract --control control.json \
  --schedule-sha256 "$SCHEDULE_SHA256" \
  --endpoint https://api.openai.com/v1/responses \
  --model PINNED_MODEL --max-output-tokens 4096 \
  --max-model-output-bytes 65536 --max-model-events 1024 \
  --timeout-ms 120000 --max-cost-usd-micros 1000000 \
  --pricing-snapshot-sha256 "$PRICING_SNAPSHOT_SHA256" \
  --max-result-bytes 262144 > scheduled-node-contract.json

# Pin pricing.json's pricing_snapshot_sha256 in the contract.
forge graph-node-contract --control control.json \
  --endpoint https://api.openai.com/v1/responses \
  --model PINNED_MODEL --max-output-tokens 4096 \
  --max-model-output-bytes 65536 --max-model-events 1024 \
  --timeout-ms 120000 --max-cost-usd-micros 1000000 \
  --pricing-snapshot-sha256 "$PRICING_SNAPSHOT_SHA256" \
  --max-result-bytes 262144 > node-contract.json

forge graph-node-dispatch-authorize \
  --control release-control.json > authorization.json

forge graph-node-terminal-receipt \
  --control terminal-control.json > terminal-receipt.json
```

`graph-node-contract` strictly validates Rust's canonical private control
snapshot and always selects `plan.waves[0][0]`; callers cannot name a node.
It freezes exact Prompts, provider configuration, budgets, zero capabilities,
and failure policy but reads no credential and performs no provider, model,
network, tool, workspace, result, memory, or writeback effect. Output is compact
canonical UTF-8 JSON with no trailing newline.

`graph-execution-schedule` accepts that same exact private v1 control only for
multi-node Graphs. It freezes one serial wave-then-authored order, Project lane
digests, authored-order direct-predecessor receipt slots, initial frontier, and
fail-fast/no-dataflow policy. The content-addressed output contains no private
manager/task/project/profile/provider/result text, observes no progress, grants
no dispatch authority, and does not advance a successor. Single-node Graphs
remain on the separate terminal lifecycle.

`graph-scheduled-node-contract` independently rebuilds that schedule from the
same exact control and accepts only its lowercase digest—not a caller-supplied
schedule, ordinal, or attempt. With neither receipts nor `--target-node`, it
selects ordinal zero and emits the content-free initial candidate. A target or
one or more full scheduled terminal receipts enters the successor path: Core
strictly accepts only exact `completed`/result receipts, canonicalizes the
candidate to the schedule's complete direct-predecessor order, and requires the
selected node to be topology-ready. An explicit zero-receipt target is valid
only for an ordinal>0 node whose direct-predecessor set is empty; it never falls
back to the initial candidate. Optional `--predecessor-content` is ≤1 MiB exact
UTF-8, requires an authenticating direct receipt, and binds the canonical first
direct predecessor. `graph-scheduled-ready-nodes` exposes the same selection
rule. Every canonical v2 candidate remains passive: it creates no lifecycle or
provider request, observes no progress, grants no authority, and cannot by
itself advance a successor.

`graph-scheduled-reconcile` accepts one exact, content-free
`ScheduledGraphProgressSnapshot` projected by Rust from a single SQLite read
transaction. It strictly validates the fixed schedule-v1 serial policy and
returns exactly one source-bound disposition: `ready`, `claimed_unknown`,
`manual_recovery_required`, `failed`, `failed_uncertain`, `completed`, or
`incompatible_progress`. Only `ready` contains the next ordinal and node ID.
Evidence after the first non-completed ordinal is incompatible rather than
silently treated as serial progress. The repository-built official command is
implemented as a pure snapshot-to-decision transform with no database,
credential, provider, network, workspace, consent, lane, dispatch, recovery,
retry, resend, or successor effect. The Rust bridge nevertheless treats the
operator-selected Core as a same-user TCB: its SHA-256 pin proves byte identity
and `--protocol-version` proves protocol compatibility only. Neither is
publisher/function attestation or filesystem/network effect containment, and
the bridge does not sandbox Core. The protocol-version output is exact `1`
without a trailing newline.

`graph-node-pricing-snapshot` fixes the production destination to the official
OpenAI Responses endpoint and emits an immutable local pricing assertion. Its
rates and input-token ceiling are operator supplied, provenance is
`operator_asserted`, and vendor attestation is explicitly absent. The artifact
and its integer cost calculation are not a current vendor price sheet or bill
guarantee. The command reads no credential or file, constructs no provider,
and performs no network request.

`graph-node-dispatch-authorize` independently validates Rust's exact current
release-control snapshot and emits a passive content-addressed authorization.
It does not persist or release dispatch authority; Rust must still revalidate
it against current durable state and the exact pricing artifact.

`graph-node-terminal-receipt` strictly rebuilds the claimed single-node run,
authorization, pricing, lane, claim event, and bounded terminal artifact. It
emits Core's content-addressed terminal decision without reading credentials,
calling a provider, touching a database, or releasing the Project lane. Use
`--protocol-version` for the exact no-newline bridge preflight value `1`.

Provider endpoints use a conservative, byte-stable HTTPS grammar shared with
Rust: lowercase canonical DNS or dotted-decimal IPv4, an optional canonical
non-default port, and an empty or `/`-rooted unreserved path. Userinfo,
query/fragment, percent escapes, dot segments, IPv6, and spellings that would
normalize a host or port are rejected.

## Honest limitations (current scope)

These are real, intentional gaps — flagged here rather than hidden:

- **Agent phases dry-run by DEFAULT; a real executor ships.** The default
  `DryRunExecutor` only logs the routing decision (`phase <name> -> agent
  <agent> (tier <tier>)`) and invokes no LLM. But a real `CommandExecutor` is
  shipped: `--executor command --agent-cmd claude` builds a per-phase prompt
  from the agent's role card plus project context (ADRs + the hard engineering
  constraints) and invokes Claude with `-p` while sending the prompt through
  stdin, so repository context is absent from process argv and argv logs.
  `--agent-cmd echo` exercises the same plumbing without firing an agent.
  Child processes receive a minimal environment; Claude credential names are
  allowed explicitly and extra variables require `--agent-env NAME`.
- **YAML uses a native zero-dependency parser first.** `internal/yaml2json`
  parses the shipped workflow subset in Go. `harness/yaml2json.py` remains a
  compatibility fallback for unsupported input when Python is available; a
  missing shim does not disable the native path.
- **The stop condition is evaluated live against real signals.**
  `internal/converge` dispatches the **typed** `all_of` criteria
  (`{metric, operator, threshold|value}`) by metric: `roadmap_completion`
  (fraction of decided ROADMAP checklist items; `[~]` counts as not done)
  compared against the threshold with the criterion's operator, and
  `gates_status == green` against live gate state. `forge run` reports the
  per-criterion MET/NOT-MET verdict once; `forge evolve` reports it every
  iteration. An unknown metric is treated as unmet (convergence is never faked).
  External-stop workflows (`type: external`) run to the `--max-iter` safety
  bound as their expected clean stop. Recognized signals include roadmap and
  gate state, requirement confidence, review status, and named acceptance
  criteria; unknown metrics remain fail-closed.
- **No remote deploy is claimed; sandbox execution is explicit and local.**
  Deploy/rollback workflows
  generate and validate `docs/release/**`; external CI/operators perform the
  real action after human approval. Release phases reject `--agent-env`, custom
  `--agent-allowed-tools`, non-`claude` executables, writable phase declarations,
  and shell/network tools before command construction. Command-mode release is
  Linux-only and requires an absolute repository-external entry path named
  `claude` plus its operator-pinned SHA-256. The entry may resolve to a
  repository-external canonical executable with a different basename; an
  internal helper copies those frozen bytes into an anonymous executable
  `memfd`, applies and verifies every mutation-preventing seal, then rechecks
  the final digest and ELF magic before executing a read-only descriptor for
  that same sealed inode. This pins bytes, not vendor identity or a package
  signature; the digest needs an independent operator trust channel.
  The child uses a compiled minimal prompt—not the normal role-card/ROADMAP/ADR/
  memory context—and receives only exact `Edit(/<phase.emit>)` permissions under
  `dontAsk`. A whole-tree postflight rejects undeclared release-file changes.
  Validation requires a single successful Claude JSON envelope, an exact
  matching report verdict, and an unchanged prompt-reviewed product state.
  Its receipt and the later human marker bind agent/prompt, source-state and
  the current stage's fixed release-artifact-set digest (Deploy: its five files;
  Rollback: the release manifest plus four rollback files), so a later source
  or bound-stage artifact change invalidates approval. Freshness is contextual
  equality, not a wall-clock TTL. Ordinary command execution can opt into
  `--sandbox docker` or `--sandbox firecracker`; both runners are wired through
  the same fail-closed interface and enforce bounded input/output, timeout and
  memory configuration. `--sandbox-memory-mb` defaults to 512 MiB and accepts
  64–32768 MiB; retained output inherits `--max-output-bytes` (default 10 MiB)
  and overflow is explicit. Docker readiness shares the run deadline and a
  named container gets an independent bounded cleanup attempt. Firecracker's
  deadline includes prerequisite/rootfs work; its trusted PID 1 opens a private
  result file, drops the workload to uid/gid 65534 with no-new-privs and an
  empty capability set, waits for VMM shutdown, then reads a strict root-only
  status and exact bounded output from a fresh randomized path. Serial capture
  is bounded diagnostics only and cannot frame completion. The trusted rootfs
  must provide the emitted `/bin/setpriv` profile; missing support fails closed.
  Rootfs copying rejects special files and unsafe injection links. This is
  currently an isolated argv/stdin command
  runner, not a complete coding-workspace exchange protocol: no repository
  snapshot/mount, scoped secret channel, or declared artifact sync-back is
  claimed by the runner interface.

See [ADR 0005](../docs/adr/0005-declarative-production-delivery-boundary.md),
the [release artifact contract](../docs/release/README.md), and the
[ignition guide](../docs/ignition.md).

## Routing safety floor

`routing.TierFor` distills the ForgeOS routing/modes policy. One rule is a hard
floor, independent of mode: **`architect`, `cto`, and `reviewer` always route to
Opus** (risk beats cost; a fresh-context reviewer is never down-tiered).
