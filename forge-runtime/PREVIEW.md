# Standalone developer preview

The local Rust Dev Agent and Conversation Hub can be distributed as one
`forge-runtime` executable. The preview package also contains its source/build
manifest, dependency inspection, offline smoke report, and SHA-256 checksums.
Packaging does not grant formal repository acceptance or publish a release.

The intended audience is developers using a trusted local Linux workstation.
The preview covers local project inspection, explicit edits and verification,
durable sessions, and inspectable Runs with explicit recovery. Remote Prompt
submission does not automatically start execution. Real-provider task quality,
additional platforms, distribution licensing and a public stable release remain
separate release requirements.

## Use a package

Extract the archive, enter its directory, and verify its contents:

```sh
sha256sum -c SHA256SUMS
./forge-runtime --version
./forge-runtime --json --version
./forge-runtime --help
```

`--version` (also `-V`) prints `forge-runtime VERSION`. The JSON form returns
`{"name":"forge-runtime","version":"VERSION"}`. Version queries do not open or
create a Hub, select a workspace, or contact a provider. The version is the
Cargo package version; use `manifest.json` for the source revision and fingerprint.

This package targets Linux x86_64 with glibc. The required glibc symbol version
and direct shared libraries are recorded in `manifest.json`; the host's library
resolution is in `dependencies.txt`. In particular, Linux builds currently link
to D-Bus. This is a dynamically linked binary and does not support Alpine/musl.
The package is tested on the build host; no cross-distribution claim is made.

The executable needs no Rust, Go, Node, or Python installation for local Hub
and Agent operations. SQLite is compiled in. Project-specific tools are still
needed when asking the Agent to run that project's tests or build.

Use an existing project directory and an explicit local state directory:

```sh
./forge-runtime --state-dir ./forge-state -C /path/to/project session new --title trial
./forge-runtime --state-dir ./forge-state -C /path/to/project session list
```

To observe a task, start `tui`, press 2, select the Run and press `f`.
Press Esc to return to history. You can also start a second process.
Use the session and Run identifiers returned by the first two commands.

```sh
./forge-runtime --state-dir ./forge-state -C /path/to/project runtime sessions
./forge-runtime --state-dir ./forge-state -C /path/to/project runtime runs SESSION_ID
./forge-runtime --state-dir ./forge-state -C /path/to/project runtime events SESSION_ID RUN_ID --follow
```

These read-only queries return JSON Lines. Keep `data.next_cursor` after
each processed event page. Add `--cursor TOKEN` to continue from that
point. A terminal Run can still have more pages. Read until `has_more`
is false. Stop following with Ctrl+C. No key is needed to observe.
Only local project sessions without account ownership are visible.
For a persistent client, run `runtime serve` with the same state and project
options. Write one request per line to its stdin and read one reply per line.

```json
{"v":1,"id":"list","method":"sessions","limit":10}
```

### Project task center

Use the same state directory and project for all commands. Replace
`SESSION_ID` with an existing local session ID. This offline example
requires a project containing `README.md`.

```sh
printf '%s' 'Read the README' | ./forge-runtime --state-dir ./forge-state -C /path/to/project runtime submit SESSION_ID --key read-1 --read README.md -
./forge-runtime --state-dir ./forge-state -C /path/to/project runtime tasks
./forge-runtime --state-dir ./forge-state -C /path/to/project runtime result SESSION_ID RUN_ID
```

Use `data.run_id` from the receipt. Keep the same key and exact stdin
bytes when retrying. Each task page scans up to 20 entries by default.
For `--status nonterminal` even an empty page can have a `next_cursor`.
Open `tui` and press `4` to browse. Use `h` and `l` for pages, `g` to
refresh and `f` to follow. On Control tasks use Enter for a completed
answer or `c` then `y` to request cancellation.

```sh
./forge-runtime --state-dir ./forge-state -C /path/to/project runtime cancel SESSION_ID RUN_ID --confirm
./forge-runtime --state-dir ./forge-state -C /path/to/project runtime resume SESSION_ID RUN_ID --after-sequence N --confirm
```

These are separate actions. Cancelled tasks are terminal. Resume only a
known interrupted Run with its exact latest sequence. Use the original
`--model MODEL` for an Agent Run. A new provider request can incur costs.

### Start a task from a local client

Use a trusted local project containing `README.md`. In control mode the
service accepts one JSON object per line. This example needs no model.

```sh
./forge-runtime --state-dir ./forge-state -C /path/to/project runtime serve --control
```

