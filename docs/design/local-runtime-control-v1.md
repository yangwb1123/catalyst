# Local Runtime control v1

An editor can submit work, close its pipe and return to the same Run.
Use a trusted same-user Unix client and private Hub state. The preview is
tested on Linux. Start a child process with the project's absolute path.

```sh
forge-runtime --state-dir "$STATE" -C "$PROJECT" runtime serve --control
```

Plain `runtime serve` and one-shot queries remain
[read-only](local-runtime-observation-v1.md). Control adds five methods
over the same JSON Lines pipes. It has no network listener, authentication
or remote account identity. Anyone controlling the pipe can read project
data and completed answers. Never forward the pipes to an untrusted peer.

The [project task center](local-task-center-v1.md) also provides one-shot
CLI commands and a terminal page for these tasks. No persistent client
process is required.

## Try a disconnect and reconnect

Run this Python 3 example in a project containing `README.md`, with
`forge-runtime` on PATH. It uses an isolated temporary Hub, starts a new
process for each request and waits up to 30 seconds for progress.

```python
import json
import subprocess
import tempfile
from pathlib import Path

with tempfile.TemporaryDirectory() as state:
    base = ["forge-runtime", "--state-dir", state, "-C", str(Path.cwd()), "runtime"]

    def call(method, **fields):
        request = {"v": 1, "id": "demo", "method": method, **fields}
        reply = subprocess.check_output(
            [*base, "serve", "--control"],
            input=json.dumps(request) + "\n", text=True, timeout=30
        )
        message = json.loads(reply)
        if not message["ok"]:
            raise RuntimeError(message["error"])
        return message["data"]

    session = call("create_session", title="First task", key="s1")["conversation_id"]
    task = dict(conversation_id=session, key="t1", prompt="Read the README",
                read_path="README.md")
    run = call("submit", **task)["run_id"]
    subprocess.run([*base, "events", session, run, "--follow"], check=True, timeout=30)
    result = call("result", conversation_id=session, run_id=run)
    print(result.get("answer", result["status"]))
    retry = call("submit", **task)
    assert retry["replayed"] and retry["run_id"] == run
```

## Choose a profile at process startup

* With `--control` alone, each submission reads one relative file using
  the deterministic provider. The prompt is recorded. The answer reports
  the read and can include the file contents. There is no model request.
* `--control --model MODEL` permits the read-only Agent to use the service
  process's provider configuration. A task can send prompts, session history
  and workspace data off the machine and incur charges. Omit `read_path`.
  Use this mode only with an authorized provider and budget. The client
  cannot specify credentials, a model, an endpoint, shell commands or
  editing permissions in a frame.

Use a separate state directory outside the project. Keep both pipes private.
The service processes one line at a time. A long event wait on one pipe
can delay cancellation. Use a second process for independent requests.

## Messages

Write one UTF-8 object ending in LF, at most 16 KiB including the LF.
Replies are bounded to 128 KiB including LF. Set `v` to 1 and `id` to
1–64 ASCII letters, digits, dots, underscores or hyphens. Unknown, duplicate,
null and method-inappropriate fields fail validation. Use an opaque, stable
key of 1–128 bytes without whitespace or controls. Use a unique key per new
operation within a project. The response `id` correlates messages only.

```jsonl
{"v":1,"id":"new","method":"create_session","title":"Read project notes","key":"s1"}
{"v":1,"id":"go","method":"submit","conversation_id":"SESSION","key":"t1","prompt":"Read the README","read_path":"README.md"}
{"v":1,"id":"poll","method":"result","conversation_id":"SESSION","run_id":"RUN"}
{"v":1,"id":"stop","method":"cancel","conversation_id":"SESSION","run_id":"RUN"}
{"v":1,"id":"recover","method":"resume","conversation_id":"SESSION","run_id":"RUN","after_sequence":2}
```

Replace the placeholders with IDs from prior responses. The last two
lines illustrate separate actions. Cancelled Runs are terminal.

| Method | Contract |
| --- | --- |
| `create_session` | Registers the project if needed and returns `conversation_id`. A nonblank title of up to 256 UTF-8 bytes is required. An identical retry returns the same session. |
| `submit` | Requires a local project session and nonblank prompt. Offline paths use forward slashes and have no drive, empty, dot or parent components. Returns `conversation_id`, `run_id` and `replayed`. |
| `result` | Returns the two IDs, `latest_sequence` and `status`. Only `completed` includes `answer`. Other values are `nonterminal`, `cancelled`, `limit_exceeded` and `failed`. |
| `cancel` | Returns `cancel_requested: true` if a cooperative cancellation was sent to the active local worker. Completion can race this request. Check the final status. |
| `resume` | Requires the exact positive `after_sequence` from the current journal and a matching execution profile. Returns the two IDs and the accepted sequence. |

Example replies follow.

```jsonl
{"v":1,"id":"go","ok":true,"method":"submit","project_id":"PROJECT","data":{"conversation_id":"SESSION","run_id":"RUN","replayed":false}}
{"v":1,"id":"go","ok":false,"error":"busy"}
```

## Recovery and limits

* The worker owns one execution slot per Hub. A new competing task gets
  `busy` before it creates a prompt or Run. There is no implicit queue.
  After a lost receipt or `unavailable`, retry the **same** submission and
  key. The transaction binds the prompt, Run and first two events. A retry
  reuses the receipt without executing again. Changing the inputs can
  return `conflict`. Keep the same profile on reconnect.
* EOF closes the service. The admitted worker has its own process group
  and pipes. Host shutdown, process supervision or a crash can still stop
  the worker. A `nonterminal` journal alone cannot prove liveness. Reattach
  with `events` and save `next_cursor` to continue observation. Use
  `latest_sequence` for explicit recovery after interruption. Never use
  an event cursor as a resume request.
* Resume refuses terminal Runs, uncertain tool effects, mismatched profiles,
  stale sequences and incomplete seeds. Retrying interrupted model work may
  incur another provider charge. Cancellation cannot undo an in-flight
  request or guarantee a refund. There is no pause or automatic restart.
* Results, cancellation and recovery are restricted to control Runs in local
  project sessions without an account owner. The worker checks scope before
  model and tool calls and again inside the assistant write transaction.
  An already dispatched operation may finish and leave a durable event.
* `invalid_request` and `request_too_large` indicate bad frames. A hidden
  binding may return `not_found`. `invalid_state` means validation failed.
  `result_too_large` withholds an answer exceeding the encoded reply limit.
  Use `events` for progress. A completed result validates the full journal.
  For the SQLite live reader rules see the observation protocol.
