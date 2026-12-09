"""Exact local shapes and authority-neutral projection reconstruction."""

from __future__ import annotations

import re

from kernel_decision_contract.constants import (
    TRANSACTION_API, TRANSACTION_KIND, TRANSACTION_MODE,
)
from kernel_decision_contract.transaction import validate_decision_transaction

from .codec import ContractError, bounded_deepcopy, canonical_json, exact_object
from .constants import (
    APPROVAL_POLICY_FIELDS, ATTESTATION_FIELDS, AUTHORIZATION_DECISION,
    CANONICALIZATION, GRANT_REF_FIELDS, MAX_APPROVAL_RECORDS,
    MAX_PROJECTION_BYTES, MAX_SHORT_BYTES, POLICY_STATE, PROJECTED_TRANSACTION_FIELDS,
    PROJECTION_API, PROJECTION_FIELDS, PROJECTION_KIND, PROJECTION_MODE,
    PROPOSAL_BINDING_STATE,
)

_HASH_RE = re.compile(r"[0-9a-f]{64}\Z")


def _text(value: object, label: str, maximum: int = MAX_SHORT_BYTES) -> str:
    if type(value) is not str or not 1 <= len(value.encode("utf-8")) <= maximum:
        raise ContractError(f"{label} must be non-empty text of at most {maximum} bytes")
    return value


def _hash(value: object, label: str, *, blank: bool = False) -> str:
    if blank and value == "":
        return value
    if type(value) is not str or _HASH_RE.fullmatch(value) is None:
        raise ContractError(f"{label} must be 64 lowercase hexadecimal characters")
    return value


def validate_attestations(value: object) -> dict[str, object]:
    node = exact_object(value, ATTESTATION_FIELDS, "attestations")
    if any(item is not False for item in node.values()):
        raise ContractError("all twenty-two projection attestations must be false")
    return node


def validate_grant_ref(value: object) -> dict[str, object]:
    node = exact_object(value, GRANT_REF_FIELDS, "capability_grant_ref")
    _text(node["authority_domain"], "capability_grant_ref.authority_domain")
    digest = _hash(node["grant_sha256"], "capability_grant_ref.grant_sha256")
    if node["grant_id"] != f"capability-grant-{digest}":
        raise ContractError("capability_grant_ref.grant_id must bind grant_sha256")
    return node


def _approval_ref(value: object, label: str) -> dict[str, object]:
    fields = {"approval_id", "approval_sha256", "authority_domain"}
    node = exact_object(value, fields, label)
    digest = _hash(node["approval_sha256"], f"{label}.approval_sha256")
    if node["approval_id"] != f"approval-record-{digest}":
        raise ContractError(f"{label}.approval_id must bind approval_sha256")
    _text(node["authority_domain"], f"{label}.authority_domain")
    return node


def validate_approval_policy(value: object) -> dict[str, object]:
    node = exact_object(value, APPROVAL_POLICY_FIELDS, "approval_policy")
    if node["policy_state"] != POLICY_STATE:
        raise ContractError("approval_policy.policy_state must remain not_evaluated")
    if node["required_threshold"] is not None:
        raise ContractError("approval_policy.required_threshold must remain null")
    if node["separation_of_duties_proof"] is not None:
        raise ContractError("approval_policy.separation_of_duties_proof must remain null")
    refs = node["record_refs"]
    if type(refs) is not list or len(refs) > MAX_APPROVAL_RECORDS:
        raise ContractError("approval_policy.record_refs cardinality must be 0..32")
    for index, item in enumerate(refs):
        _approval_ref(item, f"approval_policy.record_refs[{index}]")
    encoded = [canonical_json(item, MAX_PROJECTION_BYTES) for item in refs]
    if encoded != sorted(encoded) or len(encoded) != len(set(encoded)):
        raise ContractError("approval_policy.record_refs must be sorted and unique")
    _validate_authority_domains(node["authority_domains"], refs)
    return node


def _validate_authority_domains(value: object, refs: list[dict]) -> None:
    if type(value) is not list or len(value) > MAX_APPROVAL_RECORDS:
        raise ContractError("approval_policy.authority_domains cardinality must be 0..32")
    for index, item in enumerate(value):
        _text(item, f"approval_policy.authority_domains[{index}]")
    if value != sorted(set(value), key=lambda item: item.encode("utf-8")):
        raise ContractError("approval_policy.authority_domains must be sorted and unique")
    expected = sorted({item["authority_domain"] for item in refs},
                      key=lambda item: item.encode("utf-8"))
    if value != expected:
        raise ContractError("approval_policy.authority_domains must project record_refs")


def projected_transaction(spec: dict[str, object]) -> dict[str, object]:
    result = {field: bounded_deepcopy(spec[field], MAX_PROJECTION_BYTES)
              for field in PROJECTED_TRANSACTION_FIELDS}
    result.update({
        "api_version": TRANSACTION_API,
        "canonicalization": CANONICALIZATION,
        "decision_transaction_id": spec["decision_transaction_id"],
        "decision_transaction_sha256": spec["proposal_sha256"],
        "kind": TRANSACTION_KIND,
        "transaction_mode": TRANSACTION_MODE,
    })
    return result


def _validate_projected_transaction(spec: dict[str, object]) -> None:
    try:
        transaction = validate_decision_transaction(projected_transaction(spec))
    except ValueError as error:
        raise ContractError(f"projected DecisionTransaction is invalid: {error}") from error
    if transaction["compensation"]["applicability"] != "not_applicable":
        raise ContractError("required compensation is unavailable in projection v1")


def validate_projection_shape(value: object, *, allow_blank: bool = False
                              ) -> dict[str, object]:
    spec = exact_object(value, PROJECTION_FIELDS, "unsigned projection")
    constants = {
        "api_version": PROJECTION_API, "authorization_decision": AUTHORIZATION_DECISION,
        "canonicalization": CANONICALIZATION, "kind": PROJECTION_KIND,
        "projection_mode": PROJECTION_MODE,
        "proposal_authority_binding_state": PROPOSAL_BINDING_STATE,
    }
    if any(spec[field] != expected for field, expected in constants.items()):
        raise ContractError("unsigned projection fixed vocabulary drifted")
    if any(spec[field] is not None for field in (
            "authorization_receipt_id", "grant_issuance_receipt_id", "kernel_signature")):
        raise ContractError("receipt identifiers and kernel_signature must remain null")
    validate_attestations(spec["attestations"])
    validate_grant_ref(spec["capability_grant_ref"])
    validate_approval_policy(spec["approval_policy"])
    _hash(spec["spec_sha256"], "spec_sha256", blank=allow_blank)
    _validate_projected_transaction(spec)
    return spec
