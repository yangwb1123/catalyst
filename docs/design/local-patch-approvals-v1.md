# Local patch approvals v1

Use the approval inbox to pass a specific Git patch between trusted clients
on one Unix machine. Both clients need the same private state directory,
the same original Git root and Git on PATH. Keep state outside the project.
All local clients run as the same user. Anyone with access to the approval
pipe can inspect source changes and apply patches.

## Try a handoff without a provider

Run the following Python 3 example with `forge-runtime` on PATH. It creates
a disposable project, checks one known text change, submits it with the CLI
and approves it from a second process. It then verifies undo. Only the
temporary fixture uses an automated decision.

```python
import hashlib
import json
import os
from pathlib import Path
import subprocess
import tempfile

with tempfile.TemporaryDirectory() as folder:
    project = Path(folder) / "project"
    project.mkdir()
    state = Path(folder) / "state"
    env = {"PATH": os.environ["PATH"], "HOME": folder, "GIT_CONFIG_NOSYSTEM": "1"}
    (project / "note.txt").write_text("before\n")
    for args in [["init", "-q", "--template="], ["add", "note.txt"]]:
        subprocess.run(["git", *args], cwd=project, env=env, check=True)
    base = ["forge-runtime", "--state-dir", state, "-C", project]

    def cli(*words):
        return json.loads(subprocess.check_output([*base, "--json", *words], env=env))

    copy = cli("changes", "start")
    item = copy["checkpoint_id"]
    note = Path(copy["workspace"]) / "note.txt"
    note.write_text("reviewed\n")
    preview = cli("changes", "show", item, "--patch")
    digest = preview["patch_sha256"]
    assert hashlib.sha256(preview["patch"].encode()).hexdigest() == digest
    assert preview["patch"].endswith("-before\n+reviewed\n")
    confirm = [item, "--confirm", digest]
    cli("approvals", "request", *confirm)
    note.write_text("later edit\n")
    sealed = cli("approvals", "show", item, "--patch")
    assert sealed["patch"] == preview["patch"]
    assert (project / "note.txt").read_text() == "before\n"

    request = dict(v=1, id="demo", method="approve", checkpoint_id=item,
                   patch_sha256=digest, confirm=True)
    reply = json.loads(subprocess.check_output(
        [*base, "runtime", "serve", "--approvals"], env=env, text=True,
        input=json.dumps(request) + "\n", timeout=30))
    assert reply["ok"] and reply["data"]["status"] == "applied"
    assert (project / "note.txt").read_text() == "reviewed\n"
    assert cli("approvals", "approve", *confirm)["replayed"] is True
    cli("changes", "undo", *confirm)
    assert (project / "note.txt").read_text() == "before\n"
    print(cli("approvals", "list", "--all")["checkpoints"][0]["status"])
```

## Operator workflow

Use `forge-runtime --state-dir "$STATE" -C "$PROJECT"` before each command.
Only confirm a patch after inspecting its contents and checking the full
checkpoint ID and SHA-256. Treat candidate text and paths as untrusted.

| Operation | CLI | Terminal |
| --- | --- | --- |
| Inspect a pending copy | `changes show ID --patch` | Press `3` and Enter |
| Seal a nonempty patch | `approvals request ID --confirm SHA` | Press `p` then `y` on the pending diff |
| Find requests | `approvals list` | Press `5` and `g` |
| Inspect the sealed patch | `approvals show ID --patch` | Select a request and press Enter |
| Approve **and apply now** | `approvals approve ID --confirm SHA` | Press `a` then `y` |
| Reject without editing the project | `approvals reject ID --confirm SHA` | Press `x` then `y` |
| Inspect past decisions | `approvals list --all` | Use the CLI for decision history |
| Undo after successful application | `changes undo ID --confirm SHA` | Open the applied review under `3` and press `u` then `y` |

Start `tui --dev` to enable mutations. The terminal resolves the project
directory at launch. Restart it to choose a new target after changing a
directory alias. A partial, binary or non-UTF-8 preview blocks terminal
decisions. The terminal and human-readable CLI escape literal backslashes,
control characters and trailing spaces in changed lines. Use `--json` on CLI
commands for exact patch bytes. Decode `patch_base64` when supplied. Check the acceptance result
separately. A local operator can choose to apply an untested patch.

## Project and retry semantics

* A request changes `pending` to `awaiting_approval` and freezes the pair of
  snapshots. Changes in the private work directory after that point are
  excluded. The original worktree and Git index remain untouched.
* While a request is open, ordinary `changes apply` and `changes discard`
  cannot settle it. Approval checks the project identity, fingerprint,
  file layout, sealed pair and digest before applying. Original project drift
  blocks the write. Reject the obsolete proposal and start a new review.
* Repeating a matching request while waiting or the same completed
  decision while `applied` or `rejected` returns `replayed: true` without
  reapplying. An opposite decision or another digest fails. After undo,
  history shows `decision: "approved"` and `status: "undone"`. Use a fresh
  checkpoint for further changes.
* If a client disconnects, check `approvals show ID` first. `applying` and
  `undoing` require manual reconciliation. Inspect the original worktree,
  index and sealed patch. A multi-file operation can stop after a partial
  write. Automatic retries of uncertain effects are blocked.
* Listings inspect up to 1,024 checkpoint directories and order the observed
  requests by request time, then ID, newest first. Check `truncated`.
  Busy or unreadable checkpoints may appear as placeholders with unknown
  request status. Retry later or inspect a known ID directly. Each
  checkpoint is read under its own lock, so the listing can change.
* Records and snapshots are plaintext under `checkpoints-v1` and are
  separate from Hub backups. Advisory locks coordinate cooperating local
  processes. Avoid concurrent manual edits. The inbox does not authenticate
  reviewers, sandbox local tools or grant permission to run shell commands.

## Dedicated JSON Lines pipe

Start `forge-runtime --state-dir "$STATE" -C "$PROJECT" runtime serve --approvals`.
Use a private local pipe with one UTF-8 object per line. The observer and
`--control` services refuse these methods. The approval service accepts
only the following methods. Every request needs `v: 1` and a correlation
`id` using the [observation format](local-runtime-observation-v1.md).

| Method | Additional fields |
| --- | --- |
| `approvals` | Optional boolean `all` for past decisions |
| `approval` | `checkpoint_id` and optional boolean `patch` |
| `request_approval` | `checkpoint_id`, `patch_sha256`, `confirm: true` |
| `approve` | `checkpoint_id`, `patch_sha256`, `confirm: true` |
| `reject` | `checkpoint_id`, `patch_sha256`, `confirm: true` |

```jsonl
{"v":1,"id":"queue","method":"approvals"}
{"v":1,"id":"history","method":"approvals","all":true}
```

Success returns `v`, `id`, `ok: true`, `method` and the CLI JSON value
under `data`. Failure returns `v`, `id` (possibly null), `ok: false` and a
stable `error` code. Inspect each reply independently of the process exit
status. No Hub registration is needed. The pipe pins the project chosen
at startup. Start a fresh service after replacing it.

The request limit is 16 KiB and the reply limit is 128 KiB including LF.
For `result_too_large` on a listing or patch use the CLI. A decision reply
contains compact metadata and a replay flag. It excludes file paths and
patch content. Never expose this pipe to model output or a remote peer.
