#!/usr/bin/env python3
"""Offline evidence regressions that do not require a compiled Runtime binary."""

from contextlib import closing
import copy
import hashlib
import json
from pathlib import Path
import sqlite3
import stat
import tempfile
from types import SimpleNamespace
import unittest
from unittest.mock import call, patch

import forge_runtime_release_smoke as smoke


class BackupReceiptTests(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory(prefix="forge-backup-test-")
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name)
        self.state = self.root / "state"
        self.state.mkdir(mode=0o700)
        self.backup = self.state / "backups/hub-v36-manual-a9Zp04X0Y1234567.sqlite3"
        self.backup.parent.mkdir(mode=0o700)
        with closing(sqlite3.connect(self.backup)) as db:
            db.execute("PRAGMA user_version = 36")
        self.backup.chmod(0o600)
        self.destination = self.root / "hub.sqlite3"
        self.receipt = {"v": 1, "type": "hub_backup", "schema_version": 36,
                        "backup_file": str(self.backup.relative_to(self.state)),
                        "size_bytes": self.backup.stat().st_size,
                        "sha256": hashlib.sha256(self.backup.read_bytes()).hexdigest()}

    def test_native_receipt_restores_only_into_isolated_state(self):
        driver = smoke.Smoke(None, None)
        driver.temp, driver.state = self.root, self.state
        driver.workspace, driver.dev_run_id = self.root / "workspace", "dev"
        restored = self.root / "restored-state"
        run = {"inspection": {"events": [{"type": "run_finished"}]}}
        sessions = {"sessions": [{"id": "test"}]}
        outputs = [SimpleNamespace(stdout=json.dumps(value), stderr="")
                   for value in (run, sessions, self.receipt, run, sessions)]
        with patch.object(driver, "run", side_effect=outputs) as invoke, patch.object(driver, "record"):
            driver.check_backup_restore()
        show = ["run", "show", "dev"]
        listing = ["-C", driver.workspace, "session", "list"]
        self.assertEqual(invoke.call_args_list, [
            call(["--state-dir", state, "--json", *args])
            for state, args in ((self.state, show), (self.state, listing), (self.state, ["backup", "create"]),
                                (restored, show), (restored, listing))])
        database = restored / "hub.sqlite3"
        self.assertEqual(database.read_bytes(), self.backup.read_bytes())
        self.assertEqual(stat.S_IMODE(database.stat().st_mode), 0o600)

    def test_receipt_has_exact_unique_fields_and_types(self):
        good = json.dumps(self.receipt)
        missing = self.receipt.copy()
        del missing["sha256"]
        for invalid in ("{", "null", "[]", good + good, '{"v":1,' + good[1:], json.dumps(missing)):
            with self.subTest(invalid=invalid), self.assertRaises(smoke.SmokeFailure):
                smoke.parse_backup_receipt(invalid)
        for changed in ({"extra": 1}, {"v": True}, {"v": 1.0}, {"v": 2}, {"type": "backup"},
                        {"schema_version": 36.0}, {"schema_version": 35}, {"size_bytes": True},
                        {"size_bytes": 0}, {"size_bytes": 1.0}, {"sha256": None},
                        {"sha256": "a" * 63}, {"sha256": "A" * 64}, {"sha256": "g" * 64}):
            with self.subTest(changed=changed), self.assertRaises(smoke.SmokeFailure):
                smoke.parse_backup_receipt(json.dumps({**self.receipt, **changed}))

    def test_rejects_unsafe_paths_and_non_manual_names(self):
        name = self.backup.name
        for path in (None, str(self.backup), name, f"../backups/{name}", f"backups/../{name}",
                     f"backups//{name}", f"backups/{name}\n", "backups/hub-v36-manual-.sqlite3",
                     "backups/hub-v36-manual-short.sqlite3", "backups/hub-v36-manual-é.sqlite3",
                     f"backups/{name.replace('v36', 'v35')}",
                     "backups/hub-v36-before-upgrade-1.sqlite3"):
            with self.subTest(path=path), self.assertRaisesRegex(smoke.SmokeFailure, "path"):
                smoke.parse_backup_receipt(json.dumps({**self.receipt, "backup_file": path}))

    def reject_restore(self, message, **fields):
        output = json.dumps({**self.receipt, **fields})
        with self.assertRaisesRegex(smoke.SmokeFailure, message):
            smoke.restore_backup(self.state, output, self.destination)

    def test_receipt_must_match_actual_file(self):
        self.reject_restore("size mismatch", size_bytes=self.receipt["size_bytes"] + 1)
        self.reject_restore("SHA-256 mismatch", sha256="0" * 64)

    def test_rejects_exposed_files_and_aliases(self):
        self.backup.chmod(0o644)
        self.reject_restore("private regular")
        self.backup.chmod(0o600)
        alias = self.root / "alias"
        alias.hardlink_to(self.backup)
        self.reject_restore("private regular")
        self.backup.unlink()
        self.backup.symlink_to(alias)
        self.reject_restore("private backup")
        self.assertFalse(self.destination.exists())

    def test_rejects_exposed_or_symlinked_backup_directory(self):
        folder = self.backup.parent
        folder.chmod(0o755)
        self.reject_restore("insecure backup directory")
        folder.chmod(0o700)
        moved = folder.rename(self.root / "other")
        folder.symlink_to(moved)
        self.reject_restore("private backup")
        self.assertFalse(self.destination.exists())

    def test_matching_digest_does_not_bypass_foreign_key_check(self):
        with closing(sqlite3.connect(self.backup)) as db:
            db.executescript("""
                PRAGMA foreign_keys = OFF;
                CREATE TABLE parent(id INTEGER PRIMARY KEY);
                CREATE TABLE child(parent_id INTEGER REFERENCES parent(id));
                INSERT INTO child VALUES (1);
            """)
        self.reject_restore("broken references", size_bytes=self.backup.stat().st_size,
                            sha256=hashlib.sha256(self.backup.read_bytes()).hexdigest())


