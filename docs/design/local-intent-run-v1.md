# Local intent Run preparation and execution v1

This slice connects an admitted pending Run intent to an ordinary local Run.
It is an explicit same-user operator operation. The existing HTTP admission
record remains an immutable receipt, with `pending` and its original submitted
event; execution progress belongs to the associated Run.

## Operator flow

1. Author a bounded local profile with a profile ID and exact `RunExecution`.
   `run intent-profile FILE` validates it and prints its SHA-256 pin. This command
   does not open the Hub, read credentials, or start a model.
2. Bind that profile ID and digest through the existing server-owned Project
   profile configuration and Project consent flow. Submit the pending intent
   through the existing explicitly enabled admission surface.
3. On the machine owning the Project, explicitly execute that intent with the
   same owner and exact profile:

```sh
forge-runtime --json -C /absolute/project run execute-intent INTENT_ID \
  --owner /private/owner.json --profile /private/profile.json
```

This synchronous command prepares the unique Run if needed, checks the original
consent before model/tool calls, and returns metadata. The execution and retry
rules are described below. Preparation can also remain a separate local step:

```sh
forge-runtime --json -C /absolute/project run prepare-intent INTENT_ID \
  --owner /private/owner.json --profile /private/profile.json
forge-runtime -C /absolute/project run resume RUN_ID
forge-runtime --json run explain RUN_ID
```

`owner.json` is a strict JSON object containing `issuer`, `subject`, and
`tenant_id`. It identifies the existing stored owner; it is not a login token or
proof of authentication. The local operator already controls the Hub and
workspace. This command is not exposed as an HTTP route.

Preparation returns metadata only: intent/Run IDs, created or replayed
disposition, observed journal state, and whether explicit resume is required.
It never prints the owner tuple, Prompt, profile content, or workspace path.
The intent owns its unique preparation identity; no separate idempotency key
or automatic execution flag is accepted.

## Profile bytes

The profile is compact JSON in Rust serde field order, with no insignificant
whitespace and at most one final LF. The digest is SHA-256 of those canonical
bytes without the LF. The maximum canonical document is 65,536 bytes. Unknown
fields, duplicate keys, invalid limits, unsupported providers and noncanonical
encodings fail before preparation.

Profiles cap turns at 64, tool calls at 256, output tokens per turn at 32,768,
model output at 256 KiB, tool output at 128 KiB and model events at 4,096.
The tool-call count × tool-output limit × 12 must also fit the existing 32 MiB
worst-case escaped tool-output journal budget. Zero tool calls are allowed.

This offline example performs one declared file read when explicitly executed:

```json
{"v":1,"profile_id":"local-read-v1","execution":{"provider":{"kind":"deterministic_read","path":"README.md"},"system_prompt":"Read the declared file and report its contents.","allowed_read_paths":["README.md"],"limits":{"max_turns":8,"max_tool_calls":16,"max_tool_output_bytes":65536,"max_model_output_bytes":65536,"max_model_events":4096,"max_output_tokens_per_turn":4096}}}
```

`open_ai_agent` profiles must declare the current toolset and the anchored
workspace identity. The CLI verifies that identity against the selected local
workspace before preparing. Editing the model, endpoint, tools, permissions,
limits, or any other profile field changes the consent pin. Credentials never
belong in the profile. An explicit later resume uses the existing provider,
workspace, execution-lock and uncertain-effect protections.

## Transaction and recovery

SQLite v35 adds a separate unique intent-to-Run binding. In one IMMEDIATE
transaction, the store checks owner, Project, exact profile ID/digest and the
source consent grant's current expiry/revocation state; creates one Run bound
to the already admitted Prompt; records the binding; and writes both seed
events (`run_started` and user `message_committed`). Failure rolls all of these
writes back. No second Prompt is created.

An exact repeated preparation returns the existing Run and never executes it.
The replay remains historical evidence even after the original consent expires
or is revoked. Owner, Project, profile and stored binding integrity still must
match. The CLI inspects the Run again, so a late retry reports terminal or
pending-tool state rather than presenting an already executed Run as fresh.

Preparation is not a durable authorization for a background worker. Explicit
`run resume` remains an independent same-user operator action; it does not
automatically acquire the intent-bound consent checks described below for
`run execute-intent`. No HTTP submission starts execution. Automatic workers
and remote Runner scheduling remain separate increments.

Migration retains the existing admission wire and data, follows the Hub's
backup-before-upgrade mechanism, and rejects unknown or altered schemas.

## Bounded local Intent Run inspection

