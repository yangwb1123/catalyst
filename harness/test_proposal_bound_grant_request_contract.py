"""Focused adversarial tests for proposal-bound GrantRequest v1."""

from __future__ import annotations

import copy
import hashlib
import inspect
import json
import subprocess
import sys
import unittest
from pathlib import Path

import proposal_bound_grant_request_contract as contract
from approval_record_contract.record import approval_ref, seal_record
from authorized_transaction_spec_contract import derive_projection_closure
from capability_grant_contract.grant import grant_sha256, validate_grant
try:
    from jsonschema import Draft202012Validator
    from referencing import Registry, Resource
except ModuleNotFoundError:
    Draft202012Validator = Registry = Resource = None

from proposal_bound_grant_request_contract.codec import (
    bounded_deepcopy, decode_canonical_json, measure_json,
)
from proposal_bound_grant_request_contract.constants import (
    ATTESTATION_FIELDS, FIXTURE_PATH, MAX_CLOSURE_BYTES, SUCCESS_MARKER,
)
from proposal_bound_grant_request_contract.fixture import GOLDEN_SHA256

ROOT = Path(__file__).resolve().parents[1]
EXPECTED_REQUEST_SHA256 = "d296fce4a48d648215a24abee45bfb7a04d73f509a0825ff8a9083d7de1278ac"
EXPECTED_CLOSURE_SHA256 = "367427204e6198ac9b47900432055d85cfe2b0a9820420f140a88ae3c9d90b14"
EXPECTED_GRANT_ENVELOPE = "3b7ecf4c87697400a860a61595e9404fdfa487b61ad1843155b39468615c67f9"
EXPECTED_APPROVAL_ENVELOPE = "3e302cddb2bbf27b16a6f7aa26f6bd5579d4e71ddde7aac1afa9b1f2b240e721"


def _reseal_grant(value: dict) -> dict:
    grant = copy.deepcopy(value)
    grant["grant_id"], grant["grant_sha256"] = "", ""
    digest = grant_sha256(grant)
    grant["grant_id"] = f"capability-grant-{digest}"
    grant["grant_sha256"] = digest
    return validate_grant(grant)


def _rebuild_ats(ats: dict, *, grant: dict | None = None,
                 approvals: list[dict] | None = None) -> dict:
    return derive_projection_closure(
        ats["transaction"], grant or ats["capability_grant"],
        ats["requested_action"], approvals or ats["approval_records"])


