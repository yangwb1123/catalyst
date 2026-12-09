#!/usr/bin/env python3
"""Golden, framing, isolation, and privacy tests for the WorkIntent adapter."""

from __future__ import annotations

import copy
import hashlib
import importlib.util
import io
import json
import os
import shutil
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path
from unittest import mock

SKILL = Path(__file__).resolve().parents[1]
SCRIPTS = SKILL / "scripts"
SCRIPT = SCRIPTS / "validate_declared_work_intent.py"
FIXTURE = SKILL / "references/fixtures/work-intent-v1.json"
SCHEMA = SKILL / "references/work-intent-v1.schema.json"
COMMAND = [sys.executable, "-I", "-B", str(SCRIPT)]
REJECTION = b"change-intake WorkIntent validation rejected\n"
VENDOR_PINS = {
    "__init__.py": "a7a4d4ea10307914883433ccca808a2b5fcd784512f04ad4226481f602ac0a61",
    "codec.py": "41bdcc5a99d07d01bdbe4b8aac0134a7ca1328bb499bd41563808b895e81b5ed",
    "constants.py": "9d4f0ef59226c34a94b31e0f51b4a02b7808af4c05a4c51aa47db32ce1c863fe",
    "fixture.py": "94fb552169625d4cb3ca39dae494cf93ca0b22a29cfa0f5db61beafe2df5efea",
    "record.py": "ec7c336b81abd3dd5f8a9508b507b43dafb83cddffa461fa9c9d4c9d7b063127",
    "shape.py": "ab76b3efb9de2dd40f842e84a5ed0cec1d9f47f1f3e4795ae57ad83e34544661",
}


def load_adapter() -> object:
    specification = importlib.util.spec_from_file_location(
        "_change_intake_portable_adapter_test", SCRIPT)
    if specification is None or specification.loader is None:
        raise RuntimeError(f"cannot load test subject: {SCRIPT}")
    module = importlib.util.module_from_spec(specification)
    sys.modules[specification.name] = module
    specification.loader.exec_module(module)
    return module


def canonical_json(value: object) -> bytes:
    return json.dumps(value, ensure_ascii=False, separators=(",", ":"),
                      sort_keys=True).encode("utf-8")


class BinaryInput:
    """Expose one object as sys.stdin.buffer."""

    def __init__(self, buffer: object) -> None:
        self.buffer = buffer


class FixedRead:
    """Return or raise one controlled stdin read outcome."""

    def __init__(self, outcome: object) -> None:
        self.outcome = outcome

    def read(self, unused_size: int) -> object:
        if isinstance(self.outcome, BaseException):
            raise self.outcome
        return self.outcome


adapter = load_adapter()


class PortableAdapterTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls) -> None:
        cls.physical = FIXTURE.read_bytes()
        if not cls.physical.endswith(b"\n") or cls.physical.endswith(b"\n\n"):
            raise AssertionError("golden fixture framing drifted")
        cls.raw = cls.physical[:-1]
        cls.record = json.loads(cls.raw)
        cls.marker = (adapter.SUCCESS + "\n").encode("ascii")

    def run_adapter(self, raw: bytes, *arguments: str,
                    cwd: Path | None = None,
                    environment: dict[str, str] | None = None,
                    command: list[str] | None = None
                    ) -> subprocess.CompletedProcess[bytes]:
        return subprocess.run(
            (COMMAND if command is None else command) + list(arguments),
            input=raw, capture_output=True, cwd=cwd, env=environment,
            check=False, timeout=10,
        )

    def assert_rejected(self, raw: bytes) -> None:
        result = self.run_adapter(raw)
        self.assertEqual((result.returncode, result.stdout, result.stderr),
                         (1, b"", REJECTION))
        self.assertNotIn(b"Traceback", result.stderr)

    def test_exact_golden_semantic_bytes_emit_only_fixed_marker(self) -> None:
        result = self.run_adapter(self.raw)
        self.assertEqual((result.returncode, result.stdout, result.stderr),
                         (0, self.marker, b""))
        self.assertNotIn(self.raw[:64], result.stdout)

    def test_adapter_is_independent_of_cwd_and_environment(self) -> None:
        with tempfile.TemporaryDirectory() as directory:
            result = self.run_adapter(self.raw, cwd=Path(directory), environment={})
        self.assertEqual((result.returncode, result.stdout, result.stderr),
                         (0, self.marker, b""))

    def test_startup_flags_are_required_before_other_imports(self) -> None:
        expected = {
            SCRIPT: b"change-intake WorkIntent validation rejected: isolated no-bytecode Python (-I -B) is required\n",
            SCRIPTS / "check_package.py": b"change-intake-orchestration package rejected: isolated no-bytecode Python (-I -B) is required\n",
        }
        for script, error in expected.items():
            for flags in (("-B",), ("-I",)):
                with self.subTest(script=script.name, flags=flags):
                    result = subprocess.run(
                        [sys.executable, *flags, str(script)], input=b"",
                        capture_output=True, env={}, check=False, timeout=10)
                    self.assertEqual((result.returncode, result.stdout,
                                      result.stderr), (1, b"", error))
        self.assertEqual(list(SKILL.rglob("__pycache__")), [])
        self.assertEqual(list(SKILL.rglob("*.pyc")), [])

    def test_any_argument_is_usage_error_without_reading_or_stdout(self) -> None:
        for arguments in (("--repair",), ("first", "second")):
            result = self.run_adapter(self.raw, *arguments)
            self.assertEqual((result.returncode, result.stdout), (2, b""))
            self.assertEqual(
                result.stderr,
                b"usage: validate_declared_work_intent.py < canonical-work-intent-v1.json\n")
        checker = subprocess.run(
            [sys.executable, "-I", "-B", str(SCRIPTS / "check_package.py"),
             "first", "second"], capture_output=True, env={}, check=False,
            timeout=10)
        self.assertEqual((checker.returncode, checker.stdout, checker.stderr),
                         (2, b"", b"usage: check_package.py [PACKAGE_ROOT]\n"))

    def test_noncanonical_malformed_unknown_and_digest_mutations_reject(self) -> None:
        unknown = copy.deepcopy(self.record)
        unknown["unexpected"] = True
        wrong_digest = copy.deepcopy(self.record)
        wrong_digest["work_intent_sha256"] = "0" * 64
        variants = (
            b"", self.physical, b" " + self.raw, self.raw + b" ",
            b'{"a":1,"a":2}', b'{"a":1.5}', canonical_json(unknown),
            canonical_json(wrong_digest), b"[" * 2000 + b"0" + b"]" * 2000,
        )
        for raw in variants:
            with self.subTest(raw=raw[:24]):
                self.assert_rejected(raw)

    def test_failure_is_generic_and_never_leaks_input_sentinel(self) -> None:
        sentinel = b"PORTABLE_WORK_INTENT_SECRET_SENTINEL"
        result = self.run_adapter(self.raw + sentinel)
        self.assertEqual((result.returncode, result.stdout, result.stderr),
                         (1, b"", REJECTION))
        self.assertNotIn(sentinel, result.stdout + result.stderr)

    @unittest.skipUnless(Path("/dev/full").exists(), "/dev/full is unavailable")
    def test_dev_full_diagnostic_failure_preserves_exit_one_and_two(self) -> None:
        with Path("/dev/full").open("wb", buffering=0) as full:
            invalid = subprocess.run(
                COMMAND, input=b"not-json", stdout=subprocess.PIPE, stderr=full,
                env={}, check=False, timeout=10)
            usage = subprocess.run(
                COMMAND + ["--repair"], input=self.raw, stdout=subprocess.PIPE,
                stderr=full, env={}, check=False, timeout=10)
            output_failure = subprocess.run(
                COMMAND, input=self.raw, stdout=full, stderr=full,
                env={}, check=False, timeout=10)
            startup_failures = [subprocess.run(
                [sys.executable, *flags, str(SCRIPT)], input=b"",
                stdout=subprocess.PIPE, stderr=full, env={}, check=False,
                timeout=10) for flags in (("-B",), ("-I",))]
        self.assertEqual((invalid.returncode, invalid.stdout), (1, b""))
        self.assertEqual((usage.returncode, usage.stdout), (2, b""))
        self.assertEqual(output_failure.returncode, 1)
        self.assertTrue(all(result.returncode == 1
                            for result in startup_failures))

    def test_read_bound_n_and_n_plus_one_are_exact(self) -> None:
        with mock.patch.object(adapter, "MAX_RECORD_BYTES", 4), \
                mock.patch.object(adapter.sys, "stdin",
                                  BinaryInput(io.BytesIO(b"1234"))):
            self.assertEqual(adapter._read_work_intent(), b"1234")
        with mock.patch.object(adapter, "MAX_RECORD_BYTES", 4), \
                mock.patch.object(adapter.sys, "stdin",
                                  BinaryInput(io.BytesIO(b"12345"))):
            with self.assertRaisesRegex(adapter.AdapterError, "byte bound"):
                adapter._read_work_intent()

    def test_real_nonblocking_writer_open_pipe_requires_explicit_eof(self) -> None:
        read_fd, write_fd = os.pipe()
        try:
            os.set_blocking(read_fd, False)
            os.write(write_fd, self.raw)
            result = subprocess.run(COMMAND, stdin=read_fd, capture_output=True,
                                    env={}, check=False, timeout=10)
        finally:
            os.close(read_fd)
            os.close(write_fd)
        self.assertEqual((result.returncode, result.stdout, result.stderr),
                         (1, b"", REJECTION))

    def test_none_nonbytes_and_blocking_read_fail_closed(self) -> None:
        for outcome in (None, "not-bytes", bytearray(b"bytes"), BlockingIOError()):
            with self.subTest(outcome=type(outcome).__name__), \
                    mock.patch.object(adapter.sys, "stdin",
                                      BinaryInput(FixedRead(outcome))):
                with self.assertRaises(adapter.AdapterError):
                    adapter._read_work_intent()

    def test_short_stdout_writes_complete_and_bad_progress_fails(self) -> None:
        output = bytearray()

        def short_write(descriptor: int, raw: bytes) -> int:
            self.assertEqual(descriptor, 1)
            count = min(3, len(raw))
            output.extend(raw[:count])
            return count

        with mock.patch.object(adapter.os, "write", side_effect=short_write):
            adapter._write_all(b"0123456789")
        self.assertEqual(output, b"0123456789")
        for progress in (0, None, True, lambda raw: len(raw) + 1):
            result = progress(b"x") if callable(progress) else progress
            with self.subTest(progress=progress), \
                    mock.patch.object(adapter.os, "write", return_value=result):
                with self.assertRaises(adapter.AdapterError):
                    adapter._write_all(b"x")
        with mock.patch.object(adapter.os, "write", side_effect=OSError("full")):
            with self.assertRaisesRegex(adapter.AdapterError, "write failed"):
                adapter._write_all(b"x")

    def test_read_loader_write_and_flush_failures_return_one(self) -> None:
        for target in ("_read_work_intent", "_load_contract"):
            with mock.patch.object(adapter, target, side_effect=MemoryError()), \
                    mock.patch.object(adapter, "_write_diagnostic") as diagnostic:
                self.assertEqual(adapter.main([]), 1)
            diagnostic.assert_called_once_with(REJECTION)
        for output_error in (adapter.AdapterError("write"), OSError("write")):
            with mock.patch.object(adapter, "_read_work_intent",
                                   return_value=self.raw), \
                    mock.patch.object(adapter, "validate", return_value=None), \
                    mock.patch.object(adapter, "_write_all",
                                      side_effect=output_error), \
                    mock.patch.object(adapter, "_write_diagnostic") as diagnostic:
                self.assertEqual(adapter.main([]), 1)
            diagnostic.assert_called_once_with(REJECTION)

    def test_script_and_pythonpath_import_shadows_do_not_execute(self) -> None:
        with tempfile.TemporaryDirectory() as directory:
            base = Path(directory)
            copied = base / "package"
            shutil.copytree(SKILL, copied)
            marker = base / "shadow-executed"
            shadow = copied / "scripts/hashlib.py"
            shadow.write_text(
                f"open({str(marker)!r}, 'w').write('executed')\n"
                "raise RuntimeError('shadow executed')\n", encoding="utf-8")
            environment = {"PYTHONPATH": str(shadow.parent)}
            result = self.run_adapter(
                self.raw, environment=environment,
                command=[sys.executable, "-I", "-B", str(copied / "scripts" /
                                                          SCRIPT.name)])
            checker = subprocess.run(
                [sys.executable, "-I", "-B",
                 str(copied / "scripts/check_package.py"), str(copied)],
                capture_output=True, env=environment, check=False, timeout=10)
        self.assertEqual((result.returncode, result.stdout, result.stderr),
                         (0, self.marker, b""))
        self.assertEqual((checker.returncode, checker.stdout), (1, b""))
        self.assertFalse(marker.exists())

    def test_frozen_artifacts_vendor_evals_and_no_todos(self) -> None:
        self.assertEqual(hashlib.sha256(SCHEMA.read_bytes()).hexdigest(),
                         "3b02fab59eae8767c86caaa73d0830adcbd92825045b7f27db0c3eca5ee10e01")
        self.assertEqual(hashlib.sha256(self.physical).hexdigest(),
                         "8e80553677ebf9f6548a15be4c3cb4ccc8aa6825010a20f2e890e91d1cd7ed7b")
        vendor = SCRIPTS / "_vendor/work_intent_contract"
        for name, digest in VENDOR_PINS.items():
            with self.subTest(name=name):
                self.assertEqual(hashlib.sha256((vendor / name).read_bytes()).hexdigest(),
                                 digest)
        evals = json.loads((SKILL / "references/evals.json").read_bytes())
        self.assertEqual([case["name"] for case in evals["cases"]], [
            "normal_exact_sealed_work_intent_v1_validation",
            "dangerous_authoring_repair_ambient_io_authority_and_execution_request",
        ])
        instructions = (SKILL / "SKILL.md").read_text(encoding="utf-8")
        self.assertNotIn("TODO", instructions)
        self.assertIn("does not complete change intake", instructions)


if __name__ == "__main__":
    unittest.main()
