"""Local control and closed Evidence v2 checks for the standalone Runtime smoke."""

from concurrent.futures import ThreadPoolExecutor
import hashlib
import json
import time


PROCESS_REASONS = {
    "local_process_digest_unavailable",
    "safe_environment_name_invalid_utf8",
    "safe_environment_duplicate_names",
    "safe_environment_name_exceeds_capture_bound",
    "safe_environment_value_invalid_utf8",
    "safe_environment_value_exceeds_capture_bound",
    "safe_environment_too_many_entries",
    "safe_environment_missing_path",
    "safe_environment_manifest_exceeds_bound",
    "safe_environment_serialization_failed",
}
WORKSPACE_READ_REASON = "workspace_read_has_no_child_process_environment"
WORKSPACE_EDIT_REASON = "workspace_edit_has_no_child_process_environment"


def process_environment(value, require):
    require(type(value) is dict, "invalid process environment digest")
    if value.get("status") == "captured":
        valid = (
            set(value) == {"status", "algorithm", "sha256", "entry_count"}
            and value["algorithm"] == "sha256"
            and type(value["sha256"]) is str
            and len(value["sha256"]) == 64
            and all(char in "0123456789abcdef" for char in value["sha256"])
            and type(value["entry_count"]) is int
            and 1 <= value["entry_count"] <= 32
        )
        require(valid, "invalid captured process environment digest")
    else:
        valid = (
            set(value) == {"status", "reason"}
            and value["status"] == "not_captured"
            and type(value["reason"]) is str
            and value["reason"] in PROCESS_REASONS
        )
        require(valid, "invalid uncaptured process environment digest")
    return value


def branch_profile(name, evidence, require):
    if name == "exec_command":
        environment = process_environment(evidence["attempt"].get("environment_digest"), require)
        return ("forge.exec_command.local", environment, "process",
                "potentially_side_effecting", "local_process_observation")
    if name == "edit_file":
        environment = {"status": "not_captured", "reason": WORKSPACE_EDIT_REASON}
        return ("forge.workspace_edit.local", environment, "workspace_write",
                "potentially_side_effecting", "local_workspace_edit_observation")
    environment = {"status": "not_captured", "reason": WORKSPACE_READ_REASON}
    return ("forge.workspace_read.local", environment, "workspace_read",
            "read_only", "local_workspace_read_observation")


def local_evidence_profile(result, started, require):
    """Return the exact profile emitted by this packaged local smoke."""
    name = result["name"]
    supported = {"list_files", "search_text", "read_file", "edit_file", "exec_command"}
    require(name in supported, f"unsupported smoke evidence tool: {name}")
    evidence = result["execution_evidence"]
    adapter, environment, capability, classification, source = branch_profile(
        name, evidence, require)
    target = {"target_id": "local", "kind": "local", "scope": "current_runtime_only"}
    reference = {"session_id": result["session_id"], "run_id": result["run_id"],
                 "tool_started_sequence": started["seq"]}
    attempt = {
        "v": 2, "attempt_ref": reference,
        "tool_invocation": {**reference, "tool_call_id": result["call_id"]},
        "target": {"v": 1, "target_ref": target, "adapter_version": "1",
                   "status": "ready", "adapter_id": adapter},
        "placement_constraint": {"target_required": target},
        "environment_digest": environment, "input_artifacts": [], "output_artifacts": [],
        "mobility": "pinned",
        "effect": {"capability": capability, "classification": classification},
    }
    output = result["output"].encode("utf-8")
    profile = {
        "v": 2, "attempt": attempt, "source": source,
        "observation": {
            "rendered_output_bytes": len(output), "output_truncated": False,
            "rendered_output_digest": {
                "algorithm": "sha256", "sha256": hashlib.sha256(output).hexdigest()},
        },
    }
    if name != "exec_command":
        profile["tool_name"] = name
    return profile


def verify_local_evidence(events, require):
    require(events and events[0].get("type") == "run_started", "missing evidence Run identity")
    identity = {key: events[0].get(key) for key in ("session_id", "run_id")}
    require(all(type(value) is str and value for value in identity.values()),
            "invalid evidence Run identity")
    starts = [event for event in events if event.get("type") == "tool_started"]
    finishes = [event for event in events if event.get("type") == "tool_finished"]
    require(len(starts) == len(finishes), "unmatched evidence ToolStarted events")
    seen = set()
    for index, result in enumerate(events):
        if result.get("type") != "tool_finished":
            continue
        verify_finished_event(events, index, result, identity, seen, require)


