"""Focused adversarial tests for proposal-bound GrantRequestSet v1."""

from __future__ import annotations

import copy
import hashlib
import inspect
import json
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

from capability_grant_contract.canonical import digest as action_digest
from capability_grant_contract.constants import ACTION_DOMAIN
import grant_request_set_contract as contract
from grant_request_set_contract.codec import bounded_deepcopy, decode_canonical_json
from grant_request_set_contract.constants import (
    BUDGET_FIELDS, FIXTURE_PATH, MAX_SET_BYTES, SET_FIELDS, SUCCESS_MARKER,
)
from grant_request_set_contract.fixture import GOLDEN_SHA256
from grant_request_set_contract.matrix import _validate_group, _verifier_relation
from grant_request_set_contract.relations import _aggregate
from kernel_decision_contract.transaction import seal_decision_transaction
from proposal_bound_grant_request_contract.constants import ATTESTATION_FIELDS
from proposal_bound_grant_request_contract.request import seal_request
try:
    from jsonschema import Draft202012Validator
    from referencing import Registry, Resource
except ModuleNotFoundError:
    Draft202012Validator = Registry = Resource = None

ROOT = Path(__file__).resolve().parents[1]
EXPECTED_SET_SHA256 = "eed88e1d6a9abd92d8b65a9c5a281e667c6ddf06028caa822ecae7634dbb6f4d"
EXPECTED_REQUESTS = [
    "00265e5eae1515e79c91c4b38f1e097341b1af2f8bf4008e27770f0a75f1d3fb",
    "773d399503bf1b1048aec6825872b588c27b08dcba57152a999ad1d069526bac",
    "b347f7784d4febc0798c9066441c76eaf332eb7acf82ea238d1d225deccc74c4",
]


def _blank(value: dict) -> dict:
    candidate = copy.deepcopy(value)
    candidate["request_set_id"] = candidate["request_set_sha256"] = ""
    return candidate


def _role(value: dict, role: str) -> dict:
    digest = next(row["request_sha256"] for row in value["grant_relation_matrix"]
                  if row["request_role"] == role)
    return next(item for item in value["entries"]
                if item["proposal_bound_grant_request"]["request_sha256"] == digest)


def _selected(transaction: dict) -> dict:
    return next(item for item in transaction["options"]
                if item["option_id"] == transaction["selected_option_id"])


def _blank_transaction(transaction: dict) -> dict:
    result = copy.deepcopy(transaction)
    result["decision_transaction_id"] = result["decision_transaction_sha256"] = ""
    return result


def _bind_request_to_transaction(entry: dict, **updates: object) -> None:
    request = copy.deepcopy(entry["proposal_bound_grant_request"])
    transaction = entry["transaction"]
    request["request_id"] = request["request_sha256"] = ""
    request["proposal_ref"] = {
        "decision_transaction_id": transaction["decision_transaction_id"],
        "decision_transaction_sha256": transaction["decision_transaction_sha256"],
    }
    request.update(updates)
    entry["proposal_bound_grant_request"] = seal_request(request)


def _rebind_action(entry: dict, field: str, value: int | str) -> None:
    action = copy.deepcopy(entry["requested_action"])
    target = action["usage"] if field in action["usage"] else action["resources"][0]
    target[field] = value
    digest = action_digest(ACTION_DOMAIN, action)
    transaction = _blank_transaction(entry["transaction"])
    _selected(transaction)["requested_action_sha256"] = digest
    entry["transaction"] = seal_decision_transaction(transaction)
    entry["requested_action"] = action
    _bind_request_to_transaction(entry, requested_action_sha256=digest)


def _relink_request(root: dict, old_sha256: str, entry: dict) -> None:
    new_sha256 = entry["proposal_bound_grant_request"]["request_sha256"]
    for row in root["grant_relation_matrix"]:
        if row["request_sha256"] == old_sha256:
            row["request_sha256"] = new_sha256
        if row["primary_request_sha256"] == old_sha256:
            row["primary_request_sha256"] = new_sha256
    root["entries"].sort(
        key=lambda item: item["proposal_bound_grant_request"]["request_sha256"])
    root["grant_relation_matrix"].sort(key=lambda row: (
        row["primary_request_sha256"], row["request_role"], row["request_sha256"]))


