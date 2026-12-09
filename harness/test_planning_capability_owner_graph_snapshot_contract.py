"""Semantic and compatibility tests for ADR-0138."""

from __future__ import annotations

import base64
import copy
import hashlib
import json
import os
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

import planning_capability_owner_graph_snapshot_contract as contract
from planning_capability_owner_graph_snapshot_contract.codec import digest
from planning_capability_owner_graph_snapshot_contract.constants import (
    CHECKED, DOMAINS, FIXTURE_PATH, FIXTURE_SHA256, MAX_ENVELOPE_BYTES,
    MAX_FIXTURE_BYTES, SCHEMA_PATH,
)
from planning_capability_owner_graph_snapshot_contract.records import NODE_IDENTITY_FIELDS
try:
    from jsonschema import Draft202012Validator
except ModuleNotFoundError:
    Draft202012Validator = None

ROOT = Path(__file__).resolve().parents[1]

PRIOR_PINS = {
    "docs/contracts/graph-snapshot-v1.schema.json":
        "9dcaf66cff5b6d10338af6d295c75b2a5925604238cc276f80b68d3783d72bff",
    "docs/contracts/fixtures/graph-snapshot-v1.json":
        "8ce8418e840c97ef28ed77dfd5112c4c4b7d7ae8d843b714674e102d6322b03e",
    "docs/contracts/graph-snapshot-go-test-source-v1.schema.json":
        "bfada8bb3d183061f2758bfc3645b56dc038b35d38c3c0b779a8ef32afcd17be",
    "docs/contracts/fixtures/graph-snapshot-go-test-source-v1.json":
        "df1b25a933ffa2503f750e2209c9866bfe126e273b28c1181bb211ce48cae5e9",
    "docs/contracts/planning-capability-ownership-projection-v1.schema.json":
        "a2ed6eb754c07478eeaaf2ae73a889ba985553c4220a7b6771be9e6a36078083",
    "docs/contracts/fixtures/planning-capability-ownership-projection-v1.json":
        "3d0a877bef0939cff5752fc5d602e0d3a90e19639308801008f9d2d9ff139f36",
    "docs/design/ai-engineering-os/capability-catalog.v1.yml":
        "bc6efe535539c5f129af51486d8e81b9844b5ee6448fae2bce649fc159658d74",
    "docs/design/ai-engineering-os/capability-skill-map.v1.yml":
        "bfb2277fe66cd9f0c609b5be10ad77ad0969603edd19e5a6ccbe38b8e3409462",
    "docs/contracts/project-source-snapshot-v1.schema.json":
        "7e281850579329356090dd19b9f66a8544f7af04c37ac01bca87bad1824a23b1",
    "docs/contracts/fixtures/project-source-snapshot-v1.json":
        "4b23a9c5896a7b279fb4f7a17a4939791f94489c5311354c8b008fdfe665de89",
    "skills/knowledge-graph-curation/references/package-manifest.json":
        "5f3f240f7ebaaacc9b06945367e9f6bef9cfeb03df4dcae6d2fbbd7f36ae393f",
}


class PlanningOwnerGraphContractTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls) -> None:
        cls.golden = contract.load_golden(ROOT)
        cls.envelope = contract.fixture_envelope(ROOT)
        cls.raw = contract.canonical_json(cls.envelope)

    def test_physical_fixture_and_complete_embedded_envelope_are_exact(self) -> None:
        raw = (ROOT / FIXTURE_PATH).read_bytes()
        self.assertFalse(raw.endswith(b"\n"))
        self.assertEqual(hashlib.sha256(raw).hexdigest(), FIXTURE_SHA256)
        embedded = self.golden["expected"]["canonical_envelope_json"].encode()
        self.assertEqual(embedded, self.raw)
        self.assertEqual(contract.decode_envelope(embedded), self.envelope)

    def test_topology_is_38_plus_140_nodes_and_140_unique_edges(self) -> None:
        snapshot = self.envelope["snapshot"]
        owners = [node for node in snapshot["nodes"] if node["node_type"] == "owner"]
        capabilities = [node for node in snapshot["nodes"]
                        if node["node_type"] == "business_capability"]
        projection_raw = base64.urlsafe_b64decode(
            self.envelope["request"]["ownership_projection_base64url"] + "==")
        projection = json.loads(projection_raw)
        self.assertEqual(projection["coverage"]["capability_occurrence_count"], 145)
        self.assertEqual((len(owners), len(capabilities)), (38, 140))
        self.assertEqual(len(snapshot["nodes"]), 178)
        self.assertEqual(len(snapshot["edges"]), 140)
        self.assertEqual(len({edge["edge_id"] for edge in snapshot["edges"]}), 140)

    def test_only_project_source_observes_paths_but_records_bind_both_sources(self) -> None:
        snapshot = self.envelope["snapshot"]
        project = next(item for item in snapshot["sources"]
                       if item["source_type"] == "project_source_snapshot")
        source_ids = sorted(item["source_id"] for item in snapshot["sources"])
        for record in [*snapshot["nodes"], *snapshot["edges"]]:
            self.assertEqual(record["source_ids"], source_ids)
            self.assertTrue(all(locator["source_id"] == project["source_id"]
                                for locator in record["source_locators"]))

    def test_taxonomy_aliases_and_unknown_knowledge_states_are_fixed(self) -> None:
        for node in self.envelope["snapshot"]["nodes"]:
            self.assertIn(node["node_type"], {"owner", "business_capability"})
            for field in ("freshness_status", "lifecycle_status", "owner_status",
                          "provenance_status", "validity_status"):
                self.assertEqual(node[field], "unknown")
            self.assertEqual(node["owner_node_ids"], [])
            self.assertEqual(node["claim_record_ids"], [])
            self.assertEqual(node["evidence_record_ids"], [])

    def test_coverage_and_null_freshness_do_not_promote_system_knowledge(self) -> None:
        snapshot = self.envelope["snapshot"]
        surfaces = {item["surface"]: item for item in snapshot["coverage"]["surfaces"]}
        self.assertEqual(surfaces["owner_policy"]["status"], "partial")
        self.assertEqual((surfaces["owner_policy"]["node_count"],
                          surfaces["owner_policy"]["edge_count"]), (178, 140))
        self.assertTrue(all(item["status"] == "not_observed"
                            for key, item in surfaces.items() if key != "owner_policy"))
        self.assertEqual(snapshot["system_knowledge_status"], "unknown")
        self.assertIsNone(snapshot["freshness"]["observed_at_unix_ms"])
        self.assertIsNone(snapshot["freshness"]["expires_at_unix_ms"])

    def test_profile_specific_node_domain_cannot_collide_with_adr_0065(self) -> None:
        node = self.envelope["snapshot"]["nodes"][0]
        identity = {field: node[field] for field in NODE_IDENTITY_FIELDS}
        new = digest(DOMAINS["node_identity"], identity)
        old_domain = b"forgeos.governance.graph-snapshot-node-identity.v1\0"
        old = hashlib.sha256(old_domain + contract.canonical_json(identity)).hexdigest()
        self.assertEqual(new, node["node_identity_sha256"])
        self.assertNotEqual(new, old)
        source = self.envelope["snapshot"]["sources"][0]
        source_identity = {key: value for key, value in source.items()
                           if key not in {"source_id", "source_identity_sha256",
                                          "source_sha256"}}
        new_source = digest(DOMAINS["source_identity"], source_identity)
        old_source = hashlib.sha256(
            b"forgeos.governance.graph-snapshot-source-identity.v1\0" +
            contract.canonical_json(source_identity)).hexdigest()
        self.assertEqual(new_source, source["source_identity_sha256"])
        self.assertNotEqual(new_source, old_source)

    def test_schema_accepts_complete_envelope(self) -> None:
        if Draft202012Validator is None:
            self.skipTest("jsonschema unavailable")
        schema = json.loads((ROOT / SCHEMA_PATH).read_text())
        Draft202012Validator.check_schema(schema)
        Draft202012Validator(schema).validate(self.envelope)

    def test_schema_rejects_source_type_coverage_and_node_profile_drift(self) -> None:
        if Draft202012Validator is None:
            self.skipTest("jsonschema unavailable")
        schema = json.loads((ROOT / SCHEMA_PATH).read_text())
        snapshot = copy.deepcopy(self.envelope["snapshot"])
        validator = Draft202012Validator(schema)
        original = self.envelope["snapshot"]
        snapshot["sources"][1] = snapshot["sources"][0]
        self.assertFalse(validator.is_valid({**self.envelope, "snapshot": snapshot}))
        snapshot["sources"] = original["sources"]
        surfaces = snapshot["coverage"]["surfaces"]
        surfaces[0], surfaces[1] = surfaces[1], surfaces[0]
        self.assertFalse(validator.is_valid({**self.envelope, "snapshot": snapshot}))
        surfaces[0], surfaces[1] = surfaces[1], surfaces[0]
        surfaces[0]["status"] = "partial"
        self.assertFalse(validator.is_valid({**self.envelope, "snapshot": snapshot}))
        snapshot["coverage"] = original["coverage"]
        owner = next(node for node in snapshot["nodes"] if node["node_type"] == "owner")
        owner["identity_profile_id"] = "planning-fine-capability-id-v1"
        self.assertFalse(validator.is_valid({**self.envelope, "snapshot": snapshot}))

    def test_derivation_is_pure_and_deterministic_without_ambient_reads(self) -> None:
        request = self.envelope["request"]
        ownership = base64.urlsafe_b64decode(request["ownership_projection_base64url"] + "==")
        project = base64.urlsafe_b64decode(
            request["project_source_snapshot_production_base64url"] + "==")
        with patch("builtins.open", side_effect=AssertionError("ambient read")):
            first = contract.derive_envelope(ownership, project)
            second = contract.derive_envelope(ownership, project)
        self.assertEqual(contract.canonical_json(first), contract.canonical_json(second))

    def test_checker_supports_pinned_golden_and_explicit_envelope(self) -> None:
        checker = ROOT / "harness/planning_capability_owner_graph_snapshot_contract_check.py"
        golden = subprocess.run([sys.executable, str(checker), "--golden", str(ROOT)],
                                text=True, capture_output=True, check=False)
        self.assertEqual(golden.returncode, 0, golden.stderr)
        self.assertIn(CHECKED, golden.stdout)
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "envelope.json"
            path.write_bytes(self.raw)
            explicit = subprocess.run([sys.executable, str(checker), "--file", str(path)],
                                      text=True, capture_output=True, check=False)
        self.assertEqual(explicit.returncode, 0, explicit.stderr)

    def test_checker_rejects_oversized_sparse_files_in_both_modes(self) -> None:
        checker = ROOT / "harness/planning_capability_owner_graph_snapshot_contract_check.py"
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            path = root / FIXTURE_PATH
            path.parent.mkdir(parents=True)
            for option, argument, limit in (("--file", path, MAX_ENVELOPE_BYTES),
                                             ("--golden", root, MAX_FIXTURE_BYTES)):
                with self.subTest(mode=option):
                    with path.open("wb") as stream:
                        stream.truncate(limit + 1)
                    self._assert_checker_error(checker, option, argument, "byte length")

    @unittest.skipUnless(hasattr(os, "mkfifo"), "named pipes unavailable")
    def test_checker_rejects_fifo_in_both_modes_without_waiting(self) -> None:
        checker = ROOT / "harness/planning_capability_owner_graph_snapshot_contract_check.py"
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            path = root / FIXTURE_PATH
            path.parent.mkdir(parents=True)
            os.mkfifo(path)
            for option, argument in (("--file", path), ("--golden", root)):
                with self.subTest(mode=option):
                    self._assert_checker_error(checker, option, argument, "regular")

    def _assert_checker_error(self, checker, option, argument, message) -> None:
        result = subprocess.run(
            [sys.executable, str(checker), option, str(argument)], text=True,
            capture_output=True, check=False, timeout=5)
        self.assertEqual(result.returncode, 2, result.stderr)
        self.assertEqual(result.stdout, "")
        self.assertIn(message, result.stderr)
        self.assertNotIn("Traceback", result.stderr)

    def test_prerequisite_and_portable_two_wire_pins_are_frozen(self) -> None:
        for relative, expected in PRIOR_PINS.items():
            with self.subTest(path=relative):
                self.assertEqual(hashlib.sha256((ROOT / relative).read_bytes()).hexdigest(),
                                 expected)


if __name__ == "__main__":
    unittest.main()
