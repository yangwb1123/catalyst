#!/usr/bin/env python3
"""Regressions for ADR-0132/0133 unsigned ATS candidate governance."""
import copy
import hashlib
import json
import shutil
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path
import yaml

HARNESS_ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(HARNESS_ROOT))
from governance_engineering import transaction_preflight_candidate as preflight
from governance_engineering.registry_version import ACTIVE_REGISTRY_VERSION
from governance_engineering.authorized_transaction_spec_unsigned_projection_candidate import (
    ATTESTATIONS, CANONICAL_REFS, CHECKER, CONTRACT, CORE_MANIFEST_SHA256,
    CORE_SHA256, DETECTOR, DETECTOR_ID, GO_MANIFEST_SHA256, GO_PACKAGE,
    GOVERNANCE_DECISION, GOVERNANCE_MODULE, NON_CAPABILITY, PINS,
    PYTHON_MANIFEST_SHA256, PYTHON_PACKAGE, PYTHON_TEST,
    REFERENCE_IMPLEMENTATIONS, RUNTIME_REFERENCE_ALLOWED_COUNTS,
    RUST_MODULE_MANIFEST_SHA256, RUST_PACKAGE, RUST_REGISTRATION,
    SCAFFOLD_OWNERS, SCOPE_SHA256, adr_issues, core_artifact_issues,
    detector_issues, go_parity_issues, golden_issues, integration_issues,
    registry_issues, repository_flavor_issues, roadmap_issues,
    runtime_reference_issues, rust_parity_issues, wiring_issues,
)


