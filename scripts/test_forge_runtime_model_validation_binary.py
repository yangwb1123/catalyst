"""Optional standalone-binary integration against loopback Responses fixtures."""

from contextlib import redirect_stderr, redirect_stdout
import hashlib
import io
import json
import os
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

import forge_runtime_model_validation as validation
from forge_runtime_release_smoke import LocalResponses, final_stream, tool_stream


BINARY = os.environ.get("FORGE_MODEL_VALIDATION_BINARY")


@unittest.skipUnless(BINARY, "set FORGE_MODEL_VALIDATION_BINARY for offline binary checks")
class StandaloneValidationTests(unittest.TestCase):
    def test_actual_reads_and_separate_durable_inspection_pass(self):
        for schema_output in (False, True):
            with self.subTest(json_schema_output=schema_output):
                status, report, requests, output, fixture = self.exercise(
                    json_schema_output=schema_output)
                self.assertEqual(status, 0, output)
                self.assert_success(report, requests, fixture, schema_output)

    def assert_success(self, report, requests, fixture, schema_output):
        self.assertEqual(report["status"], "passed")
        self.assertIsNone(report["failure_stage"])
        self.assertEqual(len(requests), 3)
        self.assertEqual(requests[0]["model"], "offline-validation-model")
        self.assertEqual(requests[0]["max_output_tokens"], 512)
        names = {tool["name"] for tool in requests[0]["tools"]}
        self.assertTrue({"read_file", "list_files", "search_text"} <= names)
        self.assertFalse({"edit_file", "exec_command"} & names)
        for index, path in enumerate(("release.json", "gates.txt"), 1):
            self.assert_provider_read(requests, f"call-{index}", fixture["files"][path])
        self.assertTrue(report["journal_sha256"])
        self.assertTrue(report["result_sha256"])
        self.assertIsNone(report["usage"])
        self.assertIsNone(report["cost"])
        self.assertFalse(report["hard_spend_cap"])
        for field in ("model_identity_authenticated", "publisher_authenticated",
                      "release_readiness_established", "package_manifest_modified", "os_sandbox"):
            self.assertFalse(report[field], field)
        self.assert_profile(report, requests, fixture, schema_output)

    def assert_profile(self, report, requests, fixture, schema_output):
        provider = fixture["durable_provider"]
        if schema_output:
            profile = fixture["response_format"]
            expected = {"format": {"type": "json_schema", "name": "forge_agent_result",
                        "strict": True, "schema": json.loads(profile["schema_json"])}}
            self.assertEqual(report["response_profile"], "json_schema_v1")
            self.assertEqual(report["schema_sha256"],
                             hashlib.sha256(profile["schema_json"].encode()).hexdigest())
            self.assertEqual(provider["kind"], "open_ai_agent_json_schema")
            self.assertEqual(provider["response_format"], profile)
            for request in requests:
                self.assertEqual(request.get("text"), expected)
        else:
            self.assertEqual(report["response_profile"], "text")
            self.assertIsNone(report["schema_sha256"])
            self.assertEqual(provider["kind"], "open_ai_agent")
            self.assertNotIn("response_format", provider)
            self.assertTrue(all("text" not in request for request in requests))

    def test_completed_model_answer_without_reads_is_rejected(self):
        for schema_output in (False, True):
            with self.subTest(json_schema_output=schema_output):
                status, report, requests, _, _ = self.exercise(
                    answer_only=True, json_schema_output=schema_output)
                self.assertNotEqual(status, 0)
                self.assertEqual(report["status"], "failed")
                self.assertEqual(report["failure_stage"], "tool_evidence")
                self.assertEqual(len(requests), 1)
                self.assert_unpublished_evidence(report)

    def test_schema_inspection_must_match_the_exact_persisted_profile(self):
        for mutation in ("kind", "missing", "version", "boolean_version", "float_version",
                         "schema", "extra"):
            with self.subTest(mutation=mutation):
                status, report, requests, _, _ = self.exercise(
                    json_schema_output=True, tamper_config=mutation)
                self.assertNotEqual(status, 0)
                self.assertEqual(report["status"], "failed")
                self.assertEqual(report["error_code"], "execution_configuration_mismatch")
                self.assertEqual(report["failure_stage"], "inspection")
                self.assertEqual(len(requests), 3)
                self.assert_unpublished_evidence(report)

    def assert_unpublished_evidence(self, report):
        self.assertEqual(report["event_count"], 0)
        self.assertEqual(report["tool_counts"], {})
        self.assertEqual(report["checks"], {})
        self.assertIsNone(report["result_sha256"])
        self.assertIsNone(report["journal_sha256"])

    def exercise(self, answer_only=False, json_schema_output=False, tamper_config=False):
        binary = Path(BINARY).resolve()
        self.assertTrue(binary.is_file(), "the configured standalone binary is absent")
        binary_digest = hashlib.sha256(binary.read_bytes()).hexdigest()
        fixture = {}
        original_prepare = validation.prepare_fixture
        original_verify = validation.verify_evidence
        with tempfile.TemporaryDirectory() as directory, LocalResponses([]) as server:
            report_path = Path(directory) / "report.json"
            def prepare(workspace, json_schema_output=False):
                fixture.update(original_prepare(workspace, json_schema_output))
                answer = final_stream(json.dumps(fixture["expected"]))
                reads = [tool_stream(1, "read_file", {"path": "release.json"}),
                         tool_stream(2, "read_file", {"path": "gates.txt"})]
                server.responses[:] = [answer] if answer_only else [*reads, answer]
                return fixture
            def verify(stdout, query, *arguments):
                inspection = json.loads(query)
                provider = inspection["inspection"]["run"]["execution"]["provider"]
                fixture["durable_provider"] = json.loads(json.dumps(provider))
                self.mutate_profile(provider, tamper_config)
                return original_verify(stdout, json.dumps(inspection).encode(), *arguments)
            status, output = self.run_validation(binary, binary_digest, report_path,
                                                server, prepare, verify, json_schema_output)
            report_bytes = report_path.read_text()
            endpoint = server.env["OPENAI_BASE_URL"]
            self.assertNotIn(endpoint, report_bytes + output)
            self.assertEqual(json.loads(report_bytes)["endpoint_sha256"],
                             hashlib.sha256(endpoint.encode()).hexdigest())
            for private in ("dummy-loopback-key", fixture["expected"]["package"]):
                self.assertNotIn(private, report_bytes + output)
                self.assertNotIn(hashlib.sha256(private.encode()).hexdigest(), report_bytes + output)
            self.assertFalse(server.responses, "fixture responses were not fully consumed")
            return status, json.loads(report_bytes), server.requests, output, fixture

    def run_validation(self, binary, binary_digest, report_path, server, prepare, verify,
                       json_schema_output):
        arguments = [str(binary), str(report_path), "--model", "offline-validation-model",
                     "--endpoint", server.env["OPENAI_BASE_URL"], "--execute",
                     "--acknowledge-provider-cost", "--binary-sha256", binary_digest]
        if json_schema_output:
            arguments.append("--json-schema-output")
        output = io.StringIO()
        with patch.object(validation, "prepare_fixture", side_effect=prepare), \
                patch.object(validation, "verify_evidence", side_effect=verify), \
                patch.dict(os.environ, {"OPENAI_API_KEY": "dummy-loopback-key"}), \
                redirect_stdout(output), redirect_stderr(output):
            status = validation.main(arguments)
        return status, output.getvalue()

    def mutate_profile(self, provider, mutation):
        if mutation == "kind":
            provider["kind"] = "open_ai_agent"
        elif mutation == "missing":
            provider.pop("response_format")
        elif mutation == "version":
            provider["response_format"]["profile_version"] = 2
        elif mutation == "boolean_version":
            provider["response_format"]["profile_version"] = True
        elif mutation == "float_version":
            provider["response_format"]["profile_version"] = 1.0
        elif mutation == "schema":
            provider["response_format"]["schema_json"] = '{"type":"object"}'
        elif mutation == "extra":
            provider["response_format"]["extra"] = True

    def assert_provider_read(self, requests, call_id, expected):
        outputs = [item["output"] for request in requests for item in request["input"]
                   if item.get("type") == "function_call_output"
                   and item.get("call_id") == call_id]
        self.assertTrue(outputs, "a real tool result did not reach the next provider request")
        self.assertTrue(all(value.encode() == expected for value in outputs))


if __name__ == "__main__":
    unittest.main()