Send the first line and substitute its `data.conversation_id` in the second.
After the second reply, save `data.run_id` and close stdin. Restart the
same command, fill in both IDs and send the third line.

```jsonl
{"v":1,"id":"1","method":"create_session","title":"First task","key":"session-1"}
{"v":1,"id":"2","method":"submit","conversation_id":"SESSION_ID","key":"task-1","prompt":"Read the README","read_path":"README.md"}
{"v":1,"id":"3","method":"result","conversation_id":"SESSION_ID","run_id":"RUN_ID"}
```

Wait for `completed` and read `data.answer`. You can use `runtime events
SESSION_ID RUN_ID --follow` to wait for progress. Repeat the original
submission with the same key to recover a lost receipt. Use a new key
for a new task. Only one Run executes per Hub. A `cancel` request uses
the same fields as `result`. Cancellation is cooperative. Check the final
status. An interrupted task requires explicit `resume` with the last
`latest_sequence` as `after_sequence`. Pending tools cannot be replayed.

Keep these pipes private. A control client can read project files and
completed answers. Adding `--model MODEL` to the service permits read-only
Agent calls and possible charges. Omit `read_path` for that profile.

### Run an Agent from the CLI

For model-backed tasks, set `OPENAI_API_KEY` in the environment and replace
`MODEL` with a model supported by your provider. `OPENAI_BASE_URL` may point to
a compatible Responses `/v1` endpoint; a nonempty API key is still required.

```sh
# Inspect with read-only file tools.
./forge-runtime --state-dir ./forge-state -C /path/to/project \
  agent --model MODEL "Read the project and explain its structure"

# Enable workspace edits and same-user local command execution.
./forge-runtime --state-dir ./forge-state -C /path/to/project \
  agent --model MODEL --dev "Fix the problem and run relevant checks"
```

`--dev` has no OS sandbox. Use a clean commit or disposable worktree. Prompt,
selected file content, model output, and tool results are logged locally in
plaintext and may be sent to the configured provider. Long-lived Hub state has
no automatic retention quota. Remote commands require separate services and
authentication; advanced Graph operations may require a matching Go Core binary.

An EXECUTE-assembled server can expose owner-scoped execution-consent admission.
Use `remote execution-consent preview CONVERSATION_ID` first, then pass its exact
Project/profile/digest anchors to `--idempotency-key KEY remote execution-consent
grant CONVERSATION_ID ... --expires-at-ms MS --confirm-execution-profile`.
Revoke with `--idempotency-key KEY remote execution-consent revoke GRANT_ID`.
Grant and revoke send at most one write and never retry automatically; retry an
uncertain write manually with the same 1..128-byte key. A replay receipt is
historical and does not prove current consent. The commands create no Run, lease,
device action, or Runner contact. Ordinary OFF/OBSERVE assembly returns `404` for
the consent GET, POST, and DELETE routes.

The interactive path keeps the key process-local and requires a retained
preview for the selected Conversation:

```text
./forge-runtime remote tui
open CONVERSATION_ID
execution-consent-preview
execution-consent-grant --expires-at-ms MS --confirm-execution-profile
retry
execution-consent-revoke GRANT_ID
retry
```

Grant and revoke send once and never retry automatically. On an uncertain
result, explicit `retry` reuses the same path, idempotency key, and body; replay
output is historical. EOF, oversized input, and explicit discard emit recovery
anchors without credentials, Prompt text, or request bodies. This path creates
no Run, lease, device action, dispatch, or Runner contact. Web/App/Mobile
consent mutation remains outside this preview.

### Local terminal workspace

Run in a Unix terminal at least 64 columns wide and 16 lines high. Keep
the state directory outside the project. Browsing needs no provider key.

```sh
./forge-runtime --state-dir ./forge-state -C "$PROJECT" tui
./forge-runtime --state-dir ./forge-state -C "$PROJECT" tui --dev --model MODEL
```

Press `1` for sessions, `2` for runs, `3` for reviews, `4` for tasks,
`5` for patch approvals or `6` for commands. Use `n` for a new
session and `i` for a read-only question. With `--dev`, `e` starts an edit in
a separate private Git copy. Add `--accept` to check each new edit there.
Press Enter on a checkpoint to inspect the patch, then `a` to apply, `u` to
undo or `d` to discard. Only `y` confirms. An incomplete preview disables
these actions. Use `?` for help and `q` to exit.

Use Ctrl+C to stop an active Agent. In Runs or a linked review journal
(`v`), `r` asks to resume an incomplete run. Match the original provider
URL and model. A cancelled or otherwise terminal run cannot be resumed.
Review the same-user, plaintext and provider disclosures above before
sending any prompt.

