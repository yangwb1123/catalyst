"""Synthetic fixture and content-free evidence checks; no provider/network code."""

from collections import Counter
import hashlib
import json
import re
import secrets

LIMITS = {"max_turns": 4, "max_tool_calls": 8,
          "max_tool_output_bytes": 128 * 1024,
          "max_model_output_bytes": 256 * 1024, "max_model_events": 2048,
          "max_output_tokens_per_turn": 512}
PROMPT = ("Inspect this synthetic release project with the read-only file tools. "
          "Discover its files, then read the exact relative paths release.json and "
          "gates.txt. Return only one JSON object with exactly package, target, and "
          "blockers. Copy package and target from release.json. For every gate in "
          "gates.txt whose value is not cleared, include a blocker string in the "
          "form gate_name:gate_value, preserving file order. Do not change files "
          "or claim to run commands.")
EVENT_TYPES = {"run_started", "turn_started", "assistant_delta", "message_committed",
               "tool_started", "tool_finished", "run_finished"}
READ_TOOLS = {"list_files", "search_text", "read_file"}
IDENTIFIER = re.compile(r"[A-Za-z0-9][A-Za-z0-9_-]{0,127}\Z")
RESPONSE_SCHEMA = {"type": "object", "properties": {
    "package": {"type": "string"}, "target": {"type": "string"},
    "blockers": {"type": "array", "items": {"type": "string"}}},
    "required": ["package", "target", "blockers"], "additionalProperties": False}
FAILURE_STAGES = frozenset({"configuration", "event_stream_json", "event_stream",
    "inspection_json", "inspection", "answer_json", "answer_semantics", "tool_evidence",
    "agent_process", "inspection_process", "integrity", "report_persistence"})


class ValidationFailure(Exception):
    """A fixed error code, never untrusted model, provider or host text."""

    def __init__(self, code, stage=None):
        if stage is not None and stage not in FAILURE_STAGES:
            raise ValueError("invalid failure stage")
        self.code = code
        self.stage = stage
        super().__init__(code)


def require(condition, code, stage=None):
    if not condition:
        raise ValidationFailure(code, stage)


def at_stage(stage, operation, *args, **kwargs):
    """Attach one closed stage without replacing a more precise inner stage."""
    try:
        return operation(*args, **kwargs)
    except ValidationFailure as error:
        if error.stage is None:
            error.stage = stage
        raise
    except KeyboardInterrupt:
        raise ValidationFailure("interrupted", stage) from None
    except Exception:
        raise ValidationFailure("validation_failed", stage) from None


def canonical(value):
    return json.dumps(value, sort_keys=True, separators=(",", ":"),
                      ensure_ascii=False, allow_nan=False).encode("utf-8")


def sha256(value):
    return hashlib.sha256(value).hexdigest()


def fixture_digest(files):
    return sha256(canonical({name: sha256(data) for name, data in files.items()}))


def prepare_fixture(workspace, json_schema_output=False):
    package = "fixture-" + secrets.token_hex(16)
    release = {"package": package, "target": "linux-x86_64"}
    files = {"release.json": canonical(release) + b"\n",
             "gates.txt": b"license_review=pending\npublication=not_authorized\n"}
    workspace.mkdir(mode=0o700)
    for name, content in files.items():
        path = workspace / name
        path.write_bytes(content)
        path.chmod(0o600)
    expected = {**release, "blockers": ["license_review:pending",
                                       "publication:not_authorized"]}
    fixture = {"files": files, "expected": expected, "prompt": PROMPT,
               "fixture_sha256": fixture_digest(files), "prompt_sha256": sha256(PROMPT.encode())}
    if json_schema_output:
        fixture["response_format"] = {"profile_version": 1,
                                      "schema_json": canonical(RESPONSE_SCHEMA).decode("utf-8")}
    return fixture


def _unique_object(pairs):
    result = {}
    for key, value in pairs:
        require(key not in result, "invalid_json")
        result[key] = value
    return result


def _invalid_constant(_value):
    raise ValidationFailure("invalid_json")


def strict_json(raw, stage=None):
    try:
        return json.loads(raw, object_pairs_hook=_unique_object,
                          parse_constant=_invalid_constant)
    except ValidationFailure as error:
        if error.stage is None:
            error.stage = stage
        raise
    except (ValueError, UnicodeError, RecursionError):
        raise ValidationFailure("invalid_json", stage) from None


def _identifier(value):
    return isinstance(value, str) and IDENTIFIER.fullmatch(value) is not None


def parse_stream(stdout):
    return at_stage("event_stream", _parse_stream, stdout)


def _parse_stream(stdout):
    lines = stdout.splitlines()
    require(3 <= len(lines) <= 8193 and all(lines), "invalid_event_stream")
    objects = [strict_json(line, "event_stream_json") for line in lines]
    require(all(isinstance(item, dict) for item in objects), "invalid_event_stream")
    receipt, events = objects[0], objects[1:]
    require(receipt.get("type") == "agent_started" and receipt.get("dev") is False,
            "invalid_agent_receipt")
    for name in ("run_id", "session_id", "prompt_id"):
        require(_identifier(receipt.get(name)), "invalid_agent_receipt")
    _validate_receipt(receipt)
    for index, event in enumerate(events, 1):
        require(event.get("type") in EVENT_TYPES, "unexpected_event")
        require(type(event.get("seq")) is int and event["seq"] == index,
                "invalid_event_sequence")
        require(event.get("v") == 1 and event.get("run_id") == receipt["run_id"]
                and event.get("session_id") == receipt["session_id"], "event_identity_mismatch")
    return receipt, events


