# Package-boundary split plan (architecture debt)

Status: **implemented** — source moves and targeted validation are complete;
the full repository acceptance result is reported separately.

Progress (2026-11-05): the remaining six measured violations are resolved without
changing architecture thresholds or detector rules. See
[ADR-0118](../../adr/ADR-0118-capability-owned-package-boundaries.md) for ownership,
compatibility, and reviewed-boundary decisions.

| measured boundary | before | after |
|---|---:|---:|
| `appserver` public exports | 59 | 22 |
| `deviceinventory` public exports | 136 in one package | 9 capability packages, maximum 22 |
| `deviceplacement` public exports | 245 in one package | 16 capability packages, maximum 26 |
| CLI `interfaces/src` production files | 145 | 51 |
| `runtimebridge/model` production importers | 52 | 27 |
| Runtime domain production importers | 68 | 26; extracted Device 22 and Runner 29 |

The unchanged architecture detector passes all eight checks. Contract-test
selectors now follow the actual owning packages, including corrected fixture
environment names and a previously misspelled preflight selector. Activating the
previously skipped local Runner preview fixture exposed one validator defect:
nested intent authority/binding drift was not fully checked. That invalid input
is now rejected through the existing session-receipt validator; valid wire bytes
and preview execution behavior are preserved. The placement invalid-request
sentinel has one owner so cross-package error identity remains stable.

Acceptance follow-up also identified an existing concurrent Hub-open race: a
pre-lock version could become stale before target-schema validation. Expected
contract caches now warm independently of the target; version and catalog are
validated together under the existing transaction. Deterministic two-connection
regressions preserve corruption rejection and demonstrate the old false failure.

Progress (2026-10-23): §3.1 `deviceidentity` done (`82f9d36`, 36 -> 27 + 9); the
pattern in §2 already landed for `executionlease` (`2344481`), `devicecredential`
(`4cd93d0`) and `deviceheartbeat` (`25ccd01`). Package violations: 12 -> 4
(`appserver`, `deviceinventory`, `deviceplacement`, `interfaces/src`).
Owner: architecture. Related: `.arch/rules.yaml` (`package`, `fanin`), `harness/arch/arch-check.mjs`,
`.agent/AGENTS.md` (single responsibility, 先拆分再继续), `CURRENT_SPRINT` / `SPRINT_NOTES_AUTOLOOP`.

## 1. Why

The original debt snapshot below records package boundaries rather than
file/function shape. The progress table above records the implemented result:

```
package (5):  deviceplacement 245 exports · deviceinventory 136 · appserver 59 · deviceidentity 36
              forge-runtime/crates/interfaces/src 145 files (max 60)
fan-in  (2):  runtimebridge/model 52 importers · crates/domain 65 importers (max 39)
```

Earlier rounds already proved a safe, repeatable extraction pattern (three packages, 12 → 5):

| package | before | after | evidence |
|---|---|---|---|
| `executionlease` | 78 | 30 (+`executionleaseregistry` 28) | commit `2344481` |
| `devicecredential` | 49 | 23 (+`devicecredentialerror` 26) | `4cd93d0` |
| `deviceheartbeat` | 48 | 20 (+`devicehearterror` 28) | `25ccd01` |

## 2. Principles

1. **One owner per value vocabulary.** Error codes, actions and status labels live in exactly one
   package; consumers reference them explicitly (`cerr.ErrX`, `herror.ErrX`).
2. **No alias laundering.** Re-exporting symbols through aliases only moves the count; it is not a split.
3. **Mirror only pure, frozen predicates.** If a new package needs an unexported helper or bound from
   its old package, copy the pure predicate/bound locally with a comment (as `validDigest`,
   `validateToken`, `maxLeaseIDBytes` did) instead of widening the old API.
4. **No behaviour change.** JSON/wire bytes, error strings, and validation order are unchanged.
5. **Every step is independently reversible** and ends with: `go build ./...`,
   `go test ./internal/... ./cmd/...`, `node harness/gate.mjs`, `node harness/arch/arch-check.mjs`.

## 3. Work packages

### 3.1 `deviceidentity` 36 → ≤30 (small, do first)

Move the signed-proof layer into `internal/deviceidentityproof`:
`proof_of_possession.go`, `proof_projection.go`, `proof_of_possession_test.go`
(`SignedProof`, `SigningBytes`, `VerifySignedProof`, `StructuralProof`, the five proof error vars and
their local helpers). The proof layer also needs `Owner`, `DeviceBinding`, `Challenge`, `Proof` and
`validDigest`; qualify the exported types and mirror the one pure `validDigest` predicate.
Expected result: parent ≈ 28, proof ≈ 9. Rollback: revert the move commit.

A previous attempt cascaded because it also tried to rewrite `Owner` field names; the rule is:
qualify **type positions only** (struct field types, parameter/return types), never field names.

### 3.2 `appserver` 59 → ≤30

Implemented through a narrower API boundary: methods used only by private source
interfaces and methods already wrapped in `http.HandlerFunc` are private. Methods
required by actual external interfaces remain exported. The authenticated HTTP
owner is now an app-server value, converted explicitly at bridge/placement DTO
boundaries. This resolves the measured surface without moving the server's
shared authentication, transport validation, or activation assembly into multiple
route packages. The route-group decomposition below remains a future option if
the assembly again exceeds its budgets.

Measured export groups (by file prefix): device 22, client 6, config 5, runner 5, scheduler 4,
lifecycle 3, limits 3, run 3, execution 2, instance 2, routes 2, conversations 1.

