# Local Runtime observation v1

Use this protocol from an editor or desktop client that runs as the same
local user as the Agent. It works with an existing project directory and a
current Hub. No network listener is created. The parent selects the project
and state directory when starting the process.

```sh
forge-runtime --state-dir "$STATE" -C "$PROJECT" runtime serve
```

## Requests and replies

Keep stdin open. Send one UTF-8 JSON object per line, terminated by LF.
Requests are limited to 16 KiB including LF. The service flushes one response
per request in order, with a 128 KiB reply bound. An invalid or oversized
line yields an error. Parsing restarts at the next line. An unterminated
final line is invalid. EOF closes the service. Use separate processes if a
waiting event request would delay another view.

```jsonl
{"v":1,"id":"home","method":"sessions","limit":10}
{"v":1,"id":"project","method":"tasks","status":"nonterminal"}
{"v":1,"id":"tasks","method":"runs","conversation_id":"SESSION_ID"}
{"v":1,"id":"progress","method":"events","conversation_id":"SESSION_ID","run_id":"RUN_ID","limit":16}
```

Use the actual identifiers returned by earlier requests. Set `v` to 1.
Use a request `id` of 1–64 ASCII letters, digits, dots, underscores or
hyphens. Supply optional fields only when needed. Duplicate fields, unknown
fields, null values and unsupported method options are rejected. All methods
accept an exclusive `cursor` from that same query and a `limit` of 1–32
(default 20). Page size can change between requests.

A successful response includes `v`, `id`, `ok`, `method`, `project_id` and
`data`. For example, a registered project with no visible sessions returns
a response like this.

```json
{"v":1,"id":"home","ok":true,"method":"sessions","project_id":"PROJECT_ID","data":{"sessions":[],"has_more":false,"next_cursor":null}}
```

| Method | Required scope | Data |
| --- | --- | --- |
| `sessions` | Selected project | `sessions` containing `id`, `title`, `created_at_ms`, `updated_at_ms` |
| `tasks` | Selected project, optional `status` | `tasks` containing Run summaries plus `conversation_id`, `title` and `control`, with a page-level `scanned` count |
| `runs` | `conversation_id` | `conversation_id` and `runs` containing `run_id`, `prompt_id`, `created_at_ms`, `status`, `latest_sequence` |
| `events` | `conversation_id`, `run_id` | Both IDs, `status`, `latest_sequence`, `events`, `after_sequence`, `scanned_through_sequence`, `timed_out` |

Task status filters apply to each bounded page. See the
[project task center](local-task-center-v1.md) for cursor and filter semantics.

Each result also includes `has_more` and `next_cursor`. Sessions, Tasks and Runs
use descending creation time, then descending ID. Their last page has a null
cursor. Requery the first page to discover new objects. Each page observes
a fresh snapshot. Changes to session titles do not reorder the list.

Event markers contain `seq`, `emitted_at_ms` and `type`. Sequence numbers
start at 1. Types are `run_started`, `turn_started`, `activity` and
`run_finished`. Activity can include model, message, tool and error events.
The projection excludes their payloads. A session title can still be
sensitive. Treat identifiers and titles as untrusted data when displaying
them in a terminal or HTML.

## Follow and reconnect

1. Request `events` without a cursor. Consume markers in ascending sequence
   order. An empty Run starts with sequence 0 as the observed position.
2. Save `data.next_cursor` only after processing the page. Every successful
   event response includes a cursor, even an empty page. A consumer that
   retries a page can deduplicate on project, conversation, Run and sequence.
3. If `has_more` is true, request another page right away. Size limits on
   event data can make a page shorter than the requested limit. The
   `status` and `latest_sequence` describe the current journal head, which
   can be ahead of the last marker on this page.
4. When caught up on a `nonterminal` Run, supply `wait_ms` from 0 to 5000.
   The default is 0. A nonzero wait returns on progress, terminal state,
   failure or timeout. A timeout returns an empty page with `timed_out`
   true and unchanged position. Allow extra time for opening and querying
   the Hub. A nonterminal journal alone cannot establish process liveness.
5. Stop once caught up on `completed`, `cancelled`, `limit_exceeded` or
   `failed`. Closing the observer has no effect on the writer.

A CLI can take over the same event cursor. Each output line uses the same
response format and request ID `cli`. The CLI-only `--follow` option waits
2000 ms between idle replies by default. Its explicit wait must be positive.

```sh
forge-runtime --state-dir "$STATE" -C "$PROJECT" runtime events \
  "$SESSION_ID" "$RUN_ID" --cursor "$SAVED_CURSOR" --follow
```

A failure has `v`, `ok` set to false, `id` (null if unavailable or invalid),
and a fixed `error` code. Keep the previous cursor. Retry `unavailable`
with backoff. For `invalid_cursor`, check the selected scope before starting
a fresh scan. `not_found` includes hidden objects. Other errors are
`invalid_request`, `request_too_large` and `invalid_state`. The standalone
CLI returns nonzero on failure. CLI usage errors go to stderr.

## Trust and storage boundaries

The local reader only includes project sessions without an account owner.
The cursor checksum binds the local Hub path, project, method and query
identifiers. It is neither a secret nor an authorization grant. Keep using
the same database and project. Discard saved cursors after restoring or
replacing a Hub. Each read rechecks the scope and linked objects. This
bounded progress projection does not certify the full Run journal or
determine whether a task may be resumed.

A cold read preserves the ordinary CLI's immutable database path. While
another process is writing, SQLite may coordinate its WAL and SHM files.
An unstable snapshot can return `unavailable`. The service does not create,
migrate or write Hub records. Never delete SQLite sidecars manually.
Keep the pipes private. Remote clients must use the authenticated
Coordinator interface. This protocol cannot start, cancel, approve or
resume work.

For trusted local task submission and recovery see the separately enabled
[control protocol](local-runtime-control-v1.md). The default command and
one-shot queries retain the observation contract above.
