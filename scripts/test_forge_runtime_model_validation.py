"""Check explicit execution consent, collision handling, and report privacy."""

from contextlib import redirect_stderr, redirect_stdout
import hashlib
import io
import json
import os
from pathlib import Path
import signal
import subprocess
import sys
import tempfile
import time
import unittest
from unittest.mock import patch

import forge_runtime_model_validation as validation
from forge_runtime_model_validation_process import ProcessFailure, ProcessResult
from test_forge_runtime_model_validation_evidence import (
    encoded, good_events, good_query, good_receipt,
)


class DriverPreflightTests(unittest.TestCase):
    def setUp(self):
        self.temporary = tempfile.TemporaryDirectory()
        self.addCleanup(self.temporary.cleanup)
        self.root = Path(self.temporary.name)
        self.binary = self.root / "forge-runtime"
        self.binary.write_bytes(b"binary fixture")
        self.binary.chmod(0o700)
        self.report = self.root / "report.json"
        self.options = [str(self.binary), str(self.report), "--model", "fixture-model",
                        "--endpoint", "http://127.0.0.1:12345/v1"]

    def invoke(self, extra=(), options=None):
        output = io.StringIO()
        with redirect_stdout(output), redirect_stderr(output):
            status = validation.main([*(options or self.options), *extra])
        return status, output.getvalue()

    def assert_no_execution(self, extra=(), options=None):
        with patch.object(validation, "run_process") as runner, \
                patch.object(validation, "env_key") as key:
            status, output = self.invoke(extra, options)
        runner.assert_not_called()
        key.assert_not_called()
        return status, output

    def execute_options(self):
        return ["--execute", "--acknowledge-provider-cost", "--binary-sha256",
                hashlib.sha256(self.binary.read_bytes()).hexdigest()]

    def mocked_execution(self, extra=(), mutate=None):
        fixture = {}
        original_prepare = validation.prepare_fixture
        def prepare(workspace, json_schema_output=False):
            fixture.update(original_prepare(workspace, json_schema_output))
            return fixture
        def process(arguments, **_options):
            events = good_events(fixture)
            if "agent" in arguments:
                data = b"\n".join(map(encoded, [good_receipt(), *events])) + b"\n"
            else:
                query = good_query(events, fixture)
                query["inspection"]["run"]["execution"]["provider"]["model"] = "fixture-model"
                data = encoded(query)
            result = ProcessResult(data, b"", 0)
            return mutate(arguments, fixture, result) if mutate else result
        with patch.object(validation, "prepare_fixture", side_effect=prepare), \
                patch.object(validation, "env_key", return_value="dummy-private-key"), \
                patch.object(validation, "run_process", side_effect=process):
            status, output = self.invoke([*self.execute_options(), *extra])
        return status, json.loads(self.report.read_text()), output, fixture

    def test_default_prepares_without_reading_credentials_or_starting_binary(self):
        with patch.dict(os.environ, {"OPENAI_API_KEY": "unused-secret"}):
            status, output = self.assert_no_execution()
        report = json.loads(self.report.read_text())
        self.assertEqual(status, 0)
        self.assertEqual(report["status"], "not_executed")
        self.assertEqual(report["response_profile"], "text")
        self.assertIsNone(report["schema_sha256"])
        self.assertIsNone(report["failure_stage"])
        self.assertEqual(report["endpoint_sha256"],
                         hashlib.sha256(self.options[-1].encode()).hexdigest())
        self.assertNotIn("unused-secret", self.report.read_text() + output)

    def test_schema_prepare_is_private_outside_workspace_and_has_no_execution(self):
        seen = []
        original = validation.prepare_response_schema
        def prepare(directory, fixture):
            original(directory, fixture)
            path = fixture["schema_path"]
            self.assertEqual(path.parent, directory)
            self.assertNotEqual(path.parent, directory / "workspace")
            self.assertEqual(path.stat().st_mode & 0o777, 0o600)
            self.assertEqual(directory.stat().st_mode & 0o077, 0)
            self.assertEqual(path.read_bytes(), validation.canonical(validation.RESPONSE_SCHEMA))
            self.assertEqual(fixture["response_format"], {"profile_version": 1,
                             "schema_json": path.read_text()})
            seen.append(path)
        with patch.object(validation, "prepare_response_schema", side_effect=prepare):
            status, _ = self.assert_no_execution(["--json-schema-output"])
        report = json.loads(self.report.read_text())
        self.assertEqual(status, 0)
        self.assertEqual(report["status"], "not_executed")
        self.assertEqual(report["response_profile"], "json_schema_v1")
        self.assertEqual(report["schema_sha256"],
                         validation.sha256(validation.canonical(validation.RESPONSE_SCHEMA)))
        self.assertEqual(len(seen), 1)
        self.assertFalse(seen[0].exists())

    def test_schema_flag_precedes_prompt_and_verified_evidence_is_published(self):
        schema_paths = []
        def inspect(arguments, fixture, result):
            if "agent" in arguments:
                position = arguments.index("--response-schema")
                path = Path(arguments[position + 1])
                self.assertEqual(path, fixture["schema_path"])
                self.assertEqual(arguments[-1], fixture["prompt"])
                self.assertLess(position + 1, len(arguments) - 1)
                self.assertEqual(path.read_text(), fixture["response_format"]["schema_json"])
                self.assertNotIn("--dev", arguments)
                schema_paths.append(path)
            return result
        status, report, output, fixture = self.mocked_execution(["--json-schema-output"], inspect)
        self.assertEqual(status, 0, output)
        self.assertEqual(report["status"], "passed")
        self.assertEqual(report["tool_counts"], {"read_file": 2})
        self.assertEqual(report["event_count"], 9)
        self.assertTrue(all(report["checks"].values()))
        self.assertTrue(report["checks"]["response_schema_unchanged"])
        self.assertIsNone(report["failure_stage"])
        self.assertFalse(schema_paths[0].exists())
        self.assertNotIn(fixture["expected"]["package"], self.report.read_text() + output)

    def assert_no_unverified_evidence(self, report):
        self.assertEqual(report["event_count"], 0)
        self.assertEqual(report["tool_counts"], {})
        self.assertEqual(report["checks"], {})
        self.assertIsNone(report["result_sha256"])
        self.assertIsNone(report["journal_sha256"])

    def test_schema_mutation_after_inspection_fails_before_evidence_publication(self):
        canary = "private-schema-change-44189"
        def corrupt(arguments, fixture, result):
            if "show" in arguments:
                fixture["schema_path"].write_text(canary)
            return result
        status, report, output, _ = self.mocked_execution(["--json-schema-output"], corrupt)
        self.assertNotEqual(status, 0)
        self.assertEqual(report["error_code"], "response_schema_changed")
        self.assertEqual(report["failure_stage"], "integrity")
        self.assert_no_unverified_evidence(report)
        for private in (canary, validation.sha256(canary.encode())):
            self.assertNotIn(private, self.report.read_text() + output)

    def test_schema_mutation_before_agent_stops_without_a_subprocess(self):
        original = validation.prepare_response_schema
        def corrupt(directory, fixture):
            original(directory, fixture)
            fixture["schema_path"].write_bytes(b"changed before execution")
        with patch.object(validation, "prepare_response_schema", side_effect=corrupt), \
                patch.object(validation, "env_key", return_value="private-key"), \
                patch.object(validation, "run_process") as runner:
            status, _ = self.invoke([*self.execute_options(), "--json-schema-output"])
        self.assertNotEqual(status, 0)
        runner.assert_not_called()
        report = json.loads(self.report.read_text())
        self.assertEqual(report["failure_stage"], "integrity")
        self.assert_no_unverified_evidence(report)

    def test_agent_and_inspection_process_failures_keep_codes_stages_and_privacy(self):
        canary = "private-process-output-30091"
        for stage in ("agent_process", "inspection_process"):
            self.report.unlink(missing_ok=True)
            def fail(arguments, _fixture, result):
                if ("agent" in arguments) == (stage == "agent_process"):
                    return ProcessResult(canary.encode(), canary.encode(), 1)
                return result
            with self.subTest(stage=stage):
                status, report, output, _ = self.mocked_execution(["--json-schema-output"], fail)
                self.assertNotEqual(status, 0)
                self.assertEqual(report["failure_stage"], stage)
                self.assertEqual(report["error_code"], stage + "_failed")
                self.assert_no_unverified_evidence(report)
                for private in (canary, validation.sha256(canary.encode()), "dummy-private-key"):
                    self.assertNotIn(private, self.report.read_text() + output)

    def test_inner_failure_stage_survives_outer_scope_and_process_failure_is_compatible(self):
        def fail():
            raise validation.ValidationFailure("invalid_json", "answer_json")
        with self.assertRaises(validation.ValidationFailure) as raised:
            validation.at_stage("integrity", fail)
        report = validation.base_report()
        validation._failure(report, raised.exception)
        self.assertEqual(report["failure_stage"], "answer_json")
        self.assertEqual(report["error_code"], "invalid_json")
        validation._failure(report, ProcessFailure("process_timeout"))
        self.assertEqual(report["failure_stage"], "agent_process")
        self.assertEqual(report["error_code"], "process_timeout")
        validation._failure(report, "validation_failed", "untrusted-stage")
        self.assertIn(report["failure_stage"], validation.FAILURE_STAGES)
        self.assertNotEqual(report["failure_stage"], "untrusted-stage")

    def test_each_missing_execution_guard_stops_before_credentials_or_process(self):
        cases = [("--execute",), ("--acknowledge-provider-cost",),
                 ("--execute", "--acknowledge-provider-cost"),
                 ("--execute", "--binary-sha256", "a" * 64),
                 ("--acknowledge-provider-cost", "--binary-sha256", "a" * 64)]
        for mode in ([], ["--json-schema-output"]):
            for extra in cases:
                with self.subTest(extra=extra, mode=mode):
                    self.report.unlink(missing_ok=True)
                    status, _ = self.assert_no_execution([*mode, *extra])
                    self.assertNotEqual(status, 0)
                    self.assertEqual(json.loads(self.report.read_text())["failure_stage"],
                                     "configuration")

    def test_bad_binary_pin_stops_before_credentials_or_process(self):
        status, _ = self.assert_no_execution(
            ["--execute", "--acknowledge-provider-cost", "--binary-sha256", "0" * 64])
        self.assertNotEqual(status, 0)

    def test_endpoint_validation_rejects_private_components_without_echoing(self):
        sentinel = "sensitive-endpoint-sentinel"
        invalid = [f"https://{sentinel}:password@example.invalid/v1",
                   f"https://example.invalid/v1?key={sentinel}",
                   f"https://example.invalid/v1#{sentinel}",
                   f"http://{sentinel}.invalid/v1", "https://example.invalid/v2"]
        for endpoint in invalid:
            with self.subTest(endpoint=endpoint):
                self.report.unlink(missing_ok=True)
                options = [*self.options[:-1], endpoint]
                status, output = self.assert_no_execution(options=options)
                self.assertNotEqual(status, 0)
                self.assertNotIn(sentinel, output)

    def test_existing_report_is_preserved_and_no_child_is_started(self):
        original = b'{"status":"passed","sentinel":"preserve existing bytes"}\n'
        self.report.write_bytes(original)
        status, _ = self.assert_no_execution()
        self.assertNotEqual(status, 0)
        self.assertEqual(self.report.read_bytes(), original)

    def test_report_alias_of_binary_cannot_replace_binary(self):
        original = self.binary.read_bytes()
        for alias in (self.binary, self.root / "binary-hardlink"):
            if alias != self.binary:
                os.link(self.binary, alias)
            options = [str(self.binary), str(alias), *self.options[2:]]
            with self.subTest(alias=alias):
                status, _ = self.assert_no_execution(options=options)
                self.assertNotEqual(status, 0)
                self.assertEqual(self.binary.read_bytes(), original)

    def test_report_symlinks_and_directory_remain_untouched(self):
        existing = self.root / "target"
        existing.write_bytes(b"existing target")
        for target in (existing, self.root / "missing-target"):
            self.report.symlink_to(target)
            with self.subTest(target=target):
                status, _ = self.assert_no_execution()
                self.assertNotEqual(status, 0)
                self.assertTrue(self.report.is_symlink())
                self.assertEqual(os.readlink(self.report), str(target))
                self.assertEqual(existing.read_bytes(), b"existing target")
            self.report.unlink()
        self.report.mkdir()
        status, _ = self.assert_no_execution()
        self.assertNotEqual(status, 0)
        self.assertTrue(self.report.is_dir())

    def test_prepared_report_is_private(self):
        status, _ = self.assert_no_execution()
        self.assertEqual(status, 0)
        self.assertEqual(self.report.stat().st_mode & 0o777, 0o600)

    def test_missing_or_empty_environment_key_fails_before_child_start(self):
        for environment in ({}, {"OPENAI_API_KEY": ""}, {"OPENAI_API_KEY": "   "}):
            self.report.unlink(missing_ok=True)
            with self.subTest(environment=environment), \
                    patch.dict(os.environ, environment, clear=True), \
                    patch.object(validation, "run_process") as runner:
                status, _ = self.invoke(self.execute_options())
                self.assertNotEqual(status, 0)
                runner.assert_not_called()

    def test_running_marker_and_private_copy_precede_execution_then_cleanup(self):
        seen = []
        def fail(arguments, cwd, env, timeout, **_limits):
            self.assertEqual(json.loads(self.report.read_text())["status"], "running")
            installed = Path(arguments[0])
            self.assertNotEqual(installed, self.binary)
            self.assertEqual(installed.read_bytes(), self.binary.read_bytes())
            self.assertEqual(installed.stat().st_mode & 0o077, 0)
            self.assertNotIn("--dev", arguments)
            self.assertEqual(env["PATH"], "")
            self.assertEqual(timeout, 180)
            seen.append(installed)
            raise ProcessFailure("process_timeout")
        with patch.object(validation, "env_key", return_value="ephemeral-key"), \
                patch.object(validation, "run_process", side_effect=fail):
            status, output = self.invoke(self.execute_options())
        self.assertNotEqual(status, 0)
        self.assertEqual(len(seen), 1)
        self.assertFalse(seen[0].exists(), "the copied binary and scratch state survived")
        report = json.loads(self.report.read_text())
        self.assertEqual(report["status"], "failed")
        self.assertNotIn("ephemeral-key", self.report.read_text() + output)

    def test_untrusted_child_diagnostics_never_enter_report_or_terminal(self):
        sentinel = "sensitive-provider-body-and-api-key"
        endpoint = self.options[-1]
        result = ProcessResult((sentinel + endpoint).encode(), sentinel.encode(), 1)
        with patch.object(validation, "env_key", return_value=sentinel), \
                patch.object(validation, "run_process", return_value=result):
            status, output = self.invoke(self.execute_options())
        self.assertNotEqual(status, 0)
        written = self.report.read_text()
        self.assertEqual(json.loads(written)["status"], "failed")
        self.assertNotIn(sentinel, written + output)
        self.assertNotIn(endpoint, written + output)

    def test_failure_to_flush_final_success_cannot_leave_a_passed_report(self):
        original_fsync = os.fsync
        def complete(_args, _descriptor, report):
            report["status"] = "passed"
        def fail_success_flush(descriptor):
            if json.loads(self.report.read_text())["status"] == "passed":
                raise OSError("sensitive-filesystem-diagnostic")
            return original_fsync(descriptor)
        with patch.object(validation, "perform", side_effect=complete), \
                patch.object(validation.os, "fsync", side_effect=fail_success_flush):
            status, output = self.invoke()
        self.assertNotEqual(status, 0)
        try:
            document = json.loads(self.report.read_text())
        except (ValueError, FileNotFoundError):
            document = {}
        self.assertNotEqual(document.get("status"), "passed")
        self.assertNotIn("sensitive-filesystem-diagnostic", output)

    def test_binary_symlink_cannot_supply_an_executable_after_preflight(self):
        alias = self.root / "binary-alias"
        alias.symlink_to(self.binary)
        options = [str(alias), str(self.report), *self.options[2:]]
        status, _ = self.assert_no_execution(options=options)
        self.assertNotEqual(status, 0)

    def test_actual_binary_growth_cannot_exceed_capture_or_copy_cap(self):
        original_fstat = os.fstat
        def underreported(descriptor):
            fields = list(original_fstat(descriptor))
            fields[6] = 1
            return os.stat_result(fields)
        destination = io.BytesIO()
        with patch.object(validation, "MAX_BINARY_BYTES", 4), \
                patch.object(validation.os, "fstat", side_effect=underreported), \
                self.assertRaises(validation.ValidationFailure) as raised:
            validation.digest_file(self.binary, destination)
        self.assertEqual(raised.exception.code, "binary_size_limit")
        self.assertLessEqual(len(destination.getvalue()), 4)

    def test_sigterm_to_driver_stops_its_child_and_fails_the_report(self):
        marker = self.root / "child-pid"
        source = (f"#!{sys.executable}\nimport os,signal,time\n"
                  "signal.signal(signal.SIGTERM,signal.SIG_IGN)\n"
                  f"open({str(marker)!r},'w').write(str(os.getpid()))\n"
                  "while True: time.sleep(1)\n")
        self.binary.write_text(source)
        command = [sys.executable, str(Path(validation.__file__)),
                   *self.options, *self.execute_options()]
        with subprocess.Popen(command, env={"OPENAI_API_KEY": "dummy-test-key"},
                              stdout=subprocess.PIPE, stderr=subprocess.PIPE) as driver:
            try:
                deadline = time.monotonic() + 5
                while not marker.exists() and driver.poll() is None and time.monotonic() < deadline:
                    time.sleep(0.01)
                self.assertTrue(marker.exists(), "the driver did not launch its fixture child")
                driver.send_signal(signal.SIGTERM)
                stdout, stderr = driver.communicate(timeout=8)
            finally:
                if driver.poll() is None:
                    driver.kill()
                    driver.wait(timeout=2)
        self.assertNotEqual(driver.returncode, 0)
        self.assertEqual(json.loads(self.report.read_text())["status"], "failed")
        self.assertNotIn(b"dummy-test-key", stdout + stderr + self.report.read_bytes())
        with self.assertRaises(ProcessLookupError):
            os.kill(int(marker.read_text()), 0)


if __name__ == "__main__":
    unittest.main()
