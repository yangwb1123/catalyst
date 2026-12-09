"""Reject plausible answers that lack bound, durable read evidence."""

import copy
import json
from pathlib import Path
import tempfile
import unittest

import forge_runtime_model_validation_evidence as evidence


MODEL = "offline-validation-model"
ENDPOINT = "http://127.0.0.1:12345/v1"


def encoded(value):
    return json.dumps(value).encode()


def good_receipt():
    return {"type": "agent_started", "run_id": "run-1", "session_id": "session-1",
            "prompt_id": "prompt-1", "dev": False, "agent_trust_boundary": {
                "same_user_execution": True, "workspace_read": True,
                "workspace_write": False, "workspace_delete_possible": False,
                "process_execution": False, "provider_egress": True,
                "local_plaintext_journal": True, "filesystem_isolation_enforced": False,
                "network_isolation_enforced": False}}


def good_events(fixture):
    events = [{"type": "run_started", "prompt": fixture["prompt"]},
              {"type": "message_committed",
               "message": {"role": "user", "text": fixture["prompt"]}},
              {"type": "turn_started", "turn": 1}]
    for index, (path, data) in enumerate(fixture["files"].items(), 1):
        events.extend([
            {"type": "tool_started", "call": {"id": f"call-{index}",
             "name": "read_file", "arguments": {"path": path}}},
            {"type": "tool_finished", "call_id": f"call-{index}", "name": "read_file",
             "output": data.decode(), "is_error": False, "truncated": False}])
    events.extend([{"type": "turn_started", "turn": 2},
                   {"type": "run_finished", "outcome": {
                       "status": "completed", "answer": json.dumps(fixture["expected"])}}])
    return [{"v": 1, "run_id": "run-1", "session_id": "session-1", "seq": index,
             "emitted_at_ms": index, **event} for index, event in enumerate(events, 1)]


def good_query(events, fixture=None):
    document = {"inspection": {"run": {
        "run_id": "run-1", "conversation_id": "session-1", "prompt_id": "prompt-1",
        "execution": {"provider": {"kind": "open_ai_agent", "model": MODEL,
        "endpoint": ENDPOINT, "dev": False, "toolset_version": 2},
        "limits": copy.deepcopy(evidence.LIMITS), "allowed_read_paths": []}}, "events": events,
        "recovery": {"status": "terminal", "outcome": events[-1]["outcome"]}}}
    if fixture is not None and "response_format" in fixture:
        provider = document["inspection"]["run"]["execution"]["provider"]
        provider.update({"kind": "open_ai_agent_json_schema",
                         "response_format": copy.deepcopy(fixture["response_format"])})
    return document


