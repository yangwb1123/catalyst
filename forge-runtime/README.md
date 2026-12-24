# forge-runtime

Execute one local admitted intent with
`-C PATH run execute-intent INTENT_ID --owner OWNER_FILE --profile PROFILE_FILE`.
It prepares the unique Run under the Hub execution guard and checks the original
consent before each model/tool call. Only an untouched two-event seed can start;
advanced or uncertain Runs require explicit recovery. Terminal retries return
metadata without calling a provider. The checks are cooperative call-boundary
checks, with a check-to-dispatch race; they do not interrupt in-flight effects.

For a live provider, `run execute-intent` requires the profile endpoint to
match `OPENAI_BASE_URL` exactly. The default is `https://api.openai.com/v1`.
Verify the endpoint and use a key issued for that service. A mismatch leaves
the prepared Run unexecuted and sends no provider request.

Inspect the canonical profile pin using `run intent-profile PROFILE_FILE`.
Separate effect-free preparation remains available through
`-C PATH run prepare-intent INTENT_ID --owner OWNER_FILE --profile PROFILE_FILE`.
Ordinary `run resume`, `run restart`, and `run branch` remain independent local
operator actions. Execution output is metadata-only, including with `--json`;
use `run show` or `run explain` explicitly to inspect the Run.
See [Local intent preparation and execution](../docs/design/local-intent-run-v1.md)
for consent failures, idempotent writeback, and recovery boundaries. These are
synchronous local commands; there is no automatic queue worker or new HTTP route.

Use `-C PATH run list-intents --owner OWNER_FILE` or `run show-intent INTENT_ID`
with the same Project and owner options to inspect local queue metadata.
`-C PATH run cancel-intent INTENT_ID --owner OWNER_FILE` cancels unprepared work
or a prepared Run before its first turn, with durable replay and execution-lock
protection. SQLite v36 keeps cancellation separate from the admission receipt.

First-party Rust Dev Agent Runtime and local Conversation Hub.

For a standalone Linux binary, see [Build and use a developer preview](PREVIEW.md).
`--version` / `-V` prints the Cargo package version; `--json --version` emits
the stable name/version object without opening local state.

The runtime has one authoritative Agent Loop, versioned durable Run events,
bounded Conversation-history replay, a deterministic test provider, and an
explicit OpenAI Responses provider. The `agent` command is read-only by default;
its descriptor-anchored tools can list regular files, perform bounded literal text
search, and read selected UTF-8 files. Discovery explicitly skips `.git` metadata but
does not interpret `.gitignore`. `agent --dev` on Unix additionally enables
workspace-scoped file editing and same-user local process execution so one coding
task can be inspected, changed, verified, and reported.

## Admit remote execution consent

On an EXECUTE-assembled server that mounts the owner-scoped consent routes, first
preview the exact Project/profile binding and maximum TTL, then grant it with the
same anchors and an explicit absolute expiry:

```bash
forge-runtime --json remote execution-consent preview CONVERSATION_ID
forge-runtime --json --idempotency-key KEY remote execution-consent grant CONVERSATION_ID \
  --expected-project-id PROJECT_ID --expected-profile-id PROFILE_ID \
  --expected-profile-sha256 SHA256 --expires-at-ms MS \
  --confirm-execution-profile
forge-runtime --json --idempotency-key KEY remote execution-consent revoke GRANT_ID
```

Grant never performs an implicit preview. Grant and revoke require a nonempty
1..128-byte idempotency key, send one authenticated write, and never retry it
automatically; after an uncertain result, retry manually with the same key.
Replay output is a receipt for the original write, not proof that consent is
currently active. These commands only change consent: they do not create or run
work, select a device, acquire a lease, or contact a Runner. Ordinary OFF/OBSERVE
server assembly leaves the consent GET, POST, and DELETE routes at `404`.

The interactive client exposes the same explicit boundary while keeping the
idempotency key process-local:

```text
forge-runtime remote tui
open CONVERSATION_ID
execution-consent-preview
execution-consent-grant --expires-at-ms MS --confirm-execution-profile
retry
execution-consent-revoke GRANT_ID
retry
```

TUI grant consumes only the exact validated preview retained for the currently
selected Conversation. It creates and stores the pending key before transport,
sends once, and never retries automatically. After an uncertain result,
`retry` reuses the original path, key, and body. Profile drift requires a new
preview; deterministic rejection clears the pending mutation. EOF, oversized
input, and explicit discard print credential- and body-free recovery metadata.

## Observe local Agent progress

Use an existing project and the same Hub state directory as the Agent.
Open a second terminal to inspect activity without a provider key.

```sh
forge-runtime -C "$PROJECT" runtime sessions
forge-runtime -C "$PROJECT" runtime runs "$SESSION_ID"
forge-runtime -C "$PROJECT" runtime events "$SESSION_ID" "$RUN_ID" --follow
forge-runtime -C "$PROJECT" runtime events "$SESSION_ID" "$RUN_ID" --cursor "$CURSOR"
```

Each line is a JSON response. Save `data.next_cursor` after consuming the
events. Use that cursor with the same project, session and Run in another
process. The observer can disconnect at any time without cancelling the
Agent. Use `--limit 1` through `--limit 32` to bound a page. A single
`--wait-ms 5000` waits for progress for up to five seconds plus query time.
`--follow` drains the backlog before stopping on a terminal Run and emits
idle pages until then. A nonterminal journal can also belong to a stopped
process. Observation never resumes execution.

An editor can keep one child process open for multiple requests.

```sh
printf '%s\n' '{"v":1,"id":"s1","method":"sessions","limit":10}' |
  forge-runtime -C "$PROJECT" runtime serve
```

Only local project sessions without an account owner are visible. This
includes session titles, identifiers, timestamps, Run status and event
markers. Keep that data private. For the wire format, cursor rules and
SQLite limitations see the [local observation protocol](../docs/design/local-runtime-observation-v1.md).

## Project task center

Run `forge-runtime -C "$PROJECT" runtime tasks` to discover tasks across
local sessions. Use the same state directory on every invocation. Supply
an existing local session ID and read the Run ID from the receipt.

```sh
printf '%s' 'Read the README' | forge-runtime -C "$PROJECT" runtime submit "$SESSION_ID" --key read-1 --read README.md -
forge-runtime -C "$PROJECT" runtime tasks --status nonterminal --limit 20
forge-runtime -C "$PROJECT" runtime events "$SESSION_ID" "$RUN_ID" --follow
forge-runtime -C "$PROJECT" runtime result "$SESSION_ID" "$RUN_ID"
```

The command reads stdin through EOF and exits after admission. Reuse the
same key and input to retrieve a receipt. Only tasks marked `control: true`
support explicit result, cancel and resume operations. See the
[task center guide](../docs/design/local-task-center-v1.md) for cancellation,
interrupted Runs, cursor handling and the optional read-only Agent profile.

## Control local tasks

A trusted Unix client can start a background task and close its pipe after
the receipt. A new process can follow progress, request cancellation, read
the completed answer or resume an interrupted Run at a verified sequence.
Use the same project and state directory in each process.

```sh
forge-runtime --state-dir "$STATE" -C "$PROJECT" runtime serve --control
```

The default control profile reads one named file without a provider.
Explicitly adding `--model MODEL` permits a read-only Agent to send project
data to the configured provider and can incur charges. Keep both pipes private.
See the [control protocol and reconnect example](../docs/design/local-runtime-control-v1.md).

## Local terminal workspace

On Unix, open a terminal at least 64 columns wide and 16 rows high.
`tui` selects the current directory. Use `-C` to select another project.
The local workspace uses the same Hub, Agent commands and review copies
as the CLI. `remote tui` continues to use the remote service.

```sh
forge-runtime tui
forge-runtime --state-dir "$HOME/.forge-local" -C "$PROJECT" tui --model MODEL
forge-runtime --state-dir "$HOME/.forge-local" -C "$PROJECT" tui --dev --accept
```

Keep the state directory private and outside the Git root. Browsing opens
local Hub state and requires no provider credential. Sending a prompt uses
`OPENAI_API_KEY` and the configured Responses endpoint. Session history,
including earlier prompts outside the displayed journal, selected files and
tool results can reach the provider. Local journals contain plaintext.

| Keys | Action |
| --- | --- |
| `1` / `2` / `3` / `4` / `5` / `6`, Tab | Browse Sessions, Runs, Reviews, Tasks, Approvals or Commands |
| Enter on Commands | Inspect one waiting invocation. With `--dev`, press `a` to approve or `x` to reject, then `y` to confirm |
| `p`, then `y` on a pending diff | Freeze the patch and request local approval in development mode |
| Enter on Approvals | Inspect the sealed diff. With `--dev`, press `a` to approve and apply or `x` to reject, then `y` to confirm |
| `h` / `l` on Tasks | Browse newer or older pages across sessions. Press `g` to refresh from the first page |
| `f` on Tasks | Follow event markers. Press Esc to return |
| Enter on Tasks | View the answer of a completed Control task |
| `c`, then `y` on Tasks | Request cancellation of the selected nonterminal Control task. Check its final status |
| ↑ / ↓ or `k` / `j` | Select an entry, or scroll an open diff |
| PgUp / PgDn, Home / End | Scroll the transcript or diff |
| `n`, `i` | Create a named session, or ask a read-only question in the selected session |
| `e` | Start a fresh Agent in a private copy with `--dev` enabled |
| Enter, Ctrl+J, Esc | Submit, insert a newline in a prompt, or cancel editing |
| Enter on a review, `v` | Inspect the patch, or read its linked Run |
| `a` / `u` / `d`, then `y` | Apply, undo or discard the displayed patch with `--dev` enabled |
| Ctrl+C | Ask the active Agent to stop, or exit when idle |
| `f` on Runs | Follow the selected local Run. Press `f` or Esc to return to its history |
| `r`, then `y` | Confirm resumption of an eligible incomplete Run |
| `g`, `?`, `q` | Refresh, show shortcuts or exit |

On the Runs page, follow mode shows recent event markers and incoming
progress from another process. The view stays on that Run until you
leave it. While following, Ctrl+C exits this terminal and leaves the
writer running. If the observer loses access it clears the progress view.
Leaving a failed observation does not reopen the transcript automatically.
Normal TUI browsing retains the local operator's existing history access.
Press `g` outside follow mode to discover new Runs.

Sessions display up to four recent runs. Runs lists up to 50 entries for
that session. The timeline combines assistant deltas and summarizes tool
activity without displaying raw arguments or tool output. Use `run show` for
the complete journal. Review edits always start a new session in the copy,
even with an existing project session selected. With `--accept`, the project
gate checks each new edit in that copy. The UI displays the observed verdict.
Same-user commands can access paths outside the copy.