### Approve each command

On Unix, start `agent --dev --approve-commands "Run the focused tests"`.
Choose a private state directory outside the project. In a second terminal
open `tui --dev` with the same state and project. Press `6`, then `g` to
refresh. Press Enter to inspect every argument, workspace, cwd and timeout.
Press `a` to approve or `x` to reject, then `y` to confirm. The waiting Agent
consumes each decision once. Rejection and expiry allow it to continue.

Use `approvals commands`, then `approvals command ID` for the full preview.
Use `approvals approve ID --confirm SHA` or `approvals reject ID --confirm SHA`.
Wait time defaults to five minutes per invocation. File edits remain enabled.
Approved programs retain your permissions. Keep the dedicated operator pipe
`runtime serve --commands` private. With `--review`, select the original
project to approve during the initial launch. Omit `--accept`.

### Request a local patch approval

On Unix, inspect a nonempty pending diff under `3` in `tui --dev`. Press
`p`, then `y` to seal it. On the same machine another terminal using the
same state directory and Git root can press `5`, then Enter to inspect the
exact proposal. With `--dev`, press `a` to approve and apply immediately or
`x` to reject, then `y` to confirm. Later edits to the private copy stay out
of the approved patch. Use `3` to undo a successful application.

```sh
./forge-runtime --state-dir ./forge-state -C "$PROJECT" approvals list
./forge-runtime --state-dir ./forge-state -C "$PROJECT" approvals show "$ID" --patch
./forge-runtime --state-dir ./forge-state -C "$PROJECT" approvals list --all
```

Use `approvals request`, `approvals approve` or `approvals reject` with
`"$ID" --confirm "$SHA"` after checking the digest and contents. The separate
`runtime serve --approvals` operator pipe can read patches and modify the
original worktree. Keep it private. Local approval applies to this patch
only. It provides no user authentication or process sandbox.

### Review a local Git change

Keep the state directory private and outside your trusted Git root. With
Git on PATH, put `--dev --review` before the prompt. The Agent gets a fresh
session and a private Git copy including uncommitted edits. Ignored untracked
files, history and remotes stay behind. Use `changes start` instead of the
Agent to create a copy without a model call.

```sh
./forge-runtime --state-dir ./forge-state -C "$PROJECT" agent --model MODEL \
  --dev --review "Fix the failing test"
# Set ID to the checkpoint_id printed above or listed by changes list.
./forge-runtime --state-dir ./forge-state -C "$PROJECT" changes show "$ID" --patch
# Set SHA to the patch_sha256 printed with the reviewed diff.
./forge-runtime --state-dir ./forge-state -C "$PROJECT" changes apply "$ID" --confirm "$SHA"
```

Use `discard` in place of `apply` to archive a pending proposal, or `undo`
to reverse an applied patch. Both require the ID and digest. These decisions
leave the original index untouched. Do not edit concurrently. If interrupted
in `applying` or `undoing`, inspect the saved diff and original files manually.
The CLI blocks automatic retries for an uncertain write.

For a project with a trusted `harness/acceptance.mjs` and Node, add
`--accept` before the prompt to check the copy. Inspect `acceptance` in
`changes show`. A pass applies to the observed copy only. Applying a patch
always requires an explicit decision. Checkpoints retain plaintext source
under local state separately from Hub backups. Same-user commands still
have access outside the copy. This preview supports regular single-link
files with UTF-8 names and patches up to 8 MiB.

### Back up before upgrading

Pause Hub writers. Before the first ordinary command from the new package,
use **that package's binary** to back up the existing state directory. Keep the
old binary for recovery. Verify that help lists the full two-word command.

```sh
./forge-runtime --help
./forge-runtime --state-dir ./forge-state --json backup create
```

Use both words. Older releases can interpret a lone `backup` as a project path.
On success, `backup_file` names a new file under `backups/` relative to the
state directory. Save its `sha256`, `size_bytes` and `schema_version` with the
snapshot. Check the digest after copying it to protected storage. The file
contains plaintext Hub data. Workspace files and OS keyring entries are excluded.

The command accepts existing private WAL Hubs with a recognized schema (v1–v36).
It never initializes or migrates the source. It uses SQLite's backup API,
including committed data in a valid WAL/SHM pair, then checks the standalone
copy's schema, integrity and foreign keys before publishing it without overwrite.
Missing or inconsistent sidecars can block the backup. Preserve them and stop
the upgrade on failure. The checks cannot establish journal compatibility or
recover missing commits from a damaged WAL. A crash can leave a private
`.hub-backup-*` staging directory. Rely on a successful receipt and a checked
copy for recovery.

