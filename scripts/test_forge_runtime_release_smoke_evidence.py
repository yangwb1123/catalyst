"""Preview smoke must observe the new ABI, even when old journals remain readable."""

import copy
import hashlib
import json
from pathlib import Path
import unittest

import forge_runtime_release_smoke as smoke


GOLDEN = (Path(__file__).resolve().parents[1]
          / "forge-runtime/crates/domain/tests/fixtures/local_execution_evidence.v2.json")
SUPPORTED = ("list_files", "search_text", "read_file", "edit_file", "exec_command")


def fixture_events(names=("read_file",), output="ok"):
    golden = json.loads(GOLDEN.read_text(encoding="utf-8"))
    identity = {"session_id": "session-1", "run_id": "run-1"}
    events = [{"type": "run_started", **identity, "seq": 1}]
    for index, name in enumerate(names):
        sequence, call_id = 4 + 2 * index, f"call-{index}"
        branch = {"exec_command": "process", "edit_file": "workspace_edit"}.get(
            name, "workspace_read")
        evidence = copy.deepcopy(golden[branch])
        attempt = evidence["attempt"]
        attempt["attempt_ref"]["tool_started_sequence"] = sequence
        attempt["tool_invocation"].update(tool_call_id=call_id, tool_started_sequence=sequence)
        if name != "exec_command":
            evidence["tool_name"] = name
        observation = evidence["observation"]
        observation["rendered_output_bytes"] = len(output.encode("utf-8"))
        observation["rendered_output_digest"]["sha256"] = hashlib.sha256(
            output.encode("utf-8")).hexdigest()
        arguments = ({"path": "private-path", "old_text": "private-old",
                      "new_text": "private-new", "credential": "private-credential"}
                     if name == "edit_file" else {})
        events.extend([
            {"type": "tool_started", **identity, "seq": sequence,
             "call": {"id": call_id, "name": name, "arguments": arguments}},
            {"type": "tool_finished", **identity, "seq": sequence + 1, "call_id": call_id,
             "name": name, "output": output, "is_error": False, "truncated": False,
             "execution_evidence": evidence}])
    return events, {name: output for name in names}


def objects(value, path=()):
    yield path
    for key, child in value.items():
        if type(child) is dict:
            yield from objects(child, (*path, key))


def at(value, path):
    for key in path:
        value = value[key]
    return value


