"""Adversarial exact-input, provenance, authority, and bound tests for ADR-0138."""

from __future__ import annotations

import base64
import copy
import hashlib
import json
import unittest
from pathlib import Path
from unittest.mock import patch

from graph_snapshot_contract.constants import PROFILE_ID, TEST_SOURCE_PROFILE_ID
from graph_snapshot_contract.dispatch import validate_profile_envelope_bytes

import planning_capability_owner_graph_snapshot_contract as contract
from planning_capability_owner_graph_snapshot_contract.codec import decode_canonical, encode_base64url
from planning_capability_owner_graph_snapshot_contract.constants import (
    CATALOG_PATH, MAPPING_PATH, MAX_AGGREGATE_LOCATORS, MAX_ARRAY_ITEMS,
    MAX_CAPABILITIES, MAX_DEPTH, MAX_EDGES, MAX_FIELDS, MAX_NODES, MAX_OWNERS,
)
from planning_capability_owner_graph_snapshot_contract.edges import build_edges, enforce_locator_bound
from planning_capability_owner_graph_snapshot_contract.inputs import Inputs
from planning_capability_owner_graph_snapshot_contract.nodes import build_nodes
from project_source_snapshot_contract import build_production
from project_source_snapshot_contract.codec import canonical_json as project_json

ROOT = Path(__file__).resolve().parents[1]


def _decode_input(value: dict[str, object], field: str) -> bytes:
    return base64.urlsafe_b64decode(value[field] + "=" * (-len(value[field]) % 4))


def _entry(source: dict[str, object], path: str, tracking: str,
           absent: bool = False) -> dict[str, object]:
    return {
        "bytes": 0 if absent else source["content_bytes"],
        "content_sha256": None if absent else source["content_sha256"],
        "executable": None if absent else False,
        "index_mode": "100644" if tracking == "tracked" else None,
        "kind": "tracked_absent" if absent else "regular",
        "path": path,
        "tracking": tracking,
    }


def _production(projection: dict[str, object], *, tracking: str = "tracked",
                absent_catalog: bool = False, swap: bool = False,
                extra: bool = False) -> bytes:
    request = projection["request"]
    paths = (MAPPING_PATH, CATALOG_PATH) if swap else (CATALOG_PATH, MAPPING_PATH)
    entries = [
        _entry(request["catalog_source"], paths[0], tracking, absent_catalog),
        _entry(request["mapping_source"], paths[1], tracking),
    ]
    if extra:
        raw = b"unrelated\n"
        entries.append({
            "bytes": len(raw), "content_sha256": hashlib.sha256(raw).hexdigest(),
            "executable": False, "index_mode": "100644", "kind": "regular",
            "path": "README.md", "tracking": "tracked",
        })
    git_raw = b"adversarial-fixture-git"
    git = {"executable_bytes": len(git_raw),
           "executable_sha256": hashlib.sha256(git_raw).hexdigest(),
           "version": "git version 2.50.1"}
    value = build_production(
        "fixture-planning-owner-graph", "fixture-owner-graph-001", entries, [],
        git, 0, "git-sha1:" + "3" * 40)
    return project_json(value)


class PlanningOwnerGraphAdversarialTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls) -> None:
        cls.envelope = contract.fixture_envelope(ROOT)
        cls.raw = contract.canonical_json(cls.envelope)
        request = cls.envelope["request"]
        cls.ownership_raw = _decode_input(request, "ownership_projection_base64url")
        cls.project_raw = _decode_input(
            request, "project_source_snapshot_production_base64url")
        cls.projection = json.loads(cls.ownership_raw)

    def assert_invalid_value(self, value: dict[str, object]) -> None:
        with self.assertRaises(contract.ContractError):
            contract.decode_envelope(contract.canonical_json(value))

    def test_noncanonical_duplicate_float_trailing_utf8_and_bidi_fail(self) -> None:
        cases = [
            self.raw + b"\n",
            json.dumps(self.envelope, indent=2).encode(),
            self.raw.replace(b'{"api_version":',
                             b'{"api_version":"duplicate","api_version":', 1),
            self.raw.replace(b'"edge_count":140', b'"edge_count":140.0', 1),
            self.raw[:-1] + b"\xff",
            self.raw.replace(b'"result":"', b'"result":"\\u202e', 1),
        ]
        for raw in cases:
            with self.subTest(raw=raw[:40]), self.assertRaises(contract.ContractError):
                contract.decode_envelope(raw)

    def test_container_limits_precede_full_json_materialization(self) -> None:
        cases = (
            b"[" * (MAX_DEPTH + 1) + b"]" * (MAX_DEPTH + 1),
            b"[" + b"0," * MAX_ARRAY_ITEMS + b"0]",
            b"{" + b",".join(f'"x{index}":0'.encode()
                             for index in range(MAX_FIELDS + 1)) + b"}",
        )
        with patch("json.loads", side_effect=AssertionError("materialized rejected input")):
            for raw in cases:
                with self.assertRaises(contract.ContractError):
                    decode_canonical(raw, len(raw), "bounded container")
        nested = {"valid": 'literal commas, {braces}, [brackets] and a quote: "'}
        canonical = contract.canonical_json(nested)
        self.assertEqual(decode_canonical(canonical, len(canonical), "escaped string"), nested)

    def test_unknown_field_bool_as_int_and_authority_promotions_fail(self) -> None:
        candidates = []
        item = copy.deepcopy(self.envelope); item["unknown"] = True; candidates.append(item)
        item = copy.deepcopy(self.envelope); item["snapshot"]["coverage"]["surface_count"] = True
        candidates.append(item)
        item = copy.deepcopy(self.envelope); item["snapshot"]["system_knowledge_status"] = "complete"
        candidates.append(item)
        item = copy.deepcopy(self.envelope); item["snapshot"]["freshness"]["status"] = "fresh"
        candidates.append(item)
        item = copy.deepcopy(self.envelope); item["snapshot"]["freshness"]["observed_at_unix_ms"] = 1
        candidates.append(item)
        for candidate in candidates:
            with self.subTest(candidate=candidate), self.assertRaises(contract.ContractError):
                contract.decode_envelope(contract.canonical_json(candidate))

    def test_padded_alternate_and_oversized_base64url_fail(self) -> None:
        for value in (self.envelope["request"]["ownership_projection_base64url"] + "=",
                      "+" + self.envelope["request"]["ownership_projection_base64url"][1:],
                      "a" * 5_592_408):
            candidate = copy.deepcopy(self.envelope)
            candidate["request"]["ownership_projection_base64url"] = value
            with self.subTest(value=value[:10]), self.assertRaises(contract.ContractError):
                contract.decode_envelope(contract.canonical_json(candidate))

    def test_upstream_seal_profile_project_and_run_drift_fail(self) -> None:
        fields = [
            ("ownership_projection_sha256", "0" * 64),
            ("project_source_snapshot_envelope_sha256", "0" * 64),
            ("project_id", "different-project"),
            ("run_id", "different-run"),
        ]
        for field, value in fields:
            candidate = copy.deepcopy(self.envelope)
            candidate["request"][field] = value
            with self.subTest(field=field), self.assertRaises(contract.ContractError):
                contract.decode_envelope(contract.canonical_json(candidate))

    def test_locator_source_swap_two_source_binding_and_domain_swap_fail(self) -> None:
        snapshot = self.envelope["snapshot"]
        ownership_id = next(item["source_id"] for item in snapshot["sources"]
                            if item["source_type"] ==
                            "planning_capability_ownership_projection")
        candidates = []
        item = copy.deepcopy(self.envelope)
        item["snapshot"]["nodes"][0]["source_locators"][0]["source_id"] = ownership_id
        candidates.append(item)
        item = copy.deepcopy(self.envelope); item["snapshot"]["edges"][0]["source_ids"].pop()
        candidates.append(item)
        item = copy.deepcopy(self.envelope)
        first, second = item["snapshot"]["sources"]
        first["source_identity_sha256"], second["source_identity_sha256"] = (
            second["source_identity_sha256"], first["source_identity_sha256"])
        candidates.append(item)
        for candidate in candidates:
            self.assert_invalid_value(candidate)

    def test_per_record_locator_three_and_identity_collision_fail(self) -> None:
        candidate = copy.deepcopy(self.envelope)
        candidate["snapshot"]["edges"][0]["source_locators"].append(
            copy.deepcopy(candidate["snapshot"]["edges"][0]["source_locators"][0]))
        self.assert_invalid_value(candidate)
        candidate = copy.deepcopy(self.envelope)
        candidate["snapshot"]["nodes"][1] = copy.deepcopy(
            candidate["snapshot"]["nodes"][0])
        self.assert_invalid_value(candidate)

    def test_tracked_and_untracked_regular_bind_but_absent_and_swap_fail(self) -> None:
        for tracking in ("tracked", "untracked"):
            project = _production(self.projection, tracking=tracking)
            value = contract.derive_envelope(self.ownership_raw, project)
            self.assertEqual(len(value["snapshot"]["edges"]), 140)
        for project in (_production(self.projection, absent_catalog=True),
                        _production(self.projection, swap=True)):
            with self.assertRaises(contract.ContractError):
                contract.derive_envelope(self.ownership_raw, project)

    def test_unrelated_manifest_entry_changes_provenance_not_topology_ids(self) -> None:
        changed = contract.derive_envelope(
            self.ownership_raw, _production(self.projection, extra=True))
        original = self.envelope["snapshot"]
        derived = changed["snapshot"]
        self.assertEqual([item["node_id"] for item in original["nodes"]],
                         [item["node_id"] for item in derived["nodes"]])
        self.assertEqual([item["edge_id"] for item in original["edges"]],
                         [item["edge_id"] for item in derived["edges"]])
        self.assertNotEqual(original["source_set_sha256"], derived["source_set_sha256"])
        self.assertNotEqual(original["snapshot_sha256"], derived["snapshot_sha256"])

    def test_both_old_graph_snapshot_profiles_reject_new_envelope_and_vice_versa(self) -> None:
        fixtures = ROOT / "docs/contracts/fixtures"
        pairs = (("graph-snapshot-v1.json", PROFILE_ID),
                 ("graph-snapshot-go-test-source-v1.json", TEST_SOURCE_PROFILE_ID))
        for name, profile in pairs:
            with self.subTest(profile=profile):
                wrapper = json.loads((fixtures / name).read_text())
                raw = wrapper["expected"]["canonical_envelope_json"].encode()
                self.assertEqual(validate_profile_envelope_bytes(raw, profile), [])
                self.assertTrue(validate_profile_envelope_bytes(self.raw, profile))
                with self.assertRaises(contract.ContractError):
                    contract.decode_envelope(raw)

    def test_owner_capability_node_and_aggregate_boundaries(self) -> None:
        self.assertEqual((MAX_OWNERS, MAX_CAPABILITIES, MAX_NODES, MAX_EDGES),
                         (64, 512, 576, 512))
        projection = copy.deepcopy(self.projection)
        projection["bindings"] = [
            {"owner_skill": f"owner-{index % 64:02d}",
             "capability_id": f"capability-{index:03d}"}
            for index in range(512)
        ]
        projection["coverage"]["mapping_package_count"] = 64
        inputs = Inputs(projection, {"request": {"project_id": "p", "run_id": "r"}})
        sources = [{"source_id": "graph-source-" + "1" * 64},
                   {"source_id": "graph-source-" + "2" * 64}]
        project = sources[1]
        extractor = {"extractor_sha256": "3" * 64}
        nodes, owners, capabilities, locators = build_nodes(inputs, sources, project, extractor)
        self.assertEqual(len(nodes), 576)
        source_ids = [item["source_id"] for item in sources]
        edges = build_edges(inputs, owners, capabilities, locators, source_ids,
                            extractor["extractor_sha256"])
        self.assertEqual(len(edges), MAX_EDGES)
        projection["bindings"][64]["owner_skill"] = "owner-64"
        projection["coverage"]["mapping_package_count"] = 65
        with self.assertRaisesRegex(contract.ContractError, "owner count"):
            build_nodes(inputs, sources, project, extractor)
        projection["bindings"][64]["owner_skill"] = "owner-00"
        projection["coverage"]["mapping_package_count"] = 64
        projection["bindings"].append(
            {"owner_skill": "owner-00", "capability_id": "capability-512"})
        with self.assertRaisesRegex(contract.ContractError, "capability count"):
            build_nodes(inputs, sources, project, extractor)
        capabilities["capability-512"] = {"node_id": "graph-node-" + "4" * 64}
        with self.assertRaisesRegex(contract.ContractError, "edge count"):
            build_edges(inputs, owners, capabilities, locators, source_ids,
                        extractor["extractor_sha256"])

    def test_aggregate_locator_2112_boundary_and_2113_rejection(self) -> None:
        records = [{"source_locators": [None, None]} for _ in range(1056)]
        enforce_locator_bound(records, [])
        self.assertEqual(sum(len(item["source_locators"]) for item in records),
                         MAX_AGGREGATE_LOCATORS)
        records[0]["source_locators"].append(None)
        with self.assertRaises(contract.ContractError):
            enforce_locator_bound(records, [])
        envelope = copy.deepcopy(self.envelope)
        snapshot = envelope["snapshot"]
        snapshot["nodes"] = [{"source_locators": [{}]} for _ in range(47)]
        snapshot["nodes"].extend({"source_locators": [{}, {}]} for _ in range(521))
        snapshot["edges"] = [{"source_locators": [{}, {}]} for _ in range(MAX_EDGES)]
        with self.assertRaisesRegex(contract.ContractError, "aggregate source locator"):
            contract.decode_envelope(contract.canonical_json(envelope))


if __name__ == "__main__":
    unittest.main()