Successful Agent read tools (`list_files`, `search_text`, `read_file`, including
allowlisted reads), `edit_file`, and `exec_command` now write content-free Evidence v2. It binds
the complete local Attempt/target descriptor and invocation/journal identities to
the environment observation and rendered-output SHA-256, byte count and truncation
flag. Only the Evidence excludes raw paths, arguments, output, workspace content,
environment values and credentials. Under the existing journal contract, the
surrounding Hub still stores raw tool arguments (including paths, programs and
argv) and raw tool output/results. Errors and cancellation produce no evidence.
WorkspaceEdit evidence covers only the existing local `edit_file` create/replace
success path; the rest of the Local ABI, remote execution and OS sandboxing remain
outside this slice.

The new binary reads legacy Evidence v1 and historical events without evidence,
including successful `edit_file` events. Older preview binaries, including
`d28fd85fb2dc` and `d5044380c6e5`, reject WorkspaceEdit-v2 and other v2 journal
records even without a SQLite schema migration. Retain the old compatible package with that
snapshot, and retain the matching new package with post-upgrade v2 data.
Automatic schema-migration backups do not protect wire changes without a
migration. Restoring the pre-upgrade snapshot with its old package restores only
that snapshot and excludes later data; it does not downgrade v2 records.

### Request a JSON answer

On Unix, save this complete schema body as
`/path/to/project/result-schema.json`:

```json
{
  "type": "object",
  "properties": {"answer": {"type": "string"}},
  "required": ["answer"],
  "additionalProperties": false
}
```

```sh
./forge-runtime --state-dir ./forge-state --json -C /path/to/project \
  agent --model MODEL --response-schema result-schema.json "Inspect the project."
```

`--json` still emits JSONL events; `--response-schema` constrains the final answer.
Relative paths use `-C`. The schema must be a regular file, at most 16 KiB;
symlinks and FIFOs are rejected. Its root must be an object. Supported types are
`object`, `array`, `string`, `number`, `boolean` and `null`; every object lists all
property names in `required` and uses `additionalProperties: false`, and arrays
require `items`. Other types and keywords, including `integer`, `enum`, annotations
and `$ref`, are rejected.
Schema shapes are bounded to depth 8, 128 schema nodes and 64 properties per
object. Answers are bounded to 64 KiB, depth 8, 4,096 JSON value nodes, 64 fields
per object and 256 items per array. Invalid JSON, duplicate keys, fences or schema
mismatches fail without answer repair or automatic retry. Tool effects are not
rolled back; `--dev` permissions stay unchanged.

The schema is sent on every provider request and stored in the plaintext Hub.
Resume uses its persisted copy. The new `open_ai_agent_json_schema` provider kind
is rejected by older binaries; this feature makes no physical database migration.
Provider/model compatibility still needs separate verification.

## Build from source

Build prerequisites are Python 3.10+, Git, the pinned Rust toolchain, a native C
toolchain, pkg-config, D-Bus development headers, GNU binutils (`strip`,
`readelf`), and `ldd`. On a compatible Debian/Ubuntu build host, the native
packages include `build-essential pkg-config libdbus-1-dev binutils`.

From the repository root, populate the locked dependency cache once, then build:

```sh
(cd forge-runtime && cargo fetch --locked)
python3 scripts/package_forge_runtime.py
# Optional separate output directory:
python3 scripts/package_forge_runtime.py --output /path/to/packages
```

The packager always builds the locked Linux x86_64 release target offline,
strips a copy, checks the self-reported version and shared libraries, and runs
the standalone smoke suite before writing the final archive and checksum.
It preserves existing packages and fails if an output name already exists.
Use another output directory to package the same source again.

The filename includes a fingerprint of the selected tracked and non-ignored
untracked source files. The manifest records the Git revision and dirty paths.
Source observations before and after validation must match; this is not an
atomic source freeze or a hermetic/reproducible-build attestation. Toolchains,
system libraries, ignored files, and environment are not covered by that source
fingerprint. Build timestamps mean repeat packages need not have identical bytes.

The generated directory contains:

- `forge-runtime`: the stripped executable, which can be copied alone.
- `README.md`, `manifest.json`, `dependencies.txt`, and `build.log`.
- `license-inventory.json` and `THIRD_PARTY_NOTICES.txt`: selected Cargo package
  declarations and collected source notices, with file hashes and explicit limits.
- `forge_runtime_model_validation.py` and its two sibling helper modules:
  optional Python tooling for explicit model task verification.