def _mutate_transaction(transaction: dict, mutation: str, request: dict) -> None:
    selected = _selected(transaction)
    if mutation == "proposal":
        transaction["idempotency_key"] = "grant-request-set-mutated-proposal-v1"
    elif mutation == "action":
        selected["requested_action_sha256"] = "0" * 64
    elif mutation == "capability":
        selected["capability"]["capability_id"] = "mutated-capability"
    elif mutation == "actor":
        transaction["actor"]["principal_id"] = "mutated-actor"
    elif mutation == "task":
        transaction["task_binding"]["task_id"] = "mutated-task"
    elif mutation == "bindings":
        transaction["bindings"]["context_sha256"] = "0" * 64
    elif mutation == "budget":
        transaction["budget"]["max_calls"] = request["budget"]["max_calls"] + 1


class GrantRequestSetContractTest(unittest.TestCase):
    def setUp(self) -> None:
        self.value = contract.load_golden(ROOT)

    def test_physical_identity_and_entry_pins_are_exact(self) -> None:
        raw = (ROOT / FIXTURE_PATH).read_bytes()
        self.assertFalse(raw.endswith(b"\n"))
        self.assertEqual(len(raw), 29_608)
        self.assertEqual(hashlib.sha256(raw).hexdigest(), GOLDEN_SHA256)
        self.assertEqual(self.value["request_set_sha256"], EXPECTED_SET_SHA256)
        actual = [item["proposal_bound_grant_request"]["request_sha256"]
                  for item in self.value["entries"]]
        self.assertEqual(actual, EXPECTED_REQUESTS)

    def test_round_trip_reseal_decode_and_deterministic_fixture(self) -> None:
        raw = contract.canonical_json(self.value)
        self.assertEqual(contract.decode_request_set(raw), self.value)
        self.assertEqual(contract.seal_request_set(_blank(self.value)), self.value)
        self.assertEqual(contract.golden_request_set(), self.value)

    def test_three_closed_roles_and_required_compensation_are_structural(self) -> None:
        rows = self.value["grant_relation_matrix"]
        self.assertEqual({row["request_role"] for row in rows},
                         {"primary", "verifier", "compensation"})
        primary = _role(self.value, "primary")
        self.assertEqual(primary["transaction"]["compensation"]["applicability"],
                         "required")
        self.assertEqual(_role(self.value, "verifier")["transaction"][
            "compensation"]["applicability"], "not_applicable")

    def test_authority_states_and_unresolved_approval_refs_are_explicit(self) -> None:
        fixed = {
            "authorization_decision": "none", "grant_issuance_state": "not_performed",
            "persistence": "none", "policy_evaluation_state": "not_evaluated",
            "scope_evaluation_state": "not_evaluated",
            "separation_of_duty_evaluation_state": "not_evaluated",
        }
        self.assertTrue(all(self.value[field] == expected for field, expected in fixed.items()))
        self.assertTrue(all(self.value["attestations"][field] is False
                            for field in ATTESTATION_FIELDS))
        self.assertTrue(all(item["proposal_bound_grant_request"]["approval_refs"]
                            for item in self.value["entries"]))

    def test_every_root_state_and_attestation_promotion_fails_closed(self) -> None:
        fixed = {
            "api_version": "forgeos.aadm.grant-request-set/v1",
            "approval_authentication_state": "not_evaluated",
            "authorization_decision": "none", "budget_evaluation_state": "not_evaluated",
            "canonicalization": "forgeos.canonical-json/v1",
            "final_risk_evaluation_state": "not_evaluated",
            "grant_authentication_state": "not_evaluated",
            "grant_issuance_state": "not_performed", "issuance_phase": "plan_finalization",
            "kind": "GrantRequestSet", "persistence": "none",
            "policy_evaluation_state": "not_evaluated",
            "proposal_binding_state": "structurally_bound_unauthenticated",
            "request_set_mode": "authority_neutral_proposal_bound_preissuance_aggregation_only",
            "requester_authentication_state": "not_evaluated",
            "scope_evaluation_state": "not_evaluated",
            "separation_of_duty_evaluation_state": "not_evaluated",
        }
        for field, expected in fixed.items():
            self.assertEqual(self.value[field], expected)
            candidate = _blank(self.value); candidate[field] = "drift"
            with self.subTest(field=field), self.assertRaises(contract.ContractError):
                contract.seal_request_set(candidate)
        for field in ATTESTATION_FIELDS:
            candidate = _blank(self.value); candidate["attestations"][field] = True
            with self.subTest(attestation=field), self.assertRaises(contract.ContractError):
                contract.seal_request_set(candidate)

    def test_entries_and_matrix_are_sorted_unique_and_total(self) -> None:
        candidate = _blank(self.value); candidate["entries"].reverse()
        with self.assertRaises(contract.ContractError):
            contract.seal_request_set(candidate)
        candidate = _blank(self.value); candidate["entries"][1] = candidate["entries"][0]
        with self.assertRaises(contract.ContractError):
            contract.seal_request_set(candidate)
        candidate = _blank(self.value); candidate["grant_relation_matrix"].reverse()
        with self.assertRaises(contract.ContractError):
            contract.seal_request_set(candidate)
        candidate = _blank(self.value); candidate["grant_relation_matrix"].pop()
        with self.assertRaises(contract.ContractError):
            contract.seal_request_set(candidate)

    def test_matrix_orphan_role_and_compensation_drift_fail_closed(self) -> None:
        mutations = [
            lambda rows: rows[0].__setitem__("primary_request_sha256", "0" * 64),
            lambda rows: rows[0].__setitem__("request_role", "primary"),
            lambda rows: rows[1].__setitem__("request_sha256", rows[0]["request_sha256"]),
        ]
        for mutate in mutations:
            candidate = _blank(self.value); mutate(candidate["grant_relation_matrix"])
            candidate["grant_relation_matrix"].sort(key=lambda row: (
                row["primary_request_sha256"], row["request_role"], row["request_sha256"]))
            with self.subTest(mutation=mutate), self.assertRaises(contract.ContractError):
                contract.seal_request_set(candidate)

    def test_entry_proposal_action_subject_and_cohort_drift_fail_closed(self) -> None:
        paths = [
            ("proposal_ref", "decision_transaction_sha256"),
            ("requested_action_sha256",), ("subject", "principal_id"),
            ("bindings", "context_sha256"), ("task_binding", "run_id"),
        ]
        for path in paths:
            candidate = _blank(self.value)
            request = candidate["entries"][0]["proposal_bound_grant_request"]
            target = request
            for part in path[:-1]:
                target = target[part]
            target[path[-1]] = "0" * 64 if "sha256" in path[-1] else "other-value"
            with self.subTest(path=path), self.assertRaises(contract.ContractError):
                contract.seal_request_set(candidate)

    def test_resealed_transaction_relations_are_load_bearing(self) -> None:
        cases = {
            "proposal": "proposal_ref differs", "action": "digests differ",
            "capability": "selected declarations differ",
            "actor": "selected declarations differ", "task": "selected declarations differ",
            "bindings": "common bindings differ", "budget": "budget exceeds",
        }
        for mutation, error in cases.items():
            candidate = _blank(self.value)
            entry = _role(candidate, "primary")
            request = entry["proposal_bound_grant_request"]
            transaction = _blank_transaction(entry["transaction"])
            _mutate_transaction(transaction, mutation, request)
            entry["transaction"] = seal_decision_transaction(transaction)
            if mutation != "proposal":
                _bind_request_to_transaction(entry)
            with self.subTest(mutation=mutation), self.assertRaisesRegex(
                    contract.ContractError, error):
                contract.seal_request_set(candidate)

    def test_resealed_request_action_scope_and_usage_relations_fail_closed(self) -> None:
        candidate = _blank(self.value)
        entry = _role(candidate, "primary")
        _bind_request_to_transaction(entry, requested_action_sha256="0" * 64)
        with self.assertRaisesRegex(contract.ContractError, "digests differ"):
            contract.seal_request_set(candidate)
        candidate = _blank(self.value); entry = _role(candidate, "primary")
        request = copy.deepcopy(entry["proposal_bound_grant_request"])
        request["request_id"] = request["request_sha256"] = ""
        request["scope"]["allow"][0]["resources"][0]["path"] = "docs/OTHER.md"
        entry["proposal_bound_grant_request"] = seal_request(request)
        with self.assertRaisesRegex(contract.ContractError, "outside request scope"):
            contract.seal_request_set(candidate)
        candidate = _blank(self.value); entry = _role(candidate, "primary")
        _rebind_action(entry, "path", "docs/OTHER.md")
        with self.assertRaisesRegex(contract.ContractError, "outside request scope"):
            contract.seal_request_set(candidate)
        candidate = _blank(self.value); entry = _role(candidate, "primary")
        _rebind_action(entry, "output_bytes", 8_193)
        with self.assertRaisesRegex(contract.ContractError, "usage exceeds"):
            contract.seal_request_set(candidate)

    def test_aggregate_budget_and_verifier_timeout_fail_closed(self) -> None:
        candidate = _blank(self.value); candidate["aggregate_budget"]["max_calls"] -= 1
        with self.assertRaises(contract.ContractError):
            contract.seal_request_set(candidate)
        maximum = {field: 0 for field in BUDGET_FIELDS}; maximum["max_calls"] = 2**63 - 1
        one = {field: 0 for field in BUDGET_FIELDS}; one["max_calls"] = 1
        synthetic = [{"proposal_bound_grant_request": {"budget": maximum}},
                     {"proposal_bound_grant_request": {"budget": one}}]
        with self.assertRaisesRegex(contract.ContractError, "signed int64"):
            _aggregate(synthetic)

    def test_verifier_action_request_and_transaction_timeouts_each_fail(self) -> None:
        primary, verifier = _role(self.value, "primary"), _role(self.value, "verifier")
        paths = (("requested_action", "usage"),
                 ("proposal_bound_grant_request", "budget"), ("transaction", "budget"))
        for first, second in paths:
            support = copy.deepcopy(verifier)
            support[first][second]["timeout_ms"] = 2_001
            with self.subTest(path=(first, second)), self.assertRaisesRegex(
                    contract.ContractError, "timeout exceeds"):
                _verifier_relation(primary, support)

    def test_compensation_presence_capability_and_action_relations_fail_closed(self) -> None:
        rows = [row for row in self.value["grant_relation_matrix"]
                if row["request_role"] != "compensation"]
        entries = {item["proposal_bound_grant_request"]["request_sha256"]: item
                   for item in self.value["entries"]}
        primary_sha = next(row["request_sha256"] for row in rows
                           if row["request_role"] == "primary")
        with self.assertRaisesRegex(contract.ContractError, "exactly follow"):
            _validate_group(primary_sha, rows, entries)
        candidate = _blank(self.value); entry = _role(candidate, "primary")
        old = entry["proposal_bound_grant_request"]["request_sha256"]
        transaction = _blank_transaction(entry["transaction"])
        transaction["compensation"] = {"applicability": "not_applicable",
                                       "capability": None, "requested_action_sha256": None}
        entry["transaction"] = seal_decision_transaction(transaction)
        _bind_request_to_transaction(entry); _relink_request(candidate, old, entry)
        with self.assertRaisesRegex(contract.ContractError, "exactly follow"):
            contract.seal_request_set(candidate)
        candidate = _blank(self.value); entry = _role(candidate, "compensation")
        old = entry["proposal_bound_grant_request"]["request_sha256"]
        transaction = _blank_transaction(entry["transaction"])
        _selected(transaction)["capability"]["capability_id"] = "mutated-compensation"
        entry["transaction"] = seal_decision_transaction(transaction)
        _bind_request_to_transaction(
            entry, capability=copy.deepcopy(_selected(entry["transaction"])["capability"]))
        _relink_request(candidate, old, entry)
        with self.assertRaisesRegex(contract.ContractError, "compensation capability differs"):
            contract.seal_request_set(candidate)
        candidate = _blank(self.value); entry = _role(candidate, "compensation")
        old = entry["proposal_bound_grant_request"]["request_sha256"]
        _rebind_action(entry, "output_bytes", 1_025); _relink_request(candidate, old, entry)
        with self.assertRaisesRegex(contract.ContractError, "compensation action differs"):
            contract.seal_request_set(candidate)

    def test_duplicate_transaction_and_request_idempotency_fail_after_reseal(self) -> None:
        candidate = _blank(self.value)
        entry, primary = _role(candidate, "verifier"), _role(candidate, "primary")
        old = entry["proposal_bound_grant_request"]["request_sha256"]
        transaction = _blank_transaction(entry["transaction"])
        transaction["idempotency_key"] = primary["transaction"]["idempotency_key"]
        entry["transaction"] = seal_decision_transaction(transaction)
        _bind_request_to_transaction(entry); _relink_request(candidate, old, entry)
        with self.assertRaisesRegex(contract.ContractError, "transaction idempotency_key"):
            contract.seal_request_set(candidate)
        candidate = _blank(self.value)
        entry, primary = _role(candidate, "compensation"), _role(candidate, "primary")
        old = entry["proposal_bound_grant_request"]["request_sha256"]
        request = copy.deepcopy(entry["proposal_bound_grant_request"])
        request["request_id"] = request["request_sha256"] = ""
        request["idempotency_key"] = primary["proposal_bound_grant_request"][
            "idempotency_key"]
        entry["proposal_bound_grant_request"] = seal_request(request)
        _relink_request(candidate, old, entry)
        with self.assertRaisesRegex(contract.ContractError, "request idempotency_key"):
            contract.seal_request_set(candidate)

    def test_exact_fields_forbid_grants_receipts_signatures_and_runtime(self) -> None:
        for field in ("capability_grants", "grant_issuance_receipt", "kernel_signature",
                      "authorization_receipt", "runtime_route", "pdp_result"):
            candidate = _blank(self.value); candidate[field] = None
            self.assertNotEqual(set(candidate), SET_FIELDS)
            with self.subTest(field=field), self.assertRaises(contract.ContractError):
                contract.seal_request_set(candidate)

    def test_caller_input_isolation_and_cycle_alias_rejection(self) -> None:
        candidate = _blank(self.value)
        sealed = contract.seal_request_set(candidate)
        candidate["entries"][0]["requested_action"]["usage"]["output_bytes"] = 1
        self.assertEqual(sealed, self.value)
        cycle: list[object] = []; cycle.append(cycle)
        alias: dict[str, object] = {}; aliased = [alias, alias]
        for value in (cycle, aliased):
            with self.subTest(kind=type(value).__name__), self.assertRaises(
                    contract.ContractError):
                contract.canonical_json(value)


