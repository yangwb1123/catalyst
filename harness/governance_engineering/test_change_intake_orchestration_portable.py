#!/usr/bin/env python3
"""Governance regressions for ADR-0131 portable WorkIntent validation."""

import copy
import hashlib
import json
import shutil
import sys
import tempfile
import unittest
from pathlib import Path

import yaml

HARNESS = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(HARNESS))

from governance_engineering.registry_version import ACTIVE_REGISTRY_VERSION
from governance_engineering.change_intake_orchestration_portable import (
    ADAPTER,
    CANONICAL_REFS,
    DECISION,
    EXPECTED_PACKAGE_FILES,
    MANIFEST_SHA256,
    NON_CAPABILITY,
    PORTABLE_VALIDATION,
    REFERENCE_IMPLEMENTATION,
    RESULT,
    SCOPE_SHA256,
    SKILL,
    VALIDATOR,
    adr_issues,
    compatibility_issues,
    detector_issues,
    integration_issues,
    package_issues,
    registry_issues,
    skill_issues,
    vendor_issues,
    wiring_issues,
)
from governance_engineering.evidence_claim_portable import EXPECTED_SCOPE
from governance_engineering.work_intent_candidate import (
    WORK_INTENT_V1_CANDIDATE_CONTRACT,
)


class ChangeIntakeOrchestrationPortableTest(unittest.TestCase):
    def setUp(self):
        self.root = Path(__file__).resolve().parents[2]
        self.agent = self.root / ".agent"
        self.policy_path = self.agent / "engineering/governance-contracts.yml"
        self.policy = yaml.safe_load(self.policy_path.read_text(encoding="utf-8"))

    def test_registry_is_v44_scope_neutral_existing_work_intent_validation_only(self):
        self.assertEqual(self.policy["version"], ACTIVE_REGISTRY_VERSION)
        self.assertEqual(registry_issues(self.policy, self.policy_path), [])
        self.assertEqual(self.policy["scope"], EXPECTED_SCOPE)
        canonical = json.dumps(
            self.policy["scope"], ensure_ascii=False, separators=(",", ":"),
            sort_keys=True,
        ).encode()
        self.assertEqual(hashlib.sha256(canonical).hexdigest(), SCOPE_SHA256)
        self.assertEqual(
            self.policy["change_intake_orchestration_portable_validation"],
            PORTABLE_VALIDATION,
        )
        self.assertEqual(self.policy["work_intent_v1_candidate_contract"],
                         WORK_INTENT_V1_CANDIDATE_CONTRACT)
        self.assertIn(NON_CAPABILITY, self.policy["non_capabilities"])
        flattened = [str(item).lower() for value in self.policy["scope"].values()
                     if isinstance(value, list) for item in value]
        self.assertFalse(any("workintent" in item or "work_intent" in item or
                             "change_intake" in item for item in flattened))

    def test_scope_authority_ref_pin_and_implementation_drift_fail_closed(self):
        mutated = copy.deepcopy(self.policy)
        mutated["scope"]["shipped_evaluators"].append("work_intent_v1")
        mutated["change_intake_orchestration_portable_validation"]["authority"][
            "g0_closure"] = True
        mutated["canonical_refs"]["change_intake_orchestration_portable_skill"] = "wrong"
        mutated["contract_pins"][
            "change_intake_orchestration_package_manifest_sha256"] = "0" * 64
        mutated["reference_implementations"][
            "change_intake_orchestration_portable_skill"]["ref"] = "runtime"
        mutated["non_capabilities"].remove(NON_CAPABILITY)
        issues = registry_issues(mutated, self.policy_path)
        for marker in ("runtime scope", "contract drifted", "canonical_refs",
                       "manifest pin", "implementation drifted", "non-capability"):
            self.assertTrue(any(marker in issue for issue in issues), (marker, issues))

    def test_validator_process_and_exact_package_shape_are_frozen(self):
        block = PORTABLE_VALIDATION
        self.assertEqual(block["input"]["max_input_bytes"], 262_144)
        self.assertEqual(block["input"]["overflow_detection_bytes"], 1)
        self.assertTrue(block["input"]["explicit_eof_required"])
        self.assertEqual(block["portable_package"]["validator_arguments"], "zero")
        self.assertEqual(block["portable_package"]["validator_argv"][-1], VALIDATOR)
        self.assertEqual(block["result"]["success_stdout_marker"], RESULT)
        self.assertEqual(block["portable_package"][
            "exact_package_files_including_manifest"], EXPECTED_PACKAGE_FILES)
        self.assertEqual(
            self.policy["contract_pins"][
                "change_intake_orchestration_package_manifest_sha256"],
            MANIFEST_SHA256,
        )

    def test_package_compatibility_vendor_and_adr_pins_are_exact(self):
        self.assertEqual(package_issues(self.root), [])
        self.assertEqual(compatibility_issues(self.root), [])
        self.assertEqual(vendor_issues(self.root), [])
        self.assertEqual(adr_issues(self.root), [])

    def test_detector_is_checker_only_shadow_and_validator_is_not_detector(self):
        self.assertEqual(detector_issues(self.agent), [])
        detectors = yaml.safe_load(
            (self.agent / "engineering/detectors.yml").read_text(encoding="utf-8")
        )["detectors"]
        commands = [item["implementation"]["argv"] for item in detectors]
        self.assertFalse(any(VALIDATOR in command for command in commands))

    def test_activation_routes_disciplines_and_skill_markers_are_frozen(self):
        self.assertEqual(wiring_issues(self.agent), [])
        self.assertEqual(skill_issues(self.root), [])
        activation = yaml.safe_load(
            (self.agent / "engineering/activation.yml").read_text(encoding="utf-8"))
        refs = activation["canonical_extension_refs"]
        self.assertEqual({key: refs.get(key) for key in CANONICAL_REFS},
                         CANONICAL_REFS)
        routes = yaml.safe_load(
            (self.agent / "engineering/context-routes.yml").read_text(encoding="utf-8"))
        by_route = {route["id"]: {item["ref"] for item in route.get("include", [])}
                    for route in routes["routes"]}
        self.assertTrue(all(SKILL not in refs for refs in by_route.values()))
        self.assertEqual({key for key, refs in by_route.items() if ADAPTER in refs},
                         {"governance", "architecture-boundary"})

    def test_shared_integration_is_exact(self):
        self.assertEqual(
            self.policy["reference_implementations"][
                "change_intake_orchestration_portable_skill"],
            REFERENCE_IMPLEMENTATION,
        )
        self.assertEqual(integration_issues(
            self.policy, self.policy_path, self.root, self.agent), [])

    def test_temp_manifest_vendor_adapter_route_and_adr_drift_reject(self):
        root = self._temporary_repo()
        manifest = root / "skills/change-intake-orchestration/references/package-manifest.json"
        manifest.write_bytes(manifest.read_bytes() + b"\n")
        self.assertTrue(package_issues(root))
        vendor = (root / "skills/change-intake-orchestration/scripts/_vendor/"
                  "work_intent_contract/record.py")
        vendor.write_bytes(vendor.read_bytes() + b"\n")
        self.assertTrue(vendor_issues(root))
        adapter = root / ADAPTER
        adapter.write_text(adapter.read_text().replace("explicit EOF", "implicit", 1))
        self.assertTrue(skill_issues(root))
        decision = root / DECISION
        decision.write_bytes(decision.read_bytes() + b"\n")
        self.assertTrue(adr_issues(root))
        routes = root / ".agent/engineering/context-routes.yml"
        text = routes.read_text()
        routes.write_text(text.replace(
            "      - { ref: .agent/skills/evidence-claim-management.md,",
            f"      - {{ ref: {SKILL}, lane: instruction, required: true, max_bytes: 65536 }}\n"
            "      - { ref: .agent/skills/evidence-claim-management.md,", 1))
        self.assertTrue(wiring_issues(root / ".agent"))

    def _temporary_repo(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        root = Path(temporary.name)
        for relative in (
            ".agent", "skills/change-intake-orchestration",
            "harness/governance_contract", "harness/architecture_decision_record_v2",
            "harness/work_intent_contract", "docs/adr", "docs/contracts",
        ):
            target = root / relative
            target.parent.mkdir(parents=True, exist_ok=True)
            shutil.copytree(self.root / relative, target)
        return root


if __name__ == "__main__":
    unittest.main()