- `smoke.py`, `forge_runtime_release_evidence.py`, and `smoke-report.json`:
  optional test driver, its closed Evidence v2 profiles, and observed results.
- `SHA256SUMS`: checksums of all other package files.

The sibling `.tar.gz.sha256` verifies the archive itself. The package is unsigned;
checksums detect byte changes but do not establish publisher identity.

License materials are collected offline from the CLI's normal/build dependency
graph for the package target, including build tools and procedural macros.
They preserve declared license expressions and matching source notice files;
an identified SQLite source-header notice is included with its byte range and
source hash. This is a source-material inventory, not an exact list of linked
code or a determination that redistribution requirements have been satisfied.
Native source headers outside the explicit excerpt and system libraries need
separate review; `dependencies.txt` identifies dynamic library dependencies.
No project license is selected by the packager. Missing local license
declarations and distribution clearance stay unresolved in the inventory.

## Prepare model task verification

The optional Python 3.10+ verifier uses the packaged executable and a disposable
two-file workspace. Its default command only hashes the binary and writes a
`not_executed` report; it starts no Agent or provider request and needs no key:

```sh
python3 -B forge_runtime_model_validation.py ./forge-runtime ./model-plan.json \
  --model MODEL --endpoint https://YOUR_PROVIDER/v1
```

The optional `--json-schema-output` flag prepares the same two-file scenario
with the native `--response-schema` answer mode. Preparation still starts no
Runtime or provider request:

```sh
python3 -B forge_runtime_model_validation.py ./forge-runtime ./schema-model-plan.json \
  --model MODEL --endpoint https://YOUR_PROVIDER/v1 --json-schema-output
```

To execute the read-only scenario, configure `OPENAI_API_KEY` in your environment,
copy the binary SHA-256 from the manifest or preparation report, and choose a new
report filename. Both execution flags and the exact binary pin are required:

```sh
python3 -B forge_runtime_model_validation.py ./forge-runtime ./model-check.json \
  --model MODEL --endpoint https://YOUR_PROVIDER/v1 \
  --binary-sha256 BINARY_SHA256 --execute --acknowledge-provider-cost
```

Include `--json-schema-output` in the execution command to test that mode;
omitting it retains the original answer mode and strict answer checks.

Execution may incur provider charges even when verification fails. The fixed
bounds are four turns, eight tool calls, 512 output tokens per turn, 180 seconds
for the Agent and 30 seconds for the durable inspection. These are not a hard
currency or input-token cap. The tool runs no edit or process tools, performs no
automatic retry/resume, and uses no existing Hub or project. Its temporary binary,
workspace and plaintext Hub are removed on completion and handled failures.
Abrupt termination can leave private temporary state and a non-success report;
this does not provide OS isolation or guaranteed secure erasure.

Verification requires successful reads of both generated files, the expected
structured answer, and an independently inspected durable journal matching the
emitted events and read-only configuration. Public reports contain digests,
counts and fixed failure codes, without raw output, the endpoint or credentials.
Token usage and actual cost remain unknown because this CLI does not persist
those totals. A passing report describes one observed task through the chosen
endpoint; it does not authenticate model identity, establish release readiness or
modify the package manifest's `real_model_validated` field. Existing reports are
preserved; use a new destination for every attempt.

## Validate a package

The packaged smoke script is optional and uses Python only as a test driver:

```sh
python3 smoke.py ./forge-runtime /tmp/forge-runtime-smoke-report.json
```

It copies the binary alone outside the checkout, runs with an empty PATH and
temporary state/workspace directories, and checks version/help output, durable
sessions and deterministic runs, idempotent replay, missing credentials, and
Agent read/edit/execute loops against loopback Responses fixtures. The execution
fixture must return exit code zero. No real model or paid request is made.
Successful read, edit and process results must contain strict Evidence v2 matching
the Run, invocation, branch-specific local target/environment/effect and exact
rendered-output digest; missing, legacy or cross-branch evidence cannot pass this
new-package check.
This validates runtime plumbing, not real-model quality or remote deployment.
The fixture also runs `backup create` after the other commands have exited,
verifies the receipt, permissions, size and SHA-256, copies the snapshot into a
separate state directory, checks database integrity and references,
and compares the restored sessions and complete Run journal through the binary.
This is a local completed-Run restore check, not a production disaster-recovery
or interrupted-effect recovery certification.

The packager does not run full repository acceptance. Before a stable public
release, complete that acceptance, platform compatibility checks, and review
the distribution license and collected third-party materials. This tooling does not infer or add a
project license, signing identity, deployment approval, or external publication.