class ProposalBoundGrantRequestContractTest(unittest.TestCase):
    def setUp(self) -> None:
        self.closure = contract.load_golden(ROOT)
        self.ats = self.closure["ats_projection_closure"]
        self.request = self.closure["proposal_bound_grant_request"]

    def test_exact_physical_and_domain_separated_pins(self) -> None:
        raw = (ROOT / FIXTURE_PATH).read_bytes()
        self.assertEqual(hashlib.sha256(raw).hexdigest(), GOLDEN_SHA256)
        self.assertEqual(self.request["request_sha256"], EXPECTED_REQUEST_SHA256)
        self.assertEqual(self.closure["closure_sha256"], EXPECTED_CLOSURE_SHA256)
        self.assertEqual(self.closure["grant_envelope_sha256"], EXPECTED_GRANT_ENVELOPE)
        self.assertEqual(self.closure["approval_envelope_sha256s"],
                         [EXPECTED_APPROVAL_ENVELOPE])

    def test_round_trip_reseal_and_decode_are_exact(self) -> None:
        raw = contract.canonical_json(self.closure, MAX_CLOSURE_BYTES)
        self.assertEqual(contract.decode_closure(raw), self.closure)
        candidate = copy.deepcopy(self.closure)
        candidate["closure_id"] = candidate["closure_sha256"] = ""
        self.assertEqual(contract.seal_closure(candidate), self.closure)
        request = copy.deepcopy(self.request)
        request["request_id"] = request["request_sha256"] = ""
        self.assertEqual(contract.seal_request(request), self.request)

    def test_request_explicitly_binds_proposal_and_grant_slot(self) -> None:
        transaction = self.ats["transaction"]
        self.assertEqual(self.request["proposal_ref"], {
            "decision_transaction_id": transaction["decision_transaction_id"],
            "decision_transaction_sha256": transaction["decision_transaction_sha256"],
        })
        self.assertEqual(self.ats["capability_grant"]["bindings"][
            "grant_request_sha256"], self.request["request_sha256"])
        self.assertEqual(self.request["proposal_binding_state"],
                         "structurally_bound_unauthenticated")

    def test_authority_promotion_is_explicitly_absent(self) -> None:
        for field in ("requester_authentication_state", "grant_authentication_state",
                      "approval_authentication_state"):
            self.assertEqual(self.request[field], "not_evaluated")
        self.assertEqual(self.request["authorization_decision"], "none")
        self.assertTrue(all(self.request["attestations"][name] is False
                            for name in ATTESTATION_FIELDS))
        self.assertEqual(self.closure["result"], SUCCESS_MARKER)

    def test_derivation_is_deterministic_and_isolated_from_mutation(self) -> None:
        derived = contract.derive_request(
            self.ats, requested_at_unix_ms=self.request["requested_at_unix_ms"],
            expires_at_unix_ms=self.request["expires_at_unix_ms"],
            requested_ttl_ms=self.request["requested_ttl_ms"],
            idempotency_key=self.request["idempotency_key"])
        self.assertEqual(derived, self.request)
        source = copy.deepcopy(self.ats)
        derived["subject"]["principal_id"] = "mutated"
        self.assertNotEqual(derived, self.request)
        self.assertEqual(source, self.ats)

    def test_every_projected_request_relation_fails_closed(self) -> None:
        mutations = [
            lambda item: item["proposal_ref"].update(
                decision_transaction_id=f"decision-transaction-{'0' * 64}",
                decision_transaction_sha256="0" * 64),
            lambda item: item.__setitem__("selected_option_id", "other-option"),
            lambda item: item.__setitem__("requested_action_sha256", "0" * 64),
            lambda item: item["subject"].__setitem__("principal_id", "other-subject"),
            lambda item: item["task_binding"].__setitem__("role", "other-role"),
            lambda item: item["capability"].__setitem__("capability_id", "other-capability"),
            lambda item: item["budget"].__setitem__("max_calls", 3),
            lambda item: item["bindings"].__setitem__("context_sha256", "0" * 64),
            lambda item: item.__setitem__("approval_refs", []),
            lambda item: item["separation_of_duty"]["requester"].__setitem__(
                "principal_id", "other-requester"),
            lambda item: item["scope"]["allow"][0]["resources"][0].__setitem__(
                "path", "docs/OTHER.md"),
            lambda item: item["usage_policy"].__setitem__("consumption_mode", "single_use"),
        ]
        for mutate in mutations:
            candidate = copy.deepcopy(self.request)
            candidate["request_id"] = candidate["request_sha256"] = ""
            mutate(candidate)
            changed = contract.seal_request(candidate)
            with self.subTest(mutation=mutate):
                with self.assertRaises(contract.ContractError):
                    contract.validate_request_relations(self.ats, changed)

    def test_reserved_authority_fields_and_attestations_reject(self) -> None:
        for field, value in (
            ("authorization_decision", "authorized"),
            ("proposal_binding_state", "authenticated"),
            ("grant_authentication_state", "authenticated"),
        ):
            candidate = copy.deepcopy(self.request)
            candidate["request_id"] = candidate["request_sha256"] = ""
            candidate[field] = value
            with self.subTest(field=field):
                with self.assertRaises(contract.ContractError):
                    contract.seal_request(candidate)
        for attestation in ATTESTATION_FIELDS:
            candidate = copy.deepcopy(self.request)
            candidate["request_id"] = candidate["request_sha256"] = ""
            candidate["attestations"][attestation] = True
            with self.subTest(attestation=attestation):
                with self.assertRaises(contract.ContractError):
                    contract.seal_request(candidate)
        candidate = copy.deepcopy(self.request)
        candidate["request_id"] = candidate["request_sha256"] = ""
        candidate["selected_option_id"] = "Bad Option"
        with self.assertRaises(contract.ContractError):
            contract.seal_request(candidate)

    def test_grant_must_bind_the_exact_request_digest(self) -> None:
        grant = copy.deepcopy(self.ats["capability_grant"])
        grant["bindings"]["grant_request_sha256"] = "0" * 64
        changed_ats = _rebuild_ats(self.ats, grant=_reseal_grant(grant))
        with self.assertRaises(contract.ContractError):
            contract.validate_request_relations(changed_ats, self.request)

    def test_approval_requires_the_exact_proposal_artifact_profile(self) -> None:
        approval = copy.deepcopy(self.ats["approval_records"][0])
        approval["approval_id"] = approval["approval_sha256"] = ""
        approval["bindings"]["artifacts"][0]["artifact_kind"] = "generic-artifact"
        approval = seal_record(approval)
        grant = copy.deepcopy(self.ats["capability_grant"])
        grant["approval_refs"] = [approval_ref(approval)]
        changed_ats = _rebuild_ats(
            self.ats, grant=_reseal_grant(grant), approvals=[approval])
        with self.assertRaises(contract.ContractError):
            contract.derive_request(
                changed_ats, requested_at_unix_ms=self.request["requested_at_unix_ms"],
                expires_at_unix_ms=self.request["expires_at_unix_ms"],
                requested_ttl_ms=self.request["requested_ttl_ms"],
                idempotency_key=self.request["idempotency_key"])

    def test_complete_grant_proof_bytes_are_envelope_bound(self) -> None:
        grant = copy.deepcopy(self.ats["capability_grant"])
        grant["authority_proof"]["proof_base64url"] = "b3RoZXItZ3JhbnQtcHJvb2Y"
        changed_ats = _rebuild_ats(self.ats, grant=validate_grant(grant))
        candidate = copy.deepcopy(self.closure)
        candidate["ats_projection_closure"] = changed_ats
        candidate["closure_id"] = candidate["closure_sha256"] = ""
        with self.assertRaises(contract.ContractError):
            contract.seal_closure(candidate)

    def test_complete_approval_proof_bytes_are_envelope_bound(self) -> None:
        for proof_field in ("authority_proof", "separation_of_duty"):
            approval = copy.deepcopy(self.ats["approval_records"][0])
            approval[proof_field]["proof_base64url"] = "b3RoZXItYXBwcm92YWwtcHJvb2Y"
            changed_ats = _rebuild_ats(self.ats, approvals=[approval])
            candidate = copy.deepcopy(self.closure)
            candidate["ats_projection_closure"] = changed_ats
            candidate["closure_id"] = candidate["closure_sha256"] = ""
            with self.subTest(proof_field=proof_field):
                with self.assertRaises(contract.ContractError):
                    contract.seal_closure(candidate)

    def test_approval_envelope_digest_cardinality_is_bounded(self) -> None:
        approvals = [self.ats["approval_records"][0]] * 33
        with self.assertRaises(contract.ContractError):
            contract.approval_envelope_digests(approvals)

    def test_grant_validity_cannot_exceed_requested_ttl(self) -> None:
        grant = copy.deepcopy(self.ats["capability_grant"])
        grant["validity"]["expires_at_unix_ms"] = 1_795_007_200_000
        changed_ats = _rebuild_ats(self.ats, grant=_reseal_grant(grant))
        with self.assertRaises(contract.ContractError):
            contract.validate_request_relations(changed_ats, self.request)
        grant = copy.deepcopy(self.ats["capability_grant"])
        issued = grant["validity"]["issued_at_unix_ms"]
        grant["validity"]["not_before_unix_ms"] = issued + 7_200_000
        grant["validity"]["expires_at_unix_ms"] = issued + 10_800_000
        changed_ats = _rebuild_ats(self.ats, grant=_reseal_grant(grant))
        with self.assertRaises(contract.ContractError):
            contract.validate_request_relations(changed_ats, self.request)