class AuthorizedTransactionSpecCandidateTest(unittest.TestCase):
    def setUp(self):
        self.repo = Path(__file__).resolve().parents[2]
        self.agent = self.repo / ".agent"
        self.policy_path = self.agent / "engineering/governance-contracts.yml"
        self.policy = yaml.safe_load(self.policy_path.read_text(encoding="utf-8"))

    def test_registry_is_v44_scope_neutral_unsigned_projection_candidate(self):
        self.assertEqual(ACTIVE_REGISTRY_VERSION, self.policy["version"])
        self.assertEqual(CONTRACT, self.policy[
            "authorized_transaction_spec_unsigned_projection_v1_candidate_contract"])
        self.assertEqual([], registry_issues(self.policy, self.policy_path))
        raw = json.dumps(self.policy["scope"], sort_keys=True,
                         separators=(",", ":")).encode()
        self.assertEqual(SCOPE_SHA256, hashlib.sha256(raw).hexdigest())
        self.assertEqual(22, len(ATTESTATIONS))
        self.assertTrue(all(value is False for value in ATTESTATIONS.values()))
        completion = CONTRACT["completion"]
        narrow = "unsigned_authorized_transaction_spec_structural_projection_repository_slice_complete"
        self.assertEqual(9, len(completion))
        self.assertTrue(completion[narrow])
        self.assertTrue(all(value is False for field, value in completion.items()
                            if field != narrow))
        self.assertIn(NON_CAPABILITY, self.policy["non_capabilities"])

    def test_none_null_unavailable_and_not_evaluated_are_exact(self):
        semantics = CONTRACT["effective_semantics"]
        self.assertEqual("none", semantics["authorization_decision"])
        self.assertEqual("unavailable_in_upstream_v1",
                         semantics["proposal_authority_binding_state"])
        self.assertEqual("not_evaluated", semantics["approval_policy_state"])
        for field in ("authorization_receipt_id", "grant_issuance_receipt_id",
                      "kernel_signature", "required_threshold",
                      "separation_of_duties_proof"):
            self.assertIsNone(semantics[field])
        self.assertFalse(semantics["required_compensation_supported"])
        self.assertEqual("none", CONTRACT["persistence"])

    def test_refs_pins_and_language_distribution_split_are_exact(self):
        for owner, expected in (("canonical_refs", CANONICAL_REFS),
                                ("contract_pins", PINS),
                                ("reference_implementations", REFERENCE_IMPLEMENTATIONS)):
            self.assertEqual(expected, {key: self.policy[owner][key]
                                        for key in expected})
        self.assertEqual(13, len(CORE_SHA256))
        self.assertEqual(16, len(SCAFFOLD_OWNERS))
        self.assertEqual(10, len([*CORE_SHA256]) - 3)
        for digest in (PYTHON_MANIFEST_SHA256, CORE_MANIFEST_SHA256,
                       GO_MANIFEST_SHA256, RUST_MODULE_MANIFEST_SHA256):
            self.assertEqual(64, len(digest))
        for language in ("go", "rust"):
            projection = REFERENCE_IMPLEMENTATIONS[
                f"authorized_transaction_spec_unsigned_projection_v1_{language}"]["projection"]
            self.assertIn("not_scaffolded", projection)

    def test_prior_dependencies_are_not_reowned(self):
        forbidden = (
            "harness/approval_record_contract/", "harness/capability_grant_contract/",
            "harness/kernel_operational_contract/", "harness/kernel_decision_contract/",
        )
        self.assertFalse(any(path.startswith(forbidden) for path in SCAFFOLD_OWNERS))
        self.assertTrue(CONTRACT["source_distribution"][
            "reuses_prior_dependencies_without_reownership"])

    def test_core_golden_and_adrs_are_frozen(self):
        self.assertEqual([], core_artifact_issues(self.repo))
        self.assertEqual([], golden_issues(self.repo))
        self.assertEqual([], adr_issues(self.repo))

    def test_catalyst_go_parity_is_frozen(self):
        if not (self.repo / GO_PACKAGE).is_dir():
            self.skipTest("Catalyst-only Go parity is not distributed")
        self.assertEqual([], go_parity_issues(self.repo))

    def test_catalyst_rust_parity_is_frozen(self):
        if not (self.repo / RUST_PACKAGE).is_dir():
            self.skipTest("Catalyst-only Rust parity is not distributed")
        self.assertEqual([], rust_parity_issues(self.repo))

    def test_checker_and_source_only_focused_suite_are_executable(self):
        checker = subprocess.run(
            [sys.executable, "-S", "-B", CHECKER, "--golden", "."], cwd=self.repo,
            text=True, capture_output=True, check=False)
        self.assertEqual(0, checker.returncode, checker.stderr)
        self.assertEqual(CONTRACT["positive_result"] + "\n", checker.stdout)
        focused = subprocess.run(
            [sys.executable, "-S", "-B", PYTHON_TEST], cwd=self.repo,
            text=True, capture_output=True, check=False)
        self.assertEqual(0, focused.returncode, focused.stderr)
        self.assertIn("OK (skipped=1)", focused.stderr)

    def test_single_checker_only_shadow_and_route_skill_absence(self):
        self.assertEqual([], detector_issues(self.agent))
        self.assertEqual([], wiring_issues(self.agent, self.repo))
        detectors = yaml.safe_load(
            (self.agent / "engineering/detectors.yml").read_text())["detectors"]
        item = next(value for value in detectors if value["id"] == DETECTOR_ID)
        self.assertEqual(DETECTOR["argv"], item["implementation"]["argv"])
        self.assertEqual("shadow", item["state"])
        self.assertFalse(item["invocation"]["load_bearing"])

    def test_scope_argv_authority_completion_and_distribution_drift_fail_closed(self):
        mutations = []
        data = copy.deepcopy(self.policy); data["version"] = 41; mutations.append(data)
        data = copy.deepcopy(self.policy); data["scope"]["planned_kinds"].append("AuthorizedTransactionSpec"); mutations.append(data)
        data = copy.deepcopy(self.policy); data[
            "authorized_transaction_spec_unsigned_projection_v1_candidate_contract"][
                "completion"]["unsigned_authorized_transaction_spec_structural_projection_repository_slice_complete"] = False; mutations.append(data)
        data = copy.deepcopy(self.policy); data[
            "authorized_transaction_spec_unsigned_projection_v1_candidate_contract"][
                "completion"]["authorized_transaction_spec_complete"] = True; mutations.append(data)
        data = copy.deepcopy(self.policy); data[
            "authorized_transaction_spec_unsigned_projection_v1_candidate_contract"][
                "attestations"]["authorization_attestation"] = True; mutations.append(data)
        data = copy.deepcopy(self.policy); data["contract_pins"][next(iter(PINS))] = "0" * 64; mutations.append(data)
        data = copy.deepcopy(self.policy); data["reference_implementations"][
            "authorized_transaction_spec_unsigned_projection_v1_go"]["projection"] = "scaffolded_runtime"; mutations.append(data)
        for data in mutations:
            with self.subTest(version=data.get("version")):
                self.assertTrue(registry_issues(data, self.policy_path))

    def test_unowned_runtime_consumer_fails_closed(self):
        root = self._generated_tree()
        path = root / "runtime/unowned_consumer.py"
        path.parent.mkdir(parents=True)
        path.write_text(
            "from authorized_transaction_spec_contract import load_golden\n",
            encoding="utf-8")
        path.chmod(0o644)
        issues = runtime_reference_issues(root)
        self.assertTrue(any("unowned_consumer.py" in issue and "unauthorized" in issue
                            for issue in issues), issues)

    def test_exact_package_rejects_extra_directory_and_symlink(self):
        for kind in ("directory", "symlink"):
            with self.subTest(kind=kind):
                root = self._generated_tree()
                extra = root / PYTHON_PACKAGE / "extra"
                if kind == "directory":
                    extra.mkdir()
                else:
                    extra.symlink_to("constants.py")
                issues = core_artifact_issues(root)
                self.assertTrue(any("exact eight-file package drifted" in issue
                                    for issue in issues), issues)

    def test_generated_shape_excludes_go_rust_registration_and_runtime(self):
        root = self._generated_tree()
        policy_path = root / ".agent/engineering/governance-contracts.yml"
        policy = yaml.safe_load(policy_path.read_text(encoding="utf-8"))
        self.assertEqual([], repository_flavor_issues(root))
        self.assertFalse((root / GO_PACKAGE).exists())
        self.assertFalse((root / RUST_PACKAGE).exists())
        self.assertEqual([], go_parity_issues(root))
        self.assertEqual([], rust_parity_issues(root))
        self.assertEqual([], integration_issues(
            policy, policy_path, root, root / ".agent"))

    def test_governance_integration_is_clean_in_catalyst(self):
        self.assertEqual([], roadmap_issues(self.repo))
        source = preflight.GO_PACKAGE
        expected = ({f"{source}/fixture_test.go: unauthorized unsigned ATS runtime consumer"}
                    if (self.repo / source).is_dir() else set())
        self.assertEqual(expected, set(integration_issues(
            self.policy, self.policy_path, self.repo, self.agent)))
        relative = Path("docs/design/ai-engineering-os/implementation-roadmap.md")
        if (self.repo / relative).is_file():
            marker = "Unsigned AuthorizedTransactionSpec structural projection repository slice"
            text = (self.repo / relative).read_text(encoding="utf-8")
            lines = [line.replace("- [x]", "- [ ]", 1) if marker in line else line
                     for line in text.splitlines()]
            with tempfile.TemporaryDirectory() as temporary:
                root = Path(temporary)
                (root / ".agent").mkdir()
                shutil.copy2(self.agent / "project.yml", root / ".agent/project.yml")
                target = root / relative
                target.parent.mkdir(parents=True)
                target.write_text("\n".join(lines) + "\n", encoding="utf-8")
                self.assertTrue(roadmap_issues(root))

    def _generated_tree(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        root = Path(temporary.name)
        shutil.copytree(self.agent, root / ".agent")
        project = root / ".agent/project.yml"
        data = yaml.safe_load(project.read_text(encoding="utf-8"))
        data["repository_flavor"] = "scaffolded_project"
        project.write_text(yaml.safe_dump(data, sort_keys=False), encoding="utf-8")
        state = root / ".agent/scaffold-state.json"
        state.write_text(json.dumps({"version": 1, "copied": sorted(SCAFFOLD_OWNERS)},
                                    indent=2) + "\n", encoding="utf-8")
        state.chmod(0o644)
        excluded = (f"{GO_PACKAGE}/", f"{RUST_PACKAGE}/",
                    "forge-core/internal/proposalboundgrantrequestcontract/",
                    "forge-runtime/crates/domain/src/proposal_bound_grant_request_contract/",
                    "harness/scaffold/")
        allowed = (path for path in RUNTIME_REFERENCE_ALLOWED_COUNTS
                   if path != RUST_REGISTRATION and not path.startswith(excluded))
        for relative in sorted({*CORE_SHA256, GOVERNANCE_DECISION, *allowed}):
            source, target = self.repo / relative, root / relative
            if not source.is_file():
                continue
            target.parent.mkdir(parents=True, exist_ok=True)
            shutil.copy2(source, target)
        return root


if __name__ == "__main__":
    unittest.main()
