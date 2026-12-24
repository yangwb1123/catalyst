# Project task center v1

The task center lists Runs across all local, ownerless sessions in one
project. The CLI, terminal and editor protocol share the same Hub. Choose
the same state and project directories in every client. Keep the state
directory outside the project.

## Start and revisit an offline task

The following shell example runs on a Unix host with `forge-runtime` on
PATH. Python 3 extracts IDs from JSON. Set `PROJECT` to an existing project
containing a short, readable `README.md`. Set `STATE` to a private Hub
directory. A fresh session and a fresh task key make the example repeatable.

```sh
set -eu
forge_local_task() {
  forge-runtime --state-dir "$STATE" -C "$PROJECT" "$@"
}
SESSION=$(forge_local_task --json session new --title "Project notes" |
  python3 -c 'import sys,json; print(json.load(sys.stdin)["session"]["id"])')
RUN=$(printf '%s' 'Read the README' |
  forge_local_task runtime submit "$SESSION" --key "read-$SESSION" --read README.md - |
  python3 -c 'import sys,json; print(json.load(sys.stdin)["data"]["run_id"])')
forge_local_task runtime tasks --limit 10
forge_local_task runtime events "$SESSION" "$RUN" --follow
forge_local_task runtime result "$SESSION" "$RUN"
```

The final dash reads UTF-8 through EOF. Newlines are part of the input.
The entire JSON Lines request, including escaped text, metadata and LF,
must fit in 16 KiB. The CLI prints a single control reply for each action.
Check both the exit code and the response. Admission is separate from
completion. Closing a client after the receipt leaves the worker running.

If a receipt is lost, repeat the exact submission with the same project,
session, profile, prompt and key. The reply carries the original Run ID and
`replayed: true`. A conflicting input fails. A competing new Run may get
`busy` until the worker finishes its final writeback and releases the Hub.

## Browse in a terminal

Run `forge-runtime --state-dir "$STATE" -C "$PROJECT" tui` and press `4`.
The sidebar shows a status symbol, session title and short Run ID suffix.
Suffixes can repeat. Check the full ID in the detail pane before cancelling.

| Key | Action |
| --- | --- |
| ↑ / ↓ or `k` / `j` | Select a task and inspect its IDs, source, status and latest sequence |
| `h` / `l` | Move to a newer or older page |
| `g` | Reload from the newest page |
| `f` | Follow durable event markers for the selected Run |
| Enter | Open the answer for a completed Control task |
| Esc | Return from a detail view or dismiss a confirmation |
| `c`, then `y` | Request cancellation of the selected nonterminal Control task |

Tasks marked **Observe** support metadata and event following. **Control**
identifies the submission path. The service rechecks ownership and Run
bindings on each operation. Follow or close a view without cancelling work.

## Filter and paginate

```sh
forge-runtime --state-dir "$STATE" -C "$PROJECT" runtime tasks --status failed --limit 10
```

An editor may send the corresponding request to either `runtime serve`
or `runtime serve --control` using the
[observation protocol](local-runtime-observation-v1.md).

```jsonl
{"v":1,"id":"inbox","method":"tasks","status":"failed","limit":10}
```

* The newest creation time comes first, then descending Run ID. A new
  event or a session rename leaves that order unchanged. Refresh the first
  page to discover recent submissions or status changes.
* Each reply contains `data.tasks`, `scanned`, `has_more` and `next_cursor`.
  A row includes `conversation_id`, `title`, `control`, `run_id`, `prompt_id`,
  `created_at_ms`, `status` and `latest_sequence`. Treat titles and IDs as
  private, untrusted strings. No prompt text, answer, file contents,
  provider configuration or retry key is included in the list.
* `limit` bounds the number of summaries examined per page, from 1 to 32
  with a default of 20. The event byte budget can shorten a page.
  A filter only returns matches from the examined rows. **An empty page
  can have more results.** Pass `next_cursor` as `--cursor TOKEN` or the
  `cursor` field with the same filter until `has_more` is false. Restart
  at the first page if the cursor's anchor is no longer visible.
* Valid statuses are `nonterminal`, `completed`, `failed`, `cancelled` and
  `limit_exceeded`. Each page is a fresh snapshot. The current schema can
  require sorting candidate keys across sessions. The scan limit bounds
  summary decoding and the response size.

## Cancel or recover

A nonterminal journal can belong to an active worker or a stopped process.
Use the two IDs returned by `tasks` and verify the current status.

```sh
forge_local_task runtime cancel "$SESSION" "$RUN" --confirm
forge_local_task runtime result "$SESSION" "$RUN"
```

A cancellation receipt means the request was sent. Completion can race
cancellation. A cancelled task is terminal. For an interrupted task only,
use the current positive `latest_sequence` as `N` in the following command.

```sh
forge_local_task runtime resume "$SESSION" "$RUN" --after-sequence "$N" --confirm
```

The controller checks the current journal, profile and local ownership.
It rejects stale sequences, pending tool effects and terminal tasks.
The generic `run resume` command cannot resume a reserved control Run ID.

For model-backed tasks replace `--read README.md` on submit with
`--model MODEL` and include the matching model on recovery. Only choose
this profile with authorization to send workspace data to the configured
provider and incur costs. Interrupting a request does not undo its cost.
See the [control protocol](local-runtime-control-v1.md) for limits and
operating assumptions.