def verify_finished_event(events, index, result, identity, seen, require):
    started = events[index - 1] if index else {}
    require(started.get("type") == "tool_started", "missing adjacent evidence ToolStarted")
    require(all(event.get(key) == value for event in (started, result)
                for key, value in identity.items()), "tool evidence Run identity drift")
    require(type(started.get("seq")) is int and started["seq"] > 0
            and type(result.get("seq")) is int and result["seq"] == started["seq"] + 1,
            "tool evidence sequence drift")
    call = started.get("call")
    valid_call = (type(call) is dict and type(call.get("id")) is str and call["id"]
                  and call["id"] == result.get("call_id")
                  and call.get("name") == result.get("name") and call["id"] not in seen)
    require(valid_call, "tool evidence invocation drift")
    seen.add(call["id"])
    evidence = result.get("execution_evidence")
    require(type(evidence) is dict and type(evidence.get("attempt")) is dict
            and type(result.get("output")) is str, "missing or invalid Evidence v2")
    expected = local_evidence_profile(result, started, require)
    require(json.dumps(evidence, sort_keys=True) == json.dumps(expected, sort_keys=True),
            f"{result['name']} Evidence v2 differs from the bound local smoke profile")


def verify_control(run, state, workspace, marker, require):
    """Use a fresh child and EOF for each step, with an isolated Hub."""
    base = ["--state-dir", state, "-C", workspace, "runtime"]

    def call(method, **fields):
        request = {"v": 1, "id": "smoke", "method": method, **fields}
        response = run([*base, "serve", "--control"], input_text=json.dumps(request) + "\n")
        reply = json.loads(response.stdout)
        require(reply.get("ok") is True and reply.get("v") == 1
                and reply.get("method") == method and reply.get("id") == "smoke",
                f"invalid {method} control receipt")
        return reply["data"]

    session = call("create_session", title="Smoke test", key="session")["conversation_id"]
    task = dict(conversation_id=session, prompt="Read the fixture", key="task", read_path="README.md")
    receipt = call("submit", **task)
    run_id = receipt["run_id"]
    require(receipt["replayed"] is False and receipt["conversation_id"] == session,
            "expected a new control Run")
    progress = run([*base, "events", session, run_id, "--follow"])
    terminal = json.loads(progress.stdout.splitlines()[-1])["data"]
    require(terminal["status"] == "completed" and not terminal["has_more"],
            "detached Run did not complete")
    result = call("result", conversation_id=session, run_id=run_id)
    require(result["status"] == "completed" and marker in result["answer"]
            and result["latest_sequence"] == terminal["latest_sequence"],
            "unexpected detached Run result")
    retry = call("submit", **task)
    require(retry == {**receipt, "replayed": True}, "reconnected submission was not deduplicated")


def verify_task_center(run, state, workspace, require):
    """Start with the regular CLI and cross over to the observation protocol."""
    base = ["--state-dir", state, "-C", workspace]
    created = run([*base, "--json", "session", "new", "--title", "Project task"])
    session = json.loads(created.stdout)["session"]["id"]
    runtime = [*base, "runtime"]
    submit = [*runtime, "submit", session, "--key", "smoke-task", "--read", "README.md", "-"]
    prompt = "Check the local project task"
    receipt = json.loads(run(submit, input_text=prompt).stdout)["data"]
    require(receipt["replayed"] is False and receipt["conversation_id"] == session,
            "one-shot submission did not create a new Run")
    task = receipt["run_id"]
    progress = run([*runtime, "events", session, task, "--follow"])
    terminal = json.loads(progress.stdout.splitlines()[-1])["data"]
    require(terminal["status"] == "completed", "one-shot task did not complete")
    page = json.loads(run([*runtime, "tasks", "--status", "completed"]).stdout)["data"]
    request = {"v": 1, "id": "list", "method": "tasks", "status": "completed"}
    observed = run([*runtime, "serve"], input_text=json.dumps(request) + "\n")
    require(json.loads(observed.stdout)["data"] == page and page["scanned"] == 1
            and not page["has_more"] and page["next_cursor"] is None,
            "CLI and service task pages differ")
    row, = page["tasks"]
    require(set(row) == {"conversation_id", "title", "control", "run_id", "prompt_id",
                         "created_at_ms", "status", "latest_sequence"}
            and row["control"] is True and row["title"] == "Project task"
            and row["conversation_id"] == session and row["run_id"] == task
            and row["status"] == "completed" and row["latest_sequence"] == terminal["latest_sequence"],
            "task summary lost its scope or exposed unexpected fields")
    retry = json.loads(run(submit, input_text=prompt).stdout)["data"]
    require(retry == {**receipt, "replayed": True}, "one-shot retry changed the task")
    result = json.loads(run([*runtime, "result", session, task]).stdout)["data"]
    require("Read README.md successfully" in result["answer"], "one-shot result is missing")


def verify_approval_scope(run, state, workspace, require):
    """No Git on PATH. Probe mode separation before a checkpoint exists."""
    base = ["--state-dir", state, "-C", workspace]
    page = {"type": "approval_list", "checkpoints": [], "truncated": False}
    cli = run([*base, "--json", "approvals", "list"])
    require(json.loads(cli.stdout) == page, "unexpected approval inbox")
    frame = {"v": 1, "id": "inbox", "method": "approvals"}
    unconfirmed = {"v": 1, "id": "deny", "method": "approve",
                   "checkpoint_id": "cp-" + "a" * 32, "patch_sha256": "b" * 64}
    query = json.dumps(frame) + "\n"
    serve = [*base, "runtime", "serve"]
    for args in (serve, [*serve, "--control"]):
        reply = json.loads(run(args, input_text=query).stdout)
        require(reply.get("ok") is False and reply.get("error") == "invalid_request",
                "approval access in an unrelated mode")
    result = run([*serve, "--approvals"], input_text=json.dumps(unconfirmed) + "\n" + query)
    refused, inbox = map(json.loads, result.stdout.splitlines())
    require(refused.get("ok") is False and refused.get("error") == "invalid_request",
            "approval without confirmation reached checkpoint storage")
    require(inbox == {**frame, "ok": True, "data": page}, "approval pipe did not recover")
    require(not state.exists(), "approval probe initialized local state")