Split into an assembly package plus route-group packages:
- `appserver` — server assembly, middleware, shared response/error writers, limits (the must-stay glue);
- `appserverdevice` — device inventory/credential/heartbeat/lifecycle routes + their readers;
- `appserverrunner` — runner receipt/attempt/transport routes;
- `appserverscheduler` — scheduler selection/lease routes;
- `appserverconversation` — conversation, prompt, pending-intent and change-feed routes.
Handlers stay exported only where the assembly needs them; each route group stays under 30 exports.
Tests move with their routes (same package name per group).

### 3.3 `deviceinventory` 136 → ≤30 each

Measured groups: lifecycle 46, status 22, persistence 18, snapshot 17, execution 12, file 11,
enrollment 10. `lifecycle` alone exceeds the budget, so split it by its second segment
(`lifecycle_registry_*`, `lifecycle_persistence_*`, `lifecycle_pending_*`, …) before grouping:

- `deviceinventory` — status/snapshot/enrollment value contracts (≈49 → split again or move status);
- `deviceinventorylifecycle` — heartbeat lifecycle CAS state machine (registry + persistence split further
  if one package still exceeds 30);
- `deviceinventoryfiles` — file CAS/read adapters (file + persistence);
- `deviceinventorylease` — the execution-lease registry adapter (12).

### 3.4 `deviceplacement` 245 → ≤30 each

Measured groups: runner 66, session 36, persisted 34, run 24, client 23, types 19, policy 15, local 11,
scheduler 7, command 4, resource 4. Sub-split by second segment (`runner_dispatch_*`, `runner_execution_*`,
`session_observation_*`, `persisted_inventory_*`, …), then group:

- `deviceplacement` — placement evaluation + policy/types vocabulary (candidate/decision/requirements);
- `deviceplacementobservation` — persisted inventory observation v1/v2 + canonical input;
- `deviceplacementregistry` — persisted placement registry and its file adapters;
- `deviceplacementpreview` — scheduler selection / local-runner / dispatch-plan previews;
- `deviceplacementclient` — client-instance and session resource views.

Each target package must be re-measured; further sub-splits are expected for `runner_*` and `session_*`.

### 3.5 `forge-runtime/crates/interfaces/src` 145 files (max 60)

Two options; **A is preferred**, B is the documented fallback if A exceeds its timebox:

- **A. Rust-aware regrouping.** Move cohesive file groups into module directories that already exist or
  mirror them (`remote/`, `device/`, `run/`, `group/`, `agent/`, `cli_args/`), keeping module names via
  `#[path]` only where a move would otherwise rename a module. Use `rust-analyzer`-driven moves (or move
  one group at a time and `cargo build` after each), never a regex rewriter: a previous scripted attempt
  failed on multi-line `include_str!`, child-module resolution of `#[path]` modules, and declaration line
  drift after inserting attributes.
- **B. Budget exception (governance decision).** Add a documented exception for this flat crate in
  `.arch/rules.yaml` with the rationale (single CLI binary, 40 test modules, capability-based file names)
  and a revisit trigger. This must be an explicit, reviewed decision; it is not a silent raise.

### 3.6 fan-in

Implemented: `runtimebridge/model` no longer owns the private identity value used
throughout device/Runner HTTP routes; exact conversions live at the transport
boundary, reducing its importers to 27 without a forwarding alias. Rust's Device
and pure Runner protocol definitions moved to `crates/device/domain` and
`crates/runner/domain`. Their dedicated consumers import the actual owner;
compatibility re-exports in the original domain preserve the same Rust type
identity. Protected Attempt/lifecycle/fabric definitions stay in the original
domain and retain exact-source and adversarial boundary checks.

The original alternatives were:

- `runtimebridge/model` 52 → split into `model/{hub,run,intent,changes}` sub-packages with one
  compatibility façade only if a caller truly needs the union. Measure importers per symbol first.
- `crates/domain` 65 → split into domain crates by aggregate (`domain-hub`, `domain-device`,
  `domain-execution`). This is the largest change in this plan; it needs its own ADR because the
  `Attempt`/`Lease`/`Hub` contracts are frozen and cross-crate type identity changes.

## 4. Sequencing and gates

1. `deviceidentity` proof split (smallest, pattern-proven).
2. `appserver` route-group split.
3. `deviceinventory` then `deviceplacement` (sub-split, measure, repeat).
4. fan-in `model` split, then `domain`.
5. `interfaces/src` option A (timebox 4h) or option B decision.

Each step lands as one commit and must satisfy:

```
go build ./... && go test ./internal/... ./cmd/... (touched packages at minimum, full suite preferred)
node harness/gate.mjs                       PASS
node harness/arch/arch-check.mjs            package/fanin count strictly decreases, no other check regresses
cargo clippy --workspace --all-targets -- -D warnings   (when Rust files move)
```

`forge accept` is re-run after step 2 and after step 5; it stays `REJECTED` until `architecture` is clean.

## 5. Risks and rollback

- **Wire/type identity drift**: moving a type changes its Go/Rust path. JSON bytes stay identical, but
  cross-package type assertions (e.g. `x.(devicecredential.ErrorCode)`) break; the compiler finds them.
- **Test relocation**: keep each test file in the package it tests; exported test helpers become
  package-private where the move allows it.
- **Rollback unit**: one package split per commit; `git revert <commit>` restores the prior tree.
- **No budget changes** without a separate governance decision (option 3.5-B or fan-in exceptions).
