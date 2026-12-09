#!/usr/bin/env python3
"""Regressions for ADR-0134/0135 proposal-bound GrantRequest governance."""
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
import governance_engineering_check as governance
from agent_engineering.support import engineering, make_temp_repo
from governance_engineering import transaction_preflight_candidate as preflight
from governance_engineering.registry_version import ACTIVE_REGISTRY_VERSION
from governance_engineering.proposal_bound_grant_request_candidate import (
    ATTESTATIONS, CANONICAL_REFS, CHECKER, CONTRACT, CORE_MANIFEST_SHA256,
    CORE_SHA256, DETECTOR, DETECTOR_ID, GO_MANIFEST_SHA256, GO_PACKAGE,
    GOVERNANCE_DECISION, NON_CAPABILITY, PINS, PYTHON_MANIFEST_SHA256,
    PYTHON_PACKAGE, PYTHON_TEST, REFERENCE_IMPLEMENTATIONS,
    RUNTIME_REFERENCE_ALLOWED_COUNTS, RUST_MODULE_MANIFEST_SHA256,
    RUST_PACKAGE, RUST_REGISTRATION, SCAFFOLD_OWNERS, SCOPE_SHA256,
    adr_issues, core_artifact_issues, detector_issues, go_parity_issues,
    golden_issues, integration_issues, registry_issues,
    repository_flavor_issues, roadmap_issues, runtime_reference_issues,
    rust_parity_issues, wiring_issues,
)


