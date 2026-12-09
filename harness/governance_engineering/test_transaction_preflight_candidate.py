"""Adversarial checks for the standalone source-evidence boundary."""
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import unittest

HARNESS_ROOT = Path(__file__).resolve().parents[1]
if str(HARNESS_ROOT) not in sys.path:
    sys.path.insert(0, str(HARNESS_ROOT))

from governance_engineering import transaction_preflight_candidate as candidate

ROOT = Path(__file__).resolve().parents[2]


class DeclaredPreflightCandidateTests(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.root = Path(temporary.name)
        self.set_flavor(candidate.CATALYST)
        for relative in (candidate.CHECKER, candidate.DECISION):
            target = self.root / relative
            target.parent.mkdir(parents=True, exist_ok=True)
            shutil.copy2(ROOT / relative, target)
        self.package = self.root / candidate.GO_PACKAGE
        self.package.parent.mkdir(parents=True)
        shutil.copytree(ROOT / candidate.GO_PACKAGE, self.package)

    def write(self, relative, value, mode=0o644):
        path = self.root / relative
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_bytes(value)
        path.chmod(mode)
        return path

    def set_flavor(self, flavor):
        self.write(candidate.PROJECT, f"repository_flavor: {flavor}\n".encode())

    def set_ledger(self, paths):
        return self.write(candidate.SCAFFOLD_STATE,
                          json.dumps({"version": 1, "copied": paths}).encode(), 0o600)

    def as_scaffold(self):
        self.set_flavor(candidate.SCAFFOLD)
        self.set_ledger([".agent/policy.yml", "harness/check.py"])
        shutil.rmtree(self.package)
        (self.root / candidate.CHECKER).unlink()
        (self.root / candidate.DECISION).unlink()

    def assert_rejected(self, message):
        additions, issues = candidate.candidate_upstream_additions(self.root)
        self.assertEqual(additions, {})
        self.assertTrue(any(message in issue for issue in issues), issues)

    def test_exact_source_and_only_four_independently_checked_additions(self):
        additions, issues = candidate.candidate_upstream_additions(self.root)
        prefix = candidate.GO_PACKAGE
        expected_ats = {f"{prefix}/fixture_test.go": (0, 1)}
        expected_binding = {
            f"{prefix}/{name}": (0, 1) for name in
            ("fixture_test.go", "preflight_test.go", "upstream.go")
        }
        self.assertEqual(issues, [])
        self.assertEqual(additions, {candidate.ATS_TOKENS: expected_ats,
                                     candidate.PB_TOKENS: expected_binding})
        additions[candidate.ATS_TOKENS].clear()
        self.assertEqual(candidate.candidate_upstream_additions(self.root)[0][candidate.ATS_TOKENS],
                         expected_ats)
        for name in candidate.GO_SHA256:
            (self.package / name).chmod(0o644)
        self.assertEqual(candidate.candidate_issues(self.root), [])

    def test_source_requires_exact_package_paths_and_count(self):
        extra = self.package / "extra.go"
        shutil.copy2(self.package / "codec.go", extra)
        self.assert_rejected("exact10 candidate Go path closure drifted")
        extra.unlink()
        (self.package / "extra_dir").mkdir()
        self.assert_rejected("exact10 candidate Go path closure drifted")
        (self.package / "extra_dir").rmdir()
        (self.package / "codec.go").unlink()
        self.assert_rejected("exact10 candidate Go path closure drifted")
        shutil.rmtree(self.package)
        self.assert_rejected("candidate Go package unreadable")

    def test_changed_go_bytes_invalidate_both_pins(self):
        path = self.package / "reads.go"
        path.write_bytes(path.read_bytes() + b"\n")
        self.assert_rejected("reads.go: physical pin drifted")
        self.assert_rejected("exact10 candidate Go manifest drifted")

    def test_disallows_symlink_hardlink_and_unlisted_modes(self):
        path = self.package / "reads.go"
        for mode in (0o600, 0o666, 0o755, 0o4644):
            with self.subTest(mode=oct(mode)):
                path.chmod(mode)
                self.assert_rejected("must be regular 0644/0664 with link count one")
        path.chmod(0o644)
        backup = self.root / "other" / "copy.txt"
        backup.parent.mkdir()
        os.link(path, backup)
        self.assert_rejected("must be regular 0644/0664 with link count one")
        path.unlink()
        path.symlink_to(backup)
        self.assert_rejected("reads.go: candidate Go source unreadable")

    def test_adr_must_be_present_proposed_pinned_and_regular(self):
        path = self.root / candidate.DECISION
        original = path.read_bytes()
        path.write_bytes(original.replace(b'"status":"proposed"', b'"status":"accepted"'))
        self.assert_rejected("Proposed ADR failed")
        path.write_bytes(original + b"\n")
        self.assert_rejected("Proposed ADR failed")
        path.write_bytes(original)
        path.chmod(0o755)
        self.assert_rejected("must be regular 0644/0664 with link count one")
        path.unlink()
        self.assert_rejected("Proposed ADR failed")

    def test_exact_upstream_reference_counts_are_required_in_each_file(self):
        for tokens, name, label in ((candidate.ATS_TOKENS, "fixture_test.go", "unsigned ATS"),
                                    (candidate.PB_TOKENS, "upstream.go", "proposal-bound Grant request")):
            with self.subTest(label=label):
                path = self.package / name
                original = path.read_bytes()
                path.write_bytes(original.replace(tokens[1].encode(), b"othercontract"))
                self.assert_rejected(f"{name}: {label} reference counts (0, 0) != (0, 1)")
                path.write_bytes(original)
                misplaced = self.package / "preflight.go"
                raw = misplaced.read_bytes()
                misplaced.write_bytes(raw + b"\n// " + tokens[1].encode() + b"\n")
                self.assert_rejected(f"preflight.go: {label} reference counts (0, 1) != (0, 0)")
                misplaced.write_bytes(raw)

    def test_no_other_source_consumer_or_extra_checker_reference(self):
        token = candidate.PACKAGE_TOKEN.encode()
        for relative, raw in (
            ("forge-core/cmd/runtime/main.go", b'package main\nimport "local/internal/' + token + b'"\n'),
            ("forge-runtime/src/lib.rs", b"pub mod " + token + b";\n"),
            ("harness/runtime.py", b"import " + token + b"\n"),
        ):
            with self.subTest(path=relative):
                path = self.write(relative, raw)
                self.assert_rejected(f"{relative}: unauthorized transaction preflight runtime consumer")
                path.unlink()
        checker = self.root / candidate.CHECKER
        checker.write_bytes(checker.read_bytes() + b"\n# " + token)
        self.assert_rejected("allowed reference count drifted")

    def test_go_runtime_consumer_rejected_with_escaped_or_raw_import(self):
        token = candidate.PACKAGE_TOKEN.encode()
        for escape in (rb"\x74", rb"\164", rb"\u0074", rb"\U00000074"):
            with self.subTest(escape=escape):
                literal = b'"local/internal/' + escape + token[1:] + b'"'
                path = self.write("forge-core/cmd/runtime/main.go", b"package main\nimport " + literal)
                self.assert_rejected("main.go: unauthorized transaction preflight runtime consumer")
                path.unlink()
        literal = b"`local/internal/" + token[:3] + b"\r" + token[3:] + b"`"
        self.write("forge-core/cmd/runtime/main.go", b"package main\nimport " + literal)
        self.assert_rejected("main.go: unauthorized transaction preflight runtime consumer")

    def test_scaffold_contributes_no_paths_and_can_omit_proposed_adr(self):
        self.as_scaffold()
        self.assertEqual(candidate.candidate_upstream_additions(self.root), ({}, []))
        shutil.copy2(ROOT / candidate.DECISION, self.root / candidate.DECISION)
        self.assertEqual(candidate.candidate_upstream_additions(self.root), ({}, []))
        self.package.mkdir()
        self.assert_rejected("scaffold cannot contain Catalyst-only source")
        self.package.rmdir()
        self.package.symlink_to(self.root / "missing", target_is_directory=True)
        self.assert_rejected("scaffold cannot contain Catalyst-only source")

    def test_scaffold_ledger_cannot_claim_candidate_or_unstable_identity(self):
        self.as_scaffold()
        for path in (candidate.GO_PACKAGE, f"{candidate.GO_PACKAGE}/codec.go",
                     candidate.GO_PACKAGE.upper()):
            with self.subTest(path=path):
                self.set_ledger([path])
                self.assert_rejected("scaffold cannot own Catalyst-only source")
        self.set_ledger([candidate.GO_PACKAGE.replace("/", "\\")])
        self.assert_rejected("copied paths must be canonical and unique")
        self.write(candidate.SCAFFOLD_STATE, b'{"version":1,"copied":[],"copied":[]}', 0o600)
        self.assert_rejected("duplicate scaffold ledger field")
        self.write(candidate.SCAFFOLD_STATE, b'{"version":true,"copied":[]}', 0o600)
        self.assert_rejected("scaffold ledger shape drifted")
        self.set_ledger([]).unlink()
        self.assert_rejected("requires explicit Catalyst identity or physical scaffold ledger")

    def test_catalyst_cannot_claim_scaffold_identity_or_link_config(self):
        self.set_ledger([]).unlink()
        (self.root / candidate.SCAFFOLD_STATE).symlink_to(self.root / "missing")
        self.assert_rejected("requires explicit Catalyst identity or physical scaffold ledger")
        (self.root / candidate.SCAFFOLD_STATE).unlink()
        project = self.root / candidate.PROJECT
        target = project.rename(self.root / "alternate.yml")
        project.symlink_to(target)
        self.assert_rejected("repository identity unreadable")

    def test_cli_reports_actual_stage_as_evidence_only(self):
        result = subprocess.run([sys.executable, "-B", str(ROOT / candidate.CHECKER), str(ROOT)],
                                capture_output=True, text=True, check=False)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn(candidate.SUCCESS_MARKER, result.stdout)
        self.assertIn("source evidence only; Registry unchanged", result.stdout)


if __name__ == "__main__":
    unittest.main()