The review view switches to two columns at 76 columns. Literal backslashes
are doubled, control characters escaped, and trailing spaces shown as
`\x20`. The viewer blocks decisions on binary, non-UTF-8 or partial previews.
The display limit is 128 KiB, 2,000 lines and 4,096 bytes per line. For a
larger patch, inspect the full `changes show ID --patch` output before using
the [checkpoint commands](#review-a-change-before-applying-it). The CLI
rechecks the displayed digest and project state before writing.

Resume requires a nonempty journal without uncertain tool effects.
Terminal runs, including cancelled runs, stay closed. For a private run,
open its pending checkpoint with `v` in `tui --dev`. For an original
in-place development run, inspect it and use the original CLI. Resume
continues recorded tools without automatically rerunning acceptance.
The TUI requires the recorded model. Both the CLI and the TUI refuse
live continuation when the recorded endpoint differs from the current
`OPENAI_BASE_URL` or its default, before loading the current credential.

## Use the Dev Agent

```bash
# From this directory. The selected project must already exist.
OPENAI_API_KEY=... cargo run -p forge-runtime-cli -- \
  -C /path/to/project agent --dev \
  "Inspect the project, fix the failing test, and run the relevant checks."

# Keep a sensitive prompt out of argv and shell history (maximum 256 KiB UTF-8).
OPENAI_API_KEY=... cargo run -p forge-runtime-cli -- \
  -C /path/to/project agent -
# Type the prompt on stdin, then send EOF (usually Ctrl-D).
```

The command creates or reuses one local Project session, persists the user
prompt, streams a concise human-readable trace, and journals model/tool events
and the final result in the local Hub. Omit `--dev` for a read-only inspection.
Each untrusted assistant line in the human trace starts with `[assistant]`, terminal
controls are escaped, and later human Prompt listings escape persisted provider text;
trusted `[run]`/`[tool]` status lines therefore remain distinguishable.
Use `--session SESSION_ID` to select another existing Project session and
`--model MODEL` to override the default. `OPENAI_BASE_URL` may select an
OpenAI-compatible self-hosted `/v1` endpoint.

### Hand off a patch for local approval

For a pending Git review copy, request approval with the digest from
`changes show ID --patch`. Other clients using the same local state and
original project can inspect the sealed patch, apply it or reject it.
Decisions are bound to the checkpoint ID and exact patch digest. Use
`approvals list --all` to inspect the history, including later undo.
The separate `runtime serve --approvals` pipe can modify the original project.
Reserve it for a trusted operator. See the
[offline walkthrough and protocol](../docs/design/local-patch-approvals-v1.md).

### Approve individual Agent commands

On Unix, start a foreground Agent with `--dev --approve-commands`. Use the
same private state outside the project in both terminals. During the initial launch,
review requests from the original project, even with `--review`. After an
explicit `run resume`, use the same `-C` path as the resumed run for **command**
decisions. For a private review this means `-C "$PRIVATE_COPY"`, using the
workspace shown by `changes show`. Patch decisions stay with the original
project. A resumed Agent starts fresh five-minute waits.

```sh
# Terminal 1
forge-runtime -C "$PROJECT" agent --dev --approve-commands "Run the focused tests"
# Terminal 2
forge-runtime -C "$PROJECT" approvals commands
forge-runtime -C "$PROJECT" approvals command "$ID"
# After checking each argument, cwd, workspace and timeout, choose approve or reject.
forge-runtime -C "$PROJECT" approvals approve "$ID" --confirm "$SHA"
```

Use the reviewed `cmd-` ID and `command_sha256`. Each invocation has its
own digest. `--approval-timeout-ms` sets a wait of 1 to 3600000 ms for this
launch, default 300000. Rejection and expiry return a tool error and the
Agent may continue. Stop it with Ctrl+C to cancel the run. An approval
receipt alone cannot establish what ran. Consult the Run journal.

Only `exec_command` waits. Edits remain enabled. Approved commands retain
same-user filesystem and network access. The reviewed arguments and cwd
do not freeze programs, files or environment. Keep the state and operator
pipe private. See [command approvals](../docs/design/local-command-approvals-v1.md)
for JSONL, recovery and the limits of this local workflow.

### Review a change before applying it

On Unix, select a trusted Git root and place all Agent flags **before** the
prompt. Use the same private `--state-dir` outside the repository on every
invocation if overriding the default.

```sh
forge-runtime -C "$PROJECT" agent --dev --review "Fix the failing test"
forge-runtime -C "$PROJECT" changes list
# Set ID to the checkpoint_id printed by the Agent or list.
forge-runtime -C "$PROJECT" changes show "$ID" --patch

# Set SHA to the patch_sha256 you just reviewed.
forge-runtime -C "$PROJECT" changes apply "$ID" --confirm "$SHA"
# To reverse the applied change, use the same digest.
forge-runtime -C "$PROJECT" changes undo "$ID" --confirm "$SHA"
# Alternatively, close a pending proposal without applying it.
forge-runtime -C "$PROJECT" changes discard "$ID" --confirm "$SHA"
```

The first `agent_checkpoint` event includes the ID and private workspace.
Each review creates a fresh session there, so omit `--session` and
`--idempotency-key`. For a manually editable copy or a keyed Agent retry,
run `changes start` first and use the returned `workspace` as the Agent's
`-C` path without `--review`. Use that path for Run recovery too. Always
inspect and decide from the **original** root. `changes` needs no provider.
The list samples up to 1,024 records and sets `truncated` when incomplete.

The copy starts with the current worktree bytes, including staged and
unstaged edits and non-ignored untracked files. It has one synthetic Git
commit, no original history or remotes, and no ignored dependency caches.
The patch compares the two snapshots. Apply and undo leave the original Git
index untouched. `show` lists paths and the digest by default. `--patch`
reveals content. Human output escapes control characters. For exact bytes use
`--json` and read the UTF-8 `patch` or decode `patch_base64`.

Combine `--dev --review --accept` to run the project gate inside the copy.
`changes show` reports the recorded `acceptance` for that candidate and
marks a mismatched observation `stale`. After a decision it describes the
sealed proposal. An explicit digest confirms a patch independently of the
gate verdict. Run checks again in the destination when its environment matters.

Changes to the patch or drift in the original project block apply. Undo checks
the live index, saved candidate paths and affected files again, even if
`.gitignore` or a custom excludes file hides them. Newly visible or newly
created untracked files outside that set are left alone. Avoid concurrent
writers. If a process stops during
`applying` or `undoing`, inspect the frozen patch and original files manually
before recovery. The CLI will not retry an uncertain operation automatically.

This preview supports regular, single-link files with UTF-8 names. It rejects
submodules, symlinks, special mode bits and unsafe path collisions. The limits
are 100,000 entries, a 16 MiB Git listing, 1 GiB of file content per observation
and an 8 MiB patch. Git tracks content and the executable bit. New files are
owner-only. The CLI preserves pre-existing parent directories and their basic
permissions when Git prunes them. The patch excludes empty-directory edits,
ownership, extended attributes and ACLs. Snapshots and archived proposals remain in plaintext under
`checkpoints-v1` in local state, separate from Hub database backups. Keep
space for multiple copies. Only run trusted tools and projects. Same-user
commands can still access paths outside the copy, and undo cannot reverse
their external effects.

### Require project acceptance after a local edit

On a trusted Unix host with Git and Node installed, select the project root
and put both flags before the prompt. Keep the Hub state outside that tree.

```sh
forge-runtime -C /path/to/project agent --dev --accept "Fix the failing test"
forge-runtime --json -C /path/to/project agent --dev --accept -
```

By default a successful Agent exit means the model finished answering.
`--accept` additionally requires a **fresh completed Run** and a passing
`node harness/acceptance.mjs --json` in the selected Git root. The CLI checks
the entry file and Git snapshot before starting the Agent. It runs the gate
after releasing the Hub execution guard. Only use this on projects whose
code and tools you trust to run with your account's permissions.

| Exit | Meaning with `--dev --accept` |
| --- | --- |
| 0 | The local gate passed on an unchanged candidate. |
| 1 or 2 | Setup, execution or argument error, or the Run did not complete. |
| 3 | The gate rejected the candidate. |
| 4 | The Run completed but acceptance was skipped, stale or indeterminate. |

Human mode prints the checks to stderr. In JSON mode keep reading beyond
`run_finished` for the separate `agent_acceptance` line. It includes the Run
ID, status (`passed`, `failed`, `unknown`, `stale` or `not_run`), reason,
gate exit code, baseline and candidate SHA-256, and per-criterion status and
category. Missing results never count as a pass. N-A stays distinct from PASS.
Raw gate output and detail strings are omitted. Save the final line if you need
a receipt. It is local CLI output, separate from the model transcript and Hub
journal. An idempotent replay never runs the gate or reuses a previous verdict.
To verify the current tree separately, run `node harness/acceptance.mjs` at its root.

The CLI compares the Git index and actual tracked and non-ignored untracked
files at both ends of the check. It also compares the selected directory
identity and entry-file digest. Git-ignored untracked files, changes made and
reverted between observations, and edits after the report are outside this
comparison. This local digest differs from the Harness scanner fingerprint.
The entry check is no protection against a malicious project or imported code.
See [the proposed contract](../docs/adr/ADR-0159-local-agent-acceptance-v1.md)
for resource limits, environment and cancellation behavior.

### Structured final answers

On Unix, `agent --response-schema FILE` requests a JSON answer and validates its
original text before recording a completed Run. Save a schema body such as this
as `/path/to/project/result-schema.json`:

```json
{
  "type": "object",
  "properties": {
    "summary": {"type": "string"},
    "findings": {"type": "array", "items": {"type": "string"}}
  },
  "required": ["summary", "findings"],
  "additionalProperties": false
}
```

```bash
OPENAI_API_KEY=... cargo run -p forge-runtime-cli -- \
  --json -C /path/to/project agent --model MODEL \
  --response-schema result-schema.json "Inspect the project and report findings."
```

Relative schema paths use the selected `-C` workspace. The input must be a regular
file of at most 16 KiB; symlinks, FIFOs and other non-regular inputs are rejected
before Hub state or provider requests. The schema root must be an object. This
closed profile supports only `object`, `array`, `string`, `number`, `boolean` and
`null`; every object must list all properties in `required` and set
`additionalProperties: false`. Arrays require one `items` schema. Other types or
keywords, including `integer`, `enum`, annotations such as `description`/`title`,
and references such as `$ref`, are rejected. Schema shapes have depth at most 8
and 128 nodes, with at most 64 properties per object. Answers are limited to
64 KiB, depth 8, 4,096 JSON value nodes, 64 fields per object and 256 items per
array; duplicate keys are rejected.

`--json` continues to emit JSONL Run events. The schema constrains only the final
answer; tool calls and intermediate events retain their existing forms. Invalid
JSON, Markdown fences or schema mismatches fail with `response_schema_invalid`;
the Runtime does not repair, strip or automatically retry the answer. Completed
tool effects are not rolled back, and `--dev` permissions remain unchanged.

The validated schema is sent with every provider request and saved in the
plaintext Hub. Explicit resume uses that persisted schema, even if the original
file changes or disappears. These Runs use provider kind
`open_ai_agent_json_schema`; older binaries reject that unknown kind. No physical
database migration is required. Provider/model support for tools together with
structured output requires separate verification. Omitting the flag preserves the
existing answer mode.

### Local tool evidence and upgrade compatibility

Pause writers and run the new binary's `backup create` command **before** any
ordinary Hub operation. Verify the command appears in `--help`. Use the full
command because older binaries can interpret a bare `backup` as a project path.

```sh
forge-runtime --state-dir /path/to/existing-state --json backup create
```

The command opens an existing private WAL Hub without creating or migrating it
and checks the copied schema, integrity and foreign keys. Each successful call
produces a new plaintext snapshot. Resolve `backup_file` relative to the state
directory, keep the SHA-256 receipt, and protect the file like the original Hub.
See [the upgrade procedure](PREVIEW.md#back-up-before-upgrading) for constraints.
Use `-C ./backup` to select a project directory named `backup`.

Successful Agent `list_files`, `search_text`, `read_file` (including allowlisted
reads), `edit_file`, and `exec_command` results now carry content-free Evidence
v2 in the journal. It binds the session/Run/call, adjacent journal sequences,
complete local Attempt and target descriptor, environment observation, and
rendered-output SHA-256, byte count and truncation flag. WorkspaceEdit-v2 covers
only the existing local create/unique-replace success paths and requires the
`forge.workspace_edit.local` adapter, `workspace_write` effect, empty artifact
sets, pinned mobility, and an untruncated result. Direct tool execution keeps its
existing output-only contract.

New successful process observations also include an optional `process_exit`
on the surrounding `tool_finished` event. For example,
`{"kind":"exited","code":7}` records a real nonzero exit and
`{"kind":"signaled"}` records termination by signal. This field leaves Evidence
v2 unchanged. A command can return a nonzero code for an expected probe.
Tool dispatch, process exit, Run completion and project acceptance are separate
observations. Historical events may have no exit observation.

The evidence contains no raw paths, arguments, output, workspace content,
environment values or credentials. Under the existing journal contract, the
surrounding Hub still stores raw tool arguments and raw tool output/results;
for `edit_file` those include the path and before/after digests. Errors and
cancellation do not produce evidence. An effect-uncertain edit keeps only the
pending `ToolStarted` prefix and is never automatically replayed. The rest of
the Local ABI, remote execution and OS sandboxing remain outside this slice.

The new binary reads legacy Evidence v1 and historical events without evidence,
including successful edits. Older preview binaries, including `d28fd85fb2dc` and
`d5044380c6e5`, reject WorkspaceEdit-v2 and other v2 journal records even when
the SQLite schema version has not changed. Before upgrading, explicitly make a
consistent Hub backup, retain the old compatible package with that snapshot,
and retain the matching new package with post-upgrade v2 data. Automatic
pre-migration backups do not cover wire changes without a schema migration.
Restoring the old snapshot with its old package restores only that snapshot; it
does not downgrade newer v2 data. See [backup and recovery](../docs/backup-recovery.md).

### Workspace and recovery boundaries

Workspace selection opens one descriptor-anchored bundle and proves that the
selected and canonical paths identify it; the Runtime factory and all Agent tools
reuse that same bundle and captured filesystem identity. Prompt, Run,
`run_started`, and the matching user event are inserted in one SQLite immediate
transaction. With a global `--idempotency-key KEY`, only the first `Created`
pristine seed may call the provider. An exact replay never sends automatically:
it returns the stored terminal outcome, reconciling assistant writeback only for
a completed Run; an incomplete Run requires explicit `run resume` after inspection.
All original-start and explicit-resume execution owners hold one nonblocking,
OS-released cooperative lock on an empty private Hub-side coordination file through
the provider/tool loop. On Unix the opened file is hardened and reverified as a
current-user-owned, single-link `0600` empty regular file regardless of caller umask.
The zero-byte file persists but contains no owner token; only
its OS lock is transient. Thus one Hub executes at most one local Run at a time; a
concurrent attempt fails before provider/tool use. This coordinates participating
Forge processes, not non-cooperating same-user programs, and is no remote exactly-once
guarantee.

`--dev` is Unix-only in v1 and fails before Agent state is created on other hosts.
It is an explicit trust boundary, not an OS sandbox. File tools stay under
the selected workspace and reject traversal and escaping symlinks, but an
executed process runs as the current OS user and can access anything that user
can access. Start from a clean commit or disposable worktree. Secrets are not
intentionally inherited by the process tool, but prompts, model responses, tool
arguments/results, and file contents used by the Agent are stored locally in
plaintext and may be sent to the configured model provider.

The edit tool stages contents in a private `0600` same-directory file and rejects
target identity/content drift before commit. Replacement requires the staged inode
to match the old owner/group and verifies the restored POSIX mode. On Linux it fails
closed rather than silently dropping a parent default ACL, any target or staged
xattr/access ACL enumerable by the calling process, or unreadable/
changing enumerable extended metadata. Kernel-hidden attributes are not guaranteed,
and general ACL/xattr preservation on other Unix systems is not claimed. Any error
from the namespace-changing rename/link call or a later confirmation is
effect-uncertain, including an ambiguous network-filesystem error. A pre-commit
error is also effect-uncertain when deletion/absence of the private plaintext
staging name cannot be confirmed.

Every abnormal result after `exec_command` spawns—including timeout,
cancellation, wait failure, or an output pipe retained after direct-child exit—is
`tool_effect_uncertain`. Process-group kill/reap is bounded best effort, not proof
that no descendant escaped to a new session; the journal keeps `ToolStarted`
pending and automatic effect replay stays disabled. Pre-spawn cancellation remains
effect-free.

An interrupted incomplete Run can be inspected with `run list` / `run show`
and explicitly continued with `-C PATH run resume RUN_ID`. Agent resume keeps the
redacted human trace by default; add global `--json` only when the complete event
stream, including tool arguments/results, is intentionally required. The Agent has finite
turn, tool-call, output, timeout, cleanup-grace, and capture limits. If process cleanup
cannot be confirmed—or any other abnormal post-spawn result occurs—the Run remains
visibly pending instead of recording a false terminal result or replaying the effect.
Public Agent bounds are 64 turns, 256 configured tool calls, 32,768 output tokens,
256 KiB cumulative model output, and 2,048 replay-accounted text/tool/context events.
Each turn accepts at most one aggregate Usage event and exactly one Finished event;
duplicate Usage is a provider protocol failure, so explicit resume can reconstruct the
bounded event counter. Per-tool output is
`min(128 KiB, 32 MiB / (12 × max_tool_calls))`, reserving capacity under worst-case
JSON escaping and the two journal copies of a tool result. The implementation
remains under Proposed ADR-0108. Repository acceptance checks the local Agent
contract; real-provider task quality and a specific distributable package require
their own validation. Production deployment and a multi-agent autonomous roadmap
loop remain outside this Agent's scope.
These per-Run/history-output limits do not cap lifetime Hub disk growth or the SQL/
memory work used by full-Conversation integrity checks. Agent Project and explicit
session selection use exact indexed lookups; selected metadata sizes and other
APIs' full session/Hub snapshots retain their existing contracts. V1 has
no retention/pruning quota, so long-lived local state is operator-managed.
The persisted Agent toolset version keeps historical Runs on their original tools
and fails closed on unknown future versions. See
[First-party Dev Agent v1](../docs/design/first-party-dev-agent-v1.md).

The domain crate also exports strict Rust bindings for the Proposed
[Platform Core Envelope v1](../docs/contracts/platform-core-envelope-v1.md) and
[Platform Core Receipt v1](../docs/contracts/platform-core-receipt-v1.md).
They validate and canonically encode supplied identity, scope, artifact,
command, event, execution/verification receipt values, and pure state-edge
membership. They are not wired to Hub persistence, dispatch, provider calls,
check execution, current-state mutation, or completion policy.

## Offline device placement dry-run

The CLI can evaluate a bounded placement parity document without opening the
Hub, contacting a service, or writing state:

```bash
cargo run -p forge-runtime-cli -- --json \
  device placement dry-run --input docs/contracts/fixtures/forge-device-placement-policy-parity-v1.json
# Use --input - to read the same bounded JSON document from stdin.
```

This command consumes the strict `forge.device-placement-policy-parity-test/v1`
fixture shape and reuses the Rust domain placement evaluator. It reports
per-device eligibility and exclusion reasons in stable order. The output always
sets `identity_verified`, `heartbeat_persisted`, `inventory_authoritative`,
`reservation_created`, `execution_authorized`, and `dispatch_performed` to
`false`; it is a comparison projection rather than live inventory, scheduling,
reservation, or execution.

## Offline device inventory show

The CLI can render a bounded caller-supplied inventory observation without
opening the Hub, contacting a service, or writing state:

```bash
cargo run -p forge-runtime-cli -- --json \
  device inventory show --input docs/contracts/fixtures/forge-device-inventory-observation-v1.json
# Use --input - to read the same bounded JSON document from stdin.
```

This command consumes the strict
`forge.device-inventory-observation/v1` fixture, validates the owner tuple and
composite device/instance keys, and sorts rows by `(device_id, instance_id)`.
The shared contract accepts at most 128 device/Runner-instance declarations;
larger caller-supplied documents fail closed before rendering.
The output copies declared CPU, memory, storage, GPU, runtime, placement and
liveness fields for read-only inspection. All declarations remain explicitly
unverified, and every authority bit (`identity_verified`, `heartbeat_persisted`,
`inventory_authoritative`, `reservation_created`, `execution_authorized`, and
`dispatch_performed`) is `false`. The command does not register or select a
device, reserve capacity, schedule work, dispatch a Runner, or execute a task.

The interactive `remote tui` can render the same local observation with
`inventory show --input FILE`. It requires a file path so the TUI's stdin
remains available for commands; use the standalone command with `--input -`
when the observation is supplied on stdin. This TUI view is still local,
unverified, and authority-free, and it emits no device API request.

## Authenticated lossless v2 inventory candidate

An explicitly injected test Coordinator may expose the lossless v2 candidate
to the authenticated remote clients:

```bash
cargo run -p forge-runtime-cli -- --json remote inventory show-v2
```

The command performs one logical authenticated `GET
/api/v1/devices/observations/v2` (with the client's bounded transient retry
policy) and validates the complete owner, revision, Runner
generation/heartbeat, reservation, and multi-GPU envelope before returning it.
The TUI uses `inventory read-v2` for the same metadata-only view. Production
constructors never mount this candidate, so the endpoint remains `404` until
ADR-0039 and ADR-0114 receive their required acceptance; the command does not
register or heartbeat a device, persist inventory, select or reserve capacity,
schedule, dispatch, contact a Runner, or execute work.

## Accepted EXECUTE scheduler selection preview

An explicitly accepted `EXECUTE + P4` Coordinator may expose one additional
owner-bound comparison endpoint:

```text
POST /api/v1/device-placement/scheduler-preview
```

The request contains `conversation_id`, `run_id`, `attempt_id`, and strict
placement requirements. The response uses
`forge.scheduler-selection-preview/v1` and deterministically reports the first
eligible `(device_id, instance_id)` from the current v2 observation, or a
`no_eligible_candidate` reason. The selected IDs are display-only: the
response always has `preview_only: true` and all placement, reservation, lease,
execution, dispatch, and Audit authority fields set to `false`. The route does
not create a Run/Attempt, persist a lease, contact a Runner, or mutate device
state. Default, `OFF`, `INVENTORY`, and `OBSERVE` Runtime assemblies keep this
endpoint at `404`; a future P4 adapter must revalidate the observation and
acquire a fenced durable lease before dispatch.

## Accepted EXECUTE scheduler lease claim

An explicitly accepted `EXECUTE + P4` Coordinator may additionally expose the
owner-bound fenced lease candidate:

```bash
cargo run -p forge-runtime-cli -- --json \
  --idempotency-key scheduler-lease-1 \
  remote placement scheduler-lease --input scheduler-lease-request.json
# Optionally bind the lease request to one client instance. The online form
# reads the authenticated converged session/resource pair first and rejects a
# hidden or drifted Conversation before sending the lease request. A local
# --instance-view FILE|- is a read-only display projection; omitting both
# options preserves the legacy unfiltered request.
cargo run -p forge-runtime-cli -- --json \
  --idempotency-key scheduler-lease-2 \
  remote placement scheduler-lease --input scheduler-lease-request.json \
  --instance client-web-001
```

The request binds one Conversation, Run, Attempt, requirement set, and bounded
TTL. The server re-evaluates the policy-complete inventory, claims the first
unoccupied target, and returns `forge.execution-lease-registry/v1` with the
inventory counters and fenced epoch. Reusing the same key and request replays
the original receipt; the idempotency digest uses the strict decoded
canonical request projection, so Core, Rust, and Flutter may serialize object
members in different orders and still replay the same grant. A different key
can claim only another eligible target.
The CLI validates the owner and authority split, while the human TUI withholds
the fencing token. Placement, reservation, and lease issuance are true;
execution authorization, Runner dispatch, command execution, renewal, and
Audit publication remain false. The route is absent unless the private
lease/policy files and accepted gate are configured.

To extend a still-active lease, write the exact current proof and use a new
explicit key:

```bash
cargo run -p forge-runtime-cli -- --json \
  --idempotency-key scheduler-lease-renew-1 \
  remote placement scheduler-lease-renew --input scheduler-lease-renewal.json
# Renewal accepts the same optional --instance/--instance-view projection and
# fails closed before the renewal POST when the Conversation is not visible.
```

The renewal route validates the attempt/target/epoch/token proof against the
owner-private registry, issues the next fencing epoch with a Coordinator-side
clock, and replays the same replacement grant for the same key. Expired or
superseded proofs fail closed; the TUI uses a fresh key and withholds both old
and new fencing material from human output. Renewal still grants no command,
Runner, execution, release, or Audit authority.

To release an active reservation after the caller has finished using it, write
the exact current proof and use a new explicit key:

```bash
cargo run -p forge-runtime-cli -- --json \
  --idempotency-key scheduler-lease-release-1 \
  remote placement scheduler-lease-release --input scheduler-lease-release.json
# Release accepts the same projection. Its default unfiltered form remains
# compatible, while a selected instance must pass the visibility guard first.
```

The release route marks the matching registry entry inactive, preserves its
epoch for stale-runner fencing, and replays the release receipt for the same
key. It rejects stale, expired, foreign, malformed, and conflicting proofs.
The response has all authority fields false and contains no fencing token;
release does not authorize execution, dispatch, or Audit publication.

## Offline persisted inventory observation

The CLI can convert a bounded set of already restored inventory values into
the shared, owner-bound observation envelope without reading storage or a
clock:

```bash
cargo run -p forge-runtime-cli -- --json \
  device inventory persisted-observation --input docs/contracts/fixtures/forge-device-inventory-persisted-observation-v1.json
```

The input carries an explicit owner and evaluation time plus an expected
`forge.device-inventory-observation/v1` value. The adapter sorts rows and
rejects owner drift, duplicate identities, unsafe/future timestamps,
reservation declarations, and GPU values the current envelope cannot represent
losslessly. The output remains unverified and all authority fields are `false`;
this command performs no registration, reservation, scheduling, dispatch, or
execution. The TUI accepts the same file with
`inventory persisted-observation --input FILE`.

## Offline device inventory status

The CLI also projects the shared, fixed-time inventory status contract without
opening the Hub or contacting a device:

```bash
cargo run -p forge-runtime-cli -- --json \
  device inventory status --input docs/contracts/fixtures/forge-device-inventory-status-contract-v1.json
# Use --input - to read the same bounded JSON document from stdin.
```

The command strictly decodes `forge-device-inventory-status-contract-v1`,
recomputes every case through the pure Rust domain projector, and rejects
unknown fields, duplicate case names, oversized input, mismatched expected
results, or any claimed authority. It reports status, freshness, and the
caller-declared eligibility display flag; this flag is not a scheduler or
execution decision. `remote tui` accepts `inventory status --input FILE` and
keeps stdin available for interactive commands. Both paths keep every
identity, heartbeat, inventory, reservation, execution, and dispatch authority
bit false and emit no device API request.

## Offline inventory snapshot canonicalization

The CLI also validates and canonicalizes the owner-scoped inventory snapshot
contract without mutating the caller's rows or contacting the Hub/device:

```bash
cargo run -p forge-runtime-cli -- --json \
  device inventory snapshot-canonical --input docs/contracts/fixtures/forge-device-inventory-snapshot-canonical-v1.json
# Use --input - for bounded JSON stdin.
```

The output preserves stable `(device_id, instance_id)` ordering and the
domain-separated digest, or the contract error for an invalid case. Duplicate
case names, unknown fields, oversized input, expected-result mismatches, and
claimed authority fail closed. `remote tui` accepts
`inventory snapshot-canonical --input FILE`; the TUI requires a file path so
its interactive stdin remains available. This digest is an integrity label
for an unverified declaration, not identity, freshness, reservation, or
execution authority.

## Offline device heartbeat persistence preview

The CLI can evaluate the value-level heartbeat compare-and-swap contract
without opening a database, reading a clock, contacting a service, or writing
state:

```bash
cargo run -p forge-runtime-cli -- --json \
  device heartbeat-persistence-preview --input docs/contracts/fixtures/forge-device-heartbeat-persistence-contract-v1.json
# Use --input - for bounded JSON stdin.
```

The command restores each caller-supplied snapshot, applies the pure Rust
heartbeat and revision rules, and compares every result with the fixed
fixture. It rejects unknown fields, duplicate JSON keys, duplicate case names,
oversized input, invalid approval state, and any authority bit. Accepted rows
show the replacement revision, generation, sequence, server observation time,
and lease expiry; rejected rows show the contract error. `remote tui` accepts
`heartbeat-persistence-preview --input FILE` and keeps its interactive stdin
available. This previews a future transaction shape: it does not persist a
heartbeat, enroll or authenticate a device, publish authoritative inventory,
select or reserve capacity, schedule, dispatch, or execute a Runner.

## Offline device identity proof preview

The CLI can compare caller-supplied device identity bindings and one-time
challenge declarations through the pure domain evaluator without cryptography
or a service call:

```bash
cargo run -p forge-runtime-cli -- --json \
  device identity-proof-preview --input docs/contracts/fixtures/forge-device-identity-proof-contract-v1.json
# Use --input - to read the same bounded JSON document from stdin.
```

The command checks owner, device, key, challenge, approval, credential, and
validity bindings against the shared fixture cases. It rejects unknown fields,
duplicate JSON keys, oversized input, mismatched expectations, and any claimed
authority. `remote tui` accepts `identity-proof-preview --input FILE` and
keeps its interactive stdin available. The output is a local comparison only:
it does not verify cryptography, consume a challenge, persist or enroll a
device, publish authoritative inventory, select or reserve capacity, schedule,
dispatch, or execute a Runner. Every authority bit remains `false`.

## Flutter identity and heartbeat persistence contract consumers

Flutter Console also consumes the shared identity-proof and heartbeat
persistence fixtures used by the Go and Rust references. The identity model
checks exact owner/device/key/challenge bindings and caller-supplied
credential, approval, and validity declarations. The heartbeat model uses
bounded `BigInt` values for the uint64 fields and computes the complete
compare-and-swap replacement, including revision, generation, sequence, lease,
rollback, and overflow cases.

These are strict local value consumers. They do not perform cryptography,
consume challenges, read a clock, write persistence, open a network route,
enroll a device, publish authoritative inventory, reserve capacity, schedule,
dispatch, or execute a Runner. Every authority bit remains false.

Flutter Console also consumes the shared `forge-device-heartbeat-contract-v1`
sequencing fixture. Its `BigInt` transition preserves full uint64 generation,
sequence, server-time, and lease-expiry values while checking device binding,
revocation, generation restarts, instance changes, monotonic sequences, TTL,
and overflow. This is still a strict offline projection: capabilities are
unverified declarations and no heartbeat is authenticated, persisted,
published, or used to authorize inventory, reservation, scheduling, dispatch,
or Runner execution.

## Pending-write recovery metadata

Recovery contracts are deliberately separate. The frozen shared
`forge.pending-write-recovery/v1` schema and its
`forge-pending-write-recovery-v1` fixture cover only `append_prompt` and
`create_conversation`. Pending Run-intent uses
`forge.pending-run-intent-recovery/v1` with the fixed operation
`submit_pending_run_intent`. Interactive execution-consent recovery uses the
TUI-only `forge.remote-execution-consent-recovery/v1` schema with the exact
grant anchors and expiry, or the exact revoke grant ID.

Each projection contains only the bindings and idempotency key needed for an
operator-controlled same-key replay. Token, Authorization header, Prompt text,
title, scope, and request body are excluded. The Rust CLI/TUI prints the
applicable metadata after an uncertain write; EOF, oversized input, and
explicit discard also print pending TUI recovery. Nothing automatically
replays or persists a request body. These projections read no clock, contact no
Hub/Runner, create no Run, and add no device route, inventory authority,
reservation, scheduling, dispatch, or Runner execution.

The live Go HTTP → Rust Hub → Flutter API journey also submits one Prompt
twice with the same expected version and idempotency key. The second response
is an exact replay (`replayed=true`) with the original Prompt identity and
aggregate version, and the owner change feed contains one Prompt. This is
storage retry evidence; it does not create a Run or authorize device work.

## Snaplink Forge profile parity

The CLI/TUI and Flutter Console use the shared
`forge-snaplink-profile-v1` configuration contract. It fixes the
`forge-api` resource/audience and the two conversation scopes. `forge-cli` is
the public RFC 8628 device-code client with refresh-token support;
`forge-console` is the public authorization-code client with refresh-token
support. Go resource-server
validation, Rust login constants, and Flutter OAuth constants are checked
against the same fixture by `scripts/test-forge-contracts.sh`.

The fixture's issuer is a deployment placeholder and all authority markers are
false. This proves profile parity only; it does not claim a live issuer,
client registration, token/consent, Conversation access, device inventory,
scheduling, dispatch, or Runner execution.

The same fixture separately names `forge:devices:read` for owner-scoped device
observation and describes a disabled `forge-device-observer` profile. The
default CLI/Console clients remain conversation-only, and the optional profile
does not mount a route or grant inventory, scheduling, dispatch, or execution
authority.

## Runner execution-intent binding

The pure `forge.runner-execution-intent/v1` contract repeats the owner,
Conversation, Prompt receipt, Run, Attempt, command, opaque target, command
digest, and idempotency identities before a future Runner adapter boundary.
Rust Runtime, Go placement code, and Flutter Console consume the shared
fixture. The Flutter consumer reproduces the domain-separated direct-argv
command digest and rejects confused Run or target bindings.

The observation is always preview-only: `selected_target_id` is null and
device identity, command persistence, reservation, execution authorization,
dispatch, and audit publication are false. It does not issue or persist a
lease, read a clock, stage a workspace, open transport, dispatch a command,
execute a process, or publish audit. A separate Accepted P4
execution/security decision remains required.

## Runner terminal receipt observation

Go `deviceplacement`, Rust Runtime, and Flutter Console consume the shared
`forge-runner-command-terminal-receipt-v1` fixture. The consumers recompute
the domain-separated direct-argv command digest and bind the command ID,
attempt/target/epoch/fencing proof, bounded lease window, and caller-supplied
observation time. A completed result requires its declared receipt digest;
failed and uncertain results retain bounded reasons, with `uncertain` always
requiring reconciliation and never implying automatic retry.

This remains a pure value boundary. The grant is not issued, renewed,
revoked, or persisted; no clock, Runner transport, process, reservation,
staging, dispatch, or audit outbox is accessed. Authority bits remain false,
and P4 still requires a separately Accepted execution/security decision.

## Runner lease-fencing preview

The CLI and TUI can exercise the canonical
`forge.runner-lease-fencing/v1` fixture without opening a device or Runner
connection:

```bash
forge-runtime --json device runner-lease-fencing-preview \
  --input docs/contracts/fixtures/forge-runner-lease-fencing-v1.json
```

The command rejects duplicate or unknown fields, noncanonical schema/mode,
enabled authority, oversized input, and fixture expectation drift before
running the bounded renewal, proof, terminal, replay, conflict, and uncertain
cases. Human and JSON output includes only lease identity/time metadata and
redacted case outcomes; fencing tokens, receipt digests, and terminal reasons
are never rendered. The TUI accepts the path-only command
`runner-lease-fencing-preview --input FILE`.

This is execution-precondition evidence only. It does not issue or persist a
lease, read a clock, select or reserve a target, schedule or dispatch work,
contact a Runner, execute a process, persist a receipt, or publish Audit
evidence. All authority fields remain false and P3b/P4 still require their
separate accepted governance and security decisions.

## Runner Attempt lifecycle boundary preview

The pure `forge.runner-attempt-boundary/v1` observation can be inspected from
a bounded local file or stdin without opening HTTP or contacting a Runner:

```bash
forge-runtime --json device runner-attempt-boundary-preview \
  --input docs/contracts/fixtures/forge-runner-attempt-boundary-v1.json
```

The consumer strictly rejects duplicate, unknown, trailing, malformed,
lifecycle, readiness, and authority drift, and the human rendering contains
only owner, Attempt lifecycle, epoch, rejection, and all-false authority
metadata. It does not persist an Attempt, read or mutate a lease, authorize or
dispatch a command, execute argv, or publish Audit. The TUI remains file-only
for this preview and exposes `runner-attempt-boundary-preview --input FILE`,
so no authenticated route or implicit request is introduced. `-` remains
reserved for the standalone CLI; the TUI renders the same metadata-only human
projection and never displays command payloads or fencing material.

The authenticated candidate is available separately as
`remote placement runner-attempt-boundary-preview --input FILE|-`. With
`--instance ID`, the CLI first reads a converged session/resource pair, then
refreshes the inventory-v2/resource pair before posting the metadata-only
preview. The Conversation must remain visible and the target must match a
device ID or Runner instance ID in the observed resource image. An optional
`--instance-view FILE` accepts a validated resource or converged fixture;
a session-only fixture cannot establish the target binding.

The remote TUI command `runner-attempt-boundary-remote-preview --input FILE`
applies the same target check to an active instance filter. Open converged
session/resource and inventory/resource observations first; the command
refreshes inventory/resource data and rechecks Conversation visibility before
POST. Missing observations, revoked sessions, resource drift, and foreign
targets block the candidate. These observations grant no Attempt persistence,
Runner transport, execution, or Audit authority; the server candidate remains
subject to its existing activation gate.

## Session-bound Runner receipt observation

The `forge.session-runner-receipt-observation/v1` value bridge binds that
payload-free terminal receipt projection to an existing
`forge.runner-execution-intent/v1` owner, Conversation, Prompt, Run, attempt,
command, target, and digest observation. Go and Rust reject foreign or
drifted identities, selected targets, uncertain-state inconsistencies, and
authority mutations before emitting the canonical envelope. The resulting
value is still preview-only: it does not persist a receipt or lease, contact a
Runner, reserve or dispatch a device, execute a process, transfer artifacts,
or publish audit data.

The same envelope can be inspected locally from a canonical file without
opening the Hub:

```bash
forge-runtime --json device session-runner-receipt-preview \
  --input docs/contracts/fixtures/forge-session-runner-receipt-observation-v1.json
```

The authenticated TUI command
`session-runner-receipt-preview --input FILE` posts the same canonical value to
the session preview route after binding it to the selected Conversation/Run.
`session-runner-receipt-offline-preview --input FILE` remains available for
file-only local inspection; `-` remains reserved for the standalone CLI so the
TUI's command stream stays interactive. Both consumers strictly reject unknown
fields, selected targets, authority bits, and invalid receipt/session bindings.

An authenticated session can also revalidate the same canonical value through
the read-only `forge:conversations:read` route:

```text
POST /api/v1/conversations/{conversation_id}/runs/{run_id}/runner-receipt-observation/preview
```

The envelope is the strict request and response body. The route binds its owner
and Conversation/Run identifiers to the authenticated principal and path; it
does not read Hub state, persist receipt evidence, select a device, issue a
lease, dispatch a Runner, or execute a process.

An explicitly enabled Core candidate can revalidate the same bounded history
through the authenticated remote CLI:

```bash
forge-runtime --json remote session-runner-receipt-history preview \
  --input docs/contracts/fixtures/forge-session-runner-receipt-history-v1.json
```

The TUI command is
`session-runner-receipt-history-preview --input FILE`. It binds the history to
the selected Conversation/Run, posts it once to
`/api/v1/conversations/{conversation_id}/runs/{run_id}/runner-receipt-history/preview`,
and rechecks Core's canonical reduction before rendering. This opt-in route is
read-only; it does not persist history, retry an uncertain attempt, select or
reserve a target, dispatch a Runner, execute work, or publish Audit evidence.

## Session-bound Runner receipt history

The `forge.session-runner-receipt-history/v1` envelope is a bounded local
reduction of caller-supplied session-bound receipt observations. It permits a
definite `failed` attempt to precede a later observation, but a `completed` or
`uncertain` observation closes the history. An `uncertain` latest result always
requires manual reconciliation and never enables automatic retry.

The CLI and TUI consume the canonical file without opening a device or making
an API request:

```bash
forge-runtime --json device session-runner-receipt-history-preview \
  --input docs/contracts/fixtures/forge-session-runner-receipt-history-v1.json
```

The TUI command is
`session-runner-receipt-history-offline-preview --input FILE`; `-` remains
reserved for the standalone CLI. Both surfaces reject duplicate, unknown, or
trailing JSON, lifecycle violations such as retrying after `uncertain`, and
summary drift. The projection is metadata-only: it performs no persistence,
retry, device request, Runner transport, execution, or Audit publication.

## Session Runner manual reconciliation projection

Runtime consumes the canonical uncertain-terminal projection only from an
explicit local input:

```bash
forge-runtime --json remote session-runner-reconciliation preview \
  --input docs/contracts/fixtures/forge-session-runner-reconciliation-projection-v1.json
```

The TUI command is
`session-runner-reconciliation-preview --input FILE`. Both consumers reject
unknown, duplicate, or trailing JSON and any owner/session, source-history,
latest-value, flag, selected-target, or authority drift. The standalone CLI
does not require `FORGE_API_URL` and does not open a remote client. The value
requires manual reconciliation, keeps automatic retry disabled, selects no
target, and performs no persistence, scheduling, dispatch, execution, or Audit
publication.

An authenticated client can instead submit the complete receipt history to the
opt-in Core projector once:

```bash
forge-runtime --json remote session-runner-reconciliation remote-preview \
  --input docs/contracts/fixtures/forge-session-runner-receipt-history-v1.json
```

The TUI equivalent is
`session-runner-reconciliation-remote-preview --input FILE`. It binds the
history to the selected Conversation/Run, revalidates Core's canonical
projection, and renders the same manual review result. This route is a
stateless read-only preview: it never retries, selects or reserves a target,
dispatches a Runner, executes work, persists a receipt, or publishes Audit.

## Offline Run-intent preview

The CLI can bind a payload-free accepted Prompt receipt and observed Run to a
separately supplied session placement observation:

```bash
cargo run -p forge-runtime-cli -- --json \
  device placement run-intent-preview \
  --input docs/contracts/fixtures/forge-run-intent-observation-v1.json \
  --placement-input docs/contracts/fixtures/forge-session-placement-observation-v1.json
```

Each input is limited to 2 MiB, unknown fields and mismatched owner/session/
Prompt/Run bindings fail closed, and at most one input may use `-`. The command
recomputes the session placement observation through the Rust domain model,
then produces a stable `forge.run-intent-observation/v1` preview. It carries no
Prompt content, selects no device or instance, and keeps all identity,
inventory, reservation, execution, and dispatch authority false.

The interactive `remote tui` exposes the same local view as
`run-intent-preview --input RUN_FILE --placement-input SESSION_FILE`. Both TUI
inputs must be file paths so interactive stdin remains available. Neither path
contacts Hub or a device endpoint, writes state, reserves capacity, dispatches
a Runner, or executes a process.

## Offline multi-instance resource summary

The pure resource summary combines a caller-supplied inventory declaration
with an already observed session placement declaration:

```text
forge-device-resource-summary-v1
```

The bounded local view is available from the CLI and the interactive TUI:

```text
forge-runtime [--json] device inventory resource-summary --input FILE|-
forge-runtime remote tui
inventory resource-summary --input FILE
```

The standalone CLI accepts `-` for bounded UTF-8 stdin. The TUI requires a
filesystem path so its interactive command stream remains available.

Go, Rust, and Flutter bind the exact owner, Conversation/Run, and
`(device_id, instance_id)` pairs, then aggregate declared device and Runner
instance counts, available CPU/memory/storage/GPU totals, and eligible device
and instance counts. Totals include declarations from ineligible instances;
they describe supplied values and do not represent schedulable capacity.
Every value remains unverified, selected IDs are empty, and all identity,
heartbeat, inventory, reservation, execution, and dispatch authority bits are
false. Duplicate, foreign, malformed, missing, and overflow bindings fail
closed. The contract has no Hub/device request, network discovery, clock,
persistence, registration, heartbeat, selection, reservation, scheduling,
dispatch, Runner, or process execution.

## Offline client-instance/resource view

The composed read-only view keeps independent CLI, TUI, Web, App, and Mobile
client instance rows next to caller-declared device/Runner resource metadata:

```text
forge-runtime [--json] device client-instance-resource-view-preview --input FILE|-
forge-runtime remote tui
client-instance-resource-view-preview --input FILE
```

`instance_id` identifies a client display row while `runner_instance_id`
identifies only the declared Runner reference; neither proves device identity.
The bounded decoder requires exact owner bindings, stable ordering, lifecycle
states, capacity monotonicity, and all-false authority. It renders revision,
generation, heartbeat, liveness, reservation, CPU, memory, storage, and GPU
metadata only. It does not read a registry, bind a Conversation, write a
Prompt, create a Run, select or reserve a device, schedule or dispatch work,
contact a Runner, execute a process, persist a receipt, or publish Audit.

When an authenticated TUI has explicitly opened both the lossless v2 inventory
and the client-instance/resource view, `sync` compares each device/Runner
pair's revision, generation, and heartbeat sequence before committing the new
display image. A mismatch retains the previous pair and leaves the owner
change cursor unchanged so a later sync can retry the same boundary. This is
a display consistency check only; it does not establish inventory authority,
freshness, placement, reservation, or execution permission.

The TUI also has an explicit paired client-instance read:

```text
client-instances show-converged
```

It performs one authenticated session-view GET and one resource-view GET,
renders both only after the owner declaration and complete instance rows
converge, and commits the two projections together. A drift or non-authority
failure leaves the previous pair intact; an authorization failure clears the
local owner view. The command remains display-only and does not register a
client, authorize a session or Prompt write, select or reserve a device,
schedule or dispatch work, contact a Runner, persist a receipt, or publish
Audit.

R0-C5 implements one pure Runtime-owned Attempt request value under Proposed
ADR-0107 and closes only FR-03a. It validates caller-supplied Platform Core scope and
explicit refs, Control aggregate versions, executor and typed record
declarations, an optional snapshot-bound context artifact, effects, budgets,
timeout, and idempotency, then defensively owns the result with initial state
fixed to `requested`. It does not add serde or a canonical wire, a lifecycle
reducer, durable idempotency, SQLite journal/outbox, artifact resolution,
authenticated Grant/Approval authority, budget reservation,
protocol/adapter dispatch, or any effect. See the
[Runtime Attempt Request Domain v1 design](../docs/design/forge-workspace/runtime-attempt-domain-v1.md).

R0-C6 implements the pure `execution::attempt_lifecycle` module under Proposed
[ADR-0109](../docs/adr/ADR-0109-runtime-attempt-lifecycle-domain-v1.md).
`AttemptLifecycle::requested()` seeds an immutable value;
seven closed requests reduce it through the existing Platform Core edge validator.
Terminal states cannot reopen. Effect uncertainty is an explicit caller declaration
whose evidence is neither authenticated nor retained here. The value has no durable
identity/version, restoration, wire, budget, storage, consumer, or effect authority.
Completion is conditional on same-tree formal acceptance under Sprint 150's
`completion_boundary` in [CURRENT_SPRINT](../.agent/CURRENT_SPRINT.md), which retains the prior failed runs. Acceptance closes only FR-03b;
Session/Turn/Action and FR-04 remain open.

R0-C7 / FR-04a implements isolated SQLite requested admission;
see [the admission design](../docs/design/forge-workspace/runtime-attempt-admission-v1.md).
It atomically retains the immutable request, creation event and pending outbox, with exact
replay and bounded integrity checks. The caller supplies an already-open on-disk connection
and owns filesystem/VFS trust. It does not migrate the Hub, advance lifecycle, authorize or
run effects, deliver/acknowledge events, or expose a product protocol. Completion remains
subject to Sprint 151 review and same-tree formal acceptance.

The Hub adds persistent local discovery:

```bash
# No path: Global Space
cargo run -p forge-runtime-cli -- --state-dir /tmp/forge-hub

# Path: register/open this Project Space
cargo run -p forge-runtime-cli -- --state-dir /tmp/forge-hub .

# Create a persistent Project Conversation
cargo run -p forge-runtime-cli -- \
  --state-dir /tmp/forge-hub -C . \
  session new --title "Runtime work"

# Persist Prompt text using stdin; type it, then send EOF (usually Ctrl-D).
cargo run -p forge-runtime-cli -- \
  --state-dir /tmp/forge-hub \
  prompt add SESSION_ID -
# Query persisted Prompt text.
cargo run -p forge-runtime-cli -- \
  --state-dir /tmp/forge-hub prompt list
```

## Shared Forge sessions

The remote CLI and line-oriented TUI use the authenticated Forge session API.
The Snaplink deployment must define the public `forge-cli` client with the
`urn:ietf:params:oauth:grant-type:device_code` and `refresh_token` grants,
resource `forge-api`, and the
`forge:conversations:read forge:conversations:write` scopes.

```bash
export SNAPLINK_ISSUER_URL=https://id.example
export FORGE_API_URL=https://forge.example

# Sign in with Snaplink's device authorization page.
cargo run -p forge-runtime-cli -- remote login

# Browse the shared owner-scoped conversations and change feed.
cargo run -p forge-runtime-cli -- remote sessions list
cargo run -p forge-runtime-cli -- remote tui
cargo run -p forge-runtime-cli -- remote changes list
# Poll the owner change feed for a bounded live-delivery window. Empty pages
# back off; a change or backlog resets the delay. The saved cursor advances
# after each validated page.
cargo run -p forge-runtime-cli -- remote changes watch --polls 8
# Opt in to one bounded authenticated SSE/long-poll page. A 204 timeout is
# reported as timed_out=true and leaves the checkpoint unchanged.
cargo run -p forge-runtime-cli -- remote changes stream --wait-ms 5000
# Override the saved cursor for one read without changing the checkpoint.
cargo run -p forge-runtime-cli -- remote changes list --after-cursor 0

# Preview a local ownerless Conversation before sharing it with the authenticated
# Coordinator. Repeat with the exact displayed digest to upload only its visible
# user/assistant Prompts; the local source remains unchanged.
cargo run -p forge-runtime-cli -- remote sessions import LOCAL_CONVERSATION_ID
cargo run -p forge-runtime-cli -- remote sessions import LOCAL_CONVERSATION_ID \
  --confirm SHA256_FROM_PREVIEW
# The interactive TUI accepts the same flow without leaving its command stream:
# import LOCAL_CONVERSATION_ID
# import LOCAL_CONVERSATION_ID --confirm SHA256_FROM_PREVIEW

# Submit a caller-supplied offline placement declaration for authenticated
# comparison; the response never authorizes, reserves, selects, or dispatches.
cargo run -p forge-runtime-cli -- remote placement preview --input placement-request.json

# In an accepted EXECUTE + P4 assembly, preview one owner-bound scheduler
# candidate. The selected IDs remain display-only and all authority is false.
cargo run -p forge-runtime-cli -- remote placement scheduler-preview --input scheduler-request.json
# Limit the preview to a Conversation declared by one client instance. The
# online form reads one converged authenticated session/resource pair first;
# --instance-view FILE|- uses an explicit local display observation instead.
cargo run -p forge-runtime-cli -- remote placement scheduler-preview \
  --input scheduler-request.json --instance client-web-001

# Inspect metadata for Runs already attached to a shared Conversation.
cargo run -p forge-runtime-cli -- remote runs list CONVERSATION_ID
cargo run -p forge-runtime-cli -- remote runs timeline CONVERSATION_ID RUN_ID
# Inspect consent-checked pending Run-intent receipts without submitting work.
cargo run -p forge-runtime-cli -- remote run-intents list CONVERSATION_ID
cargo run -p forge-runtime-cli -- remote run-intents timeline CONVERSATION_ID INTENT_ID

# Filter the current server page by an exact Project or Group scope.
cargo run -p forge-runtime-cli -- remote sessions list --scope project:PROJECT_ID
# Scan up to 64 pages, applying the scope filter across all scanned pages.
cargo run -p forge-runtime-cli -- --json remote sessions list --scope project:PROJECT_ID --all
# Apply a local display projection from an explicit client-instance
# session/resource observation.
cargo run -p forge-runtime-cli -- --json remote sessions list \
  --instance client-web-001 --instance-view client-instance-view.json
# Capture one paired session/resource observation, then reuse it for a local
# session filter and an owner/CAS/idempotent Prompt append.
cargo run -p forge-runtime-cli -- --json remote client-instances show-converged \
  > client-instance-convergence.json
cargo run -p forge-runtime-cli -- --json remote sessions list \
  --instance client-web-001 --instance-view client-instance-convergence.json
cargo run -p forge-runtime-cli -- --idempotency-key prompt-2 \
  remote prompts add CONVERSATION_ID --expected-version 1 \
  --instance client-web-001 --instance-view client-instance-convergence.json \
  "Review the current task."

# Create a shared conversation and append a prompt with CAS/idempotency guards.
cargo run -p forge-runtime-cli -- --idempotency-key create-1 \
  remote sessions create --scope group:GROUP_ID --title "Shared work"
# Verify one selected instance before the same single owner-wide create.
cargo run -p forge-runtime-cli -- --idempotency-key create-instance-1 \
  remote sessions create --instance client-web-001 \
  --instance-view client-instance-convergence.json --title "Web work"
cargo run -p forge-runtime-cli -- --idempotency-key prompt-1 \
  remote prompts add CONVERSATION_ID --expected-version 1 "Review the current task."
# Or keep a multiline/sensitive Prompt out of argv and shell history (256 KiB max).
cat prompt.txt | cargo run -p forge-runtime-cli -- \
  --idempotency-key prompt-stdin \
  remote prompts add CONVERSATION_ID --expected-version 1 -
```

Authenticated remote conversations can use Global, Project, or Group scope when
the selected scope already exists in the Hub. Scope organizes a Conversation;
the exact authenticated owner still controls its visibility, so Group membership
does not share it with other accounts. Project paths and files are not returned,
and a Project scope grants no execution authority. CLI and TUI can create
conversations in all three scopes; CLI creation defaults to Global. The TUI
displays each session scope. By default CLI `--scope` filters only the current
server page; `--all` scans at most 64 keyset pages (8,192 sessions) and applies
the filter across them. If `has_more` remains true, continue from the returned
`next_after_id` with another `--all --after ID` request. Pages are read
separately rather than from a frozen snapshot. Appending a remote Prompt stores
it but does not create or dispatch a Run.

`remote sessions list --instance INSTANCE_ID` applies a local caller-declared
projection from the selected instance's opaque `session_ids` after the already
authenticated Conversation page arrives. Without `--instance-view`, the CLI
reads both owner-bound session-view and resource-view candidates and requires
their instance rows to converge before any private Conversation, Prompt, Run,
or pending Run-intent request. `--instance-view FILE|-` accepts the
strict `forge.client-instance-session-view/v1` or
`forge.client-instance-resource-view/v1` observation locally. It also accepts
the paired `forge.client-instance-session-resource-convergence/v1` output from
`client-instances show-converged`; the CLI strictly validates both nested views,
matching owner and instance rows, and all-false authority before projecting its
session view. Without a supplied file, the paired owner-bound candidates are
read once and must converge. The instance value does not become a request query,
owner claim, registration, or authority. `remote sessions create --instance`
uses the same strict projection check before its one owner-wide storage write;
it does not create instance membership or select private Prompt/Run state. In
the TUI, open
`client-instances session-view` or `client-instances resource-view`, then use
`instance INSTANCE_ID`, `instance list`, or `instance clear`; an explicit
reader can be revoked with `client-instances clear session-view` or
`client-instances clear resource-view`. Selection and local Prompt/Run panels
are reselected or cleared when a session leaves the projection, and an active
instance filter remains empty until a new validated reader succeeds.
After a TUI reader has been opened, `sync` refreshes the same owner-scoped
instance declaration in the running process. If the refreshed image changes
the instance ID, select the new declared instance before reopening its session;
the normal owner/CAS/idempotency Prompt write then remains available for that
local projection. A TUI `create` under an active instance filter requires both
owner-bound readers to be present and converged before its owner-wide storage
write; an ordinary unfiltered `create` keeps the existing path. If the
independently refreshed session/resource images drift,
the TUI retains their bounded metadata for display but shows that the
client-instance filter and private Prompt/Run projection are blocked until the
pair converges again. A failed second read cannot publish a mixed pair. With no
active instance filter, ordinary owner reads keep their existing behavior.

Run inspection is read-only and metadata-only: summaries expose the Run and
Prompt IDs, creation time, latest sequence and a closed status; timeline pages
expose event sequence, timestamp and one of four sanitized event kinds. Assistant
text, tool details, execution configuration, paths and error messages are not
returned. Run pages cap at 25 entries and timeline pages at 128 entries; both
also obey a 2 MiB source-event budget and may return a shorter page with a
continuation cursor. `nonterminal` means the latest recorded event is not
terminal; it does not prove that a process is currently running.

Pending Run-intent inspection is also read-only and metadata-only. The list is
owner-scoped and newest-first; the timeline exposes only the immutable event
envelope (`event_id`, sequence, timestamp, and `submitted` type). On an
explicitly accepted `EXECUTE` activation, the same owner-scoped API can also
expose consent and pending-intent submission as an admission record. That
record still does not select a device, issue a lease, reserve capacity, create
a Run, dispatch a Runner, authorize execution, or publish Audit. The default
production app-server keeps the execution surface closed; only the separate
accepted admission assembly can mount it. That assembly also exposes the
metadata-only Attempt/lease, Runner-receipt, dispatch-plan, and reconciliation
preflight projections; they keep target selection and authority closed and do
not read or mutate durable execution state.

The authenticated `remote run-attempt-lease-dispatch-preflight-preview` command
also accepts `--instance INSTANCE_ID`. Without `--instance-view`, it reads the
owner-bound client-instance session/resource pair before the candidate POST;
with `--instance-view FILE|-`, it validates the caller-supplied display view
locally. A Conversation hidden from the selected instance fails closed without
a preflight request, while omitting the filter preserves the legacy path.

The default Snaplink client ID is `forge-cli`; override it with
`SNAPLINK_CLIENT_ID` only when the deployment uses a different profile.
On Unix, login saves the access token under
`$XDG_CONFIG_HOME/forge-runtime/credentials` (or
`$HOME/.config/forge-runtime/credentials`) with current-user ownership and
private directory/file modes. macOS Keychain or Linux Secret Service stores
the refresh token; on Linux a working D-Bus Secret Service is required.
Saved access tokens refresh within 60 seconds of expiry, including between
requests from a long-lived TUI. A private per-account lock coordinates refresh
and login replacement across local CLI/TUI processes. Refresh tokens are not
stored in the credential file or sent to the Forge API; the refresh grant is
sent only to the configured Snaplink issuer token endpoint. API requests are
not replayed after a `401`. Read-only remote `GET` requests retry transport and
transient `408`, `425`, `429`, or `5xx` responses at most twice with a bounded
50/100-ms backoff; mutating `POST` requests are never replayed automatically.
The TUI keeps an uncertain write's original body, CAS version, and
idempotency key for an explicit `retry`. `FORGE_ACCESS_TOKEN`, when set,
overrides saved credentials and does not refresh. If several accounts match,
set `SNAPLINK_SUBJECT` and, when needed, `SNAPLINK_TENANT_ID` to select one.
Persisted CLI login currently
supports Linux and macOS; Windows, Android, and other unsupported targets fail
closed for persistent credentials and can use the explicit environment-token
override.

With a saved login, `remote changes list` and TUI `sync` share a private local
checkpoint keyed by the API origin and exact saved account. The CLI resumes and
advances it after a valid page; `--after-cursor` is a one-off override. TUI only
commits the cursor after refreshing the conversation list and selected history.
Setting `FORGE_ACCESS_TOKEN` disables checkpoint persistence.

`remote changes watch` is a bounded live-delivery helper for clients that do
not have a push transport yet. It polls the same owner-bound dense feed for a
fixed number of cycles (default 8), backs off exponentially across empty
pages, resets the delay when a change or backlog is observed, and persists an
advancing saved cursor after each valid page. Set `--min-delay-ms` and
`--max-delay-ms` to tune the bounded window; an explicit `--after-cursor`
remains a one-off watch and never replaces the saved checkpoint. It only
reads Conversations and does not touch device or execution routes.

`remote changes stream` is an explicit one-page SSE/long-poll read for clients
that can use the Core stream transport. Its `--wait-ms` value is bounded to
10,000 ms so it remains within the Runtime HTTP timeout. The response must be
one `conversation_changes` event whose SSE id matches the page's scanned
cursor; malformed framing, duplicate or unknown fields, unsafe values, and
cursor drift fail closed. An empty `204` returns `timed_out=true` and does not
advance the checkpoint. TUI users can issue the same request with
`changes stream [--after-cursor N] [--wait-ms 0..10000]`; the existing polling
and `changes watch` commands remain the default behavior.

When the TUI has an explicit `instance:INSTANCE_ID` filter, both change-feed
commands refresh the owner-bound client-instance session/resource observations
before requesting the feed. Drift, refresh failure, or a previously selected
Conversation that is no longer declared by that instance stops before the feed
request and leaves the local cursor unchanged. Without an instance filter, no
additional reads are made.

The CLI checks the returned JWT claims to catch a mismatched issuer, owner,
audience, or scope before saving; Forge Core remains responsible for token
signature and request authorization. Prompt submission currently persists a
Prompt in the shared Conversation and returns its storage result. It does not
create a Run or dispatch work to a device. The API also requires the HTTP Host
to match its bound listener authority, so a reverse proxy that preserves a
different public Host currently receives `421`; see the active
[cross-device implementation plan](../docs/design/ai-engineering-os/cross-device-session-and-fabric-plan.md)
for the remaining Run, proxy, and device-fabric work.

Local-private Groups can link several Projects with descriptive roles and own
their own discussion Conversations:

The block below is a protocol map, not a copy-paste script: replace every
uppercase token with the preceding JSON output. For the two exclusive contract
branches, repeat `group graph run prepare` with distinct idempotency keys and
assign the resulting IDs to `MULTI_NODE_GRAPH_RUN_ID` and
`LEGACY_SINGLE_NODE_GRAPH_RUN_ID`. Read `SCHEDULE_SHA256` from Core's schedule
JSON; `PRICING_SNAPSHOT_SHA256` is an operator-supplied 64-hex pricing identity.

```bash
forge-runtime group create "SSO rollout"
forge-runtime group add GROUP_ID ../frontend --role frontend
forge-runtime group add GROUP_ID ../backend --role backend
forge-runtime group add GROUP_ID ../identity --role sso
forge-runtime --group GROUP_ID session new --title "Integration discussion"

# Atomic local manifest: provenance, hashes, byte counts, no Prompt bodies.
forge-runtime --json group context GROUP_ID

# Explicitly inspect bounded Prompt excerpts; this still reads no project files.
forge-runtime --json group context GROUP_ID \
  --include-content --max-bytes 262144

# Freeze the exact dossier locally. Reuse the key after uncertain output.
forge-runtime --json --idempotency-key sso-freeze-1 \
  group run prepare GROUP_ID --max-bytes 262144

# Inspect the original frozen bytes or list prepared metadata.
forge-runtime --json group run show GROUP_RUN_ID
forge-runtime --json group run show GROUP_RUN_ID --include-content
forge-runtime --json group run list GROUP_ID --limit 20

# Validate one frozen snapshot and persist a local execution receipt.
forge-runtime --json --idempotency-key sso-execution-1 \
  group execution start GROUP_RUN_ID
forge-runtime --json group execution show GROUP_EXECUTION_ID
forge-runtime --json group execution list GROUP_RUN_ID --limit 20

# Freeze an authored manager/task dependency graph without executing it.
forge-runtime --json --idempotency-key sso-graph-1 \
  group graph prepare GROUP_RUN_ID --spec graph.json
forge-runtime --json group graph show GROUP_AGENT_GRAPH_ID
forge-runtime --json group graph show GROUP_AGENT_GRAPH_ID --include-spec
forge-runtime --json group graph list GROUP_RUN_ID --limit 20

# Have the sole Go control plane recompute and bind the topology.
forge graph-plan --graph-id GROUP_AGENT_GRAPH_ID \
  --manifest-sha256 GRAPH_MANIFEST_SHA256 --input graph.json > core-plan.json

# Freeze that exact passive plan; this still releases no execution authority.
forge-runtime --json --idempotency-key sso-graph-run-1 \
  group graph run prepare GROUP_AGENT_GRAPH_ID --plan core-plan.json
forge-runtime --json group graph run show GROUP_AGENT_GRAPH_RUN_ID
forge-runtime --json group graph run show GROUP_AGENT_GRAPH_RUN_ID --include-plan
forge-runtime --json group graph run list GROUP_AGENT_GRAPH_ID --limit 20

# Multi-node passive-candidate branch. Do not use the legacy-contract branch
# below for this same Run: schema v15 preserves the two contract families' exclusion.
forge-runtime group graph run control export MULTI_NODE_GRAPH_RUN_ID > multi-control.json

# Freeze and admit Core's passive multi-node serial policy. This does not execute it.
forge graph-execution-schedule --control multi-control.json > schedule.json
forge-runtime --json --idempotency-key sso-schedule-1 \
  group graph run schedule admit MULTI_NODE_GRAPH_RUN_ID \
  --schedule schedule.json
forge-runtime --json group graph run schedule show GRAPH_EXECUTION_SCHEDULE_ID
forge-runtime --json group graph run schedule show GRAPH_EXECUTION_SCHEDULE_ID \
  --include-schedule
forge-runtime --json group graph run schedule list MULTI_NODE_GRAPH_RUN_ID --limit 20

# Atomically observe durable scheduled progress and ask an operator-trusted,
# pinned official Go Core for one serial disposition. `ready` is not authority.
forge-runtime --json group graph run reconcile MULTI_NODE_GRAPH_RUN_ID \
  --core-bin /absolute/path/to/forge \
  --core-bin-sha256 LOWERCASE_SHA256

# Bind Core's ordinal-zero candidate to the claimed schedule digest and pristine head.
# This sidecar is not a dispatchable lifecycle contract.
forge graph-scheduled-node-contract --control multi-control.json \
  --schedule-sha256 "$SCHEDULE_SHA256" \
  --endpoint https://api.openai.com/v1/responses \
  --model PINNED_MODEL --max-output-tokens 4096 \
  --max-model-output-bytes 65536 --max-model-events 1024 \
  --timeout-ms 120000 --max-cost-usd-micros 1000000 \
  --pricing-snapshot-sha256 "$PRICING_SNAPSHOT_SHA256" \
  --max-result-bytes 262144 > scheduled-node-contract.json
forge-runtime --json --idempotency-key sso-scheduled-contract-1 \
  group graph run scheduled-contract admit MULTI_NODE_GRAPH_RUN_ID \
  --contract scheduled-node-contract.json
forge-runtime --json group graph run scheduled-contract show SCHEDULED_CONTRACT_ID
forge-runtime --json group graph run scheduled-contract show SCHEDULED_CONTRACT_ID \
  --include-contract
forge-runtime --json group graph run scheduled-contract list \
  MULTI_NODE_GRAPH_RUN_ID --limit 20

# Freeze the candidate's exact Responses bytes without authorizing or sending them.
forge-runtime --json --idempotency-key sso-scheduled-request-1 \
  group graph run scheduled-contract provider-request prepare SCHEDULED_CONTRACT_ID
forge-runtime --json group graph run scheduled-contract provider-request \
  show SCHEDULED_NODE_PROVIDER_REQUEST_ID
forge-runtime --json group graph run scheduled-contract provider-request \
  show SCHEDULED_NODE_PROVIDER_REQUEST_ID --include-request
forge-runtime --json group graph run scheduled-contract provider-request \
  list MULTI_NODE_GRAPH_RUN_ID --limit 20

# Apply the scheduled ordinal-zero sidecar once. This is a separate lifecycle
# from legacy `dispatch execute`; it never advances the scheduled Run journal.
forge-runtime --json group graph run scheduled-contract provider-request \
  dispatch execute SCHEDULED_NODE_PROVIDER_REQUEST_ID \
  --authorization scheduled-authorization.json \
  --pricing pricing.json \
  --core-bin /absolute/path/to/forge \
  --core-bin-sha256 LOWERCASE_SHA256 \
  --confirm-off-machine

# Alternative legacy lifecycle branch: start from a different pristine Run.
# This path can later prepare/authorize/execute only a single-node Graph.
forge-runtime group graph run control export LEGACY_SINGLE_NODE_GRAPH_RUN_ID \
  > legacy-control.json
forge graph-node-contract --control legacy-control.json \
  --endpoint https://api.openai.com/v1/responses \
  --model PINNED_MODEL --max-output-tokens 4096 \
  --max-model-output-bytes 65536 --max-model-events 1024 \
  --timeout-ms 120000 --max-cost-usd-micros 1000000 \
  --pricing-snapshot-sha256 "$PRICING_SNAPSHOT_SHA256" \
  --max-result-bytes 262144 > node-contract.json

# Admission uses an exact event cursor/head CAS and still releases no dispatch.
forge-runtime --json --idempotency-key sso-node-contract-1 \
  group graph run contract admit LEGACY_SINGLE_NODE_GRAPH_RUN_ID \
  --contract node-contract.json
forge-runtime --json group graph run contract show NODE_CONTRACT_ID
forge-runtime --json group graph run contract show NODE_CONTRACT_ID --include-contract
forge-runtime --json group graph run contract list \
  LEGACY_SINGLE_NODE_GRAPH_RUN_ID --limit 20

# Prepare an exact single-model request locally, without reading credentials.
forge-runtime --json --idempotency-key sso-analysis-1 \
  group analysis prepare GROUP_RUN_ID \
  --model gpt-5.6-sol --max-output-tokens 4096
forge-runtime --json group analysis show GROUP_ANALYSIS_ID
forge-runtime --json group analysis list GROUP_RUN_ID --limit 20

# This separate phase sends the complete frozen dossier off-machine once.
# Supply OPENAI_API_KEY through your secret manager/environment first.
forge-runtime --json group analysis send GROUP_ANALYSIS_ID \
  --confirm-off-machine
forge-runtime --json group analysis show GROUP_ANALYSIS_ID --include-result

# Freeze two through eight completed analyses in caller-selected order.
forge-runtime --json --idempotency-key sso-panel-1 \
  group panel prepare GROUP_RUN_ID \
  --analysis FRONTEND_ANALYSIS_ID \
  --analysis BACKEND_ANALYSIS_ID \
  --analysis SSO_ANALYSIS_ID
forge-runtime --json group panel show GROUP_PANEL_ID
forge-runtime --json group panel show GROUP_PANEL_ID --include-results
forge-runtime --json group panel list GROUP_RUN_ID --limit 20

# Prepare a separate single-model synthesis over that exact ordered panel.
forge-runtime --json --idempotency-key sso-synthesis-1 \
  group synthesis prepare GROUP_PANEL_ID \
  --model gpt-5.6-sol --max-output-tokens 4096
forge-runtime --json group synthesis show GROUP_SYNTHESIS_ID
forge-runtime --json group synthesis list GROUP_PANEL_ID --limit 20

# Fresh consent is required to resend every copied panel result off-machine.
# V1 adds no separate dossier fields; copied results may still quote source text.
forge-runtime --json group synthesis send GROUP_SYNTHESIS_ID \
  --confirm-off-machine
forge-runtime --json group synthesis show GROUP_SYNTHESIS_ID --include-result
```

Group context includes only the Group's own discussion history and current
member Projects' persisted `user`/`assistant` Prompts. It excludes Global,
other-Group, and nonmember history. The deterministic dossier is bounded,
causally orders delayed Run answers with their source Prompt, reports
omissions/truncation, and never turns role labels into capabilities. It is an
on-demand local preview and never a model-analysis call.
With `--include-content`, the JSON `excerpt` fields and per-Prompt hashes expose
the exact domain-separated canonical payload covered by `slice_sha256`; the
default redacted manifest omits both and intentionally does not contain enough
body data to rehash it. Neither mode is an anonymized export.

`group run prepare` persists that exact canonical slice as a separate
`prepared` Group Run. The first use of an idempotency key freezes one SQLite
snapshot; a same-Group/same-policy retry returns the original Run ID, time,
bytes, and hashes without querying newer history. A different Group or policy
with the same key conflicts. `snapshot_sha256` covers the exact frozen slice
bytes with the `forge.group-run-snapshot.v1\0` domain separator. Default
prepare/show output remains redacted; `--include-content` makes the bounded
snapshot visible, and `--json --include-content` makes both digest inputs
independently rehashable. `group run list` reads and validates
metadata only; use `show` to verify a snapshot body.

Prepared Group Runs are local input artifacts, not executions. These commands
do not open a workspace, provider, model, or tool and do not create Project Run
events or assistant Prompts.

`group execution start` is a separate, synchronous local transition. It fully
validates the referenced frozen snapshot, persists a versioned execution
record and integrity receipt, and never queries newer Group history. Reusing
the same explicit idempotency key and Group Run ID returns the original
execution and receipt across processes. If a process stops after creating the
intent or an evidence prefix, that same key validates the prefix and appends
only the deterministic missing suffix; success is returned only at the
terminal receipt. `show` inspects one execution; `list` returns bounded
metadata. Output contains record/status/receipt summary only: no events,
excerpts, Prompt content or hashes, canonical paths, idempotency key, or raw
context JSON.

This local execution mode is deliberately not a model run. It constructs no
model/provider, does not read `OPENAI_API_KEY`, opens no workspace, registers
no tools or capabilities, and performs no network request. A successful
`snapshot_validated` receipt is not analysis, discussion, planning, or a task
result.

`group graph prepare` is a separate, immutable graph-definition step over one
exact Group Run. Its bounded, versioned JSON spec names a manager label,
authored task nodes, frozen member project/role bindings, acceptance text, and
dependency edges. The application canonicalizes edge order, preserves authored
node order, rejects unknown/self/cyclic dependencies, and persists
deterministic Kahn waves. Multiple nodes may target one project because a node
identifies a task. Edges and waves express readiness only; they do not carry
results and prove no scheduling or execution occurred.

Preparation and `show` revalidate the frozen source, every member binding,
canonical bytes, counts, and domain-separated digest. Same-key edge reordering
replays the original graph; source, node-order, or task changes conflict.
Default output hides the manager instruction, tasks, acceptance criteria,
project IDs, roles, spec path, and idempotency key. `--include-spec` explicitly
reveals the validated plaintext manifest; `list` is metadata-only. This slice
does not resolve profile labels, run a manager or node Agent, choose a model,
grant capabilities, discover or traverse member workspaces beyond the
explicitly named spec file, use tools/network, produce task results, or write
Conversation/task/memory state. Output reports whether a spec file was read.

`forge graph-plan` is the only scheduler-side topology planner. It consumes the
same authored graph spec, canonicalizes its edges, and uses the same inward
dependency implementation as the Go workflow orchestrator. Its canonical plan
binds the stored Graph manifest digest, authored node order, edges, waves, and
scheduler protocol. Both `execution_contract_present` and
`dispatch_authority_released` are fixed false.

`group graph run prepare` passively validates that Core Plan against the exact
stored Graph and atomically records an `awaiting_execution_contract` Run plus
one `graph_run_prepared` event. Exact same-key replay returns the original
receipt. `show` revalidates Run, plan, journal, Graph source, and member
bindings in one snapshot; `list` remains metadata-only. No node/wave state is
advanced, and topology wave zero is not dispatch authority. Plan preparation
and admission do not select or call a model/provider, inspect a workspace,
grant a capability, run a manager/node, produce a result, or write
Conversation/Prompt/task/memory state.

`group graph run control export` privately emits the exact revalidated v1 Run,
plan, Graph manifest, event cursor, and head digest as bounded canonical JSON.
For a Graph with at least two nodes, `forge graph-execution-schedule` consumes
only that exact control and freezes one content-addressed passive policy:
serial execution, wave-then-authored selection, a single in-flight node,
attempt one, Project lane digest per node, authored-order direct-predecessor
receipt slots, initial frontier/selection, no predecessor or partial-output
dataflow, and fail-fast/no-retry outcomes. It omits manager/task/acceptance,
Project/member/profile, provider/model/credential, and result text.

`group graph run schedule admit` independently rebuilds the exact control and
stores the canonical artifact in current SQLite v28 (the schedule sidecar was
introduced in v13) as one immutable row per Run.
The transaction consumes no Graph Run journal sequence and leaves the Run,
event head, Graph, Conversations, Prompts, credentials, providers, network,
workspaces, tools, results, and writeback unchanged. Same-key exact input
replays the original bytes and time; another key, stale control, policy or
topology drift, and stored corruption fail closed. `show` fully revalidates the
source and artifact; default show/list output hides schedule body, node and
predecessor identities, lane digests, and replay key. Only
`show --include-schedule` reveals the artifact. Public false flags are named
`artifact_*`, and `current_run_lifecycle_included=false` makes clear that a
historical schedule may coexist with a later legacy contract without reporting
the Run's current lifecycle. Schedule presence is not progress, successor
advancement, a contract, dispatch authority, or proof that frontend/backend/SSO
ran. Single-node schedules are rejected.

`forge graph-scheduled-node-contract` then rebuilds Core's exact schedule from
that same control and accepts only the caller's claimed schedule digest. It
does not read Hub state; Rust admission later requires that digest to match the
stored schedule. With neither receipts nor `--target-node`, Core selects ordinal
zero and emits the content-free initial candidate. Either an explicit target
or verified terminal-receipt input enters the successor path: Core selects a
topology-ready successor and carries exactly the selected node's canonical
direct-predecessor receipts. Thus an explicit ordinal>0 target with an empty
direct-predecessor set may use zero receipts, while a target whose predecessors
are not fully evidenced fails closed and never falls back to ordinal zero.
Optional `--predecessor-content` embeds at most 1 MiB of exact UTF-8 result text
only when an authenticating direct receipt is present; it binds the canonical
first direct predecessor. Every candidate remains passive and keeps all six
lifecycle/authority/progress flags false.

`group graph run scheduled-contract admit` stores that artifact in current
SQLite v28 (initial sidecars began in v14; successor/per-node evolution spans
v17–v24) as an immutable passive row. Initial candidate v2 and the legacy
lifecycle contract remain mutually exclusive; successor rows use per-node and
per-ordinal slots. Admission and exact replay revalidate the current source,
stored schedule, direct-receipt set and durable predecessor lifecycles before
returning; divergent identity/input, stale state or stored corruption fails
closed. The Run and main journal remain byte-for-byte unchanged. Default
show/list output hides candidate plaintext and private routing fields; only
`show --include-contract` reveals the exact artifact. Go Core's
`graph-scheduled-ready-nodes` lists the current topology-ready set, while
`wave-admit` materializes those passive
candidates with deterministic per-node idempotency keys; neither command by
itself claims dispatch authority or execution progress.

`group graph run scheduled-contract provider-request prepare` then fully
revalidates that candidate and every source binding before using the production
Responses codec as a deterministic, side-effect-free encoder. Current SQLite
v28 stores the exact compact canonical body in a separate immutable sidecar,
historically introduced in v15, while the Run remains v1/seq 1 and the main
journal remains unchanged. The candidate's own
`provider_request_present=false` is an immutable creation-time field; request
inspection separately reports `provider_request_sidecar_present=true` without
claiming a lifecycle request. Default show/list output hides body, endpoint,
model, Prompt, lane, pricing, digests and replay key; only
`show --include-request` reveals the exact private bytes.

Preparation itself performs no send/authorize/ready/claim/execute/complete
operation and is not part of legacy dispatch discovery. It reads no consent or
credential, constructs no provider or transport, opens no network connection,
accesses no workspace/tool, and releases no lifecycle/dispatch/lane/progress/
receipt/successor authority. Legacy `dispatch execute` completes source,
consent and readiness preflight before constructing the pinned Core bridge, so
a scheduled-only Run cannot start that process through the old lifecycle.

At any durable scheduled stage, `group graph run reconcile` opens only an
existing exact-current v28 Hub through the live read-only path. One deferred
SQLite transaction validates the Run, Graph, schedule and each ordinal's
candidate/request/lifecycle/terminal identity, then seals a content-free
progress snapshot. The explicitly SHA-256-pinned official Go Core returns one
serial disposition; Rust revalidates its canonical bytes, digest and source binding.
Only `ready` carries the exact next ordinal/node observation. Claimed work is
unknown, quarantined or adjudicated work requires manual recovery, terminal
failures remain separated by certainty, and non-contiguous evidence is
incompatible with schedule v1.

Reconcile accepts no consent, pricing, authorization or idempotency option.
Forge Runtime does not read credentials or workspace files, construct a
provider, access a network, claim a Project lane, mutate logical Hub state,
execute/recover/retry/resend a node, or grant successor authority. SQLite may
still coordinate the live reader through SHM locks or transient empty sidecars.
This is the read-only input boundary for a future one-node step, not that step
or a whole-Graph loop.

The Core executable is an operator-trusted same-user TCB. Its digest pin proves
only which bytes Runtime copied and executed; the handshake proves only
protocol compatibility. Empty environment, sealed executable bytes and bounded
I/O do not sandbox Core, and Runtime applies no filesystem, network/egress,
namespace, mount or syscall confinement. The official Core command is designed
and tested as a pure transform, but arbitrary operator-pinned bytes are not
attested or effect-contained.

JSON makes that boundary explicit: `effect_facts_scope="forge_runtime"` scopes
the all-false `runtime_effect_facts` object, including `credential_read`,
`network_accessed`, `workspace_accessed` and `logical_hub_mutated`. A separate
`core_trust_boundary` object reports `same_user_code`,
`operator_trust_required`, `binary_identity_validated`,
`protocol_handshake_validated` and `empty_environment` as true, and reports
`filesystem_isolation_enforced`, `network_isolation_enforced`,
`effect_containment_enforced` and `effect_attestation_present` as false. Human
output likewise says that the operator-pinned Core is trusted same-user code
and that its byte pin is not effect containment or attestation. These are
contract and trust-boundary disclosures, not syscall observations about the
child.

The scheduled sidecar now has one deliberately separate effectful entry point:

```text
forge-runtime group graph run scheduled-contract provider-request \
  dispatch execute PROVIDER_REQUEST_ID \
  --authorization FILE|- \
  --pricing FILE|- \
  --core-bin /absolute/path/to/forge \
  --core-bin-sha256 SHA256 \
  --confirm-off-machine
```

This command repeats release and readiness validation after fresh consent, reads
one header-safe credential, resolves the registered provider without a health
request, and opens current SQLite schema v28 only at the effectful boundary.
Its immediate transaction claims the exact scheduled request and global Project
lane. The one-shot provider stream is reduced to bounded result/uncertainty
evidence; a pinned Go Core receives a scheduled terminal control and returns one
canonical receipt. A successful second transaction stores artifact/control/
receipt evidence and releases the lane. Any Core or commit failure stores an
artifact-only quarantine and forbids retry/resend. Existing scheduled request
rows remain isolated from legacy dispatch discovery, the scheduled Graph Run
stays v1/seq-1, and no successor/wave/receipt dataflow is inferred. Default
output is metadata-only; `--include-result` explicitly reveals the validated
stored result. The one-shot lifecycle itself has no retry, resume, lease or
provider health check; successor planning/admission is a separate receipt-bound
command family described above.

For the legacy unscheduled chain, `forge graph-node-contract` remains the only
node selector: v1 always chooses
`plan.waves[0][0]` and freezes its exact Prompts, HTTPS destination/model,
token/byte/event/time/cost/result budgets, zero tools/workspace/dataflow, and
fail-closed retry policy. The caller cannot choose a node.

Both binaries accept the same byte-stable endpoint subset: lowercase canonical
DNS or IPv4 HTTPS, optional non-default port, and an unreserved path; ambiguous
or normalized URL spellings fail closed.

`group graph run contract admit` rejects malformed or noncanonical input before
opening SQLite, then revalidates the complete source and admits at most one
contract by exact seq/head compare-and-swap. The transaction appends event two
and changes only that Run to `awaiting_core_dispatch`; dispatch authority stays
false. Same-key replay preserves the original bytes and time. Default show/list
hides the contract, Prompts, task, member/project, endpoint/model, pricing
digest, key, and path. Control export and `--include-contract` reveal private
plaintext. This slice reads no credential, contacts no provider, invokes no
Agent, opens no workspace, uses no tool/network, produces no result, and writes
no Conversation/Prompt/memory.

`group graph run dispatch prepare` then reconstructs that admitted logical
request and calls only the existing pure Responses encoder. SQLite v11 stores
the exact compact request bytes, their domain-separated identities, and one
`node_dispatch_request_prepared` seq-3 event in the same immediate transaction
that moves the Run to `awaiting_dispatch_authorization`. Same-key replay returns
the original request, event, body, and time; a second key, stale seq/head, or
corrupt source fails closed. `dispatch show` fully revalidates the complete
source, contract, journal, and byte-for-byte codec result; `dispatch list` is
metadata-only. Default output hides Prompt/body/endpoint/model/pricing material,
while `show --include-request` explicitly reveals the exact private body.

Preparation is not dispatch. It accepts no consent flag, reads no credential,
constructs no provider or HTTP client, makes no network or workspace access,
uses no tool, produces no result, and writes no Conversation/Prompt/memory.
Dispatch authority remains false at this boundary; the separate, all-or-
quarantine single-node execution boundary is described below.

The effect-free release boundary now also has an exact pricing prerequisite and
a combined readiness diagnostic. Create the immutable operator assertion before
building the Node contract, pin its digest in that contract, and retain the
exact artifact for the later check:

```text
forge graph-node-pricing-snapshot --model MODEL \
  --input-usd-micros-per-token-unit N \
  --output-usd-micros-per-token-unit N \
  --max-input-tokens N > pricing.json
forge-runtime group graph run dispatch release-control export GRAPH_RUN_ID
forge graph-node-dispatch-authorize --control FILE|-
forge-runtime group graph run dispatch authorization verify GRAPH_RUN_ID \
  --authorization FILE|-
forge-runtime group graph run dispatch readiness verify GRAPH_RUN_ID \
  --authorization FILE|- --pricing pricing.json
```

Rust export fully reloads the v3 source, plan, manifest, three-event journal,
contract, exact prepared request and production codec bytes, then emits one
private canonical snapshot with no trailing LF. The snapshot contains Prompt,
task, project, endpoint, model, pricing and exact body plaintext; the explicit
export command is the disclosure boundary and `--json` deliberately does not
wrap its bytes. Go independently reconstructs the original v1 control and all
scheduler/request bindings before emitting a domain-separated,
content-addressed authorization. Rust verify rebuilds the release control from
current durable state and accepts only the one exact canonical authorization.
Both Rust commands require an existing private exact-v11/v12/v13/v14/v15/v16 Hub. Their dedicated
read-only open does not create or migrate state, change permissions, configure
WAL, or start a write transaction. It requires a persistent WAL `2/2` database
header; missing/legacy/corrupt state and any present SQLite WAL, SHM, or
rollback-journal sidecar fail closed.

The pricing artifact fixes `openai_responses` at
`https://api.openai.com/v1/responses`, the exact model and destination digest,
micro-USD rates per one million tokens, an operator-declared maximum input-token
count, and `ceil_each_token_component_v1`. Go and Rust independently compute
each input/output component with integer ceiling and checked addition. Readiness
accepts only exact canonical bytes whose declared maximum fits the frozen
authorization budget. This is a mathematical bound conditional on
operator-asserted rates and token ceiling: `vendor_attestation_present` is
false, and no live price, invoice, or billing guarantee is claimed.

Readiness reloads the same current v3 aggregate and exact request, verifies the
authorization, pricing bindings and registered destination, and returns only
redacted metadata plus explicit effect flags. It neither reads a credential nor
constructs the registered provider. The production provider factory separately
supports pure metadata resolution followed by construction from an explicit
header-safe credential. The transport also disables ambient proxy discovery;
no environment lookup or network request occurs during either construction
phase.

Authorization and readiness are still not dispatch. Neither is persisted,
and the scheduled sidecar remains unchanged,
the Run stays v3 `awaiting_dispatch_authorization`, and authority remains
false. Pricing/export/authorize/verify obtain no consent, read no credential, construct
no provider, claim no Project lane, access no network/workspace/tool, produce
no result, write nothing back, and do not advance the graph.

The only effectful Graph surface is deliberately one complete single-node
lifecycle:

```text
forge-runtime group graph run dispatch execute GRAPH_RUN_ID \
  --authorization authorization.json \
  --pricing pricing.json \
  --core-bin /absolute/path/to/forge \
  --core-bin-sha256 LOWERCASE_SHA256 \
  --confirm-off-machine
```

It rejects every Graph except one authored node, one wave containing that node,
and zero edges before credential access or mutation. After fresh consent it
reads only `OPENAI_API_KEY`, constructs the fixed no-proxy/no-redirect/no-retry
Responses adapter, and atomically claims both seq-3/head and the Hub-global
Project lane. On the approved service path, only the committing winner receives
a non-`Clone` authority for the exact persisted request body; trusted in-process
store adapters remain part of the TCB. The collector sends once, bounds time/events/
bytes/tokens, rejects tools and trailing data, requires true EOF for a known
result, and never acts on a retryable hint.

Result or uncertainty evidence binds claim, lane, authorization, request body,
pricing, observed usage/cost, output and no-retry flags. On Linux, the bridge
copies the operator-pinned Go Core bytes into a sealed executable memfd, verifies
the final anonymous bytes, and runs that descriptor; unsupported hosts fail
closed. Core revalidates the complete private v4 snapshot and returns a canonical
terminal receipt. One final transaction saves artifact and receipt, appends seq
5, terminalizes the Graph and releases the exact lane ownership. A hard crash,
Core failure or uncertain final commit leaves v4 `dispatch_unknown` plus the
active lane; reinvocation reports the existing quarantine before credential or
network access. There is no lease release, retry/resume, or separate public
claim/send/complete command. Protocol v1 does not execute multi-node Graphs.
For a hard-crash hot WAL, the re-entry-only reader verifies the exact v12/v13/v14/v15/v16 main
database and WAL/SHM identities, requires a complete valid sidecar pair, rejects
rollback journals, and leaves logical Hub content plus database/WAL bytes
unchanged; `SQLite` may update transient SHM read-lock bytes.
The claim, Result/Uncertainty artifact, bounded output or partial output, and
Core receipt remain local SQLite plaintext. Execution output is metadata-only
by default; `--include-result` explicitly reveals the fully validated stored
output with terminal-safe Human rendering. Fresh consent authorizes only this
one exact request: it grants no workspace/tool, Conversation/Prompt/memory/task
writeback, other-node, retry, or recovery capability. This is Hub-local
single-consumption and does not claim remote exactly-once delivery.
Collector cancellation uses an explicit application token. This CLI version
does not translate OS signals into that token, so abrupt termination follows
the hard-crash/quarantine semantics rather than a caught-cancellation artifact.

`group analysis prepare` is the next independent boundary. It fully validates
one frozen Group Run, pins the versioned analysis Prompt, destination, model,
and limits, and atomically stores one exact OpenAI Responses request with its
first journal event. The request has one user message containing the exact
frozen `context_json`, `tools: []`, `store: false`, and bounded streaming
output. Preparation is local: it does not read `OPENAI_API_KEY`, construct a
provider, inspect current Group history or project files, open a workspace, or
mutate a Conversation, Project Run, task, or memory.

`group analysis send` is a separate irreversible-effect phase. An analysis in
`awaiting_consent` requires `--confirm-off-machine`; only then does the command
read and locally validate the environment credential and verify the prepared
provider target. SQLite commits one exclusive dispatch claim before the claim
winner receives the exact stored request bytes. Concurrent or later senders
receive no bytes and never dispatch again.

The state becomes `dispatch_unknown` as soon as that claim commits. A crash,
timeout, cancellation, transport/protocol failure, missing terminal frame, or
result-commit failure cannot prove whether the provider accepted the request,
so this version never retries it automatically. A deliberate retry requires a
new prepared analysis and may duplicate disclosure and cost. Only a complete,
validated provider `completed` or `length` terminal with no completed or
partial tool call, followed by real transport EOF, can atomically add the final
result and completion event. Application and SQLite bind that result with the
same canonical JSON bytes; reopening the database revalidates the artifact.
A trailing frame or payload fails closed. This is one model-generated
analysis—not verified fact, multi-Agent discussion, tool-completed work, or
persistent Conversation memory.

Prepare/show/send output omits exact request/config/event bodies, frozen
excerpts, idempotency keys, credentials, provider context, and result text by
default. `--include-result` reveals only the validated final projection and
escapes terminal controls in human output. List is deliberately metadata-only.
The API key stays environment-only, but the Hub stores the dossier, request and
completed result in plaintext. `store: false` is a request setting, not a
provider privacy guarantee.

`group panel prepare` is a separate local assembly step. It accepts two through
eight unique, terminal-`completed` analyses from the same exact Group Run,
preserves their caller-supplied order, and atomically copies their validated
metadata and result artifacts into one canonical 8 MiB manifest. Same-key
replay returns the original panel identity and bytes; a changed analysis,
result, source, or order conflicts. A `length` result is not eligible.

Panel preparation and inspection do not read credentials, call a provider,
open a workspace, invoke tools, query newer Prompt history, or write a
Conversation, task, memory, or Project Run. Default output hides result text;
`--include-results` reveals only the copied projections after the Group Run,
source analyses, member rows, canonical manifest, and digests have all been
revalidated. This is a durable side-by-side assembly, not a discussion,
synthesis, consensus, factual verification, or tool-completed result.

`group synthesis prepare` creates a new, independently versioned boundary over
one exact panel. It fully revalidates the panel and source artifacts, uses the
canonical ordered panel manifest as its only user message, pins a moderator
Prompt and fixed `local_artifact`/no-writeback targets, and stores the exact
zero-tool, `store: false` Responses request locally. It does not read a
credential or send anything. Version 1 includes every copied analysis result
and panel/source metadata but deliberately omits the original frozen dossier
and excerpts.

`group synthesis send` requires a fresh `--confirm-off-machine`; consent used
for any source analysis does not carry forward. Credential, exact
endpoint/model, source and byte-for-byte request checks occur before SQLite
commits one exclusive dispatch claim. Only the claim winner receives the
persisted request bytes. The state becomes `dispatch_unknown` at claim, and
post-claim timeout, cancellation, transport/protocol/tool/local-limit, EOF or
result-store failures never trigger an automatic resend.

Only a validated zero-tool provider `completed` or `length` terminal followed
by real transport EOF can atomically persist a synthesis result. Default
prepare/send/show/list output hides the Prompt, copied panel results, exact
request, events, key, credential and result text; `--include-result` reveals
only the validated final projection. JSON and human output label it one
single-model panel synthesis—not discussion, consensus, factual verification,
workspace/tool work, or Conversation memory.

Use `--json` for a versioned, scriptable response. Without `--state-dir`, the
Hub uses `FORGE_RUNTIME_HOME`, the platform state directory, or the documented
per-user fallback. If a relative directory is named `group`, `prompt`, `run`,
`session`, `demo`, or `help`, select it as `./group` or with `-C` so it is not
ambiguous with a command.

The local Hub is not encrypted. Prompt/history bodies, frozen Group Run
snapshots, Group-Agent-Graph instructions/tasks, execution schedules,
scheduled-node contract candidates and exact provider-request sidecars,
Group-analysis request/result
bodies, copied panel manifests, panel-synthesis request/result bodies, local
paths, exact Graph Node Dispatch Request bodies, Project Run configuration,
model deltas, provider context, tool
arguments/results, and allowed file contents can all be stored in plaintext
SQLite and exposed by explicit queries such as `prompt list`, `group run show
--include-content`, `group graph show --include-spec`, `group analysis show
--include-result`, `group panel show --include-results`, `group synthesis show
--include-result`, `group graph run schedule show --include-schedule`,
`group graph run scheduled-contract show --include-contract`, `group graph run
scheduled-contract provider-request show --include-request`, `group graph run
dispatch show --include-request`, and `run show`. New or empty dedicated Unix state
directories are narrowed to the current user; populated shared directories are
rejected instead of chmodded. Direct Prompt arguments may be visible in
process listings and shell history, so use stdin (`-`) for sensitive input.
`prompt add` returns a body-free receipt, but this is not an encryption
boundary.

The Group-context, snapshot, execution-event, analysis-request, journal, and
result SHA-256 values are unkeyed local integrity identities, not
authentication against a same-user database rewrite. A validation receipt is
not a MAC, signature, remote-provider attestation, or proof that model output
is factual; its digests and aggregate statistics can correlate related
content, so it is not anonymized or safe to share by default.

Mutating commands accept `--idempotency-key KEY`. Reuse the same key and exact
payload for a retry after uncertain output; single-transaction local mutations
can generate a key when it is omitted. Group snapshot-validation execution and
live Project execution require an explicit key. Completed Run replays never
call the provider or tools again; they only reconcile the final assistant
Prompt. Incomplete or pending-tool Project Runs fail closed and are never
automatically resumed.

Each Run durably binds its provider/model, system Prompt, exact read allowlist,
and execution limits. Terminal assistant insertion is authorized by the
validated completed Run and its Run-to-Prompt association in one SQLite
transaction; it is not a caller-constructible Prompt convention.

SQLite opening retries the complete connection/PRAGMA/WAL/schema sequence on
`BUSY`/`LOCKED` with 10–100 ms capped exponential backoff under one 15-second deadline.
An in-flight SQLite attempt can finish its 250 ms busy timeout after that
deadline, but no further retry starts. Tests exercise 8×16 concurrent first
opens, a 2.3-second held lock, deadline exhaustion, and real `0600` DB/WAL/SHM files. This is
now also an append-only Run/event journal. It makes interrupted state visible;
it does not prove that replaying an interrupted tool effect is safe. Run
inspection reads its record, cursor, events, and bound Prompt from one SQLite
snapshot so a concurrent append cannot look like corruption.

The main SQLite catalog is exclusively Hub-owned. Every declared v0–v29 schema
is validated before migration DDL (v0 must be empty); the final migration step
then validates the exact v30 catalog, including the v27 governance semantic view,
the immutable Project Run direct-parent lineage table, and the v30 Conversation
change journal, plus all DDL, columns, keys, foreign keys, structural/index
contracts, and the absence of extra views/triggers/tables before the immediate
transaction commits.
Per-version exact DDL expectations are regenerated from the immutable migration
batches, while each independent structural contract is release-pinned; exact
DDL validators separately catch CHECK-only drift. v30 owns 46 tables, 42
explicit indexes and 109 implicit index signatures. Its structural-contract
SHA-256 is
`fdc63fbc80e97b208abd53e47a8802911ca0e283050a95fb393147a19e40b4e8`.
Unexpected state fails as corruption and is never auto-repaired.
Environmental SQLite failures remain unavailable. This detects schema drift
but is not a same-user tamper or TOCTOU boundary.

## Local governance journal and semantic view

The governance journal stores already-valid canonical `EvidenceRecord` and
`KnowledgeClaim` bytes plus a rebuildable structural head. `append` is the only
journal mutation; ordinary `show`, `list`, and `head` use the immutable,
sidecar-rejecting current-schema reader. The v1 declared-semantic read surface is:

```text
forge-runtime governance journal view KIND AGGREGATE_ID --as-of-unix-ms N
forge-runtime governance journal conflicts --as-of-unix-ms N [--limit N]
forge-runtime governance journal validation-jobs --as-of-unix-ms N [--due-only] [--limit N]
```

These commands always select the exact current structural tail; caller-supplied
`as_of_unix_ms` evaluates that tail and never selects history. They open an existing
exact-v28 database with live SQLite `mode=ro` plus `query_only` and use one Deferred
snapshot. They do not migrate or logically write Hub rows, but SQLite may coordinate
SHM locks or create/remove empty WAL/SHM sidecars; a fully read-only filesystem may
therefore return unavailable. Each inspected aggregate shares a 1,024-record/16-MiB
budget across complete history, transitive references, and complete owning batches;
multi-head scans additionally share 65,536 records/256 MiB/1,000,000 work units.
Crossing a bound cannot become a partial/empty result. Every result remains a
declared projection only: it does not establish truth, authority, a conflict winner,
a validation verdict, knowledge adoption, hard-gate satisfaction, or completion.

## Durable Project Run

Create a user Prompt first, then bind a Run to that exact Prompt:

```bash
# Offline deterministic execution (the safe default).
forge-runtime --idempotency-key run-local-1 -C . \
  run start SESSION_ID PROMPT_ID --read README.md

# Inspect durable evidence from another process.
forge-runtime run list SESSION_ID
forge-runtime run show RUN_ID
forge-runtime run explain RUN_ID

# Continue a safe incomplete Run or reconcile completed-terminal writeback.
forge-runtime -C . run resume RUN_ID

# Prepare a new independent Run from a validated terminal source.
forge-runtime --idempotency-key restart-1 -C . \
  run restart SOURCE_RUN_ID

# Create a root-input branch with immutable direct-parent lineage.
forge-runtime --idempotency-key branch-1 -C . \
  run branch PARENT_RUN_ID

# Query one Run's direct parent without returning content.
forge-runtime --json run lineage RUN_ID
```

`run list/show/explain/lineage` 使用 existing-current immutable SQLite reader：不会创建、迁移、
配置或写入 Hub，数据库缺失、schema 非当前版本或存在活动 sidecar 时会 fail closed。
`run explain` 是 journal-derived 解释视图：它按事件序列给出可复验的
evidence summary，返回已提交消息的 role/长度/hash、工具生命周期、显式 workspace
read scope 和 `run resume` 是否是安全的 bounded continuation。它不回显 Prompt、工具
输出或答案正文；之前的 Conversation history 没有在 Project Run v1 中快照绑定，认证的
Grant/Approval/PDP 也不在此记录中，因此这些边界会明确标为 open，而不是被推断为事实。
Provider 生成的 tool-call ID 也只显示长度与 SHA-256；已完成但尚未写入 Tool message 的
工具输出只显示指纹，纯拒绝调用会作为 `rejected` 生命周期项出现。人类输出折叠流式
`assistant_delta`，同时保留其计数，并显示消息/工具输出指纹、实际 read scope 和 terminal
outcome。provider-controlled 工具名只保留受信标签（当前为 `list_files`、`read_file`、
`search_text`、`edit_file`、`exec_command`）或 `unrecognized` 加长度/SHA-256，Human 输出对所有配置路径做
terminal-safe 转义。

`run resume` 对安全 incomplete prefix 继续执行；仅对 `RunOutcome::Completed` 的已完成终态
Run 执行 writeback-only recovery。该 completed 路径先验证 Project 绑定，再幂等
reconcile 已持久化 assistant answer 与 Conversation，并在
credential/provider/tool/history setup 前返回；它不调用 provider/tool，也不读取
workspace 内容。`RunOutcome::Failed`、`RunOutcome::Cancelled` 与
`RunOutcome::LimitExceeded` 终态仍拒绝 resume。
已提交 `turn_started` 但尚无 durable provider response 的 prefix 无法证明请求是否已经发出；
`run explain` 会保留显式 resume 命令但标记 `safe=false`，因为继续可能重复 provider egress
与费用，尽管它不会重放已开始的工具效果。completed terminal 则把同一命令明确标为安全、
幂等且仅用于 assistant writeback reconciliation。

`run restart` 将终态 source Run 绑定的 Project、Conversation、user Prompt 与完整 execution
configuration 物化为一个新的、可显式恢复的独立 Run。source Run 指纹与显式 idempotency
key 在专用域内稳定映射到同一 Run ID；换 source 复用 key 会冲突，精确重试只重放同一个
`run_started` seed。准备阶段只解析并校验所选 Project，不读取 credential 或 workspace 内容，
不调用 provider/tool/network，也不复制 source journal、answer 或 result。输出保持
content-free；新 seed 返回 `ready_to_resume`，晚到重试则返回目标 Run 的真实
`incomplete`/`pending_tool_effect`/`terminal` 状态。真正执行仍由调用者随后运行
`run resume NEW_RUN_ID`。restart 保持 independent rerun 语义，不创建 lineage。

`run branch` 只接受已完整验证的 terminal parent。Hub 在一个 immediate transaction 中
原子创建 child Run、immutable direct-parent lineage 和恰好一个 fresh
`run_started` seed。child 复用 parent 的 Project、Conversation、user Prompt 与 exact
execution configuration，但复制零 parent journal suffix、result、answer 或 tool events。
准备过程不读取 credential/workspace 内容，不构造 provider/tool/transport，也不
访问 network；真实执行只在调用者显式运行 `run resume CHILD_RUN_ID` 后开始。
lineage 固定为 `root_input`、source event seq 1，并持久化 source-event 与 lineage
SHA-256 绑定；context snapshot 与 workspace snapshot 均未绑定。`run lineage`
只返回 content-free direct-parent metadata，不展开祖先链或 Prompt/event 内容。任意
event-prefix branching 不在这个 root-input 切片内。

The Run loads at most 16 complete causal messages before the selected user
Prompt, with a strict 512 KiB history-content budget. A recovered Run answer is
ordered immediately after its bound user Prompt even when its durable
writeback happens later. The global record budget keeps complete newer causal
groups, then reserves the cutoff source and adds its newest answers that fit
(at most 15 when it is the only group), reporting truncation. Contradictory
Run/Prompt associations fail as corruption before limiting. History removes
orphaned assistant prefixes and appends the current Prompt exactly once. Only
lowercase `user` and `assistant` Prompt roles can enter model context; unknown,
system, and tool-shaped records fail closed.

Live OpenAI execution is opt-in:

```bash
# Supply OPENAI_API_KEY through your secret manager or environment first.
forge-runtime --idempotency-key run-live-1 -C . \
  run start SESSION_ID PROMPT_ID --live \
  --model gpt-5.6-sol --max-output-tokens 4096 \
  --allow-read src/lib.rs
```

`--live` is rejected without an explicit idempotency key and
`OPENAI_API_KEY`. The key is never accepted in argv and is not written to the
Hub or errors. Live mode exposes no tools and grants no workspace-read
capability by default. Each repeatable `--allow-read RELATIVE_FILE` grants one
exact file target; unlisted aliases and paths fail before a workspace read.

The provider accepts only HTTPS `https://api.openai.com/v1/responses`, disables
redirects and implicit HTTP retries, validates `text/event-stream`, bounds the
entire response/frame/buffer/pending-call state, and uses explicit timeouts.
Requests use `store: false`. Between tool turns they preserve and replay the
complete validated Responses output-item sequence—including encrypted
reasoning, function-call identity/status, and assistant message phase—without
duplicating the runtime's Assistant projection. Unsupported items, fields, or
projection mismatches fail closed. Streamed message/function identities must
match the terminal output. `commentary` is retained in raw provider context
but excluded from the final Assistant projection; explicit `final_answer` and
legacy null/omitted phases remain live-streamed. Only a
`max_output_tokens` incomplete reason becomes a normal model-output limit.
Content filtering, unknown reasons, contradictory statuses, and incomplete
tool calls fail closed; no incomplete response can execute a tool. A later
terminal failure cannot retract text already streamed to an observer, but it
prevents Assistant commit and tool execution. `--max-output-tokens` is per
model turn; a Run also has fixed turn, tool-call, model-byte, and model-event limits.
Prompt/history and explicitly allowed file/tool output sent to a live provider
leave the machine; `store: false` is not a substitute for your organization’s
data-handling policy.

## Deterministic Agent demo

```bash
cargo run -p forge-runtime-cli -- \
  -C .. demo --read README.md "Inspect README.md"
```

Demo standard output is LF-delimited runtime JSON. Standard error is reserved
for diagnostics. The demo remains separate from the Hub and does not silently
persist its Prompt.

## Verify

```bash
cargo fmt --all --check
cargo test --workspace --all-targets --all-features --offline
cargo clippy --workspace --all-targets --all-features --offline -- -D warnings
cargo check --workspace --all-targets --all-features --offline
cargo build --workspace --all-targets --all-features --offline
```

The repository-local `rust-toolchain.toml` and CI both pin Rust 1.93.0; CI
fetches versions recorded in `Cargo.lock` and runs the quality commands without
network access. `rusqlite` is pinned to the
Rust-1.93-compatible 0.39 line.

Architecture:

- [Agent Runtime ADR](../docs/adr/0006-pi-inspired-agent-runtime-boundary.md)
- [Conversation Hub ADR](../docs/adr/0007-local-first-conversation-hub.md)
- [Durable Project Run ADR](../docs/adr/0008-durable-project-run-and-responses-provider.md)
- [Prepared Group Run ADR](../docs/adr/0009-durable-prepared-group-run-snapshot.md)
- [Local Group execution receipt ADR](../docs/adr/0010-local-group-execution-receipt.md)
- [Two-phase Group model analysis ADR](../docs/adr/0011-two-phase-group-model-analysis.md)
- [Strict Hub schema ownership ADR](../docs/adr/0012-strict-hub-schema-ownership.md)
- [Durable local Group analysis panel ADR](../docs/adr/0013-durable-local-group-analysis-panel.md)
- [Two-phase Group panel synthesis ADR](../docs/adr/0015-two-phase-group-panel-synthesis.md)
- [Durable local Group Agent Graph ADR](../docs/adr/0017-durable-group-agent-graph.md)
- [Core-owned Group Agent Graph Run plan ADR](../docs/adr/0018-core-owned-group-agent-graph-run-plan.md)
- [Core-owned first-node execution contract ADR](../docs/adr/0019-core-owned-first-node-execution-contract.md)
- [Core-owned Node Dispatch Request preparation ADR](../docs/adr/0021-core-owned-node-dispatch-request-preparation.md)
- [Effect-free Node Dispatch release authorization ADR](../docs/adr/0022-effect-free-node-dispatch-release-authorization.md)
- [Effect-free registered destination and pricing readiness ADR](../docs/adr/0023-effect-free-node-dispatch-readiness.md)
- [Single-node Dispatch terminal lifecycle ADR](../docs/adr/0024-single-node-dispatch-terminal-lifecycle.md)
- [Passive multi-node execution schedule ADR](../docs/adr/0025-passive-multi-node-execution-schedule.md)
- [Passive schedule-bound initial-node contract candidate ADR](../docs/adr/0026-passive-schedule-bound-initial-node-contract.md)
- [Passive scheduled-node provider request ADR](../docs/adr/0027-passive-scheduled-node-provider-request.md)
- [Scheduled Graph progress/Core reconcile ADR (Proposed)](../docs/adr/ADR-0096-scheduled-graph-progress-reconcile-v1.md)
- [Scheduled Graph progress/Core reconcile design](../docs/design/scheduled-graph-progress-reconcile-v1.md)
- [Hub local-foundation design](../docs/design/conversation-hub-phase1.md)
- [Durable Run journal design](../docs/design/run-journal-phase1.md)
- [Project Run root-input branch v1 design](../docs/design/run-root-input-branch.md)
- [Project Run root-input branch v1 ADR](../docs/adr/ADR-0095-project-run-root-input-branch-v1.md)
