"""Unsigned ATS structural projection derivation, sealing, and validation."""

from __future__ import annotations

import hashlib

from .codec import (
    ContractError, bounded_deepcopy, canonical_json, decode_canonical_json,
    exact_object,
)
from .constants import (
    ATTESTATION_FIELDS, AUTHORIZATION_DECISION, CANONICALIZATION,
    MAX_PROJECTION_BYTES, PROJECTED_TRANSACTION_FIELDS, PROJECTION_API,
    PROJECTION_DOMAIN, PROJECTION_FIELDS, PROJECTION_KIND, PROJECTION_MODE,
    PROPOSAL_BINDING_STATE,
)
from .relations import (
    project_approval_policy, project_grant_ref, validate_approval_resolution,
    validate_transaction_grant_relations, validated_approval_records,
    validated_grant, validated_transaction,
)
from .shape import validate_projection_shape


def _blanked(value: object) -> dict[str, object]:
    exact_object(value, PROJECTION_FIELDS, "projection digest input")
    result = bounded_deepcopy(value, MAX_PROJECTION_BYTES)
    result["spec_sha256"] = ""
    return result


def unsigned_projection_digest(value: object) -> str:
    """Return the local self-digest; this does not establish source provenance."""
    spec = validate_projection_shape(value, allow_blank=True)
    raw = canonical_json(_blanked(spec), MAX_PROJECTION_BYTES)
    return hashlib.sha256(PROJECTION_DOMAIN + raw).hexdigest()


def _validate_unsigned_projection_local(value: object) -> dict[str, object]:
    spec = validate_projection_shape(value)
    if len(canonical_json(spec, MAX_PROJECTION_BYTES)) > MAX_PROJECTION_BYTES:
        raise ContractError("unsigned projection exceeds its byte ceiling")
    if spec["spec_sha256"] != unsigned_projection_digest(spec):
        raise ContractError("spec_sha256 does not match the canonical preimage")
    return spec


def _seal_unsigned_projection_local(value: object) -> dict[str, object]:
    if type(value) is not dict or value.get("spec_sha256") != "":
        raise ContractError("sealing an unsigned projection requires blank spec_sha256")
    spec = bounded_deepcopy(
        validate_projection_shape(value, allow_blank=True), MAX_PROJECTION_BYTES)
    digest = unsigned_projection_digest(spec)
    spec["spec_sha256"] = digest
    return _validate_unsigned_projection_local(spec)


def _derive_checked(transaction: dict[str, object], grant: dict[str, object]
                    ) -> dict[str, object]:
    spec = {field: bounded_deepcopy(transaction[field], MAX_PROJECTION_BYTES)
            for field in PROJECTED_TRANSACTION_FIELDS}
    spec.update({
        "api_version": PROJECTION_API,
        "approval_policy": project_approval_policy(grant),
        "authorization_decision": AUTHORIZATION_DECISION,
        "authorization_receipt_id": None,
        "canonicalization": CANONICALIZATION,
        "capability_grant_ref": project_grant_ref(grant),
        "decision_transaction_id": transaction["decision_transaction_id"],
        "grant_issuance_receipt_id": None,
        "kernel_signature": None,
        "kind": PROJECTION_KIND,
        "projection_mode": PROJECTION_MODE,
        "proposal_authority_binding_state": PROPOSAL_BINDING_STATE,
        "proposal_sha256": transaction["decision_transaction_sha256"],
        "spec_sha256": "",
    })
    return _seal_unsigned_projection_local(spec)


def derive_unsigned_projection(transaction: object, grant: object,
                               approval_records: object) -> dict[str, object]:
    checked_transaction = validated_transaction(transaction)
    checked_grant = validated_grant(grant)
    checked_approvals = validated_approval_records(approval_records)
    if checked_transaction["compensation"]["applicability"] != "not_applicable":
        raise ContractError("required compensation is unavailable in projection v1")
    validate_transaction_grant_relations(checked_transaction, checked_grant)
    validate_approval_resolution(checked_grant, checked_approvals)
    return _derive_checked(checked_transaction, checked_grant)


def _compare_to_sources(value: object, transaction: object, grant: object,
                        approval_records: object) -> dict[str, object]:
    supplied = _validate_unsigned_projection_local(value)
    expected = derive_unsigned_projection(transaction, grant, approval_records)
    if (canonical_json(supplied, MAX_PROJECTION_BYTES) !=
            canonical_json(expected, MAX_PROJECTION_BYTES)):
        raise ContractError("unsigned projection differs from fresh source derivation")
    return supplied


def validate_unsigned_projection(value: object, transaction: object, grant: object,
                                 approval_records: object) -> dict[str, object]:
    return _compare_to_sources(value, transaction, grant, approval_records)


def seal_unsigned_projection(value: object, transaction: object, grant: object,
                             approval_records: object) -> dict[str, object]:
    sealed = _seal_unsigned_projection_local(value)
    return _compare_to_sources(sealed, transaction, grant, approval_records)


def decode_unsigned_projection(raw: bytes, transaction: object, grant: object,
                               approval_records: object) -> dict[str, object]:
    value = decode_canonical_json(raw, MAX_PROJECTION_BYTES)
    return _compare_to_sources(value, transaction, grant, approval_records)


def false_attestations() -> dict[str, bool]:
    return {field: False for field in ATTESTATION_FIELDS}