class CodecSchemaAndCheckerTest(unittest.TestCase):
    def test_public_canonical_default_and_preparse_bounds_are_proposal_local(self) -> None:
        default = inspect.signature(contract.canonical_json).parameters["maximum"].default
        self.assertEqual(default, MAX_CLOSURE_BYTES)
        overwide_object = b"{" + b",".join(
            f'"a{index}":null'.encode() for index in range(65)) + b"}"
        invalid = (
            b"[" + b",".join([b"null"] * 257) + b"]",
            overwide_object,
            b'"' + b"x" * 16_385 + b'"',
            b"[" * 19 + b"null" + b"]" * 19,
        )
        for raw in invalid:
            with self.subTest(size=len(raw)):
                with self.assertRaises(contract.ContractError):
                    decode_canonical_json(raw, 1_000_000)
        leaf = b"{}"
        for _ in range(3):
            leaf = b"[" + b",".join([leaf] * 101) + b"]"
        with self.assertRaisesRegex(contract.ContractError, "aggregate nodes"):
            contract.decode_closure(b'{"a":' + leaf + b"}")
        tree: object = {}
        for _ in range(3):
            tree = [tree] * 101
        with self.assertRaisesRegex(contract.ContractError, "aggregate nodes"):
            contract.canonical_json({"a": tree})
        cycle: list[object] = []
        cycle.extend([cycle] * 256)
        for operation in (contract.canonical_json,
                          lambda value: bounded_deepcopy(value, MAX_CLOSURE_BYTES)):
            with self.assertRaises(contract.ContractError):
                operation(cycle)

    def test_duplicate_float_overflow_and_noncanonical_inputs_fail(self) -> None:
        bad = [
            b'{"a":1,"a":1}', b'{"a":1.0}', b'{"a":9223372036854775808}',
            b' {}', b'{}\n', b'{"b":1,"a":2}', b'{"a":"\xff"}',
        ]
        for raw in bad:
            with self.subTest(raw=raw):
                with self.assertRaises(contract.ContractError):
                    contract.decode_closure(raw)

    def test_depth_width_array_string_and_hostile_unicode_bounds(self) -> None:
        depth_eighteen = None
        for _ in range(17):
            depth_eighteen = {"a": depth_eighteen}
        measure_json(depth_eighteen, 1_000_000)
        for value in ({"a": depth_eighteen},
                      {f"a{index}": None for index in range(65)},
                      [None] * 257, "x" * 16_385, {"a": "unsafe\u202e"}):
            with self.assertRaises(contract.ContractError):
                measure_json(value, 1_000_000)
        with self.assertRaises(contract.ContractError):
            decode_canonical_json(b'{"a":"\xff"}', 1_000_000)

    def test_checker_accepts_the_pinned_golden(self) -> None:
        run = subprocess.run(
            [sys.executable, "-B", "harness/proposal_bound_grant_request_contract_check.py",
             "--golden", "."], cwd=ROOT, text=True, capture_output=True, check=False)
        self.assertEqual(run.returncode, 0, run.stderr)
        self.assertEqual(run.stdout.strip(), SUCCESS_MARKER)

    @unittest.skipIf(Draft202012Validator is None or Registry is None,
                     "jsonschema/referencing are unavailable in source-only Python")
    def test_schema_registry_validates_the_exact_golden(self) -> None:
        contract_root = ROOT / "docs/contracts"
        names = [
            "proposal-bound-grant-request-v1.schema.json",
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
