"""Focused ADR-0132 unsigned ATS structural projection tests."""

from __future__ import annotations

import copy
import hashlib
import json
import unittest
from pathlib import Path

import authorized_transaction_spec_contract as contract
try:
    from jsonschema import Draft202012Validator
    from referencing import Registry, Resource
except ModuleNotFoundError:
    Draft202012Validator = Registry = Resource = None
from approval_record_contract.canonical import canonical_json as approval_json
from approval_record_contract.record import approval_ref, seal_record
from capability_grant_contract.canonical import digest as grant_digest
from capability_grant_contract.constants import ACTION_DOMAIN
from capability_grant_contract.grant import grant_sha256, validate_grant
from kernel_decision_contract.transaction import seal_decision_transaction

from authorized_transaction_spec_contract.constants import (
    ATTESTATION_FIELDS, FIXTURE_PATH, MAX_CLOSURE_BYTES, MAX_PROJECTION_BYTES,
    MAX_REQUESTED_ACTION_BYTES, PROJECTED_TRANSACTION_FIELDS,
)
from authorized_transaction_spec_contract.codec import (
    canonical_json as bounded_canonical_json, decode_canonical_json, measure_json,
)
from authorized_transaction_spec_contract.fixture import (
    GOLDEN_SHA256, fixture_approval_record, fixture_grant, fixture_requested_action,
    fixture_transaction, golden_bytes,
)
from authorized_transaction_spec_contract.projection import (
    _seal_unsigned_projection_local,
)

ROOT = Path(__file__).resolve().parents[1]
EXPECTED_CLOSURE_SHA256 = "526567860a2cf8880c3dfd97e6f1c0b38e952b0ddd9dd9e6831f6f8d24cc4f49"
EXPECTED_SPEC_SHA256 = "8977b1faecc1f80428ec30ca7e540c2fc11965fa4a486a73fc679412905499ac"


def _reseal_transaction(value: dict) -> dict:
    candidate = copy.deepcopy(value)
    candidate["decision_transaction_id"] = ""
    candidate["decision_transaction_sha256"] = ""
    return seal_decision_transaction(candidate)


def _reseal_grant(value: dict) -> dict:
    candidate = copy.deepcopy(value)
    candidate["grant_id"] = ""
    candidate["grant_sha256"] = ""
    digest = grant_sha256(candidate)
    candidate["grant_id"] = f"capability-grant-{digest}"
    candidate["grant_sha256"] = digest
    return validate_grant(candidate)


def _second_approval() -> dict:
    candidate = copy.deepcopy(fixture_approval_record())
    candidate["approval_id"] = ""
    candidate["approval_sha256"] = ""
    candidate["approver"]["principal_id"] = "fixture-read-approver-two"
    source = candidate["authority_proof"]["authority_source"]
    source["principal_id"] = "fixture-read-approver-two"
    candidate["decision_basis"]["rationale_sha256"] = "a" * 64
    return seal_record(candidate)


def _two_approval_inputs() -> tuple[dict, dict, list[dict]]:
    action = fixture_requested_action()
    transaction = fixture_transaction(action)
    records = [fixture_approval_record(), _second_approval()]
    records.sort(key=lambda item: approval_json(approval_ref(item)))
    grant = fixture_grant(records[0])
    grant["approval_refs"] = [approval_ref(item) for item in records]
    return transaction, _reseal_grant(grant), records


def _two_mib_boundary(extra_bytes: int = 0) -> list[str]:
    full = "x" * 16_384
    return [full] * 127 + ["x" * (15_999 + extra_bytes)]


def _forty_mib_boundary(extra_bytes: int = 0) -> list[list[str]]:
    full = "x" * 16_384
    full_chunk = [full] * 256
    tail_chunk = [full] * 255 + ["x" * (8_683 + extra_bytes)]
    return [full_chunk] * 9 + [tail_chunk]


class GoldenAndIdentityTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls) -> None:
        cls.closure = contract.load_golden(ROOT)

    def test_physical_golden_and_semantic_digests_are_pinned(self) -> None:
        raw = (ROOT / FIXTURE_PATH).read_bytes()
        self.assertEqual(hashlib.sha256(raw).hexdigest(), GOLDEN_SHA256)
        self.assertEqual(raw, golden_bytes())
        self.assertEqual(raw.count(b"\n"), 1)
        self.assertEqual(self.closure["closure_sha256"], EXPECTED_CLOSURE_SHA256)
        self.assertEqual(self.closure["unsigned_spec"]["spec_sha256"],
                         EXPECTED_SPEC_SHA256)

    def test_derive_decode_and_reseal_are_exact(self) -> None:
        source = self.closure
        derived = contract.derive_projection_closure(
            source["transaction"], source["capability_grant"],
            source["requested_action"], source["approval_records"])
        self.assertEqual(derived, source)
        raw = contract.canonical_json(source)
        self.assertEqual(contract.decode_projection_closure(raw), source)
        blank = copy.deepcopy(source)
        blank["closure_id"] = blank["closure_sha256"] = ""
        self.assertEqual(contract.seal_projection_closure(blank), source)

    def test_public_projection_apis_require_exact_sources(self) -> None:
        source = self.closure
        spec = source["unsigned_spec"]
        inputs = (source["transaction"], source["capability_grant"],
                  source["approval_records"])
        self.assertEqual(contract.validate_unsigned_projection(spec, *inputs), spec)
        raw = contract.canonical_json(spec)
        self.assertEqual(contract.decode_unsigned_projection(raw, *inputs), spec)
        blank = copy.deepcopy(spec)
        blank["spec_sha256"] = ""
        self.assertEqual(contract.seal_unsigned_projection(blank, *inputs), spec)
        self.assertEqual(contract.unsigned_projection_digest(spec), EXPECTED_SPEC_SHA256)

    def test_missing_proposal_binding_and_authority_are_explicit(self) -> None:
        spec = self.closure["unsigned_spec"]
        self.assertEqual(spec["authorization_decision"], "none")
        self.assertEqual(spec["proposal_authority_binding_state"],
                         "unavailable_in_upstream_v1")
        self.assertNotEqual(self.closure["capability_grant"]["bindings"][
            "grant_request_sha256"], spec["proposal_sha256"])
        self.assertIsNone(spec["authorization_receipt_id"])
        self.assertIsNone(spec["grant_issuance_receipt_id"])
        self.assertIsNone(spec["kernel_signature"])
        self.assertTrue(all(spec["attestations"][name] is False
                            for name in ATTESTATION_FIELDS))

    def test_derivation_is_isolated_from_caller_mutation(self) -> None:
        source = copy.deepcopy(self.closure)
        derived = contract.derive_projection_closure(
            source["transaction"], source["capability_grant"],
            source["requested_action"], source["approval_records"])
        source["transaction"]["actor"]["principal_id"] = "mutated"
        source["approval_records"][0]["decision"] = "reject"
        self.assertEqual(derived, self.closure)


class ProjectionFailClosedTest(unittest.TestCase):
    def setUp(self) -> None:
        self.closure = contract.load_golden(ROOT)
        self.spec = self.closure["unsigned_spec"]

    def _reject_spec(self, mutate) -> None:
        candidate = copy.deepcopy(self.spec)
        mutate(candidate)
        with self.assertRaises(contract.ContractError):
            contract.validate_unsigned_projection(
                candidate, self.closure["transaction"],
                self.closure["capability_grant"], self.closure["approval_records"])

    def test_reserved_authority_fields_cannot_be_promoted(self) -> None:
        mutations = [
            lambda item: item.__setitem__("authorization_decision", "allow"),
            lambda item: item.__setitem__("authorization_receipt_id", "receipt-1"),
            lambda item: item.__setitem__("grant_issuance_receipt_id", "receipt-2"),
            lambda item: item.__setitem__("kernel_signature", {}),
            lambda item: item["approval_policy"].__setitem__("policy_state", "satisfied"),
            lambda item: item["approval_policy"].__setitem__("required_threshold", 1),
            lambda item: item["approval_policy"].__setitem__(
                "separation_of_duties_proof", "proof"),
            lambda item: item["attestations"].__setitem__(
                "authorization_attestation", True),
        ]
        for mutate in mutations:
            with self.subTest(mutate=mutate):
                self._reject_spec(mutate)

    def test_unknown_missing_and_digest_drift_are_rejected(self) -> None:
        self._reject_spec(lambda item: item.__setitem__("unknown", False))
        self._reject_spec(lambda item: item.pop("accountable_owner"))
        self._reject_spec(lambda item: item.__setitem__("spec_sha256", "0" * 64))

    def test_required_compensation_fails_closed(self) -> None:
        def mutate(item):
            item["compensation"] = {
                "applicability": "required", "capability": item["options"][0]["capability"],
                "requested_action_sha256": item["options"][0]["requested_action_sha256"],
            }
        self._reject_spec(mutate)

    def test_every_projected_transaction_field_is_digest_bound(self) -> None:
        for field in PROJECTED_TRANSACTION_FIELDS:
            candidate = copy.deepcopy(self.spec)
            candidate[field] = None
            with self.subTest(field=field):
                with self.assertRaises(contract.ContractError):
                    contract.validate_unsigned_projection(
                        candidate, self.closure["transaction"],
                        self.closure["capability_grant"],
                        self.closure["approval_records"])