class CodecSchemaAndCheckerTest(unittest.TestCase):
    def test_default_limit_and_depth_width_array_string_node_bounds(self) -> None:
        default = inspect.signature(contract.canonical_json).parameters["maximum"].default
        self.assertEqual(default, MAX_SET_BYTES)
        bad = [
            b"[" + b",".join([b"null"] * 257) + b"]",
            b"{" + b",".join(f'"a{i}":null'.encode() for i in range(65)) + b"}",
            b'"' + b"x" * 16_385 + b'"', b"[" * 21 + b"null" + b"]" * 21,
        ]
        for raw in bad:
            with self.subTest(size=len(raw)), self.assertRaises(contract.ContractError):
                decode_canonical_json(raw, 1_000_000)
        tree: object = {}
        for _ in range(3):
            tree = [copy.deepcopy(tree) for _ in range(101)]
        with self.assertRaisesRegex(contract.ContractError, "aggregate nodes"):
            contract.canonical_json(tree)

    def test_duplicate_float_overflow_noncanonical_utf8_and_newline_fail(self) -> None:
        bad = [b'{"a":1,"a":1}', b'{"a":1.0}', b'{"a":9223372036854775808}',
               b' {}', b'{}\n', b'{"b":1,"a":2}', b'{"a":"\xff"}']
        for raw in bad:
            with self.subTest(raw=raw), self.assertRaises(contract.ContractError):
                contract.decode_request_set(raw)

    def test_checker_normal_and_source_only_accept_exact_golden(self) -> None:
        for isolated in (False, True):
            command = [sys.executable]
            if isolated:
                command.append("-S")
            command += ["-B", "harness/grant_request_set_contract_check.py", "--golden", "."]
            run = subprocess.run(command, cwd=ROOT, text=True, capture_output=True, check=False)
            self.assertEqual(run.returncode, 0, run.stderr)
            self.assertEqual(run.stdout.strip(), SUCCESS_MARKER)

    @unittest.skipIf(Draft202012Validator is None or Registry is None,
                     "jsonschema/referencing unavailable in source-only Python")
    def test_complete_schema_registry_validates_golden(self) -> None:
        names = ["grant-request-set-v1.schema.json",
                 "proposal-bound-grant-request-v1.schema.json",
                 "kernel-decision-reference-core-v1.schema.json",
                 "kernel-operational-reference-core-v1.schema.json",
                 "capability-grant-v1.schema.json",
                 "authorized-transaction-spec-unsigned-projection-v1.schema.json",
                 "approval-record-v1.schema.json"]
        registry = Registry()
        documents = {}
        for name in names:
            value = json.loads((ROOT / "docs/contracts" / name).read_text())
            documents[name] = value
            registry = registry.with_resource(value["$id"], Resource.from_contents(value))
        validator = Draft202012Validator(documents[names[0]], registry=registry)
        self.assertEqual([], list(validator.iter_errors(self.value_or_load())))

    def value_or_load(self) -> dict:
        return contract.load_golden(ROOT)

    def test_file_mode_rejects_newline_and_reports_without_traceback(self) -> None:
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "bad.json"
            path.write_bytes((ROOT / FIXTURE_PATH).read_bytes() + b"\n")
            run = subprocess.run(
                [sys.executable, "-B", "harness/grant_request_set_contract_check.py",
                 "--file", str(path)], cwd=ROOT, text=True, capture_output=True, check=False)
            self.assertEqual(run.returncode, 2)
            self.assertNotIn("Traceback", run.stderr)


if __name__ == "__main__":
    unittest.main()