class ReadEvidenceTests(unittest.TestCase):
    def setUp(self):
        self.temporary = tempfile.TemporaryDirectory()
        self.addCleanup(self.temporary.cleanup)
        self.workspace = Path(self.temporary.name) / "workspace"
        self.fixture = evidence.prepare_fixture(self.workspace)
        self.events = good_events(self.fixture)
        self.receipt = good_receipt()

    def stream(self, events=None, receipt=None):
        events = self.events if events is None else events
        receipt = self.receipt if receipt is None else receipt
        return b"\n".join(map(encoded, [receipt, *events])) + b"\n"

    def verify(self, events=None, query=None, receipt=None, stdout=None):
        events = self.events if events is None else events
        stdout = self.stream(events, receipt) if stdout is None else stdout
        query = good_query(events, self.fixture) if query is None else query
        query = query if isinstance(query, (bytes, str)) else encoded(query)
        return evidence.verify_evidence(stdout, query, self.fixture, MODEL, ENDPOINT)

    def assert_rejected_stage(self, stage, **values):
        with self.assertRaises(evidence.ValidationFailure) as raised:
            self.verify(**values)
        self.assertEqual(raised.exception.stage, stage)
        self.assertIn(raised.exception.stage, evidence.FAILURE_STAGES)
        return raised.exception

    def schema_fixture(self):
        self.fixture = evidence.prepare_fixture(
            self.workspace.with_name("schema-workspace"), json_schema_output=True)
        self.events = good_events(self.fixture)

    def reject_mutation(self, mutate):
        events = copy.deepcopy(self.events)
        mutate(events)
        with self.assertRaises(evidence.ValidationFailure):
            self.verify(events)

    def test_fixture_answer_requires_content_absent_from_prompt(self):
        package = self.fixture["expected"]["package"]
        self.assertNotIn(package, self.fixture["prompt"])
        self.assertIn(package.encode(), self.fixture["files"]["release.json"])
        self.assertEqual({path.name for path in self.workspace.iterdir()},
                         {"release.json", "gates.txt"})
        for path in self.workspace.iterdir():
            self.assertEqual(path.stat().st_mode & 0o777, 0o600)
        self.assertNotIn("response_format", self.fixture)

    def test_complete_bound_read_evidence_yields_only_metadata(self):
        report = self.verify()
        self.assertEqual(report["tool_counts"], {"read_file": 2})
        self.assertTrue(all(report["checks"].values()))
        self.assertEqual(len(report["journal_sha256"]), 64)
        self.assertEqual(len(report["result_sha256"]), 64)
        text = json.dumps(report)
        self.assertNotIn(self.fixture["expected"]["package"], text)
        self.assertNotIn(ENDPOINT, text)

    def test_answer_only_cannot_substitute_for_tool_observations(self):
        events = [event for event in self.events if not event["type"].startswith("tool_")]
        for index, event in enumerate(events, 1):
            event["seq"] = index
        with self.assertRaises(evidence.ValidationFailure):
            self.verify(events)

    def test_tool_errors_truncation_and_wrong_bytes_fail_despite_correct_answer(self):
        for change in ({"is_error": True}, {"truncated": True}, {"output": "forged"},
                       {"call_id": "different-call"}, {"name": "search_text"}):
            with self.subTest(change=change):
                self.reject_mutation(lambda events: events[4].update(change))

    def test_read_requires_the_exact_requested_path_and_matching_start(self):
        for path in ("../release.json", "/release.json", "other.json"):
            with self.subTest(path=path):
                self.reject_mutation(
                    lambda events: events[3]["call"]["arguments"].update(path=path))
        self.reject_mutation(lambda events: events[3]["call"].update(id="different-call"))

    def test_dev_or_process_tools_are_rejected(self):
        for tool in ("edit_file", "exec_command"):
            with self.subTest(tool=tool):
                self.reject_mutation(lambda events: events[3]["call"].update(name=tool))
        receipt = copy.deepcopy(self.receipt)
        receipt["dev"] = True
        with self.assertRaises(evidence.ValidationFailure):
            self.verify(receipt=receipt)

    def test_failed_nonterminal_or_wrong_answer_is_rejected(self):
        self.reject_mutation(lambda events: events[-1]["outcome"].update(status="failed"))
        self.reject_mutation(lambda events: events[-1]["outcome"].update(answer='{"done":true}'))
        query = good_query(self.events)
        query["inspection"]["recovery"]["status"] = "interrupted"
        with self.assertRaises(evidence.ValidationFailure):
            self.verify(query=query)

    def test_durable_events_must_match_the_streamed_observation(self):
        query = copy.deepcopy(good_query(self.events))
        query["inspection"]["events"][4]["output"] = "changed after execution"
        with self.assertRaises(evidence.ValidationFailure):
            self.verify(query=query)

    def test_durable_provider_configuration_cannot_substitute_offline_or_dev_run(self):
        changes = [{"kind": "deterministic_read"}, {"model": "another-model"},
                   {"endpoint": "https://different.invalid/v1"}, {"dev": True}]
        for changed in changes:
            query = copy.deepcopy(good_query(self.events))
            query["inspection"]["run"]["execution"]["provider"].update(changed)
            with self.subTest(changed=changed), self.assertRaises(evidence.ValidationFailure):
                self.verify(query=query)

    def test_durable_limits_and_ids_must_belong_to_the_executed_run(self):
        query = copy.deepcopy(good_query(self.events))
        query["inspection"]["run"]["execution"]["limits"]["max_turns"] = 64
        with self.assertRaises(evidence.ValidationFailure):
            self.verify(query=query)
        query = copy.deepcopy(good_query(self.events))
        query["inspection"]["run"]["run_id"] = "other-run"
        with self.assertRaises(evidence.ValidationFailure):
            self.verify(query=query)

    def test_duplicate_answer_keys_cannot_override_a_claim(self):
        answer = json.dumps(self.fixture["expected"])
        duplicate = '{"package":"forged",' + answer[1:]
        self.reject_mutation(lambda events: events[-1]["outcome"].update(answer=duplicate))

    def test_fixed_schema_binds_all_three_fields_and_no_private_fixture_content(self):
        self.schema_fixture()
        profile = self.fixture["response_format"]
        expected = {"type": "object", "additionalProperties": False,
                    "properties": {"package": {"type": "string"},
                                   "target": {"type": "string"},
                                   "blockers": {"type": "array", "items": {"type": "string"}}},
                    "required": ["package", "target", "blockers"]}
        self.assertEqual(profile, {"profile_version": 1,
                                  "schema_json": evidence.canonical(expected).decode()})
        self.assertEqual(json.loads(profile["schema_json"]), evidence.RESPONSE_SCHEMA)
        self.assertNotIn(self.fixture["expected"]["package"], profile["schema_json"])
        self.assertEqual(self.verify()["tool_counts"], {"read_file": 2})

    def test_schema_profile_requires_exact_saved_kind_version_and_schema(self):
        self.schema_fixture()
        profile = self.fixture["response_format"]
        changed = [{"kind": "open_ai_agent"}, {"response_format": None},
                   {"response_format": {**profile, "profile_version": 2}},
                   {"response_format": {**profile, "profile_version": True}},
                   {"response_format": {**profile, "profile_version": 1.0}},
                   {"response_format": {**profile, "schema_json": profile["schema_json"] + "\n"}},
                   {"response_format": {**profile, "extra": "unrecognized"}},
                   {"response_format": {**profile, "schema_json": '{"type":"string"}'}}]
        for mutation in changed:
            query = good_query(self.events, self.fixture)
            query["inspection"]["run"]["execution"]["provider"].update(mutation)
            with self.subTest(mutation=mutation):
                failure = self.assert_rejected_stage("inspection", query=query)
                self.assertEqual(failure.code, "execution_configuration_mismatch")

    def test_schema_mode_preserves_two_exact_reads_and_strict_raw_json(self):
        self.schema_fixture()
        events = [event for event in copy.deepcopy(self.events)
                  if not event["type"].startswith("tool_")]
        for index, event in enumerate(events, 1):
            event["seq"] = index
        self.assert_rejected_stage("tool_evidence", events=events)
        events = copy.deepcopy(self.events)
        events[4]["output"] = "plausible but unobserved"
        self.assert_rejected_stage("tool_evidence", events=events)
        events = copy.deepcopy(self.events)
        events[-1]["outcome"]["answer"] = "```json\n" + json.dumps(self.fixture["expected"]) + "\n```"
        self.assert_rejected_stage("answer_json", events=events)

    def test_three_json_paths_report_the_inner_parse_stage(self):
        lines = self.stream().splitlines()
        lines[1] = b'{"private":"bad-json",'
        self.assert_rejected_stage("event_stream_json", stdout=b"\n".join(lines))
        self.assert_rejected_stage("inspection_json", query=b'{"inspection":')
        events = copy.deepcopy(self.events)
        events[-1]["outcome"]["answer"] = '{"package":'
        self.assert_rejected_stage("answer_json", events=events)

    def test_duplicate_keys_and_nonfinite_values_keep_json_failure_stages(self):
        lines = self.stream().splitlines()
        lines[0] = b'{"dev":true,' + lines[0][1:]
        self.assert_rejected_stage("event_stream_json", stdout=b"\n".join(lines))
        self.assert_rejected_stage("inspection_json", query=b'{"inspection":null,"inspection":{}}')
        self.assert_rejected_stage("inspection_json", query=b'{"inspection":NaN}')
        for answer in ('{"package":"forged",' + json.dumps(self.fixture["expected"])[1:],
                       '{"blockers":NaN}'):
            events = copy.deepcopy(self.events)
            events[-1]["outcome"]["answer"] = answer
            self.assert_rejected_stage("answer_json", events=events)

    def test_semantic_event_inspection_answer_and_tool_failures_are_distinct(self):
        events = copy.deepcopy(self.events)
        events[0]["seq"] = 0
        self.assert_rejected_stage("event_stream", events=events)
        query = copy.deepcopy(good_query(self.events))
        query["inspection"]["run"]["run_id"] = "other-run"
        self.assert_rejected_stage("inspection", query=query)
        events = copy.deepcopy(self.events)
        events[-1]["outcome"]["answer"] = json.dumps({**self.fixture["expected"], "target": "wrong"})
        self.assert_rejected_stage("answer_semantics", events=events)
        events = copy.deepcopy(self.events)
        events[4]["truncated"] = True
        self.assert_rejected_stage("tool_evidence", events=events)

    def test_failure_exposes_only_fixed_code_and_stage_without_canary_or_its_hash(self):
        canary = "private-validation-canary-011247"
        events = copy.deepcopy(self.events)
        events[-1]["outcome"]["answer"] = "```json\n" + canary + "\n```"
        failure = self.assert_rejected_stage("answer_json", events=events)
        failure_text = str(failure) + repr(vars(failure))
        for private in (canary, evidence.sha256(canary.encode()), ENDPOINT,
                        evidence.sha256(ENDPOINT.encode())):
            self.assertNotIn(private, failure_text)
        for result in ("result_sha256", "journal_sha256", "tool_counts", "checks", "event_count"):
            self.assertNotIn(result, vars(failure))


if __name__ == "__main__":
    unittest.main()