class CrossContractRelationTest(unittest.TestCase):
    def setUp(self) -> None:
        self.source = contract.load_golden(ROOT)

    def _derive(self, transaction=None, grant=None, action=None, approvals=None):
        return contract.derive_projection_closure(
            transaction or self.source["transaction"],
            grant or self.source["capability_grant"],
            action or self.source["requested_action"],
            approvals if approvals is not None else self.source["approval_records"],
        )

    def test_actor_task_capability_and_common_binding_drift(self) -> None:
        mutations = [
            ("actor", lambda grant: grant["subject"].__setitem__("principal_id", "other")),
            ("task", lambda grant: grant["task_binding"].__setitem__("task_id", "other")),
            ("capability", lambda grant: grant["capability"].__setitem__(
                "capability_id", "other-capability")),
            ("binding", lambda grant: grant["bindings"].__setitem__(
                "context_sha256", "e" * 64)),
        ]
        for label, mutate in mutations:
            grant = copy.deepcopy(self.source["capability_grant"])
            mutate(grant)
            grant = _reseal_grant(grant)
            with self.subTest(label=label):
                with self.assertRaises(contract.ContractError):
                    self._derive(grant=grant)

    def test_transaction_and_action_dual_budget_relations(self) -> None:
        transaction = copy.deepcopy(self.source["transaction"])
        transaction["budget"]["max_calls"] = 5
        with self.assertRaises(contract.ContractError):
            self._derive(transaction=_reseal_transaction(transaction))

        action = copy.deepcopy(self.source["requested_action"])
        action["usage"]["call_count"] = 3
        transaction = copy.deepcopy(self.source["transaction"])
        transaction["options"][0]["requested_action_sha256"] = grant_digest(
            ACTION_DOMAIN, action)
        with self.assertRaises(contract.ContractError):
            self._derive(transaction=_reseal_transaction(transaction), action=action)

    def test_action_digest_effect_and_scope_drift(self) -> None:
        action = copy.deepcopy(self.source["requested_action"])
        action["resources"][0]["path"] = "docs/other.md"
        with self.assertRaises(contract.ContractError):
            self._derive(action=action)
        transaction = copy.deepcopy(self.source["transaction"])
        transaction["options"][0]["requested_action_sha256"] = grant_digest(
            ACTION_DOMAIN, action)
        with self.assertRaises(contract.ContractError):
            self._derive(transaction=_reseal_transaction(transaction), action=action)

        grant = copy.deepcopy(self.source["capability_grant"])
        grant["scope"]["deny"] = [copy.deepcopy(
            self.source["requested_action"]["resources"][0])]
        with self.assertRaises(contract.ContractError):
            self._derive(grant=_reseal_grant(grant))

    def test_approval_records_must_resolve_refs_exactly_and_in_order(self) -> None:
        with self.assertRaises(contract.ContractError):
            self._derive(approvals=[])
        duplicate = self.source["approval_records"] * 2
        with self.assertRaises(contract.ContractError):
            self._derive(approvals=duplicate)
        transaction, grant, records = _two_approval_inputs()
        accepted = contract.derive_projection_closure(
            transaction, grant, fixture_requested_action(), records)
        self.assertEqual(len(accepted["approval_records"]), 2)
        with self.assertRaises(contract.ContractError):
            contract.derive_projection_closure(
                transaction, grant, fixture_requested_action(), list(reversed(records)))

    def test_approval_decision_and_revocation_remain_unevaluated(self) -> None:
        approval = copy.deepcopy(self.source["approval_records"][0])
        approval["approval_id"] = approval["approval_sha256"] = ""
        approval["decision"] = "reject"
        approval["validity"]["revoked_at_unix_ms"] = 1_795_000_001_000
        approval = seal_record(approval)
        grant = copy.deepcopy(self.source["capability_grant"])
        grant["approval_refs"] = [approval_ref(approval)]
        result = self._derive(grant=_reseal_grant(grant), approvals=[approval])
        self.assertEqual(result["unsigned_spec"]["approval_policy"]["policy_state"],
                         "not_evaluated")

    def test_projection_reassembly_rejects_semantic_drift_after_reseal(self) -> None:
        candidate = copy.deepcopy(self.source)
        spec = copy.deepcopy(candidate["unsigned_spec"])
        spec["capability_grant_ref"]["authority_domain"] = "different.authority"
        spec["spec_sha256"] = ""
        attacker_spec = _seal_unsigned_projection_local(spec)
        self.assertEqual(contract.unsigned_projection_digest(attacker_spec),
                         attacker_spec["spec_sha256"])
        with self.assertRaises(contract.ContractError):
            contract.validate_unsigned_projection(
                attacker_spec, self.source["transaction"],
                self.source["capability_grant"], self.source["approval_records"])
        candidate["unsigned_spec"] = attacker_spec
        candidate["closure_id"] = candidate["closure_sha256"] = ""
        with self.assertRaises(contract.ContractError):
            contract.seal_projection_closure(candidate)


