#!/usr/bin/env python3
"""Focused positive and drift tests for Registry v44's shadow-only candidate."""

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

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
from governance_engineering.registry_version import ACTIVE_REGISTRY_VERSION
from governance_engineering import planning_capability_owner_graph_snapshot_candidate as candidate

ROOT = Path(__file__).resolve().parents[2]
POLICY = ".agent/engineering/governance-contracts.yml"
DETECTORS = ".agent/engineering/detectors.yml"
ROUTES = ".agent/engineering/context-routes.yml"
NARROW_COMPLETION = "planning_capability_owner_graph_snapshot_repository_slice_complete"


class PlanningOwnerGraphCandidateTest(unittest.TestCase):
    def setUp(self):
        self.policy = yaml.safe_load((ROOT / POLICY).read_bytes())
        self.temporary = tempfile.TemporaryDirectory()
        self.addCleanup(self.temporary.cleanup)
        self.sandbox = Path(self.temporary.name)

    def _copy(self, paths):
        for path in paths:
            target = self.sandbox / path
            target.parent.mkdir(parents=True, exist_ok=True)
            shutil.copy2(ROOT / path, target)

    def _ledger(self, owners=None):
        project = self.sandbox / ".agent/project.yml"
        project.parent.mkdir(parents=True, exist_ok=True)
        project.write_text("repository_flavor: scaffolded_project\n")
        state = self.sandbox / candidate.SCAFFOLD_STATE
        if owners is None:
            owners = sorted(candidate.SCAFFOLD_OWNERS)
        state.write_text(json.dumps({"version": 1, "copied": owners}))
        state.chmod(0o644)
        return state

    def _mutate_yaml(self, path, apply):
        node = yaml.safe_load(path.read_bytes())
        apply(node)
        path.write_text(yaml.safe_dump(node, sort_keys=False))

    def test_registry_is_v44_scope_neutral_narrow_repository_slice_candidate(self):
        self.assertEqual([], candidate.registry_issues(self.policy, POLICY))
        self.assertEqual(ACTIVE_REGISTRY_VERSION, self.policy["version"])
        keys = self.policy[candidate.KEY]
        self.assertEqual(11, len(keys["completion"]))
        self.assertEqual(22, len(keys["attestations"]))
        self.assertIs(keys["completion"][NARROW_COMPLETION], True)
        self.assertTrue(all(value is False for name, value in keys["completion"].items()
                            if name != NARROW_COMPLETION))
        self.assertTrue(all(value is False for value in keys["attestations"].values()))
        self.assertIs(self.policy["grant_request_set_v1_candidate_contract"]["completion"][
            "grant_request_set_structural_repository_slice_complete"], True)
        scope = json.dumps(self.policy["scope"], sort_keys=True, separators=(",", ":"))
        self.assertEqual(candidate.SCOPE_SHA256, hashlib.sha256(scope.encode()).hexdigest())

    def test_scope_argv_authority_completion_and_distribution_drift_fail_closed(self):
        mutations = (
            lambda d: d.update({"version": 43}),
            lambda d: d["scope"].update({"shipped_projectors": ["extra"]}),
            lambda d: d[candidate.KEY]["input_boundary"].update({"checker_argv": ["true"]}),
            lambda d: d[candidate.KEY]["effective_semantics"].update({"authorization_decision": "allow"}),
            lambda d: d[candidate.KEY]["graph_projection"].update({"observed_at_unix_ms": 1}),
            lambda d: d[candidate.KEY]["completion"].update({NARROW_COMPLETION: False}),
            lambda d: d[candidate.KEY]["attestations"].update({"authority_attestation": True}),
            lambda d: d[candidate.KEY]["attestations"].update({"authority_attestation": 0}),
            lambda d: d[candidate.KEY]["source_distribution"].update({
                "copies_go_rust_or_runtime_registration": True}),
            lambda d: d["contract_pins"].update({candidate.KEY_PREFIX + "rogue_sha256": "0" * 64}),
            lambda d: d["reference_implementations"].update({candidate.KEY_PREFIX + "rust": {}}),
            lambda d: d["grant_request_set_v1_candidate_contract"]["completion"].update({
                "grant_request_set_structural_repository_slice_complete": False}),
        ) + tuple(
            lambda d, name=name: d[candidate.KEY]["completion"].update({name: True})
            for name in candidate.COMPLETION if name != NARROW_COMPLETION
        )
        for index, mutate in enumerate(mutations):
            with self.subTest(index=index):
                value = copy.deepcopy(self.policy)
                mutate(value)
                self.assertTrue(candidate.registry_issues(value, POLICY))

    def test_detector_contains_exact_one_safe_golden_check(self):
        self.assertEqual([], candidate.detector_issues(ROOT / ".agent"))
        for key, value in (("argv", ["python3", candidate.CHECKER, "--file", "input.json"]),
                           ("load_bearing", True), ("shell", True)):
            with self.subTest(key=key):
                self._copy([DETECTORS])
                path = self.sandbox / DETECTORS
                def mutate(data):
                    item = next(row for row in data["detectors"] if row["id"] == candidate.DETECTOR_ID)
                    item["invocation" if key == "load_bearing" else "implementation"][key] = value
                self._mutate_yaml(path, mutate)
                self.assertTrue(candidate.detector_issues(self.sandbox / ".agent"))

    def test_checker_path_alias_cannot_register_a_second_shadow(self):
        self._copy([DETECTORS])
        path = self.sandbox / DETECTORS
        for alias in ("./" + candidate.CHECKER, "harness/../" + candidate.CHECKER):
            with self.subTest(alias=alias):
                def duplicate(data):
                    original = next(row for row in data["detectors"] if row["id"] == candidate.DETECTOR_ID)
                    cloned = copy.deepcopy(original)
                    cloned["id"] += "_duplicate"
                    cloned["implementation"]["argv"][1] = alias
                    data["detectors"].append(cloned)
                self._copy([DETECTORS])
                self._mutate_yaml(path, duplicate)
                self.assertTrue(any("requires exactly one detector" in issue
                                    for issue in candidate.detector_issues(self.sandbox / ".agent")))

    def test_route_and_skill_bypasses_are_rejected(self):
        self._copy([ROUTES, ".agent/engineering/activation.yml", ".agent/engineering/disciplines.yml"])
        agent = self.sandbox / ".agent"
        self.assertEqual([], candidate.wiring_issues(agent, self.sandbox))
        path = self.sandbox / ROUTES
        self._mutate_yaml(path, lambda data: data["routes"][0].update(
            {"candidate_label": "Planning Capability Owner Partial Graph Snapshot v1"}))
        self.assertTrue(any("cannot enter a context route" in issue
                            for issue in candidate.wiring_issues(agent, self.sandbox)))
        skill = agent / "skills/unrelated-name.md"
        skill.parent.mkdir()
        skill.write_text("Use Planning Owner Graph Snapshot.\n")
        self.assertTrue(any("cannot install a Skill" in issue
                            for issue in candidate.wiring_issues(agent, self.sandbox)))

    def test_exact_pinned_core_and_compatibility_evidence(self):
        self.assertEqual(15, len(candidate.PACKAGE_SHA256))
        self.assertEqual(21, len(candidate.CORE_SHA256))
        self.assertEqual(24, len(candidate.SCAFFOLD_OWNERS))
        self.assertFalse(candidate.SCAFFOLD_OWNERS & candidate.COMPATIBILITY_SHA256.keys())
        self.assertEqual([], candidate.artifact_issues(ROOT))
        self.assertEqual([], candidate.adr_issues(ROOT))
        self.assertEqual([], candidate.golden_issues(ROOT))
        self.assertEqual([], candidate.repository_flavor_issues(ROOT))

    def test_package_rejects_extra_leaf_link_and_content_drift(self):
        self._copy((*candidate.CORE_SHA256, *candidate.COMPATIBILITY_SHA256))
        self.assertEqual([], candidate.artifact_issues(self.sandbox))
        extra = self.sandbox / candidate.PYTHON_PACKAGE / "extra.py"
        extra.write_text("# unexpected\n")
        self.assertTrue(any("exact15 files drifted" in issue
                            for issue in candidate.artifact_issues(self.sandbox)))
        extra.unlink()
        target = self.sandbox / candidate.PYTHON_PACKAGE / "constants.py"
        target.unlink()
        target.symlink_to(ROOT / candidate.PYTHON_PACKAGE / "constants.py")
        self.assertTrue(any("unreadable" in issue for issue in candidate.artifact_issues(self.sandbox)))
        target.unlink()
        target.write_text("# drifted\n")
        self.assertTrue(any("source core exact21 aggregate drifted" in issue
                            for issue in candidate.artifact_issues(self.sandbox)))

    def test_scaffold_requires_exact24_ledger_entries_and_excludes_go(self):
        state = self._ledger()
        self.assertEqual([], candidate.repository_flavor_issues(self.sandbox))
        self.assertEqual([], candidate.go_parity_issues(self.sandbox))
        (self.sandbox / candidate.GO_PACKAGE).mkdir(parents=True)
        self.assertTrue(any("scaffold cannot contain Catalyst-only" in issue
                            for issue in candidate.go_parity_issues(self.sandbox)))
        self._ledger(sorted(candidate.SCAFFOLD_OWNERS)[1:])
        self.assertTrue(any("exact24 files missing" in issue
                            for issue in candidate.repository_flavor_issues(self.sandbox)))
        self._ledger(sorted(candidate.SCAFFOLD_OWNERS) + ["a/../b"])
        self.assertTrue(any("canonical and unique" in issue
                            for issue in candidate.repository_flavor_issues(self.sandbox)))
        state.write_text('{"version":true,"copied":[]}')
        self.assertTrue(any("ledger shape" in issue
                            for issue in candidate.repository_flavor_issues(self.sandbox)))

    def test_exact_catalyst_go_parity_closure(self):
        self.assertEqual(16, len(candidate.GO_SHA256))
        self.assertEqual([], candidate.go_parity_issues(ROOT))
        if (ROOT / candidate.SCAFFOLD_STATE).exists():
            self.assertFalse((ROOT / candidate.GO_PACKAGE).exists())
        else:
            self.assertTrue((ROOT / candidate.GO_PACKAGE).is_dir())

    def test_new_contract_is_not_a_runtime_consumer_or_registration(self):
        self.assertEqual([], candidate.runtime_reference_issues(ROOT))
        self._ledger()
        paths = [path for path in candidate.RUNTIME_REFERENCE_ALLOWED_COUNTS
                 if not path.startswith((candidate.GO_PACKAGE, "harness/scaffold/"))]
        self._copy(paths)
        source = self.sandbox / "unsupported.py"
        source.write_text(f"import {candidate.RUNTIME_REFERENCE_TOKENS[0]}\n")
        self.assertTrue(any("unauthorized planning owner graph runtime consumer" in issue
                            for issue in candidate.runtime_reference_issues(self.sandbox)))
        source.unlink()
        registration = self.sandbox / "lib.rs"
        registration.write_text(f"mod {candidate.RUNTIME_REFERENCE_TOKENS[0]};\n")
        self.assertTrue(any("unauthorized planning owner graph runtime consumer" in issue
                            for issue in candidate.runtime_reference_issues(self.sandbox)))

    def test_pinned_golden_checker_is_dependency_free(self):
        process = subprocess.run([sys.executable, "-S", "-B", candidate.CHECKER, "--golden", "."],
                                 cwd=ROOT, capture_output=True, check=False, timeout=20)
        self.assertEqual(0, process.returncode, process.stderr.decode())
        self.assertRegex(process.stdout.decode(),
                         "^VALID_PLANNING_CAPABILITY_OWNER_PARTIAL_GRAPH_SNAPSHOT_V1 ")

    def test_completion_roadmap_requires_one_done_row_and_broader_items_open(self):
        self.assertEqual([], candidate.roadmap_issues(ROOT))
        if (ROOT / candidate.SCAFFOLD_STATE).exists():
            return  # The Catalyst roadmap is not a scaffold-owned artifact.
        path = "docs/design/ai-engineering-os/implementation-roadmap.md"
        self._copy([path, ".agent/project.yml"])
        (self.sandbox / ".agent/project.yml").write_text("repository_flavor: catalyst_source\n")
        roadmap = self.sandbox / path
        raw = roadmap.read_text()
        title = "Wave 2–C4 Planning Capability Owner Partial Graph Snapshot repository"
        done = f"- [x] DONE — {title} slice"
        prior = f"- [ ] IMPLEMENTED — {title} candidate"
        self.assertIn(done, raw)
        mutations = {
            "unchecked rollback": raw.replace(done, prior),
            "checked but not done": raw.replace(done, f"- [x] IMPLEMENTED — {title} slice"),
            "duplicate prior heading": raw + f"\n{prior}（ADR-0138/0139）：\n",
            "duplicate done heading": raw + "\n" + next(line for line in raw.splitlines() if done in line) + "\n",
        }
        for label, changed in mutations.items():
            with self.subTest(label=label):
                roadmap.write_text(changed)
                self.assertTrue(any("must be one checked narrow repository slice" in issue
                                    for issue in candidate.roadmap_issues(self.sandbox)))
        for token in ("建确定性 extractor", "extractor coverage", "seed → direct/transitive",
                      "compatibility、reversibility、migration", "Cost 与 Risk 独立量化",
                      "根据 impact/risk 派生", "图作为可重建索引"):
            open_row = next(line for line in raw.splitlines() if line.startswith("- [ ] ") and token in line)
            closed = open_row.replace("- [ ] ", "- [x] ", 1)
            alternate = tuple((prefix, raw + "\n" + closed.replace("- [x] ", prefix, 1) + "\n")
                              for prefix in ("* [x] ", "+ [x] ", "  - [x] ", "1. [x] "))
            for mode, changed in (("close", raw.replace(open_row, closed)),
                                  ("closed duplicate", raw + "\n" + closed + "\n"), *alternate):
                with self.subTest(token=token, mode=mode):
                    roadmap.write_text(changed)
                    self.assertTrue(any("broader Wave 2 work must remain open" in issue
                                        for issue in candidate.roadmap_issues(self.sandbox)))


if __name__ == "__main__":
    unittest.main()
