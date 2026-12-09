"""The active Registry admits pinned source, never scaffold Go or authority."""

import copy
import json
from pathlib import Path
import shutil
import sys
import tempfile
import unittest

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))

from engineering_check_support import load_yaml
from governance_engineering import transaction_preflight_candidate as candidate
from governance_engineering import transaction_preflight_governance as admission

ROOT = Path(__file__).resolve().parents[2]


class RegistryV45AdmissionTests(unittest.TestCase):
    def setUp(self):
        work = tempfile.TemporaryDirectory()
        self.addCleanup(work.cleanup)
        self.root = Path(work.name)
        self.policy = self.root / admission.POLICY
        for relative in (admission.POLICY, *admission.PORTABLE_FILES):
            self.copy_file(relative)
        self.data, error = load_yaml(self.policy)
        self.assertIsNone(error)

    def copy_file(self, relative):
        target = self.root / relative
        target.parent.mkdir(parents=True, exist_ok=True)
        shutil.copyfile(ROOT / relative, target)
        target.chmod(0o644)
        return target

    def configure(self, flavor, *, copied=None):
        (self.root / candidate.PROJECT).write_text(f"repository_flavor: {flavor}\n", encoding="utf-8")
        if copied is not None:
            ledger = self.root / candidate.SCAFFOLD_STATE
            ledger.write_text(json.dumps({"version": 1, "copied": copied}), encoding="utf-8")
            ledger.chmod(0o600)

    def check(self, data=None, path=None):
        return admission.checked_admission(
            self.data if data is None else data, self.policy if path is None else path, self.root,
        )

    def assert_denied(self, phrase, data=None, path=None):
        allowed, issues = self.check(data=data, path=path)
        self.assertEqual(allowed, {})
        self.assertTrue(any(phrase in issue for issue in issues), issues)

    def test_exact_catalyst_package_admits_only_two_owner_maps(self):
        self.configure(candidate.CATALYST)
        for name in candidate.GO_SHA256:
            self.copy_file(f"{candidate.GO_PACKAGE}/{name}")
        allowed, issues = self.check()
        self.assertEqual(issues, [])
        package = candidate.GO_PACKAGE
        self.assertEqual(allowed, {
            candidate.ATS_TOKENS: {f"{package}/fixture_test.go": (0, 1)},
            candidate.PB_TOKENS: {
                f"{package}/{name}": (0, 1) for name in ("fixture_test.go", "preflight_test.go", "upstream.go")
            },
        })
        allowed[candidate.ATS_TOKENS].clear()
        self.assertEqual(len(self.check()[0][candidate.ATS_TOKENS]), 1)

    def test_raw_policy_pin_and_selected_path_are_mandatory(self):
        self.configure(candidate.SCAFFOLD, copied=list(admission.PORTABLE_FILES))
        elsewhere = self.root / "policy.yml"
        shutil.copyfile(self.policy, elsewhere)
        self.assert_denied("requires the selected Registry path", path=elsewhere)
        self.policy.write_bytes(self.policy.read_bytes() + b"\n")
        self.assert_denied("requires the exact canonical Registry v45 bytes")
        self.policy.unlink()
        self.policy.symlink_to(elsewhere)
        self.assert_denied("Registry unreadable")

    def test_parsed_scope_references_pin_and_source_mode_cannot_drift(self):
        for field, changed, issue in (
            ("version", True, "requires the active Registry version"),
            ("scope", {}, "must preserve the entire Registry v44 scope"),
            (admission.PREFLIGHT_POLICY_KEY, {"runtime_activation": True}, "declaration drifted"),
            ("canonical_refs", {}, "canonical_refs drifted"),
            ("contract_pins", {}, "contract_pins drifted"),
        ):
            with self.subTest(field=field):
                data = copy.deepcopy(self.data)
                data[field] = changed
                self.assert_denied(issue, data=data)
        checker = self.root / candidate.CHECKER
        checker.chmod(0o755)
        self.assert_denied("source unreadable")

    def test_scaffold_requires_all_five_owned_sources_and_forbids_go(self):
        copied = list(admission.PORTABLE_FILES)
        self.configure(candidate.SCAFFOLD, copied=copied)
        self.assertEqual(self.check(), ({}, []))
        for relative in copied:
            with self.subTest(relative=relative):
                self.configure(candidate.SCAFFOLD, copied=[other for other in copied if other != relative])
                self.assert_denied(f"{relative}: Registry v45 scaffold ownership missing")
        self.configure(candidate.SCAFFOLD, copied=copied + [candidate.GO_PACKAGE])
        self.assert_denied("scaffold cannot own Catalyst-only source")
        self.configure(candidate.SCAFFOLD, copied=copied)
        self.copy_file(f"{candidate.GO_PACKAGE}/fixture_test.go")
        self.assert_denied("scaffold cannot contain Catalyst-only source")

    def test_proposed_record_and_source_checker_are_physically_pinned(self):
        self.configure(candidate.SCAFFOLD, copied=list(admission.PORTABLE_FILES))
        for relative in (candidate.DECISION, admission.GOVERNANCE_DECISION, candidate.CHECKER):
            with self.subTest(relative=relative):
                path = self.root / relative
                original = path.read_bytes()
                path.write_bytes(original + b"\n")
                self.assert_denied(f"{relative}: transaction preflight source pin drifted")
                path.write_bytes(original)
        self.assertEqual(self.check(), ({}, []))

    def test_owned_guard_modules_must_exist_as_regular_nonexecutable_files(self):
        self.configure(candidate.SCAFFOLD, copied=list(admission.PORTABLE_FILES))
        for relative in set(admission.PORTABLE_FILES) - set(admission.PIN_TARGETS.values()):
            with self.subTest(relative=relative):
                path = self.root / relative
                path.chmod(0o755)
                self.assert_denied(f"{relative}: transaction preflight source unreadable")
                elsewhere = path.with_suffix(".saved")
                path.rename(elsewhere)
                self.assert_denied(f"{relative}: transaction preflight source unreadable")
                path.symlink_to(elsewhere)
                self.assert_denied(f"{relative}: transaction preflight source unreadable")
                path.unlink()
                elsewhere.rename(path)
                path.chmod(0o644)
        self.assertEqual(self.check(), ({}, []))


if __name__ == "__main__":
    unittest.main()