class ToolEvidenceTests(unittest.TestCase):
    def test_failed_truncated_or_wrong_content_is_rejected(self):
        fixture = Path(__file__).resolve().parents[1] / "forge-runtime/crates/domain/tests/fixtures/local_execution_evidence.v2.json"
        evidence = json.loads(fixture.read_text())["workspace_read"]
        evidence["observation"]["rendered_output_bytes"] = len(smoke.README_CONTENT.encode())
        evidence["observation"]["rendered_output_digest"]["sha256"] = hashlib.sha256(
            smoke.README_CONTENT.encode()).hexdigest()
        identity = {"session_id": "session-1", "run_id": "run-1"}
        prefix = [{"type": "run_started", **identity},
                  {"type": "tool_started", **identity, "seq": 4,
                   "call": {"id": "read-1", "name": "read_file"}}]
        good = {"type": "tool_finished", "name": "read_file", "is_error": False,
                "truncated": False, "output": smoke.README_CONTENT, **identity, "seq": 5,
                "call_id": "read-1", "execution_evidence": evidence}
        smoke.verify_tool_events([*prefix, good], {"read_file": smoke.README_CONTENT})
        for changed in ({"is_error": True}, {"truncated": True}, {"output": "wrong"}):
            with self.subTest(changed=changed), self.assertRaises(smoke.SmokeFailure):
                smoke.verify_tool_events([*prefix, {**good, **changed}], {"read_file": smoke.README_CONTENT})

    def test_provider_must_receive_the_expected_read_bytes(self):
        item = {"type": "function_call_output", "call_id": "call-1", "output": smoke.NOTE_BEFORE}
        request = {"input": [item]}
        smoke.verify_provider_output([request], "call-1", smoke.NOTE_BEFORE)
        wrong = copy.deepcopy(request)
        wrong["input"][0]["output"] = "read_file: file does not exist"
        with self.assertRaises(smoke.SmokeFailure):
            smoke.verify_provider_output([wrong], "call-1", smoke.NOTE_BEFORE)

    def test_final_answer_does_not_substitute_for_tool_evidence(self):
        final = {"type": "run_finished", "outcome": {"status": "completed", "answer": "done"}}
        with self.assertRaises(smoke.SmokeFailure):
            smoke.verify_tool_events([final], {"read_file": smoke.README_CONTENT})
        with self.assertRaises(smoke.SmokeFailure):
            smoke.verify_provider_output([{"input": []}], "call-1", smoke.NOTE_BEFORE)

    def test_failed_dev_read_is_rejected_despite_successful_edit_and_exec(self):
        events = [{"type": "tool_finished", "name": name, "is_error": name == "read_file",
                   "truncated": False, "output": "missing file" if name == "read_file" else "ok"}
                  for name in ("read_file", "edit_file", "exec_command")]
        with self.assertRaisesRegex(smoke.SmokeFailure, "read_file returned a tool error"):
            smoke.verify_tool_events(events, {"read_file": smoke.NOTE_BEFORE,
                                             "edit_file": None, "exec_command": None})

    def test_check_failure_replaces_an_old_success_report(self):
        with tempfile.TemporaryDirectory(prefix="forge-smoke-report-test-") as directory:
            report = Path(directory) / "report.json"
            report.write_text('{"status":"passed","stale":true}')
            with patch.object(smoke.Smoke, "execute", side_effect=smoke.SmokeFailure("bad read")):
                with patch("sys.stderr"):
                    status = smoke.main([str(Path(directory) / "unused-binary"), str(report)])
            outcome = json.loads(report.read_text())
            self.assertEqual(status, 1)
            self.assertEqual(outcome["status"], "failed")
            self.assertNotIn("stale", outcome)
            self.assertIn("bad read", outcome["error"])


class ApprovalScopeTests(unittest.TestCase):
    def probe(self, fault=None):
        def run(arguments, input_text=None):
            page = {"type": "approval_list", "checkpoints": [], "truncated": False}
            refused = {"ok": False, "error": "invalid_request"}
            if not input_text:
                return SimpleNamespace(stdout=json.dumps(page))
            frames = list(map(json.loads, input_text.splitlines()))
            inbox = {**frames[-1], "ok": True, "data": page}
            if "--approvals" not in arguments:
                reply = inbox if fault == arguments[-1] else refused
                return SimpleNamespace(stdout=json.dumps(reply))
            if fault == "storage":
                state.mkdir()
            first = inbox if fault == "confirm" else refused
            second = refused if fault == "recovery" else inbox
            return SimpleNamespace(stdout=json.dumps(first) + "\n" + json.dumps(second))

        with tempfile.TemporaryDirectory() as folder:
            state = Path(folder) / "state"
            smoke.release_evidence.verify_approval_scope(run, state, folder, smoke.require)

    def test_isolation_confirmation_recovery_and_no_storage(self):
        self.probe()
        for fault in ["serve", "--control", "storage", "confirm", "recovery"]:
            with self.subTest(fault=fault), self.assertRaises(smoke.SmokeFailure):
                self.probe(fault)


if __name__ == "__main__":
    unittest.main()