class ProposalBoundGrantRequestCandidateTest(unittest.TestCase):
    def setUp(self):
        self.repo = Path(__file__).resolve().parents[2]
        self.agent = self.repo / ".agent"
        self.policy_path = self.agent / "engineering/governance-contracts.yml"
        self.policy = yaml.safe_load(self.policy_path.read_text(encoding="utf-8"))

    def test_registry_is_v44_scope_neutral_proposal_binding_candidate(self):
        self.assertEqual(ACTIVE_REGISTRY_VERSION, self.policy["version"])
        self.assertEqual(CONTRACT, self.policy[
            "proposal_bound_grant_request_v1_candidate_contract"])
        self.assertEqual([], registry_issues(self.policy, self.policy_path))
        raw = json.dumps(self.policy["scope"], sort_keys=True,
                         separators=(",", ":")).encode()
        self.assertEqual(SCOPE_SHA256, hashlib.sha256(raw).hexdigest())
        self.assertEqual(22, len(ATTESTATIONS))
        self.assertTrue(all(value is False for value in ATTESTATIONS.values()))
        completion = CONTRACT["completion"]
        self.assertEqual(9, len(completion))
        narrow = "proposal_bound_grant_request_structural_repository_slice_complete"
        self.assertTrue(completion[narrow])
        self.assertTrue(all(value is False for name, value in completion.items()
                            if name != narrow))
        self.assertIn(NON_CAPABILITY, self.policy["non_capabilities"])

    def test_none_null_and_not_evaluated_are_exact(self):
        semantics = CONTRACT["effective_semantics"]
        self.assertEqual("none", semantics["authorization_decision"])
        self.assertEqual("structurally_bound_unauthenticated",
                         semantics["proposal_binding_state"])
        for field in ("requester_authentication_state",
                      "grant_authentication_state", "approval_authentication_state",
                      "currentness_state", "revocation_state", "usage_reservation_state"):
            self.assertEqual("not_evaluated", semantics[field])
        for field in ("authorization_receipt_id", "grant_issuance_receipt_id",
                      "kernel_signature"):
            self.assertIsNone(semantics[field])
        self.assertEqual("none", semantics["persistence"])

    def test_refs_pins_and_language_distribution_split_are_exact(self):
        for owner, expected in (("canonical_refs", CANONICAL_REFS),
                                ("contract_pins", PINS),
                                ("reference_implementations", REFERENCE_IMPLEMENTATIONS)):
            self.assertEqual(expected, {key: self.policy[owner][key]
                                        for key in expected})
        self.assertEqual(13, len(CORE_SHA256))
        self.assertEqual(16, len(SCAFFOLD_OWNERS))
        self.assertEqual(10, len(CORE_SHA256) - 3)
        for digest in (PYTHON_MANIFEST_SHA256, CORE_MANIFEST_SHA256,
                       GO_MANIFEST_SHA256, RUST_MODULE_MANIFEST_SHA256):
            self.assertRegex(digest, r"^[0-9a-f]{64}$")
        for language in ("go", "rust"):
            projection = REFERENCE_IMPLEMENTATIONS[
                f"proposal_bound_grant_request_v1_{language}"]["projection"]
            self.assertIn("not_scaffolded", projection)

    def test_prior_dependencies_are_not_reowned(self):
        forbidden = (
            "harness/authorized_transaction_spec_contract/",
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

    def test_camelcase_route_and_skill_mutations_fail_closed(self):
        for kind in ("route", "skill"):
            with self.subTest(kind=kind):
                root = self._generated_tree()
                if kind == "route":
                    path = root / ".agent/engineering/context-routes.yml"
                    data = yaml.safe_load(path.read_text(encoding="utf-8"))
                    data["routes"][0]["match"]["predicates"][1]["values"].append(
                        "ProposalBoundGrantRequest")
                    path.write_text(yaml.safe_dump(data, sort_keys=False), encoding="utf-8")
                else:
                    path = root / ".agent/skills/unrelated-name.md"
                    path.write_text("Use ProposalBoundGrantRequest.\n", encoding="utf-8")
                    path.chmod(0o644)
                issues = wiring_issues(root / ".agent", root)
                self.assertTrue(any(kind in issue.lower() for issue in issues), issues)

    def test_scope_argv_authority_completion_and_distribution_drift_fail_closed(self):
        key = "proposal_bound_grant_request_v1_candidate_contract"
        mutations = []
        data = copy.deepcopy(self.policy); data["version"] = 41; mutations.append(data)
        data = copy.deepcopy(self.policy); data["scope"]["planned_kinds"].append(
            "ProposalBoundGrantRequest"); mutations.append(data)
        data = copy.deepcopy(self.policy); data[key]["completion"][
            "proposal_bound_grant_request_structural_repository_slice_complete"] = False
        mutations.append(data)
        data = copy.deepcopy(self.policy); data[key]["completion"][
            "proposal_authority_binding_complete"] = True; mutations.append(data)
        data = copy.deepcopy(self.policy); data[key]["attestations"][
            "authorization_attestation"] = True; mutations.append(data)
        data = copy.deepcopy(self.policy); data["contract_pins"][
            next(iter(PINS))] = "0" * 64; mutations.append(data)
        data = copy.deepcopy(self.policy); data["reference_implementations"][
            "proposal_bound_grant_request_v1_go"]["projection"] = "scaffolded_runtime"
        mutations.append(data)
        for owner, field in (("canonical_refs", "proposal.bound.grant.request.v1.skill"),
                             ("contract_pins", "ProposalBoundGrantRequestV1RuntimeSHA256"),
                             ("reference_implementations", "proposal bound grant request v1 runtime")):
            data = copy.deepcopy(self.policy); data[owner][field] = "forbidden"
            mutations.append(data)
        for data in mutations:
            with self.subTest(version=data.get("version")):
                self.assertTrue(registry_issues(data, self.policy_path))

    def test_unowned_runtime_consumer_fails_closed(self):
        root = self._generated_tree()
        path = root / "runtime/unowned_consumer.py"
        path.parent.mkdir(parents=True)
        path.write_text(
            "from proposal_bound_grant_request_contract import load_golden\n",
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
        expected = {f"{source}/{name}: unauthorized proposal binding runtime consumer"
                    for name in ("fixture_test.go", "preflight_test.go", "upstream.go")
                    if (self.repo / source).is_dir()}
        self.assertEqual(expected, set(integration_issues(
            self.policy, self.policy_path, self.repo, self.agent)))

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
                    "forge-core/internal/grantrequestsetcontract/",
                    "forge-runtime/crates/domain/src/grant_request_set_contract/",
                    "harness/scaffold/")
        allowed = (path for path in RUNTIME_REFERENCE_ALLOWED_COUNTS
                   if path != RUST_REGISTRATION and not path.startswith(excluded))
        sources = {*CORE_SHA256, GOVERNANCE_DECISION, *allowed}
        for relative in sorted(sources):
            source, target = self.repo / relative, root / relative
            if not source.is_file():
                continue
            target.parent.mkdir(parents=True, exist_ok=True)
            shutil.copy2(source, target)
        return root


class ActiveTransactionConsumerIntegrationTests(unittest.TestCase):
    def setUp(self):
        self.repo = make_temp_repo()
        self.addCleanup(shutil.rmtree, self.repo, ignore_errors=True)

    def issues(self):
        return engineering.check_agent_engineering_spec(self.repo / ".agent")

    def test_active_admission_is_exact_and_old_standalone_defaults_still_reject(self):
        source = preflight.GO_PACKAGE
        profiles = (
            (governance._ats_candidate, "unsigned ATS", {"fixture_test.go"}),
            (governance._proposal_candidate, "proposal binding",
             {"fixture_test.go", "preflight_test.go", "upstream.go"}),
        )
        if not (self.repo / source).is_dir():
            self.assertEqual([], self.issues())  # No addition is needed on a scaffold.
            return
        for profile, label, names in profiles:
            expected = {f"{source}/{name}: unauthorized {label} runtime consumer" for name in names}
            self.assertEqual(expected, set(profile.runtime_reference_issues(self.repo)))
            denied = profile.runtime_reference_issues(
                self.repo, _admitted_sources={"forge-core/internal/extra.go": (0, 1)})
            self.assertEqual(expected | {f"{label}: invalid successor source admission"}, set(denied))
        self.assertEqual([], self.issues())

    def test_candidate_pin_failure_restores_both_old_reference_denials(self):
        target = self.repo / preflight.GO_PACKAGE / "codec.go"
        if not target.is_file():
            self.skipTest("candidate Go source is Catalyst-only")
        target.write_bytes(target.read_bytes() + b"\n")
        issues = self.issues()
        self.assertTrue(any("codec.go: physical pin drifted" in issue for issue in issues), issues)
        self.assertEqual(4, sum(issue.startswith(preflight.GO_PACKAGE + "/")
                                and "runtime consumer" in issue for issue in issues), issues)

    def test_noncanonical_policy_bytes_restore_both_old_reference_denials(self):
        if not (self.repo / preflight.GO_PACKAGE).is_dir():
            self.skipTest("candidate Go source is Catalyst-only")
        path = self.repo / ".agent/engineering/governance-contracts.yml"
        path.write_bytes(path.read_bytes() + b"\n# same YAML value, different policy bytes\n")
        issues = self.issues()
        self.assertTrue(any("protected governance contract policy" in issue for issue in issues), issues)
        self.assertEqual(4, sum(issue.startswith(preflight.GO_PACKAGE + "/")
                                and "runtime consumer" in issue for issue in issues), issues)

    def test_active_source_admission_cannot_waive_old_consumers(self):
        relative = "forge-core/cmd/foreign-consumer.go"
        path = self.repo / relative
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text("\n".join((preflight.ATS_TOKENS[1], preflight.PB_TOKENS[1])),
                        encoding="utf-8")
        issues = self.issues()
        self.assertIn(f"{relative}: unauthorized unsigned ATS runtime consumer", issues)
        self.assertIn(f"{relative}: unauthorized proposal binding runtime consumer", issues)


if __name__ == "__main__":
    unittest.main()