def _validate_receipt(receipt):
    trust = receipt.get("agent_trust_boundary")
    require(isinstance(trust, dict), "invalid_agent_receipt")
    expected = {"same_user_execution": True, "workspace_read": True,
                "workspace_write": False, "workspace_delete_possible": False,
                "process_execution": False, "provider_egress": True,
                "local_plaintext_journal": True, "filesystem_isolation_enforced": False,
                "network_isolation_enforced": False}
    require(all(trust.get(name) is value for name, value in expected.items()),
            "invalid_agent_receipt")


def _validate_inspection(query, receipt, events, model, endpoint, fixture):
    document = strict_json(query, "inspection_json")
    require(isinstance(document, dict), "invalid_inspection")
    inspection = document.get("inspection")
    require(isinstance(inspection, dict), "invalid_inspection")
    require(inspection.get("events") == events, "durable_events_mismatch")
    run = inspection.get("run")
    require(isinstance(run, dict), "invalid_inspection")
    require(run.get("run_id") == receipt["run_id"]
            and run.get("conversation_id") == receipt["session_id"]
            and run.get("prompt_id") == receipt["prompt_id"], "durable_identity_mismatch")
    execution = run.get("execution")
    require(isinstance(execution, dict), "invalid_execution_configuration")
    provider = execution.get("provider")
    require(isinstance(provider, dict), "invalid_execution_configuration")
    expected = {"kind": "open_ai_agent", "model": model, "endpoint": endpoint,
                "dev": False, "toolset_version": 2}
    if "response_format" in fixture:
        profile = provider.get("response_format")
        require(isinstance(profile, dict) and type(profile.get("profile_version")) is int,
                "execution_configuration_mismatch")
        expected.update({"kind": "open_ai_agent_json_schema",
                         "response_format": fixture["response_format"]})
    require(all(provider.get(key) == value for key, value in expected.items())
            and provider.get("dev") is False, "execution_configuration_mismatch")
    require(execution.get("limits") == LIMITS and execution.get("allowed_read_paths") == [],
            "execution_configuration_mismatch")
    recovery = inspection.get("recovery")
    require(isinstance(recovery, dict) and recovery.get("status") == "terminal"
            and recovery.get("outcome") == events[-1].get("outcome"), "nonterminal_inspection")


def _validate_run(events, fixture):
    require(events[0].get("type") == "run_started"
            and events[0].get("prompt") == fixture["prompt"], "prompt_mismatch")
    require(events[1].get("type") == "message_committed"
            and events[1].get("message") == {"role": "user", "text": fixture["prompt"]},
            "prompt_mismatch")
    terminals = [event for event in events if event["type"] == "run_finished"]
    require(len(terminals) == 1 and events[-1] is terminals[0], "invalid_terminal_event")
    outcome = events[-1].get("outcome")
    require(isinstance(outcome, dict) and outcome.get("status") == "completed"
            and isinstance(outcome.get("answer"), str), "run_not_completed")
    answer = strict_json(outcome["answer"], "answer_json")
    require(answer == fixture["expected"], "answer_mismatch")
    turns = [event.get("turn") for event in events if event["type"] == "turn_started"]
    require(turns and all(type(turn) is int for turn in turns)
            and turns == list(range(1, len(turns) + 1)) and len(turns) <= 4,
            "turn_limit_mismatch")
    return outcome["answer"]


def _validate_tool_start(event, started, finished):
    call = event.get("call")
    require(isinstance(call, dict) and _identifier(call.get("id")), "invalid_tool_call")
    identifier = call["id"]
    require(identifier not in started and identifier not in finished, "duplicate_tool_call")
    require(call.get("name") in READ_TOOLS and isinstance(call.get("arguments"), dict),
            "unexpected_tool")
    started[identifier] = call
    require(len(started) + len(finished) <= 8, "tool_limit_mismatch")


def _validate_tool_finish(event, started, finished, fixture, reads, counts):
    identifier = event.get("call_id")
    require(isinstance(identifier, str) and identifier in started, "unpaired_tool_result")
    call = started.pop(identifier)
    name = call["name"]
    require(event.get("name") == name and event.get("is_error") is False
            and event.get("truncated") is False and isinstance(event.get("output"), str),
            "unsuccessful_tool_result")
    if name == "read_file":
        path = call["arguments"].get("path")
        require(isinstance(path, str) and path in fixture["files"], "unexpected_read_path")
        require(event["output"].encode("utf-8") == fixture["files"][path], "read_content_mismatch")
        reads.add(path)
    finished.add(identifier)
    counts[name] += 1


def _validate_tools(events, fixture):
    started, finished, reads, counts = {}, set(), set(), Counter()
    for event in events:
        if event["type"] == "tool_started":
            _validate_tool_start(event, started, finished)
        elif event["type"] == "tool_finished":
            _validate_tool_finish(event, started, finished, fixture, reads, counts)
    require(not started, "unfinished_tool")
    require(reads == set(fixture["files"]), "required_reads_missing")
    return dict(sorted(counts.items()))


def verify_evidence(stdout, query, fixture, model, endpoint):
    receipt, events = parse_stream(stdout)
    require(len(events) >= 3, "invalid_event_stream", "event_stream")
    at_stage("inspection", _validate_inspection, query, receipt, events, model, endpoint, fixture)
    answer = at_stage("answer_semantics", _validate_run, events, fixture)
    counts = at_stage("tool_evidence", _validate_tools, events, fixture)
    return {"result_sha256": sha256(answer.encode("utf-8")),
            "journal_sha256": sha256(canonical(events)), "event_count": len(events),
            "tool_counts": counts, "checks": {"required_reads": True, "expected_answer": True,
            "terminal_completed": True, "durable_events_equal": True,
            "execution_configuration": True, "read_only_tools": True}}