class CodecAndSchemaTest(unittest.TestCase):
    def test_noncanonical_duplicate_float_and_overflow_inputs_fail(self) -> None:
        bad = [
            b'{"a":1,"a":1}', b'{"a":1.0}', b'{"a":9223372036854775808}',
            b' {}', b'{}\n', b'{"b":1,"a":2}',
        ]
        for raw in bad:
            with self.subTest(raw=raw):
                with self.assertRaises(contract.ContractError):
                    contract.decode_projection_closure(raw)

    def test_strict_depth_width_array_and_string_bounds(self) -> None:
        depth_eighteen = None
        for _ in range(17):
            depth_eighteen = {"a": depth_eighteen}
        measure_json(depth_eighteen, 1_000_000)
        with self.assertRaises(contract.ContractError):
            measure_json({"a": depth_eighteen}, 1_000_000)
        with self.assertRaises(contract.ContractError):
            measure_json({f"a{index}": None for index in range(65)}, 1_000_000)
        with self.assertRaises(contract.ContractError):
            measure_json([None] * 257, 1_000_000)
        with self.assertRaises(contract.ContractError):
            measure_json("x" * 16_385, 1_000_000)

    def test_hostile_unicode_and_invalid_utf8_fail(self) -> None:
        with self.assertRaises(contract.ContractError):
            measure_json({"a": "unsafe\u202e"}, 1_000_000)
        with self.assertRaises(contract.ContractError):
            decode_canonical_json(b'{"a":"\xff"}', 1_000_000)

    def test_projection_action_and_closure_byte_n_and_n_plus_one(self) -> None:
        two_mib = _two_mib_boundary()
        self.assertEqual(
            len(bounded_canonical_json(two_mib, MAX_PROJECTION_BYTES)),
            MAX_PROJECTION_BYTES)
        self.assertEqual(
            len(bounded_canonical_json(two_mib, MAX_REQUESTED_ACTION_BYTES)),
            MAX_REQUESTED_ACTION_BYTES)
        with self.assertRaises(contract.ContractError):
            bounded_canonical_json(_two_mib_boundary(1), MAX_PROJECTION_BYTES)
        with self.assertRaises(contract.ContractError):
            bounded_canonical_json(_two_mib_boundary(1), MAX_REQUESTED_ACTION_BYTES)

        forty_mib = _forty_mib_boundary()
        encoded = bounded_canonical_json(forty_mib, MAX_CLOSURE_BYTES)
        self.assertEqual(len(encoded), MAX_CLOSURE_BYTES)
        del encoded
        with self.assertRaises(contract.ContractError):
            bounded_canonical_json(_forty_mib_boundary(1), MAX_CLOSURE_BYTES)

    def test_schema_freezes_two_object_non_authority_wire(self) -> None:
        path = (ROOT / "docs/contracts" /
                "authorized-transaction-spec-unsigned-projection-v1.schema.json")
        schema = json.loads(path.read_text(encoding="utf-8"))
        semantics = schema["x-forgeos-authority-semantics"]
        self.assertEqual(schema["$ref"], "#/$defs/closure")
        self.assertEqual(semantics["authorization_decision"], "none")
        self.assertEqual(semantics["proposal_authority_binding_state"],
                         "unavailable_in_upstream_v1")
        self.assertIsNone(semantics["kernel_signature"])
        self.assertIs(semantics["all_twenty_two_attestations"], False)

    @unittest.skipUnless(
        Draft202012Validator is not None,
        "jsonschema/referencing are unavailable in source-only Python",
    )
    def test_schema_registry_validates_the_exact_golden(self) -> None:
        contract_root = ROOT / "docs/contracts"
        names = [
            "authorized-transaction-spec-unsigned-projection-v1.schema.json",
            "approval-record-v1.schema.json", "capability-grant-v1.schema.json",
            "kernel-decision-reference-core-v1.schema.json",
            "kernel-operational-reference-core-v1.schema.json",
        ]
        schemas = [json.loads((contract_root / name).read_text(encoding="utf-8"))
                   for name in names]
        registry = Registry()
        for schema in schemas:
            registry = registry.with_resource(
                schema["$id"], Resource.from_contents(schema))
        Draft202012Validator.check_schema(schemas[0])
        validator = Draft202012Validator(schemas[0], registry=registry)
        golden = json.loads((ROOT / FIXTURE_PATH).read_text(encoding="utf-8"))
        self.assertEqual(list(validator.iter_errors(golden)), [])


if __name__ == "__main__":
    unittest.main()
