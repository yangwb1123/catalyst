"""Closed Evidence v2 profiles used by the standalone Runtime smoke."""

import hashlib
import json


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