class EvidenceV2SmokeTests(unittest.TestCase):
    def reject_change(self, change, names=("read_file",), output="ok"):
        events, expected = fixture_events(names, output)
        change(events)
        with self.assertRaises(smoke.SmokeFailure):
            smoke.verify_tool_events(events, expected)

    def test_domain_golden_accepts_every_supported_tool_and_utf8_bytes(self):
        for output in ("ok", "é漢🙂\n", ""):
            with self.subTest(output=output):
                events, expected = fixture_events(SUPPORTED, output)
                smoke.verify_tool_events(events, expected)

    def test_missing_or_legacy_evidence_never_passes_preview_smoke(self):
        for name in SUPPORTED:
            for evidence in (None, {}, {"v": 1, "source": "local_process_observation"}):
                with self.subTest(name=name, evidence=evidence):
                    self.reject_change(lambda events: events[-1].update(execution_evidence=evidence), (name,))
            self.reject_change(lambda events: events[-1].pop("execution_evidence"), (name,))
        events, expected = fixture_events(("exec_command",))
        current = events[-1]["execution_evidence"]
        events[-1]["execution_evidence"] = {
            "v": 1, "attempt_ref": current["attempt"]["attempt_ref"],
            "target_ref": current["attempt"]["target"]["target_ref"],
            "source": "local_process_observation",
            "observation": {"exit_code": 0, "rendered_output_bytes": 2, "output_truncated": False}}
        with self.assertRaises(smoke.SmokeFailure):
            smoke.verify_tool_events(events, expected)

    def test_old_smoke_success_shape_cannot_stand_in_for_v2(self):
        old = {"type": "tool_finished", "name": "read_file", "is_error": False,
               "truncated": False, "output": smoke.README_CONTENT}
        with self.assertRaises(smoke.SmokeFailure):
            smoke.verify_tool_events([old], {"read_file": smoke.README_CONTENT})

    def test_each_profile_object_is_closed_and_requires_all_fields(self):
        for name in SUPPORTED:
            events, expected = fixture_events((name,))
            original = events[-1]["execution_evidence"]
            for path in objects(original):
                for field in ("future_field", *at(original, path)):
                    with self.subTest(name=name, path=path, field=field):
                        evidence = copy.deepcopy(original)
                        parent = at(evidence, path)
                        if field == "future_field":
                            parent[field] = None
                        else:
                            del parent[field]
                        events[-1]["execution_evidence"] = evidence
                        with self.assertRaises(smoke.SmokeFailure):
                            smoke.verify_tool_events(events, expected)

    def test_numeric_and_boolean_wire_types_are_exact(self):
        changes = [(('v',), True), (('v',), 2.0), (('attempt', 'v'), 2.0),
                   (('attempt', 'target', 'v'), True), (('attempt', 'target', 'v'), 1.0),
                   (('attempt', 'attempt_ref', 'tool_started_sequence'), 4.0),
                   (('attempt', 'tool_invocation', 'tool_started_sequence'), "4"),
                   (('observation', 'rendered_output_bytes'), 1.0),
                   (('observation', 'rendered_output_bytes'), True),
                   (('observation', 'output_truncated'), 0),
                   (('attempt', 'input_artifacts'), {}), (('attempt', 'output_artifacts'), None)]
        for name in SUPPORTED:
            for path, value in changes:
                with self.subTest(name=name, path=path, value=value):
                    self.reject_change(lambda events: at(events[-1]["execution_evidence"], path[:-1]).update(
                        {path[-1]: value}), (name,), output="x")
        for field, value in (("seq", 5.0), ("seq", True), ("is_error", 0), ("truncated", 0)):
            self.reject_change(lambda events: events[-1].update({field: value}))
        for value in (4.0, True, -1, "4"):
            self.reject_change(lambda events: events[-2].update(seq=value))

    def test_evidence_source_and_tool_name_cannot_cross_branches(self):
        sources = {"exec_command": "local_process_observation",
                   "edit_file": "local_workspace_edit_observation"}
        for name in SUPPORTED:
            expected = sources.get(name, "local_workspace_read_observation")
            source = next(value for value in (
                "local_process_observation", "local_workspace_read_observation",
                "local_workspace_edit_observation") if value != expected)
            self.reject_change(lambda events: events[-1]["execution_evidence"].update(source=source), (name,))
            if name != "exec_command":
                wrong = "read_file" if name == "edit_file" else "edit_file"
                self.reject_change(
                    lambda events: events[-1]["execution_evidence"].update(tool_name=wrong),
                    (name,))
        self.reject_change(lambda events: events[-1]["execution_evidence"].update(tool_name="exec_command"),
                           ("exec_command",))

    def test_complete_evidence_cannot_cross_read_edit_or_process_branches(self):
        for recipient, donor in (("read_file", "edit_file"), ("edit_file", "exec_command"),
                                 ("exec_command", "read_file")):
            with self.subTest(recipient=recipient, donor=donor):
                donor_events, _ = fixture_events((donor,))
                evidence = copy.deepcopy(donor_events[-1]["execution_evidence"])
                self.reject_change(
                    lambda events: events[-1].update(execution_evidence=evidence),
                    (recipient,))

    def test_exact_run_and_call_identity_bind_start_finish_and_evidence(self):
        for reference in ("attempt_ref", "tool_invocation"):
            for field in ("session_id", "run_id", "tool_started_sequence"):
                with self.subTest(reference=reference, field=field):
                    self.reject_change(lambda events: events[-1]["execution_evidence"]["attempt"][reference].update(
                        {field: 3 if field == "tool_started_sequence" else "other"}))
        self.reject_change(lambda events: events[-1]["execution_evidence"]["attempt"]["tool_invocation"].update(
            tool_call_id="other"))
        for index in (0, -2, -1):
            for field in ("session_id", "run_id"):
                self.reject_change(lambda events: events[index].update({field: "other"}))
        self.reject_change(lambda events: events[-2]["call"].update(id="other"))
        self.reject_change(lambda events: events[-2]["call"].update(name="search_text"))
        self.reject_change(lambda events: events[-1].update(call_id="other"))

    def test_self_consistent_forged_tool_identity_still_cannot_change_the_run(self):
        for field in ("session_id", "run_id"):
            def drift(events):
                for event in events[-2:]:
                    event[field] = "other"
                attempt = events[-1]["execution_evidence"]["attempt"]
                for reference in ("attempt_ref", "tool_invocation"):
                    attempt[reference][field] = "other"
            self.reject_change(drift)

    def test_target_descriptor_placement_effect_artifacts_and_mobility_are_fixed(self):
        changes = [(('target', 'v'), 2), (('target', 'adapter_version'), "2"),
                   (('target', 'adapter_id'), "forge.remote"), (('target', 'status'), "offline"),
                   (('target', 'target_ref', 'target_id'), "remote"),
                   (('target', 'target_ref', 'kind'), "remote"),
                   (('target', 'target_ref', 'scope'), "global"),
                   (('placement_constraint', 'target_required', 'target_id'), "remote"),
                   (('effect', 'classification'), "unknown"), (('mobility',), "portable"),
                   (('input_artifacts',), [{"artifact_id": "extra"}]),
                   (('output_artifacts',), [{"artifact_id": "extra"}])]
        for name in SUPPORTED:
            wrong_capability = "workspace_read" if name == "edit_file" else "workspace_write"
            for path, value in [*changes, (("effect", "capability"), wrong_capability)]:
                with self.subTest(name=name, path=path):
                    self.reject_change(lambda events: at(events[-1]["execution_evidence"]["attempt"], path[:-1]).update(
                        {path[-1]: value}), (name,))

    def test_digest_binds_rendered_output_even_when_no_expected_process_text_is_declared(self):
        events, expected = fixture_events(("exec_command",))
        expected["exec_command"] = None
        events[-1]["output"] = "no"  # Same byte count; only the digest detects this change.
        with self.assertRaises(smoke.SmokeFailure):
            smoke.verify_tool_events(events, expected)
        for name in SUPPORTED:
            for field, value in (("rendered_output_bytes", 99), ("output_truncated", True)):
                self.reject_change(lambda events: events[-1]["execution_evidence"]["observation"].update(
                    {field: value}), (name,))
            for field, value in (("algorithm", "sha512"), ("sha256", "0" * 64), ("sha256", "A" * 64)):
                self.reject_change(lambda events: events[-1]["execution_evidence"]["observation"][
                    "rendered_output_digest"].update({field: value}), (name,))
            self.reject_change(lambda events: events[-1]["execution_evidence"]["observation"].update(
                rendered_output_bytes=len("é漢🙂\n")), (name,), output="é漢🙂\n")

    def test_process_environment_accepts_only_closed_legal_representations(self):
        reasons = ("local_process_digest_unavailable", "safe_environment_name_invalid_utf8",
                   "safe_environment_duplicate_names", "safe_environment_name_exceeds_capture_bound",
                   "safe_environment_value_invalid_utf8", "safe_environment_value_exceeds_capture_bound",
                   "safe_environment_too_many_entries", "safe_environment_missing_path",
                   "safe_environment_manifest_exceeds_bound", "safe_environment_serialization_failed")
        values = [{"status": "not_captured", "reason": reason} for reason in reasons]
        values += [{"status": "captured", "algorithm": "sha256", "sha256": "abcdef01" * 8,
                    "entry_count": count} for count in (1, 32)]
        for value in values:
            with self.subTest(value=value):
                events, expected = fixture_events(("exec_command",))
                events[-1]["execution_evidence"]["attempt"]["environment_digest"] = value
                smoke.verify_tool_events(events, expected)
        captured = values[-1]
        invalid = [{**captured, field: value} for field, value in (
            ("algorithm", "sha512"), ("sha256", "A" * 64), ("sha256", "g" * 64), ("sha256", "a" * 63),
            ("entry_count", 0), ("entry_count", 33), ("entry_count", True), ("entry_count", 1.0),
            ("status", "future"), ("reason", "safe_environment_missing_path"))]
        invalid += [{"status": "not_captured", "reason": reason} for reason in (
            "workspace_read_has_no_child_process_environment",
            "workspace_edit_has_no_child_process_environment", "unknown", None, [])]
        invalid += [{"status": "not_captured", "reason": reasons[0], "sha256": "a" * 64}, None]
        for value in invalid:
            with self.subTest(value=value):
                self.reject_change(lambda events: events[-1]["execution_evidence"]["attempt"].update(
                    environment_digest=value), ("exec_command",))
        for value in values:
            self.reject_change(lambda events: events[-1]["execution_evidence"]["attempt"].update(
                environment_digest=value))

    def test_workspace_environment_reasons_are_branch_specific(self):
        read_reason = "workspace_read_has_no_child_process_environment"
        edit_reason = "workspace_edit_has_no_child_process_environment"
        self.reject_change(lambda events: events[-1]["execution_evidence"]["attempt"].update(
            environment_digest={"status": "not_captured", "reason": edit_reason}))
        self.reject_change(lambda events: events[-1]["execution_evidence"]["attempt"].update(
            environment_digest={"status": "not_captured", "reason": read_reason}),
            ("edit_file",))

    def test_workspace_edit_is_strict_and_all_tools_keep_ordered_bindings(self):
        names = SUPPORTED
        events, expected = fixture_events(names)
        smoke.verify_tool_events(events, expected)

        def swap_evidence(events):
            first, second = events[2], events[4]
            first["execution_evidence"], second["execution_evidence"] = (
                second["execution_evidence"], first["execution_evidence"])
        self.reject_change(swap_evidence, SUPPORTED)
        self.reject_change(lambda events: events.reverse(), SUPPORTED)
        self.reject_change(lambda events: events.pop(-2), SUPPORTED)
        self.reject_change(lambda events: events.insert(-1, {"type": "assistant_delta"}), SUPPORTED)
        self.reject_change(lambda events: events[-1].update(seq=99), SUPPORTED)

    def test_workspace_edit_evidence_excludes_private_arguments_and_result_fields(self):
        events, expected = fixture_events(("edit_file",), output=(
            '{"path":"private-path","before_sha256":"private-before",'
            '"after_sha256":"private-after"}'))
        smoke.verify_tool_events(events, expected)
        encoded = json.dumps(events[-1]["execution_evidence"], sort_keys=True)
        for sentinel in ("private-path", "private-old", "private-new", "private-credential",
                         "private-before", "private-after"):
            with self.subTest(sentinel=sentinel):
                self.assertNotIn(sentinel, encoded)


if __name__ == "__main__":
    unittest.main()