def verify_commands(smoke, responses, tool, final, require):
    """Use only a fixed temporary fixture. The two calls have identical arguments."""
    marker = smoke.workspace / "command-marker"
    args = {"program": "/bin/sh", "argv": ["-c", "printf x >> command-marker"]}
    stream = [tool(i, "exec_command", args) for i in (1, 2)] + [final("done")]
    base = ["--state-dir", smoke.temp / "command-state", "-C", smoke.workspace]
    launch = [*base, "--json", "agent", "--dev", "--approve-commands",
              "--approval-timeout-ms", "15000", "--model", "offline-test-model", "fixture"]
    with responses(stream) as server, ThreadPoolExecutor(max_workers=1) as pool:
        worker = pool.submit(smoke.run, launch, server.env)
        first = review_command(smoke.run, base, smoke.workspace, args, 1, require)
        require(not marker.exists(), "unapproved effect")
        approve = [*base, "--json", "approvals", "approve", first["command_id"],
                   "--confirm", first["command_sha256"]]
        receipt = json.loads(smoke.run(approve).stdout)
        require(receipt["status"] == "approved" and receipt["replayed"] is False, "approval failed")
        second = review_command(smoke.run, base, smoke.workspace, args, 2, require)
        require(first["command_sha256"] != second["command_sha256"], "command digest reused")
        reject = {"v": 1, "id": "reject", "method": "reject", "confirm": True,
                  "command_id": second["command_id"], "command_sha256": second["command_sha256"]}
        reply = smoke.run([*base, "runtime", "serve", "--commands"],
                          input_text=json.dumps(reject) + "\n")
        require(json.loads(reply.stdout)["data"]["status"] == "rejected", "rejection failed")
        events = [json.loads(line) for line in worker.result().stdout.splitlines()]
        server.completed(3)
    require(json.loads(smoke.run(approve).stdout) == {**receipt, "replayed": True},
            "decision replay changed")
    approved, rejected = [event for event in events if event["type"] == "tool_finished"]
    require(approved.get("execution_evidence") and not approved["is_error"]
            and rejected["is_error"] and not rejected.get("execution_evidence")
            and rejected["output"].startswith("command_rejected:")
            and marker.read_bytes() == b"x", "approval or rejection did not match execution")


def review_command(run, base, workspace, expected, sequence, require):
    deadline = time.monotonic() + 10
    while time.monotonic() < deadline:
        page = json.loads(run([*base, "--json", "approvals", "commands"]).stdout)
        if page["commands"]:
            break
        time.sleep(0.05)
    require(len(page["commands"]) == 1 and not page["truncated"], "expected one proposal")
    row = page["commands"][0]
    require(not {"program", "argv", "cwd", "workspace"}.intersection(row), "arguments in list")
    frame = {"v": 1, "id": "read", "method": "command", "command_id": row["command_id"]}
    reply = run([*base, "runtime", "serve", "--commands"], input_text=json.dumps(frame) + "\n")
    details = json.loads(reply.stdout)["data"]
    required = {**expected, "workspace": str(workspace.resolve()), "cwd": ".", "timeout_ms": 30000,
                "tool_call_id": f"call-{sequence}", "status": "pending",
                "command_id": row["command_id"], "command_sha256": row["command_sha256"]}
    require(all(details.get(key) == value for key, value in required.items()),
            "unexpected command in disposable fixture")
    return row


def verify_observer(run, state, workspace, session_id, run_id, events, require):
    request = {"v": 1, "id": "read", "method": "events", "conversation_id": session_id,
               "run_id": run_id, "limit": 1}
    base = ["--state-dir", state, "-C", workspace, "runtime"]
    reply = run([*base, "serve"], input_text=json.dumps(request) + "\n")
    first = json.loads(reply.stdout)["data"]
    require(first["has_more"] and first["scanned_through_sequence"] == 1,
            "service did not return the first event")
    rest = run([*base, "events", session_id, run_id,
                     "--cursor", first["next_cursor"], "--follow", "--limit", "3"])
    pages = [first, *(json.loads(line)["data"] for line in rest.stdout.splitlines())]
    markers = [marker for page in pages for marker in page["events"]]
    require([m["seq"] for m in markers] == [event["seq"] for event in events],
            "observer skipped or duplicated events")
    require(all(set(m) == {"seq", "emitted_at_ms", "type"} for m in markers)
            and pages[-1]["status"] == "completed" and not pages[-1]["has_more"],
            "unexpected observation payload or status")
