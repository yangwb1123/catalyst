# Local command approvals v1

A foreground Unix Agent can wait for a human before each `exec_command`.
A second trusted terminal can inspect the complete request, allow that
invocation once or reject it. The waiting Agent owns execution. This is a
local same-user workflow with no network listener.

## Start and review

Run both terminals as the same user. Use the same private state directory
outside the project. The Agent needs provider credentials and can incur
model costs. Listing and deciding requests require no provider.

```sh
# Terminal 1
forge-runtime --state-dir "$STATE" -C "$PROJECT" agent --dev --approve-commands \
  --approval-timeout-ms 300000 "Fix the test and run it"

# Terminal 2
forge-runtime --state-dir "$STATE" -C "$PROJECT" tui --dev
```

In terminal 2, press **6** to open Commands and **g** to refresh. Press
Enter to read the program, each argument, working directory, workspace,
timeout and invocation identity. Scroll to inspect long commands. Treat
arguments as data, especially shell scripts and arguments containing
escape sequences. The CLI and terminal quote strings as ASCII JSON.
Press **a** to allow or **x** to reject, then **y** to confirm. A terminal
without `--dev` can inspect. Closing the reviewer leaves the request open.

A command-line reviewer can use the same operations. Set `ID` to a listed
`cmd-` identifier. Read the preview first, then copy its `command_sha256`
into `SHA` and choose exactly one decision.

```sh
forge-runtime --state-dir "$STATE" -C "$PROJECT" approvals commands
forge-runtime --state-dir "$STATE" -C "$PROJECT" approvals command "$ID"
forge-runtime --state-dir "$STATE" -C "$PROJECT" approvals approve "$ID" --confirm "$SHA"
# To decline instead
forge-runtime --state-dir "$STATE" -C "$PROJECT" approvals reject "$ID" --confirm "$SHA"
forge-runtime --state-dir "$STATE" -C "$PROJECT" approvals commands --all
```

Add `--json` before the subcommand for machine-readable output. The listing
omits the payload, paths and model call ID. It returns at most 128 rows,
pending first, then newest first within each group. Check `truncated` and
use a known ID to retrieve a specific record. Each request contains a
different ID and digest, including repeated calls with identical arguments.
A repeated matching decision returns `replayed: true`. An opposite decision,
wrong digest, mismatched project or late first decision fails.

## Scope and timing

- The default Agent remains read-only. Ordinary `--dev` permits direct
  commands. To require per-call review, put `--approve-commands` before the
  prompt. File edits remain enabled, including changes to scripts. Optional
  `--review` starts the Agent in a private Git copy. During that launch,
  use the original project in terminal 2. The preview identifies the actual
  copy. Patch decisions remain a separate workflow on page **5**.
- The guard applies to Agent `exec_command` calls. It does not govern
  internal Git operations, workspace edits, provider traffic, other runs
  or subprocesses started by an approved program. The guarded launch
  excludes `--accept`, which would run a project harness independently.
- The default wait is five minutes per request. `--approval-timeout-ms`
  accepts 1 through 3600000 for the current launch. The initial claim must
  occur within the wait. The process timeout starts separately and defaults
  to 30000 ms. Invalid arguments and requests over 32 KiB of canonical
  request JSON, including metadata, fail before publication. Call IDs are
  limited to 1024 bytes.
- Rejection and expiry return a tool error to the model. The Agent may
  continue or request a different command. Ctrl+C in terminal 1 requests
  cancellation of the whole run. Waiting occupies the local execution slot.
- Executables, relative paths, cwd contents, symlinks, dependencies and
  environment can change between preview and execution. Approved programs
  keep your filesystem and network permissions. Review the files a command
  will use. Do not rely on this feature to contain an untrusted project.

## Evidence and recovery

Guarded runs persist toolset version 3. Resuming an eligible run requires
the guarded tool catalog. An explicit `run resume` uses a fresh five-minute
wait per new request. Use the resume command's **same** `-C` path for
command review. For a resumed private review use the checkpoint's
`workspace` from `changes show`, for example
`forge-runtime --state-dir "$STATE" -C "$PRIVATE_COPY" approvals commands`.
Return to the original project for patch decisions.

A durable `tool_started` precedes publication. The private record binds the
canonical project and execution workspace identities, run, session,
tool call, event sequence, program, argv, effective cwd and timeout, ID
and times. A SHA-256 digest identifies the request. The decision and
execution claim use a short exclusive lock. The foreground worker also
holds a separate per-invocation lock across the wait and process call.
It records `executing` before handing the original invocation to the
existing process tool.

| Observation | Meaning |
| --- | --- |
| `pending` | A live worker is waiting. |
| `approved` or `rejected` on a receipt | The decision was recorded. Only a live worker can act on approval. |
| `executing` | The worker has claimed approval. Process creation can still fail. |
| `finished` | The tool returned a process result. Check `process_exit`, including nonzero exits. |
| `failed`, `cancelled` or `expired` | Inspect the Run journal for the error and any effects. |
| `interrupted` | The worker disappeared before a final record, or the tool reported an uncertain effect. Inspect before retrying. |

Use `run show RUN_ID` and match `tool_started_sequence` to the Run journal.
Approval alone provides no execution evidence. A killed worker releases its
lock. An unresolved tool blocks automatic replay and resume even if a client
can retrieve an earlier receipt. Inspect the workspace and any external
effects before starting new work. A request with no live owner cannot
restart a process.

Command records are private plaintext under `command-approvals-v1` in the
state directory. A Hub database backup alone does not archive these files.
A trusted same-user process can change state. The digest and local locks do
not authenticate reviewers or supply a tamper-proof audit trail.

## Dedicated operator pipe

Start `forge-runtime --state-dir "$STATE" -C "$PROJECT" runtime serve --commands`.
Keep stdin and stdout private. Each line is one version 1 JSON object.
For a client, replace the placeholders with the actual reviewed ID and
digest. Do not forward requests from untrusted sources or auto-approve them.

```jsonl
{"v":1,"id":"pending","method":"commands"}
{"v":1,"id":"history","method":"commands","all":true}
{"v":1,"id":"inspect","method":"command","command_id":"<ID>"}
{"v":1,"id":"allow","method":"approve","command_id":"<ID>","command_sha256":"<SHA>","confirm":true}
```

Use method `reject` with the same required fields to decline. Success replies
carry `v`, `id`, `ok`, `method` and `data`. Failure replies carry `ok: false`
and a diagnostic code. Unknown fields, missing confirmation and mixed
patch/command frames are rejected. The observer, control and
`--approvals` pipes do not accept this protocol. Input is bounded at 16 KiB
and output at 128 KiB per line.

## Offline verification

From `forge-runtime/`, run
`cargo test --locked --offline -p forge-runtime-cli --test cli_command_approvals --test cli_runtime_command_approvals --test cli_tui`.
The standalone package smoke test uses an isolated loopback provider,
allows one fixed test command, rejects the repeated invocation and checks
the effect and replay. See [ADR-0166](../adr/ADR-0166-local-command-approvals-v1.md).