Preparation replay, cancellation (including receipt replay), and explanation
share a preflight before full bound Run inspection. In the caller's existing
transaction, scalar SQLite byte lengths must fit the current source limits:
256 KiB for the bound Prompt (`MAX_PROMPT_CONTENT_BYTES`), 64 KiB for execution
JSON, 4 MiB for cursor JSON, 8192 events, 2 MiB per event and 64 MiB for the
encoded journal. The event-size query examines at most 8193 rows, including one
sentinel, before aggregation. Sources outside these bounds fail before their
full payloads are materialized for replay; normal journal, cursor and binding
validation still follows the preflight.

Intent preparation creates a root Run. Any stored branch lineage is rejected
before general inspection could read a parent Run outside the selected Run's
limits. Scalar key checks reject an orphan Run or a preparation key redirected
to a different Run before following that key into another execution payload.
Initial preparation also checks the admitted Prompt's byte length before
creating its Run and seed. These checks do not repair corrupt records.

Preflight and full inspection share the same SQLite snapshot: IMMEDIATE for
preparation and cancellation, Deferred for explanation. Cancellation retains
its execution guard, and the existing atomic seed/cancellation writes, exact
historical replay, consent expiry/revocation and execution-call checks remain
unchanged. These transaction-local bounds do not extend across the CLI's later
general Run inspection after preparation commits. That separate read now applies
the [general reader's borrowed payload checks](run-journal-phase1.md#borrowed-payload-reads),
without becoming one atomic operation with preparation. Valid-state behavior,
success output and fixed CLI error categories stay
the same, but corrupt orphan/key states can now fail earlier as `corrupt_state`
instead of reaching the previous conflict or decoder failure. No schema migration
or automatic execution/retry is added.

These are limits on selected payloads and event-size rows, not a whole-process
memory, SQLite-internal allocation, I/O or elapsed-time budget. They add no byte
budget for other metadata or identifier fields. Existing queue observation
keeps its separate seed/profile bounds and the latest-event budget described below.
See [ADR-0123](../adr/ADR-0123-bounded-local-intent-run-inspection-v1.md).

## Validation

The v36 extension below adds local queue observation and pre-execution cancellation.

Offline validation covers canonical profiles and bounds, owner/Project/profile
denials, expired/revoked consent, transaction rollback, competing preparations,
exact replay, schema migration, and a real CLI prepare → deterministic resume
→ completed writeback → terminal replay flow. No test requires cloud model
credentials or a remote Runner.

## Local queue and cancellation (SQLite v36)

```sh
forge-runtime --json -C /absolute/project run list-intents --owner /private/owner.json --limit 25
forge-runtime --json -C /absolute/project run show-intent INTENT_ID --owner /private/owner.json
forge-runtime --json -C /absolute/project run cancel-intent INTENT_ID --owner /private/owner.json
```

List and show open an existing current-schema Hub in live read-only mode; they
do not create or migrate it. Existing mutation commands perform the normal
backup-before-upgrade migration. Cancellation also works after the workspace
has been removed when selected by its exact registered absolute path.

The list covers the selected owner and Project across Conversations. Pagination
uses descending `(submitted_at_ms, intent_id)` ordering, a limit of 1–25, and
`--before TIMESTAMP_MS:INTENT_ID`; copy both fields from `page.next_cursor`.
The cursor scopes no authority: every page independently applies the selected
owner and Project. Newer insertions are seen by restarting at the first page.
Preparation or cancellation does not change an intent's ordering key.

Output contains the immutable `admission` receipt, local `preparation`
(`unprepared`, `prepared`, or `cancelled`), optional Run summary and timestamps.
Admission remains `pending`, even after local cancellation. A Run summary is
an observation of its latest event, not a complete journal replay or proof that
a worker is active. It exposes no Prompt, owner tuple, execution profile bytes,
workspace path, model answer, tool arguments, or failure-message content.
The queue has an owner/Project pagination index, bounded profile and seed reads,
and a shared 1 MiB budget for latest-event source bytes; it can end a page early
when that budget is reached. If no latest-event bytes have been consumed yet,
one event may use the existing 2 MiB durable event limit instead. This keeps a
valid large event observable in show/explain and at the start of a page without
raising the normal page budget. Unprepared rows consume no latest-event bytes;
they may precede or follow that event. After a small event has been charged, a
large event waits for the next page; after a large event, no further bound Run
payload fits. Returned cursors continue after the last returned intent, so the
deferred intent is revisited rather than skipped. Latest-event source bytes
never exceed 2 MiB per page or single observation. Oversized or malformed events
still fail validation; no event body is included in output. This source budget
does not cover seed/profile/metadata reads or SQLite and process memory. See
[ADR-0126](../adr/ADR-0126-progressing-local-intent-event-pages-v1.md).
Project selection uses an exact indexed lookup of
the registered canonical path, reading at most one Project rather than a global
Hub snapshot. The queue's byte budget does not bound that Project's field sizes.

Cancellation is an explicit local operation and requires neither a profile file
nor current execution consent. It still verifies the stored admission's source
relationships. The store acquires the same Hub-wide execution guard as resume,
then rechecks everything in an IMMEDIATE transaction. A busy Hub returns a
conflict, including when another intent's Run owns the execution slot.

An unprepared intent receives one durable cancellation record without creating
a Run or Prompt. A prepared intent is cancellable only while its Run has exactly
the two canonical seed events. Cancellation then atomically adds the third event,
`run_finished(cancelled)`, and its cancellation record. Any execution progress,
uncertain tool effect, or other terminal state is rejected. This is not an
interrupt command for active or interrupted Runs that have already advanced.

Repeating cancellation returns the original verified receipt and timestamp.
Cancelling first prevents future preparation. If preparation won the race,
cancellation can close the unexecuted Run; later prepare retries return that
same terminal Run. Resume observes the terminal before constructing a provider.
Cancellation is final for this intent's preparation. A separate explicit local
Run, restart, branch, or new submission remains a distinct operator action.
The existing HTTP admission and timeline wire remain unchanged.

Validation adds deterministic prepare/cancel races, execution-lock contention,
transaction fault rollback, expired/revoked consent, receipt/binding/seed
corruption, owner/Project isolation, keyset and byte-budget paging, v35-to-v36
migration and backups, and real offline CLI cancellation/resume rejection.

## Read-only intent diagnosis

```sh
forge-runtime --json -C /absolute/project run explain-intent INTENT_ID \
  --owner /private/owner.json
```

This command joins the source/binding observation and complete bound Run journal
validation in one read-only SQLite snapshot. It needs no profile or credentials,
does not acquire the execution guard, and works with a removed workspace selected
by its exact registered absolute path. An expired or revoked original grant does
not prevent historical inspection. Missing Hubs are not created and old schemas
are not migrated.

JSON has `v: 1`, `type: "local_intent_explanation"`, `external_effects: false`, and
an `explanation` with `intent` (the existing summary), `diagnosis`, and
`journal_inspected`. Human output explains the diagnosis and points to the existing
`run explain RUN_ID` command for explicit recovery inspection.

| Diagnosis | Observed state |
|---|---|
| `unprepared` | No Run binding or local cancellation is recorded. |
| `cancelled` | A local cancellation receipt exists; a bound Run is still fully checked. |
| `seed_only` | Exactly the canonical two-event seed and `StartTurn(1)` are recorded. |
| `recovery_required` | The validated journal has advanced and requires explicit inspection. |
| `pending_tool_effect` | A started tool call has no durable completion. |
| `terminal` | The Run has a validated terminal outcome, including ordinary runtime cancellation. |

These labels do not establish current consent, workspace/provider availability,
an active worker, or permission to execute or resume. No work is automatically
retried, resumed, cancelled, or reconciled into Conversation history. Output omits
Prompt/model/tool content, owner tuples, profile bytes and filesystem paths.
Inspection failures return nonzero with a fixed error category rather than raw
decoder text; argument syntax errors retain the standard CLI usage messages.

Full inspection uses the shared
[bounded local Intent Run inspection](#bounded-local-intent-run-inspection)
preflight, including the bound Prompt and root-only lineage checks. The existing
metadata observation retains its separate seed/profile bounds and the normal
1 MiB latest-event budget with the single-event allowance described above.
`show-intent` remains the lighter command when only
the latest metadata is needed.

Queue cursor pages now seek directly through the existing timestamp/ID composite
index, including equal timestamps. The cursor, descending BINARY order, owner and
Project filters and continuation ordering are unchanged. See
[ADR-0119](../adr/ADR-0119-read-only-local-intent-diagnosis-v1.md) for the diagnosis
and pagination boundaries.

## Indexed Project selection

All six local Intent commands resolve the selected Project through the existing
unique `canonical_path` index. Unrelated Project, Group and Conversation rows
are not decoded during selection. An unknown path returns the existing
not-registered error without registering a Project. There is no schema change.
The shared Run-to-Project binding check also uses this lookup, preserving its
exact Project ID comparison for Intent execution, resume, restart and branch.

The service accepts only normalized absolute paths and performs no workspace
filesystem access. The CLI still canonicalizes an existing workspace; prepare
and execute retain their workspace checks. For a removed workspace, list, show,
explain and cancel preserve the earlier lexical handling of repeated separators,
`.` segments and a trailing separator, while rejecting relative paths and `..`.
The resulting path must exactly match the stored canonical path; the query does
not resolve old symlinks or repair noncanonical paths written by direct storage
callers. Case folding and prefix matches are not used.

This limits Project selection to one row, not a fixed byte or time budget.
Malformed selected Project fields still fail decoding. The lookup is separate
from the subsequent Intent transaction and grants no execution authority; that
transaction retains its owner, Project and source checks. Read commands retain
the existing live read-only opener, while mutations retain their normal writable
opener. See [ADR-0120](../adr/ADR-0120-indexed-local-intent-project-selection-v1.md).

## Explicit local execution

`run execute-intent INTENT_ID --owner OWNER_FILE --profile PROFILE_FILE`
requires an explicit Project, the exact admitted owner and profile, and a local
workspace. It acquires the Hub-wide execution guard before preparation and
retains that guard through execution and writeback. A busy Hub fails without
preparing a new Run. Preparation remains atomic and preserves the admitted
Prompt, profile pin, and immutable pending admission receipt.

The command starts only a Run with the exact two canonical seed events and
the `StartTurn(1)` resume point. A previously advanced or interrupted Run,
including one with an unresolved tool effect, is rejected instead of being
automatically replayed. Inspect that Run and use the existing explicit local
recovery commands to decide what to do next. A terminal retry returns only
metadata for the same Run, without constructing or calling a provider or
requiring the original consent to remain live. Completed Run writeback uses
the existing idempotent Conversation writeback path, including on retry.
An unprepared cancellation still prevents preparation and execution.

Before the first model call, before each later model call, and before each tool
call, a fresh short read-only SQLite snapshot checks the original source grant,
its expiry/revocation state, the owner/Project/profile bindings, and the bound
Run. No database transaction spans a model or tool await. The execution check
latches its first failure: later consent changes cannot clear that failure or
revive this invocation. Preflight checks before provider construction return a
nonzero result on failure and leave the unexecuted seed intact. During engine
execution, a failing check requests cooperative cancellation and the CLI reports
a nonzero result. Cancellation is journaled through the normal Run path; journal
failures and uncertain tool effects retain their existing recovery behavior
rather than claiming a clean terminal result.

These are checks at call boundaries. They do not interrupt a call already
released or in progress, and a revocation can race the interval between a
successful check and dispatch. They do not provide linearizable revocation,
effect containment, rollback of effects, or enforcement against a same-user
operator directly invoking `run resume`, `run restart`, or `run branch`.
Those commands remain separate explicit local actions.

Human and JSON execution results contain metadata only; they do not stream
Prompt text, model output, tool arguments/results, owner tuples, or profile
content. Use the existing `run show` or `run explain` commands explicitly for
Run inspection. Content remains in the ordinary local Run journal and follows
the existing provider and workspace behavior during execution.

JSON results have type `intent_run_executed`, with `v`, `intent_id`, `run_id`,
`state` (`completed`, `cancelled`, `failed`, or `limit_exceeded`), `disposition`
(`executed` or `replayed`), `execution_check_performed`, and
`stopped_by_execution_check`. The last two fields describe this invocation;
both are false on terminal replay and do not identify a historical cancellation
cause. Exit status is 0 for completion, 1 for errors or an execution-check stop,
and 2 for other non-completed outcomes, including a cancelled terminal replay.
Some execution/setup errors produce only a nonzero result and stderr, without
a JSON result.

This extension reuses SQLite v36 without adding a migration. It adds no HTTP
execution route, background queue consumer, worker lease, or remote Runner
dispatch, and does not complete the broader automatic execution roadmap.
Validation uses deterministic providers and injected consent changes; it does
not require real cloud model calls.

## Content-free operation failures

All local Intent commands (`intent-profile`, `prepare-intent`, `execute-intent`,
`list-intents`, `show-intent`, `explain-intent`, and `cancel-intent`) report
operation failures as a fixed category. This applies to both Human and JSON
modes. Raw decoder, storage, workspace and input error messages are not printed:
even an invalid JSON field or journal variant can contain private text.

The existing stderr prefixes are retained: `local intent operation failed`,
`local intent explanation failed`, and `intent execution failed`. They are
followed by one category:

| Category | Meaning |
|---|---|
| `not_found` | The selected intent or Run was not found in the requested scope. |
| `conflict` | The operation's input or current state violates its contract. |
| `corrupt_state` | Intent storage validation or decoding rejected stored state. |
| `store_unavailable` | The Intent storage operation could not complete. |
| `input_or_store_unavailable` | An input, setup or other error occurred outside the classified Intent storage errors. |

Execution also retains the existing fixed runtime codes, such as
`provider_error` and `tool_effect_uncertain`. Categories are intentionally broad;
they do not expose raw causes or establish that retrying is safe. Inspect the
selected intent and explicitly choose any recovery action before retrying work.

Operation errors still exit with status 1 and do not add a JSON error envelope.
Successful outputs and non-completed execution outcomes keep their existing
contracts. CLI argument syntax errors remain standard usage errors. Output
failure does not undo an already committed operation, and this presentation
change adds no retry, repair or execution behavior. See
[ADR-0121](../adr/ADR-0121-content-free-local-intent-failures-v1.md).
